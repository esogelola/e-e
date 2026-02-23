package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sogemman/e-e/internal/display"
	"github.com/sogemman/e-e/internal/engine"
	"github.com/sogemman/e-e/internal/execution"
	"github.com/sogemman/e-e/internal/feeds"
	"github.com/sogemman/e-e/internal/strategy"
	"github.com/spf13/cobra"
)

var (
	simStrategy string
	simMarket   string
	simDuration time.Duration
	simUSDC     float64
)

var simulateCmd = &cobra.Command{
	Use:   "simulate",
	Short: "Run a strategy in simulation mode against live feeds",
	Long:  "Connects to live market feeds, runs a strategy, and simulates order fills. Reports P&L on exit.",
	RunE:  runSimulate,
}

func init() {
	simulateCmd.Flags().StringVar(&simStrategy, "strategy", "maker", "Strategy name ("+strings.Join(strategy.List(), ", ")+")")
	simulateCmd.Flags().StringVar(&simMarket, "market", "", "Polymarket asset ID (default: auto-discover nearest-expiry BTC market)")
	simulateCmd.Flags().DurationVar(&simDuration, "duration", 10*time.Minute, "Simulation duration (e.g. 10m, 1h)")
	simulateCmd.Flags().Float64Var(&simUSDC, "usdc", 10000, "Initial USDC balance")
	rootCmd.AddCommand(simulateCmd)
}

