package measure

import (
	"testing"
	"time"
)

func TestComputeSummary_TimeBoundsAndRates(t *testing.T) {
	t0 := time.Date(2026, 2, 21, 12, 0, 0, 0, time.UTC)
	t1 := t0.Add(10 * time.Second)

	data := &RunData{
		RunID: "r",
		RefTicks: []RefPoint{
			{TSRecv: t0, Mid: 100},
			{TSRecv: t1, Mid: 101},
		},
		PolyBooks: []PolyPoint{
			{TSRecv: t0.Add(2 * time.Second), Mid: 0.5, TSSource: t0.Add(2 * time.Second)},
			{TSRecv: t0.Add(8 * time.Second), Mid: 0.51},
		},
		PolyBBAs: []PolyPoint{
			{TSRecv: t0.Add(3 * time.Second), Mid: 0.5, TSSource: t0.Add(3 * time.Second)},
		},
		EventCounts: map[string]int64{
			"ref_tick": 2,
			"pm_book":  2,
			"pm_bba":   1,
			"pm_trade": 0,
		},
	}

	s := ComputeSummary(data)

	if s.TotalEvents != 5 {
		t.Fatalf("TotalEvents=%d, want 5", s.TotalEvents)
	}
	if !s.StartTime.Equal(t0) || !s.EndTime.Equal(t1) {
		t.Fatalf("time bounds: got start=%s end=%s want start=%s end=%s", s.StartTime, s.EndTime, t0, t1)
	}
	if s.RefTickRate <= 0 {
		t.Fatalf("RefTickRate=%v, want > 0", s.RefTickRate)
	}
	if s.PMEventRate <= 0 {
		t.Fatalf("PMEventRate=%v, want > 0", s.PMEventRate)
	}
	// 2 books + 1 bba = 3 pm events; only 2 have non-zero TSSource => 2/3.
	wantCoverage := 2.0 / 3.0
	if (s.TSSourceCoverage - wantCoverage) > 1e-9 || (wantCoverage-s.TSSourceCoverage) > 1e-9 {
		t.Fatalf("TSSourceCoverage=%v, want %v", s.TSSourceCoverage, wantCoverage)
	}
}

