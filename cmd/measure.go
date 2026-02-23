package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/sogemman/e-e/internal/display"
	"github.com/sogemman/e-e/internal/measure"
	"github.com/spf13/cobra"
)

var (
	measureOutput       string
	measureMoveThresh   float64
	measureMaxLag       time.Duration
)

var measureCmd = &cobra.Command{
	Use:   "measure <run_dir>",
	Short: "Compute lag and staleness metrics from a recorded run",
	Long:  "Reads a recorded run's events.jsonl and computes lag distributions, staleness, and summary statistics.",
	Args:  cobra.ExactArgs(1),
	RunE:  runMeasure,
}

func init() {
	measureCmd.Flags().StringVar(&measureOutput, "output", "", "Write results as JSON to this file")
	measureCmd.Flags().Float64Var(&measureMoveThresh, "ref-move-threshold", 0.05, "Ref price move threshold in % for event-based lag")
	measureCmd.Flags().DurationVar(&measureMaxLag, "max-lag", 30*time.Second, "Maximum lag window for matching")
	rootCmd.AddCommand(measureCmd)
}

func runMeasure(cmd *cobra.Command, args []string) error {
	runDir := args[0]

	display.PrintHeader("measure")
	fmt.Println(display.TitleStyle.Render("  Loading run data..."))
	fmt.Println()

	data, err := measure.LoadRun(runDir)
	if err != nil {
		return fmt.Errorf("load run: %w", err)
	}

	// Compute all metrics.
	summary := measure.ComputeSummary(data)
	staleness := measure.ComputeStaleness(data)
	eventLag := measure.ComputeEventLag(data, measureMoveThresh, measureMaxLag)
	xcorrLag := measure.ComputeXCorrLag(data, measureMaxLag)

	result := measure.MeasureResult{
		RunID:       data.RunID,
		RunDuration: summary.EndTime.Sub(summary.StartTime),
		Summary:     summary,
		Lag: measure.LagResult{
			EventBased:       eventLag,
			CrossCorrelation: xcorrLag,
		},
		Staleness: staleness,
	}

	// Print console output.
	printMeasureConsole(result)

	// Write JSON if requested.
	if measureOutput != "" {
		jsonData, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal results: %w", err)
		}
		if err := os.WriteFile(measureOutput, jsonData, 0o644); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
		fmt.Println()
		fmt.Printf("  %s %s\n", display.MutedStyle.Render("Results written to"), measureOutput)
	}

	return nil
}

func printMeasureConsole(r measure.MeasureResult) {
	// Summary section.
	fmt.Println(display.TitleStyle.Render("  Summary"))
	printKV("Duration", formatDuration(r.RunDuration))
	printKV("Total events", fmt.Sprintf("%d", r.Summary.TotalEvents))

	refCount := r.Summary.EventCounts["ref_tick"]
	printKV("Ref ticks", fmt.Sprintf("%d (%.1f/s)", refCount, r.Summary.RefTickRate))

	bookCount := r.Summary.EventCounts["pm_book"]
	printKV("PM book", fmt.Sprintf("%d", bookCount))

	bbaCount := r.Summary.EventCounts["pm_bba"]
	printKV("PM BBA changes", fmt.Sprintf("%d", bbaCount))

	tradeCount := r.Summary.EventCounts["pm_trade"]
	if tradeCount > 0 {
		printKV("PM trades", fmt.Sprintf("%d", tradeCount))
	}

	printKV("TS source coverage", fmt.Sprintf("%.0f%%", r.Summary.TSSourceCoverage*100))
	fmt.Println()

	// Staleness section.
	fmt.Println(display.TitleStyle.Render("  Staleness"))
	if r.Staleness.BBAUpdateCount > 1 {
		printKV("Gap p50", formatDurationMs(r.Staleness.P50Gap))
		printKV("Gap p90", formatDurationMs(r.Staleness.P90Gap))
		printKV("Gap p99", formatDurationMs(r.Staleness.P99Gap))
		printKV("Max gap", formatDurationMs(r.Staleness.MaxGap))
		printKV("Gaps > 5s", fmt.Sprintf("%d", r.Staleness.GapsOver5s))
		printKV("Gaps > 10s", fmt.Sprintf("%d", r.Staleness.GapsOver10s))
	} else {
		printKV("Status", display.MutedStyle.Render("insufficient data"))
	}
	fmt.Println()

	// Event-based lag section.
	fmt.Println(display.TitleStyle.Render("  Lag (event-based)"))
	if r.Lag.EventBased != nil {
		el := r.Lag.EventBased
		printKV("Samples", fmt.Sprintf("%d", el.SampleCount))
		printKV("p50", formatDurationMs(el.P50))
		printKV("p90", formatDurationMs(el.P90))
		printKV("p99", formatDurationMs(el.P99))
		printKV("Mean", formatDurationMs(el.Mean))
		printKV("Min", formatDurationMs(el.Min))
		printKV("Max", formatDurationMs(el.Max))
	} else {
		printKV("Status", display.MutedStyle.Render("insufficient data"))
	}
	fmt.Println()

	// Cross-correlation lag section.
	fmt.Println(display.TitleStyle.Render("  Lag (cross-correlation)"))
	if r.Lag.CrossCorrelation != nil {
		xc := r.Lag.CrossCorrelation
		printKV("Peak lag", fmt.Sprintf("%dms", xc.PeakLagMs))
		printKV("Peak corr", fmt.Sprintf("%.3f", xc.PeakCorr))
		printKV("Resolution", fmt.Sprintf("%dms", xc.ResolutionMs))
	} else {
		printKV("Status", display.MutedStyle.Render("insufficient data"))
	}
}

func printKV(key, value string) {
	label := display.MutedStyle.Render(fmt.Sprintf("  %-20s", key))
	fmt.Printf("  %s %s\n", label, value)
}

func formatDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.0fs", d.Seconds())
	}
	m := int(d.Minutes())
	s := int(d.Seconds()) % 60
	if s == 0 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dm %ds", m, s)
}

func formatDurationMs(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}
