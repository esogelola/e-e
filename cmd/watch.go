package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/sogemman/e-e/internal/display"
	"github.com/sogemman/e-e/internal/feeds"
	eelog "github.com/sogemman/e-e/internal/log"
	"github.com/spf13/cobra"
)

var (
	watchNoColor bool
	watchLog     bool
)

var watchCmd = &cobra.Command{
	Use:   "watch",
	Short: "Live dual-feed scrolling event log",
	Long:  "Starts both Coinbase and Polymarket feeds and displays a scrolling event log.",
	RunE:  runWatch,
}

func init() {
	watchCmd.Flags().BoolVar(&watchNoColor, "no-color", false, "Disable color output")
	watchCmd.Flags().BoolVar(&watchLog, "log", false, "Enable JSONL session logging")
	rootCmd.AddCommand(watchCmd)
}

func runWatch(cmd *cobra.Command, args []string) error {
	cfg := AppConfig

	if watchNoColor {
		lipgloss.SetHasDarkBackground(false)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle Ctrl+C.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Println(display.MutedStyle.Render("\n  Shutting down..."))
		cancel()
	}()

	// Optional session logger.
	var logger *eelog.Logger
	if watchLog {
		var err error
		logger, err = eelog.NewSessionLogger(cfg.Logging.Path)
		if err != nil {
			return fmt.Errorf("start logger: %w", err)
		}
		defer logger.Close()
	}

	// Discover Polymarket markets first.
	discoverCtx, discoverCancel := context.WithTimeout(ctx, 15*time.Second)
	markets, err := feeds.DiscoverMarkets(discoverCtx, cfg.Polymarket.GammaURL)
	discoverCancel()
	if err != nil {
		fmt.Println(display.WarningStyle.Render(fmt.Sprintf("  Polymarket discovery failed: %v", err)))
		fmt.Println(display.MutedStyle.Render("  Continuing with Coinbase feed only..."))
	}

	if logger != nil {
		logger.LogEvent("discovery_event", map[string]any{
			"markets_found": len(markets),
		})
	}

	// Collect asset IDs for Polymarket feed.
	var assetIDs []string
	marketsByAsset := make(map[string]feeds.MarketSnapshot)
	for _, m := range markets {
		if m.AssetID != "" {
			assetIDs = append(assetIDs, m.AssetID)
			marketsByAsset[m.AssetID] = m
		}
	}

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

	// Shared state for summary line.
	var mu sync.Mutex
	var latestPrice *feeds.PriceUpdate
	latestMarket := struct {
		bid, ask float64
	}{}
	startTime := time.Now()

	display.PrintHeader("watch")

	// Price consumer goroutine — throttled to 1/sec.
	go func() {
		lastPrint := time.Time{}
		for {
			select {
			case <-ctx.Done():
				return
			case p, ok := <-priceCh:
				if !ok {
					return
				}
				mu.Lock()
				latestPrice = &p
				mu.Unlock()
				if logger != nil {
					logger.LogEvent("feed_event", p)
				}
				now := time.Now()
				if now.Sub(lastPrint) < time.Second {
					continue
				}
				lastPrint = now
				spread := p.Ask - p.Bid
				fmt.Printf("%s %s   %s  bid %s / ask %s  sprd: %s\n",
					display.FormatTimestamp(p.LocalTS),
					display.FormatTag("CB", "TICK"),
					display.FormatPrice(p.Last),
					display.FormatPrice(p.Bid),
					display.FormatPrice(p.Ask),
					display.FormatPrice(spread),
				)
			}
		}
	}()

	// Market consumer goroutine — throttled per asset+event.
	go func() {
		lastPrint := make(map[string]time.Time)
		for {
			select {
			case <-ctx.Done():
				return
			case m, ok := <-marketCh:
				if !ok {
					return
				}
				// Merge with discovered metadata.
				if existing, ok := marketsByAsset[m.AssetID]; ok {
					m.Question = existing.Question
					m.ConditionID = existing.ConditionID
					m.ExpiresAt = existing.ExpiresAt
				}
				mu.Lock()
				latestMarket.bid = m.BestBid
				latestMarket.ask = m.BestAsk
				mu.Unlock()
				if logger != nil {
					logger.LogEvent("feed_event", m)
				}
				eventKey := m.MsgType + ":" + m.AssetID
				now := time.Now()
				if now.Sub(lastPrint[eventKey]) < time.Second {
					continue
				}
				lastPrint[eventKey] = now
				spread := m.BestAsk - m.BestBid
				switch m.MsgType {
				case "book":
					fmt.Printf("%s %s   bid %s / ask %s  sprd: %.2f\n",
						display.FormatTimestamp(m.LocalTS),
						display.FormatTag("PM", "BOOK"),
						display.FormatBid(m.BestBid),
						display.FormatAsk(m.BestAsk),
						spread,
					)
				case "price_change":
					fmt.Printf("%s %s    bid %s / ask %s  sprd: %.2f\n",
						display.FormatTimestamp(m.LocalTS),
						display.FormatTag("PM", "BBA"),
						display.FormatBid(m.BestBid),
						display.FormatAsk(m.BestAsk),
						spread,
					)
				case "last_trade_price":
					fmt.Printf("%s %s  last %s\n",
						display.FormatTimestamp(m.LocalTS),
						display.FormatTag("PM", "TRADE"),
						display.FormatBid(m.LastPrice),
					)
				default:
					fmt.Printf("%s %s   bid %s / ask %s\n",
						display.FormatTimestamp(m.LocalTS),
						display.FormatTag("PM", m.MsgType),
						display.FormatBid(m.BestBid),
						display.FormatAsk(m.BestAsk),
					)
				}
			}
		}
	}()

	// Summary ticker — every 5 seconds.
	summaryTicker := time.NewTicker(5 * time.Second)
	defer summaryTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			cbFeed.Close()
			if polyFeed != nil {
				polyFeed.Close()
			}
			wg.Wait()
			if logger != nil {
				fmt.Println(display.MutedStyle.Render(fmt.Sprintf("  Log saved: %s", logger.Path())))
			}
			return nil
		case <-summaryTicker.C:
			mu.Lock()
			uptime := time.Since(startTime)
			uptimeStr := fmt.Sprintf("%dm %ds", int(uptime.Minutes()), int(uptime.Seconds())%60)

			priceStr := "---"
			if latestPrice != nil {
				priceStr = display.FormatPrice(latestPrice.Last)
			}

			pmStr := "---"
			if latestMarket.bid > 0 || latestMarket.ask > 0 {
				pmStr = fmt.Sprintf("%s/%s",
					display.FormatBid(latestMarket.bid),
					display.FormatAsk(latestMarket.ask),
				)
			}

			cbStatus := "ok"
			cbHealth := cbFeed.Health()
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
			mu.Unlock()

			sep := display.MutedStyle.Render(
				fmt.Sprintf("── %s │ pm %s │ feeds %s/%s │ %s ──",
					priceStr, pmStr, cbStatus, polyStatus, uptimeStr),
			)
			fmt.Println(sep)
		}
	}
}
