package measure

import (
	"math"
	"sort"
	"time"
)

// ComputeSummary computes run-level statistics from loaded data.
func ComputeSummary(data *RunData) SummaryResult {
	var total int64
	for _, c := range data.EventCounts {
		total += c
	}

	var startTime, endTime time.Time

	// Find time bounds across all series.
	for _, r := range data.RefTicks {
		if startTime.IsZero() || r.TSRecv.Before(startTime) {
			startTime = r.TSRecv
		}
		if endTime.IsZero() || r.TSRecv.After(endTime) {
			endTime = r.TSRecv
		}
	}
	for _, p := range data.PolyBooks {
		if startTime.IsZero() || p.TSRecv.Before(startTime) {
			startTime = p.TSRecv
		}
		if endTime.IsZero() || p.TSRecv.After(endTime) {
			endTime = p.TSRecv
		}
	}
	for _, p := range data.PolyBBAs {
		if startTime.IsZero() || p.TSRecv.Before(startTime) {
			startTime = p.TSRecv
		}
		if endTime.IsZero() || p.TSRecv.After(endTime) {
			endTime = p.TSRecv
		}
	}

	dur := endTime.Sub(startTime).Seconds()

	var refRate, pmRate float64
	if dur > 0 {
		refRate = float64(data.EventCounts["ref_tick"]) / dur
		pmEvents := data.EventCounts["pm_book"] + data.EventCounts["pm_bba"] + data.EventCounts["pm_trade"]
		pmRate = float64(pmEvents) / dur
	}

	// TS source coverage: fraction of PM events (books + BBAs) with non-zero ts_source.
	var pmTotal, pmWithTS int
	for _, p := range data.PolyBooks {
		pmTotal++
		if !p.TSSource.IsZero() {
			pmWithTS++
		}
	}
	for _, p := range data.PolyBBAs {
		pmTotal++
		if !p.TSSource.IsZero() {
			pmWithTS++
		}
	}
	var tsCoverage float64
	if pmTotal > 0 {
		tsCoverage = float64(pmWithTS) / float64(pmTotal)
	}

	return SummaryResult{
		TotalEvents:      total,
		EventCounts:      data.EventCounts,
		StartTime:        startTime,
		EndTime:          endTime,
		RefTickRate:      refRate,
		PMEventRate:      pmRate,
		TSSourceCoverage: tsCoverage,
	}
}

// ComputeStaleness computes inter-update gap statistics for Polymarket book events.
func ComputeStaleness(data *RunData) StalenessResult {
	if len(data.PolyBooks) < 2 {
		return StalenessResult{}
	}

	var gaps []time.Duration
	for i := 1; i < len(data.PolyBooks); i++ {
		gap := data.PolyBooks[i].TSRecv.Sub(data.PolyBooks[i-1].TSRecv)
		if gap > 0 {
			gaps = append(gaps, gap)
		}
	}

	if len(gaps) == 0 {
		return StalenessResult{BBAUpdateCount: len(data.PolyBooks)}
	}

	sortDurations(gaps)

	var gapsOver5s, gapsOver10s int
	for _, g := range gaps {
		if g > 5*time.Second {
			gapsOver5s++
		}
		if g > 10*time.Second {
			gapsOver10s++
		}
	}

	return StalenessResult{
		BBAUpdateCount: len(data.PolyBooks),
		MeanGap:        meanDuration(gaps),
		P50Gap:         percentileDuration(gaps, 50),
		P90Gap:         percentileDuration(gaps, 90),
		P99Gap:         percentileDuration(gaps, 99),
		MaxGap:         gaps[len(gaps)-1],
		GapsOver5s:     gapsOver5s,
		GapsOver10s:    gapsOver10s,
	}
}

// --- stat helpers ---

func sortDurations(d []time.Duration) {
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
}

func percentileDuration(sorted []time.Duration, pct float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(pct/100*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func meanDuration(d []time.Duration) time.Duration {
	if len(d) == 0 {
		return 0
	}
	var sum int64
	for _, v := range d {
		sum += int64(v)
	}
	return time.Duration(sum / int64(len(d)))
}
