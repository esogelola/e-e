package measure

import (
	"math"
	"time"
)

// ComputeEventLag estimates lag by matching significant ref price moves
// to the first corresponding Polymarket BBA change.
func ComputeEventLag(data *RunData, moveThreshold float64, maxLag time.Duration) *EventLagStats {
	if len(data.RefTicks) < 2 || len(data.PolyBBAs) == 0 {
		return nil
	}

	var lags []time.Duration
	polyIdx := 0 // advancing cursor into PolyBBAs

	for i := 1; i < len(data.RefTicks); i++ {
		prev := data.RefTicks[i-1]
		curr := data.RefTicks[i]

		if prev.Mid == 0 {
			continue
		}

		pctChange := (curr.Mid - prev.Mid) / prev.Mid
		if math.Abs(pctChange) < moveThreshold/100 {
			continue
		}

		direction := 1.0
		if pctChange < 0 {
			direction = -1.0
		}

		// Advance polyIdx to just before curr.TSRecv.
		for polyIdx < len(data.PolyBBAs) && data.PolyBBAs[polyIdx].TSRecv.Before(curr.TSRecv) {
			polyIdx++
		}

		// Scan forward in PolyBBAs for a move in the same direction within maxLag.
		found := false
		for j := polyIdx; j < len(data.PolyBBAs); j++ {
			pp := data.PolyBBAs[j]
			elapsed := pp.TSRecv.Sub(curr.TSRecv)
			if elapsed > maxLag {
				break
			}
			if elapsed < 0 {
				continue
			}

			// Check if poly mid moved in same direction.
			// Compare to the poly state at the time of the ref move.
			if j > 0 {
				prevPoly := data.PolyBBAs[j-1]
				polyChange := pp.Mid - prevPoly.Mid
				if polyChange*direction > 0 {
					lags = append(lags, elapsed)
					found = true
					break
				}
			}
		}
		_ = found
	}

	if len(lags) == 0 {
		return nil
	}

	sortDurations(lags)

	return &EventLagStats{
		SampleCount: len(lags),
		P50:         percentileDuration(lags, 50),
		P90:         percentileDuration(lags, 90),
		P99:         percentileDuration(lags, 99),
		Mean:        meanDuration(lags),
		Min:         lags[0],
		Max:         lags[len(lags)-1],
	}
}

// ComputeXCorrLag estimates lag via cross-correlation of resampled return series.
func ComputeXCorrLag(data *RunData, maxLag time.Duration) *XCorrLagStats {
	if len(data.RefTicks) < 10 || len(data.PolyBooks) < 10 {
		return nil
	}

	const resolutionMs = 100
	resolution := time.Duration(resolutionMs) * time.Millisecond

	// Find overlapping time range.
	refStart := data.RefTicks[0].TSRecv
	refEnd := data.RefTicks[len(data.RefTicks)-1].TSRecv
	polyStart := data.PolyBooks[0].TSRecv
	polyEnd := data.PolyBooks[len(data.PolyBooks)-1].TSRecv

	start := refStart
	if polyStart.After(start) {
		start = polyStart
	}
	end := refEnd
	if polyEnd.Before(end) {
		end = polyEnd
	}

	if end.Sub(start) < 2*maxLag {
		return nil // not enough overlap
	}

	// Resample to uniform grid using last-value-forward.
	nBins := int(end.Sub(start) / resolution)
	if nBins < 20 {
		return nil
	}

	refSeries := resampleMid(data.RefTicks, start, resolution, nBins)
	polySeries := resamplePolyMid(data.PolyBooks, start, resolution, nBins)

	// Compute log-returns.
	refReturns := logReturns(refSeries)
	polyReturns := logReturns(polySeries)

	if len(refReturns) < 10 || len(polyReturns) < 10 {
		return nil
	}

	// Cross-correlate: offset poly relative to ref (positive offset = poly lags).
	maxOffsetBins := int(maxLag / resolution)
	bestOffset := 0
	bestCorr := -2.0

	for offset := 0; offset <= maxOffsetBins; offset++ {
		corr := pearson(refReturns, polyReturns, offset)
		if corr > bestCorr {
			bestCorr = corr
			bestOffset = offset
		}
	}

	if bestCorr < 0.01 {
		return nil // no meaningful correlation
	}

	return &XCorrLagStats{
		PeakLagMs:    bestOffset * resolutionMs,
		PeakCorr:     bestCorr,
		ResolutionMs: resolutionMs,
	}
}

// resampleMid resamples RefPoints to a uniform grid using last-value-forward.
func resampleMid(pts []RefPoint, start time.Time, step time.Duration, n int) []float64 {
	series := make([]float64, n)
	idx := 0
	lastVal := pts[0].Mid

	for i := 0; i < n; i++ {
		t := start.Add(time.Duration(i) * step)
		for idx < len(pts) && !pts[idx].TSRecv.After(t) {
			lastVal = pts[idx].Mid
			idx++
		}
		series[i] = lastVal
	}
	return series
}

// resamplePolyMid resamples PolyPoints to a uniform grid using last-value-forward.
func resamplePolyMid(pts []PolyPoint, start time.Time, step time.Duration, n int) []float64 {
	series := make([]float64, n)
	idx := 0
	lastVal := pts[0].Mid

	for i := 0; i < n; i++ {
		t := start.Add(time.Duration(i) * step)
		for idx < len(pts) && !pts[idx].TSRecv.After(t) {
			lastVal = pts[idx].Mid
			idx++
		}
		series[i] = lastVal
	}
	return series
}

// logReturns computes log(p[i]/p[i-1]) for non-zero prices.
func logReturns(series []float64) []float64 {
	if len(series) < 2 {
		return nil
	}
	ret := make([]float64, len(series)-1)
	for i := 1; i < len(series); i++ {
		if series[i-1] > 0 && series[i] > 0 {
			ret[i-1] = math.Log(series[i] / series[i-1])
		}
	}
	return ret
}

// pearson computes Pearson correlation between a and b with b shifted by offset.
// a[i] is compared to b[i+offset].
func pearson(a, b []float64, offset int) float64 {
	n := len(a)
	if offset >= len(b) {
		return 0
	}
	nb := len(b) - offset
	if nb < n {
		n = nb
	}
	if n < 5 {
		return 0
	}

	var sumA, sumB, sumAB, sumA2, sumB2 float64
	for i := 0; i < n; i++ {
		ai := a[i]
		bi := b[i+offset]
		sumA += ai
		sumB += bi
		sumAB += ai * bi
		sumA2 += ai * ai
		sumB2 += bi * bi
	}

	fn := float64(n)
	num := fn*sumAB - sumA*sumB
	den := math.Sqrt((fn*sumA2 - sumA*sumA) * (fn*sumB2 - sumB*sumB))
	if den == 0 {
		return 0
	}
	return num / den
}
