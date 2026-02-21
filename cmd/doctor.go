package cmd

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/sogemman/e-e/internal/app"
	"github.com/sogemman/e-e/internal/display"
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

func runDoctor(cmd *cobra.Command, args []string) error {
	display.PrintBanner(Version)
	fmt.Println()
	fmt.Println(display.TitleStyle.Render("  Running health checks..."))
	fmt.Println()

	results := app.RunDoctor(context.Background(), AppConfig)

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
