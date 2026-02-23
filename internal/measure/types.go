package measure

import "time"

// MeasureResult is the top-level output of ee measure.
type MeasureResult struct {
	RunID       string          `json:"run_id"`
	RunDuration time.Duration   `json:"run_duration"`
	Summary     SummaryResult   `json:"summary"`
	Lag         LagResult       `json:"lag"`
	Staleness   StalenessResult `json:"staleness"`
}

// SummaryResult holds run-level statistics.
type SummaryResult struct {
	TotalEvents      int64            `json:"total_events"`
	EventCounts      map[string]int64 `json:"event_counts"`
	StartTime        time.Time        `json:"start_time"`
	EndTime          time.Time        `json:"end_time"`
	RefTickRate      float64          `json:"ref_tick_rate_per_s"`
	PMEventRate      float64          `json:"pm_event_rate_per_s"`
	TSSourceCoverage float64          `json:"ts_source_coverage"` // fraction of PM events with non-zero ts_source
}

// LagResult holds lag estimation from both approaches.
type LagResult struct {
	EventBased       *EventLagStats `json:"event_based,omitempty"`
	CrossCorrelation *XCorrLagStats `json:"cross_correlation,omitempty"`
}

// EventLagStats holds percentile stats from event-based lag measurement.
type EventLagStats struct {
	SampleCount int           `json:"sample_count"`
	P50         time.Duration `json:"p50"`
	P90         time.Duration `json:"p90"`
	P99         time.Duration `json:"p99"`
	Mean        time.Duration `json:"mean"`
	Min         time.Duration `json:"min"`
	Max         time.Duration `json:"max"`
}

// XCorrLagStats holds cross-correlation lag results.
type XCorrLagStats struct {
	PeakLagMs    int     `json:"peak_lag_ms"`
	PeakCorr     float64 `json:"peak_corr"`
	ResolutionMs int     `json:"resolution_ms"`
}

// StalenessResult holds inter-update gap statistics.
type StalenessResult struct {
	BBAUpdateCount int           `json:"bba_update_count"`
	MeanGap        time.Duration `json:"mean_gap"`
	P50Gap         time.Duration `json:"p50_gap"`
	P90Gap         time.Duration `json:"p90_gap"`
	P99Gap         time.Duration `json:"p99_gap"`
	MaxGap         time.Duration `json:"max_gap"`
	GapsOver5s     int           `json:"gaps_over_5s"`
	GapsOver10s    int           `json:"gaps_over_10s"`
}

// RefPoint is a single reference tick data point.
type RefPoint struct {
	TSRecv   time.Time
	TSSource time.Time
	Mid      float64
	Bid      float64
	Ask      float64
}

// PolyPoint is a single Polymarket data point.
type PolyPoint struct {
	TSRecv   time.Time
	TSSource time.Time
	Mid      float64
	BestBid  float64
	BestAsk  float64
	AssetID  string
}

// RunData holds loaded time series from a run.
type RunData struct {
	RunID       string
	RefTicks    []RefPoint
	PolyBBAs    []PolyPoint
	PolyBooks   []PolyPoint
	EventCounts map[string]int64
}
