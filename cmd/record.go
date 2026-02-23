package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sogemman/e-e/internal/feeds"
	"github.com/sogemman/e-e/internal/recorder"
	"github.com/spf13/cobra"
)

var (
	recordMarkets  string
	recordDuration time.Duration
)

var recordCmd = &cobra.Command{
	Use:   "record",
	Short: "Record structured feed data to JSONL",
	Long:  "Starts both feeds and writes structured, replayable event logs to a run directory.",
	RunE:  runRecord,
}

func init() {
	recordCmd.Flags().StringVar(&recordMarkets, "markets", "", "Explicit asset IDs (comma-separated, bypasses auto-discovery)")
	recordCmd.Flags().DurationVar(&recordDuration, "duration", 0, "Recording duration (e.g. 1h, 30m). Default: until Ctrl+C")
	rootCmd.AddCommand(recordCmd)
}

func runRecord(cmd *cobra.Command, args []string) error {
	cfg := AppConfig

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle Ctrl+C.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Fprintf(os.Stderr, "\n  Stopping recording...\n")
		cancel()
	}()

	// Duration limit.
	if recordDuration > 0 {
		ctx, cancel = context.WithTimeout(ctx, recordDuration)
		defer cancel()
	}

	// Discover or parse markets.
	var markets []feeds.MarketSnapshot
	var assetIDs []string
	marketsByAsset := make(map[string]feeds.MarketSnapshot)

	if recordMarkets != "" {
		// Explicit asset IDs — no discovery needed.
		for _, id := range strings.Split(recordMarkets, ",") {
			id = strings.TrimSpace(id)
			if id != "" {
				assetIDs = append(assetIDs, id)
			}
		}
	} else {
		fmt.Fprintf(os.Stderr, "  Discovering Polymarket markets...\n")
		discoverCtx, discoverCancel := context.WithTimeout(ctx, 15*time.Second)
		var err error
		markets, err = feeds.DiscoverMarkets(discoverCtx, cfg.Polymarket.GammaURL)
		discoverCancel()
		if err != nil {
			fmt.Fprintf(os.Stderr, "  Warning: Polymarket discovery failed: %v\n", err)
			fmt.Fprintf(os.Stderr, "  Continuing with Coinbase feed only...\n")
		}

		for _, m := range markets {
			if m.AssetID != "" {
				assetIDs = append(assetIDs, m.AssetID)
				marketsByAsset[m.AssetID] = m
			}
		}
	}

	// Build market info for meta.
	var marketInfos []recorder.MarketInfo
	for _, m := range markets {
		if m.AssetID != "" {
			marketInfos = append(marketInfos, recorder.MarketInfo{
				AssetID:     m.AssetID,
				ConditionID: m.ConditionID,
				Question:    m.Question,
			})
		}
	}

	// Create recorder.
	meta := recorder.RunMeta{
		StartTime: time.Now().UTC(),
		RefSource: cfg.Exchange.Provider,
		RefSymbol: cfg.Exchange.Symbol,
		Markets:   marketInfos,
		EEVersion: Version,
	}

	rec, err := recorder.New(cfg.Record.RunsDir, meta)
	if err != nil {
		return fmt.Errorf("create recorder: %w", err)
	}

	// Write run_start meta event.
	rec.RecordMeta("run_start", nil)

	fmt.Fprintf(os.Stderr, "  Recording to %s\n", rec.Dir())

	// Start feeds.
	priceCh := make(chan feeds.PriceUpdate, 100)
	marketCh := make(chan feeds.MarketSnapshot, 100)

	cbFeed := feeds.NewCoinbaseFeed(cfg.Exchange.WSURL, cfg.Exchange.Symbol)

	var polyFeed *feeds.PolymarketFeed
	if len(assetIDs) > 0 {
		polyFeed = feeds.NewPolymarketFeed(cfg.Polymarket.WSURL, assetIDs)
	}

	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		cbFeed.Run(ctx, priceCh)
	}()

	if polyFeed != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			polyFeed.Run(ctx, marketCh)
		}()
	}

	// Consumer goroutines — range until channels are closed on shutdown.
	var consumerWg sync.WaitGroup

	consumerWg.Add(1)
	go func() {
		defer consumerWg.Done()
		for p := range priceCh {
			if err := rec.RecordPrice(p); err != nil {
				slog.Error("record price failed", "err", err)
			}
		}
	}()

	consumerWg.Add(1)
	go func() {
		defer consumerWg.Done()
		for m := range marketCh {
			// Merge with discovered metadata.
			if existing, ok := marketsByAsset[m.AssetID]; ok {
				m.Question = existing.Question
				m.ConditionID = existing.ConditionID
				m.ExpiresAt = existing.ExpiresAt
			}
			if err := rec.RecordMarket(m); err != nil {
				slog.Error("record market failed", "err", err)
			}
		}
	}()

	// Status line updates.
	startTime := time.Now()
	statusTicker := time.NewTicker(2 * time.Second)
	defer statusTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			// Stop feeds first so no more events are produced.
			cbFeed.Close()
			if polyFeed != nil {
				polyFeed.Close()
			}
			wg.Wait()

			// Close channels to let consumers drain remaining events and exit.
			close(priceCh)
			close(marketCh)
			consumerWg.Wait()

			// Write run_stop meta event.
			rec.RecordMeta("run_stop", nil)
			rec.Close()

			elapsed := time.Since(startTime)
			fmt.Fprintf(os.Stderr, "\n  Recording complete\n")
			fmt.Fprintf(os.Stderr, "  Run ID:     %s\n", rec.RunID())
			fmt.Fprintf(os.Stderr, "  Directory:  %s\n", rec.Dir())
			fmt.Fprintf(os.Stderr, "  Events:     %d\n", rec.EventCount())
			fmt.Fprintf(os.Stderr, "  Duration:   %s\n", elapsed.Truncate(time.Second))
			return nil

		case <-statusTicker.C:
			elapsed := time.Since(startTime)

			cbHealth := cbFeed.Health()
			cbStatus := "ok"
			if !cbHealth.Connected {
				cbStatus = "down"
			}

			polyStatus := "n/a"
			if polyFeed != nil {
				ph := polyFeed.Health()
				if ph.Connected {
					polyStatus = "ok"
				} else {
					polyStatus = "down"
				}
			}

			fmt.Fprintf(os.Stderr, "\r  Recording: %s | events: %d | ref: %s | poly: %s | elapsed: %s   ",
				rec.RunID(),
				rec.EventCount(),
				cbStatus,
				polyStatus,
				elapsed.Truncate(time.Second),
			)
		}
	}
}
