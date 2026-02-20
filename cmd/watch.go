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
	Short: "Live dual-feed monitoring dashboard",
	Long:  "Starts both Coinbase and Polymarket feeds and displays a live updating dashboard.",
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

	// Dashboard state.
	var mu sync.Mutex
	var latestPrice *feeds.PriceUpdate
	latestMarkets := make(map[string]feeds.MarketSnapshot)
	startTime := time.Now()

	// Consumer goroutines.
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case p := <-priceCh:
				mu.Lock()
				latestPrice = &p
				mu.Unlock()
				if logger != nil {
					logger.LogEvent("feed_event", p)
				}
			}
		}
	}()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-marketCh:
				mu.Lock()
				// Merge with discovered metadata.
				if existing, ok := marketsByAsset[m.AssetID]; ok {
					m.Question = existing.Question
					m.ConditionID = existing.ConditionID
					m.ExpiresAt = existing.ExpiresAt
				}
				latestMarkets[m.AssetID] = m
				mu.Unlock()
				if logger != nil {
					logger.LogEvent("feed_event", m)
				}
			}
		}
	}()

	// Render loop.
	refreshInterval := time.Duration(cfg.Display.RefreshMs) * time.Millisecond
	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()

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
		case <-ticker.C:
			mu.Lock()
			renderDashboard(latestPrice, latestMarkets, cbFeed, polyFeed, startTime, markets)
			mu.Unlock()
		}
	}
}

func renderDashboard(
	price *feeds.PriceUpdate,
	latestMarkets map[string]feeds.MarketSnapshot,
	cbFeed *feeds.CoinbaseFeed,
	polyFeed *feeds.PolymarketFeed,
	startTime time.Time,
	discoveredMarkets []feeds.MarketSnapshot,
) {
	// Clear screen and move cursor to top.
	fmt.Print("\033[H\033[2J")

	uptime := time.Since(startTime)
	uptimeStr := fmt.Sprintf("%dm %ds", int(uptime.Minutes()), int(uptime.Seconds())%60)

	var lines []string

	// BTC section.
	if price != nil {
		age := time.Since(price.LocalTS)
		lines = append(lines, "")
		lines = append(lines, display.TitleStyle.Render(fmt.Sprintf("  BTC-USD (Coinbase)     %s", display.FormatPrice(price.Last))))
		lines = append(lines, display.MutedStyle.Render(fmt.Sprintf(
			"  bid %s  ask %s  age %s",
			display.FormatPrice(price.Bid),
			display.FormatPrice(price.Ask),
			display.FormatAge(age),
		)))
	} else {
		lines = append(lines, "")
		lines = append(lines, display.MutedStyle.Render("  BTC-USD (Coinbase)     connecting..."))
	}

	lines = append(lines, "")

	// Polymarket section.
	if len(latestMarkets) > 0 {
		for _, m := range latestMarkets {
			question := m.Question
			if question == "" {
				question = "BTC market"
			}
			if len(question) > 40 {
				question = question[:37] + "..."
			}

			lines = append(lines, display.InfoStyle.Render(fmt.Sprintf(
				"  Polymarket            bid %.2f  ask %.2f",
				m.BestBid, m.BestAsk,
			)))

			expiryStr := ""
			if !m.ExpiresAt.IsZero() {
				remaining := time.Until(m.ExpiresAt)
				if remaining > 0 {
					expiryStr = fmt.Sprintf("    expires %dm %ds", int(remaining.Minutes()), int(remaining.Seconds())%60)
				} else {
					expiryStr = "    expired"
				}
			}

			lines = append(lines, display.MutedStyle.Render(fmt.Sprintf(
				"  \"%s\"%s",
				question, expiryStr,
			)))
			lines = append(lines, "")
		}
	} else if len(discoveredMarkets) > 0 {
		// Show discovered market info while waiting for WS data.
		m := discoveredMarkets[0]
		question := m.Question
		if len(question) > 40 {
			question = question[:37] + "..."
		}
		lines = append(lines, display.MutedStyle.Render(fmt.Sprintf(
			"  Polymarket            bid %.2f  ask %.2f",
			m.BestBid, m.BestAsk,
		)))
		lines = append(lines, display.MutedStyle.Render(fmt.Sprintf("  \"%s\"    connecting...", question)))
		lines = append(lines, "")
	} else {
		lines = append(lines, display.MutedStyle.Render("  Polymarket            no BTC markets found"))
		lines = append(lines, "")
	}

	// Feed health.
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

	healthLine := fmt.Sprintf("  feeds: poly=%s btc=%s | uptime %s", polyStatus, cbStatus, uptimeStr)
	lines = append(lines, display.MutedStyle.Render(healthLine))

	content := strings.Join(lines, "\n")

	headerStyle := lipgloss.NewStyle().
		Foreground(display.Primary).
		Bold(true)

	header := headerStyle.Render("ECHO ECHO") + display.MutedStyle.Render(" --- watch mode")

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(display.Primary).
		Padding(0, 2).
		BorderTop(true).
		BorderBottom(true).
		BorderLeft(true).
		BorderRight(true).
		Render(fmt.Sprintf("\n %s\n%s\n", header, content))

	fmt.Println(box)
	fmt.Println(display.MutedStyle.Render("  Press Ctrl+C to exit"))
}