func runSimulate(cmd *cobra.Command, args []string) error {
	cfg := AppConfig

	display.PrintHeader("simulate")

	// Resolve strategy.
	strat, ok := strategy.Get(simStrategy)
	if !ok {
		return fmt.Errorf("unknown strategy %q (available: %s)", simStrategy, strings.Join(strategy.List(), ", "))
	}
	fmt.Fprintf(os.Stderr, "  Strategy:  %s\n", display.InfoStyle.Render(simStrategy))
	fmt.Fprintf(os.Stderr, "  USDC:      %s\n", display.InfoStyle.Render(fmt.Sprintf("%.0f", simUSDC)))
	fmt.Fprintf(os.Stderr, "  Duration:  %s\n", display.InfoStyle.Render(simDuration.String()))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle Ctrl+C.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Fprintf(os.Stderr, "\n  Stopping simulation...\n")
		cancel()
	}()

	// Duration limit.
	if simDuration > 0 {
		ctx, cancel = context.WithTimeout(ctx, simDuration)
		defer cancel()
	}

	// Discover or use explicit market.
	var assetIDs []string
	var marketMeta feeds.MarketSnapshot

	if simMarket != "" {
		assetIDs = []string{simMarket}
		marketMeta = feeds.MarketSnapshot{AssetID: simMarket}
	} else {
		// Default: find the current/next 5-minute BTC up/down market.
		fmt.Fprintf(os.Stderr, "  Discovering 5m BTC up/down market...\n")
		discoverCtx, discoverCancel := context.WithTimeout(ctx, 15*time.Second)
		snap, err := feeds.Discover5mMarket(discoverCtx, cfg.Polymarket.GammaURL)
		discoverCancel()
		if err != nil {
			return fmt.Errorf("market discovery failed: %w", err)
		}

		marketMeta = *snap
		assetIDs = []string{marketMeta.AssetID}
		fmt.Fprintf(os.Stderr, "  Market:    %s\n", display.InfoStyle.Render(marketMeta.Question))
		fmt.Fprintf(os.Stderr, "  Asset ID:  %s\n", display.MutedStyle.Render(marketMeta.AssetID))
		fmt.Fprintf(os.Stderr, "  Expires:   %s\n", display.MutedStyle.Render(marketMeta.ExpiresAt.Format(time.RFC3339)))
	}

	// Create sim executor.
	sim := execution.NewSimExecutor(simUSDC)

	// Create feeds + channels.
	priceCh := make(chan feeds.PriceUpdate, 100)
	marketCh := make(chan feeds.MarketSnapshot, 100)

	cbFeed := feeds.NewCoinbaseFeed(cfg.Exchange.WSURL, cfg.Exchange.Symbol)
	polyFeed := feeds.NewPolymarketFeed(cfg.Polymarket.WSURL, assetIDs)

	// Start feeds.
	var feedWg sync.WaitGroup

	feedWg.Add(1)
	go func() {
		defer feedWg.Done()
		cbFeed.Run(ctx, priceCh)
	}()

	feedWg.Add(1)
	go func() {
		defer feedWg.Done()
		polyFeed.Run(ctx, marketCh)
	}()

	// Start engine.
	eng := engine.New(strat, sim, marketMeta)
	engineDone := make(chan struct{})
	go func() {
		eng.Run(priceCh, marketCh)
		close(engineDone)
	}()

	fmt.Fprintf(os.Stderr, "\n  %s\n\n", display.SuccessStyle.Render("Simulation running..."))

	// Status line updates.
	startTime := time.Now()
	statusTicker := time.NewTicker(2 * time.Second)
	defer statusTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			// Graceful shutdown: close feeds first.
			cbFeed.Close()
			polyFeed.Close()
			feedWg.Wait()

			// Close channels to let engine drain and exit.
			close(priceCh)
			close(marketCh)
			<-engineDone

			elapsed := time.Since(startTime)

			// Compute mid from last known book.
			summary := sim.Summary(marketMeta.BestBid)

			// Print P&L summary.
			fmt.Fprintf(os.Stderr, "\n")
			fmt.Fprintf(os.Stderr, "  %s\n\n", display.TitleStyle.Render("Simulation Summary"))
			fmt.Fprintf(os.Stderr, "  Duration:      %s\n", display.MutedStyle.Render(elapsed.Truncate(time.Second).String()))
			fmt.Fprintf(os.Stderr, "  Events:        %s\n", display.MutedStyle.Render(fmt.Sprintf("%d", eng.EventCount())))
			fmt.Fprintf(os.Stderr, "  Orders placed: %s\n", display.MutedStyle.Render(fmt.Sprintf("%d", summary.PlaceCount)))
			fmt.Fprintf(os.Stderr, "  Orders filled: %s\n", display.MutedStyle.Render(fmt.Sprintf("%d", summary.FillCount)))
			fmt.Fprintf(os.Stderr, "  Cancels:       %s\n", display.MutedStyle.Render(fmt.Sprintf("%d", summary.CancelCount)))
			fmt.Fprintf(os.Stderr, "  Open orders:   %s\n", display.MutedStyle.Render(fmt.Sprintf("%d", summary.OpenOrders)))
			fmt.Fprintf(os.Stderr, "\n")
			fmt.Fprintf(os.Stderr, "  Initial USDC:  %s\n", display.MutedStyle.Render(fmt.Sprintf("%.2f", summary.InitialUSDC)))
			fmt.Fprintf(os.Stderr, "  Final USDC:    %s\n", display.MutedStyle.Render(fmt.Sprintf("%.2f", summary.FinalUSDC)))
			fmt.Fprintf(os.Stderr, "  Locked USDC:   %s\n", display.MutedStyle.Render(fmt.Sprintf("%.2f", summary.LockedUSDC)))
			fmt.Fprintf(os.Stderr, "  YES tokens:    %s\n", display.MutedStyle.Render(fmt.Sprintf("%.2f", summary.YesTokens)))
			fmt.Fprintf(os.Stderr, "  Total value:   %s\n", display.MutedStyle.Render(fmt.Sprintf("%.2f", summary.TotalValue)))

			pnlStyle := display.SuccessStyle
			pnlSign := "+"
			if summary.NetPnL < 0 {
				pnlStyle = display.ErrorStyle
				pnlSign = ""
			}
			fmt.Fprintf(os.Stderr, "  Net P&L:       %s\n", pnlStyle.Render(fmt.Sprintf("%s%.2f USDC", pnlSign, summary.NetPnL)))
			fmt.Fprintf(os.Stderr, "\n")

			return nil

		case <-statusTicker.C:
			elapsed := time.Since(startTime)

			cbHealth := cbFeed.Health()
			cbStatus := "ok"
			if !cbHealth.Connected {
				cbStatus = "down"
			}

			polyHealth := polyFeed.Health()
			polyStatus := "ok"
			if !polyHealth.Connected {
				polyStatus = "down"
			}

			fmt.Fprintf(os.Stderr, "\r  Sim: events=%d | ref=%s | poly=%s | elapsed=%s   ",
				eng.EventCount(),
				cbStatus,
				polyStatus,
				elapsed.Truncate(time.Second),
			)
		}
	}
}
