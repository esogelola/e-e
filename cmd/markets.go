package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/sogemman/e-e/internal/display"
	"github.com/sogemman/e-e/internal/feeds"
	"github.com/spf13/cobra"
)

var (
	marketsRefresh bool
	marketsJSON    bool
)

var marketsCmd = &cobra.Command{
	Use:   "markets",
	Short: "List active BTC prediction markets",
	Long:  "Discovers and displays active BTC-related markets from Polymarket.",
	RunE:  runMarkets,
}

func init() {
	marketsCmd.Flags().BoolVar(&marketsRefresh, "refresh", false, "Auto-refresh market list")
	marketsCmd.Flags().BoolVar(&marketsJSON, "json", false, "Output as JSON")
	rootCmd.AddCommand(marketsCmd)
}

func runMarkets(cmd *cobra.Command, args []string) error {
	cfg := AppConfig

	for {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		markets, err := feeds.DiscoverMarkets(ctx, cfg.Polymarket.GammaURL)
		cancel()

		if err != nil {
			return fmt.Errorf("market discovery failed: %w", err)
		}

		if marketsJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(markets)
		}

		// Sort by expiry.
		sort.Slice(markets, func(i, j int) bool {
			return markets[i].ExpiresAt.Before(markets[j].ExpiresAt)
		})

		// Clear screen on refresh.
		if marketsRefresh {
			fmt.Print("\033[H\033[2J")
		}

		display.PrintBanner(Version)
		fmt.Println()
		fmt.Println(display.TitleStyle.Render(fmt.Sprintf("  Active BTC Markets (%d found)", len(markets))))
		fmt.Println()

		if len(markets) == 0 {
			fmt.Println(display.WarningStyle.Render("  No active BTC markets found."))
			fmt.Println(display.MutedStyle.Render("  Try checking the Gamma API directly or adjusting filters."))
		} else {
			headers := []string{"Question", "Bid", "Ask", "Expires", "Status"}
			var rows [][]string

			for _, m := range markets {
				question := m.Question
				if len(question) > 50 {
					question = question[:47] + "..."
				}

				bid := fmt.Sprintf("%.2f", m.BestBid)
				ask := fmt.Sprintf("%.2f", m.BestAsk)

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

				status := display.SuccessStyle.Render("active")
				if !m.Active {
					status = display.MutedStyle.Render("inactive")
				}

				rows = append(rows, []string{question, bid, ask, expiryStr, status})
			}

			fmt.Println(display.RenderTable(headers, rows))

			// Next expiry.
			for _, m := range markets {
				if !m.ExpiresAt.IsZero() && time.Until(m.ExpiresAt) > 0 {
					fmt.Println(display.MutedStyle.Render(fmt.Sprintf("  Next expiry: %s", m.ExpiresAt.Format(time.RFC3339))))
					break
				}
			}
		}

		if !marketsRefresh {
			break
		}

		time.Sleep(time.Duration(cfg.Display.RefreshMs) * time.Millisecond)
	}

	return nil
}
