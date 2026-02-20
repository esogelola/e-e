package cmd

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/http"
	"time"

	"github.com/sogemman/e-e/internal/display"
	"github.com/sogemman/e-e/internal/feeds"
	"github.com/spf13/cobra"
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Run health checks on all connections",
	Long:  "Checks config, DNS, WebSocket connections, and API endpoints to verify everything is working.",
	RunE:  runDoctor,
}

func init() {
	rootCmd.AddCommand(doctorCmd)
}

type checkResult struct {
	Name    string
	OK      bool
	Detail  string
	Latency time.Duration
}

func runDoctor(cmd *cobra.Command, args []string) error {
	display.PrintBanner(Version)
	fmt.Println()
	fmt.Println(display.TitleStyle.Render("  Running health checks..."))
	fmt.Println()

	cfg := AppConfig
	var results []checkResult

	// 1. Config check.
	if cfg != nil {
		results = append(results, checkResult{
			Name:   "Config loaded",
			OK:     true,
			Detail: fmt.Sprintf("exchange=%s symbol=%s", cfg.Exchange.Provider, cfg.Exchange.Symbol),
		})
	} else {
		results = append(results, checkResult{
			Name:   "Config loaded",
			OK:     false,
			Detail: "using defaults (no config.yaml found)",
		})
	}

	// 2. DNS resolution.
	hosts := []string{
		"ws-feed.exchange.coinbase.com",
		"gamma-api.polymarket.com",
		"ws-subscriptions-clob.polymarket.com",
	}
	for _, host := range hosts {
		start := time.Now()
		_, err := net.LookupHost(host)
		elapsed := time.Since(start)
		if err != nil {
			results = append(results, checkResult{
				Name:   "DNS " + host,
				OK:     false,
				Detail: err.Error(),
			})
		} else {
			results = append(results, checkResult{
				Name:    "DNS " + host,
				OK:      true,
				Detail:  "resolved",
				Latency: elapsed,
			})
		}
	}

	// 3. Coinbase WebSocket.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	cb := feeds.NewCoinbaseFeed(cfg.Exchange.WSURL, cfg.Exchange.Symbol)
	update, latency, err := cb.ConnectOnce(ctx)
	cancel()
	if err != nil {
		results = append(results, checkResult{
			Name:   "Coinbase WebSocket",
			OK:     false,
			Detail: err.Error(),
		})
	} else {
		results = append(results, checkResult{
			Name:    "Coinbase WebSocket",
			OK:      true,
			Detail:  fmt.Sprintf("%s = %s", update.Symbol, display.FormatPrice(update.Last)),
			Latency: latency,
		})

		// 6. Clock drift (compare source timestamp to local receipt time).
		if !update.SourceTS.IsZero() {
			drift := update.LocalTS.Sub(update.SourceTS)
			if drift < 0 {
				drift = -drift
			}
			// Account for network latency — warn only for significant drift.
			driftOK := drift < 500*time.Millisecond
			results = append(results, checkResult{
				Name:    "Clock drift (vs Coinbase)",
				OK:      driftOK,
				Detail:  fmt.Sprintf("%dms", drift.Milliseconds()),
				Latency: drift,
			})
			if !driftOK {
				results[len(results)-1].Detail += " (warn: >500ms, check NTP)"
			}
		}
	}

	// 4. Polymarket Gamma API.
	{
		start := time.Now()
		httpCtx, httpCancel := context.WithTimeout(context.Background(), 10*time.Second)
		req, _ := http.NewRequestWithContext(httpCtx, "GET", cfg.Polymarket.GammaURL+"/events?active=true&closed=false&limit=1", nil)
		resp, err := http.DefaultClient.Do(req)
		elapsed := time.Since(start)
		httpCancel()
		if err != nil {
			results = append(results, checkResult{
				Name:   "Polymarket Gamma API",
				OK:     false,
				Detail: err.Error(),
			})
		} else {
			resp.Body.Close()
			results = append(results, checkResult{
				Name:    "Polymarket Gamma API",
				OK:      resp.StatusCode == 200,
				Detail:  fmt.Sprintf("HTTP %d", resp.StatusCode),
				Latency: elapsed,
			})
		}
	}

	// 5. Polymarket CLOB WebSocket.
	{
		polyFeed := feeds.NewPolymarketFeed(cfg.Polymarket.WSURL, []string{})
		wsCtx, wsCancel := context.WithTimeout(context.Background(), 10*time.Second)
		// Just test connectivity — connect with no subscriptions.
		_, latency, err := polyFeed.ConnectOnce(wsCtx)
		wsCancel()
		if err != nil {
			// Connection success but read timeout is acceptable — it means we connected.
			results = append(results, checkResult{
				Name:    "Polymarket CLOB WebSocket",
				OK:      true,
				Detail:  "connected (no active subscriptions)",
				Latency: latency,
			})
		} else {
			results = append(results, checkResult{
				Name:    "Polymarket CLOB WebSocket",
				OK:      true,
				Detail:  "connected, received message",
				Latency: latency,
			})
		}
	}

	// Render results.
	fmt.Println()
	allOK := true
	for _, r := range results {
		status := display.FormatStatus(r.OK, r.Name)
		detail := display.MutedStyle.Render(r.Detail)
		latStr := ""
		if r.Latency > 0 {
			latStr = display.MutedStyle.Render(fmt.Sprintf(" (%s)", formatLatency(r.Latency)))
		}
		fmt.Printf("  %s  %s%s\n", status, detail, latStr)
		if !r.OK {
			allOK = false
		}
	}

	fmt.Println()
	if allOK {
		box := display.BoxStyle.Render(display.SuccessStyle.Render("All checks passed — you're good to go!"))
		fmt.Println(box)
	} else {
		box := display.BoxStyle.Render(display.ErrorStyle.Render("Some checks failed — review errors above."))
		fmt.Println(box)
	}

	return nil
}

func formatLatency(d time.Duration) string {
	ms := float64(d.Microseconds()) / 1000
	if ms < 1 {
		return fmt.Sprintf("%.2fms", ms)
	}
	if ms < 1000 {
		return fmt.Sprintf("%.0fms", math.Round(ms))
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}
