package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/sogemman/e-e/internal/config"
	"github.com/sogemman/e-e/internal/feeds"
)

func ListMarkets(ctx context.Context, cfg *config.Config) ([]feeds.MarketSnapshot, error) {
	markets, err := feeds.DiscoverMarkets(ctx, cfg.Polymarket.GammaURL)
	if err != nil {
		return nil, fmt.Errorf("market discovery failed: %w", err)
	}

	sort.Slice(markets, func(i, j int) bool {
		return markets[i].ExpiresAt.Before(markets[j].ExpiresAt)
	})

	return markets, nil
}

// FormatMarketsText returns plain text market data suitable for LLM consumption.
func FormatMarketsText(markets []feeds.MarketSnapshot) string {
	if len(markets) == 0 {
		return "No active BTC markets found."
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Active BTC Markets (%d found):\n\n", len(markets)))

	for i, m := range markets {
		question := m.Question
		if len(question) > 60 {
			question = question[:57] + "..."
		}

		var expiryStr string
		if m.ExpiresAt.IsZero() {
			expiryStr = "n/a"
		} else {
			remaining := time.Until(m.ExpiresAt)
			if remaining < 0 {
				expiryStr = "expired"
			} else if remaining < time.Hour {
				expiryStr = fmt.Sprintf("%dm %ds", int(remaining.Minutes()), int(remaining.Seconds())%60)
			} else {
				expiryStr = fmt.Sprintf("%.1fh", remaining.Hours())
			}
		}

		status := "active"
		if !m.Active {
			status = "inactive"
		}

		b.WriteString(fmt.Sprintf("%d. %s\n   Bid: %.2f | Ask: %.2f | Expires: %s | Status: %s\n",
			i+1, question, m.BestBid, m.BestAsk, expiryStr, status))
	}

	return b.String()
}
