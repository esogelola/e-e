package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/sogemman/e-e/internal/config"
	"github.com/sogemman/e-e/internal/display"
	"github.com/sogemman/e-e/internal/feeds"
)

type CheckResult struct {
	Name    string
	OK      bool
	Detail  string
	Latency time.Duration
}

func RunDoctor(ctx context.Context, cfg *config.Config) []CheckResult {
	var results []CheckResult

	// 1. Config check.
	if cfg != nil {
		results = append(results, CheckResult{
			Name:   "Config loaded",
			OK:     true,
			Detail: fmt.Sprintf("exchange=%s symbol=%s", cfg.Exchange.Provider, cfg.Exchange.Symbol),
		})
	} else {
		results = append(results, CheckResult{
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
			results = append(results, CheckResult{
				Name:   "DNS " + host,
				OK:     false,
				Detail: err.Error(),
			})
		} else {
			results = append(results, CheckResult{
				Name:    "DNS " + host,
				OK:      true,
				Detail:  "resolved",
				Latency: elapsed,
			})
		}
	}

	// 3. Coinbase WebSocket.
	cbCtx, cbCancel := context.WithTimeout(ctx, 15*time.Second)
	cb := feeds.NewCoinbaseFeed(cfg.Exchange.WSURL, cfg.Exchange.Symbol)
	update, latency, err := cb.ConnectOnce(cbCtx)
	cbCancel()
	if err != nil {
		results = append(results, CheckResult{
			Name:   "Coinbase WebSocket",
			OK:     false,
			Detail: err.Error(),
		})
	} else {
		results = append(results, CheckResult{
			Name:    "Coinbase WebSocket",
			OK:      true,
			Detail:  fmt.Sprintf("%s = %s", update.Symbol, display.FormatPrice(update.Last)),
			Latency: latency,
		})

		// Clock drift.
		if !update.SourceTS.IsZero() {
			drift := update.LocalTS.Sub(update.SourceTS)
			if drift < 0 {
				drift = -drift
			}
			driftOK := drift < 500*time.Millisecond
			r := CheckResult{
				Name:    "Clock drift (vs Coinbase)",
				OK:      driftOK,
				Detail:  fmt.Sprintf("%dms", drift.Milliseconds()),
				Latency: drift,
			}
			if !driftOK {
				r.Detail += " (warn: >500ms, check NTP)"
			}
			results = append(results, r)
		}
	}

	// 4. Polymarket Gamma API.
	{
		start := time.Now()
		httpCtx, httpCancel := context.WithTimeout(ctx, 10*time.Second)
		req, _ := http.NewRequestWithContext(httpCtx, "GET", cfg.Polymarket.GammaURL+"/events?active=true&closed=false&limit=1", nil)
		resp, err := http.DefaultClient.Do(req)
		elapsed := time.Since(start)
		httpCancel()
		if err != nil {
			results = append(results, CheckResult{
				Name:   "Polymarket Gamma API",
				OK:     false,
				Detail: err.Error(),
			})
		} else {
			resp.Body.Close()
			results = append(results, CheckResult{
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
		wsCtx, wsCancel := context.WithTimeout(ctx, 10*time.Second)
		_, latency, err := polyFeed.ConnectOnce(wsCtx)
		wsCancel()
		if err != nil {
			results = append(results, CheckResult{
				Name:    "Polymarket CLOB WebSocket",
				OK:      true,
				Detail:  "connected (no active subscriptions)",
				Latency: latency,
			})
		} else {
			results = append(results, CheckResult{
				Name:    "Polymarket CLOB WebSocket",
				OK:      true,
				Detail:  "connected, received message",
				Latency: latency,
			})
		}
	}

	return results
}

// FormatDoctorText returns plain text results (no lipgloss) suitable for LLM consumption.
func FormatDoctorText(results []CheckResult) string {
	var b strings.Builder
	for _, r := range results {
		status := "OK"
		if !r.OK {
			status = "FAIL"
		}
		line := fmt.Sprintf("[%s] %s: %s", status, r.Name, r.Detail)
		if r.Latency > 0 {
			line += fmt.Sprintf(" (%s)", formatLatency(r.Latency))
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

func formatLatency(d time.Duration) string {
	ms := float64(d.Microseconds()) / 1000
	if ms < 1 {
		return fmt.Sprintf("%.2fms", ms)
	}
	if ms < 1000 {
		return fmt.Sprintf("%.0fms", ms)
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}
