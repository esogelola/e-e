package measure

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeLines(t *testing.T, path string, lines []string) {
	t.Helper()
	data := []byte{}
	for i, l := range lines {
		if i > 0 {
			data = append(data, '\n')
		}
		data = append(data, []byte(l)...)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestLoadRun_ParsesEventsAndCounts(t *testing.T) {
	dir := t.TempDir()

	// meta.json with explicit run_id.
	meta := struct {
		RunID string `json:"run_id"`
	}{RunID: "run-123"}
	metaBytes, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), metaBytes, 0o644); err != nil {
		t.Fatalf("write meta.json: %v", err)
	}

	t0 := time.Date(2026, 2, 21, 12, 0, 0, 0, time.UTC)
	ts := func(d time.Duration) string { return t0.Add(d).Format(time.RFC3339Nano) }

	refLine := `{"run_id":"run-123","event_type":"ref_tick","source":"binance","ts_source":"` + ts(0) + `","ts_recv":"` + ts(10*time.Millisecond) + `","payload":{"symbol":"BTCUSDT","bid":100,"ask":101,"mid":100.5,"last":100.4}}`
	bookLine := `{"run_id":"run-123","event_type":"pm_book","source":"polymarket","ts_source":"` + ts(1*time.Second) + `","ts_recv":"` + ts(1010*time.Millisecond) + `","payload":{"asset_id":"A","best_bid":0.48,"best_ask":0.52}}`
	bbaLine := `{"run_id":"run-123","event_type":"pm_bba","source":"polymarket","ts_source":"` + ts(2*time.Second) + `","ts_recv":"` + ts(2010*time.Millisecond) + `","payload":{"asset_id":"A","best_bid":0.49,"best_ask":0.51,"prev_bid":0.48,"prev_ask":0.52}}`

	// Include a malformed line to ensure it is skipped.
	malformed := `{"run_id":"run-123",`

	writeLines(t, filepath.Join(dir, "events.jsonl"), []string{refLine, malformed, bookLine, bbaLine})

	data, err := LoadRun(dir)
	if err != nil {
		t.Fatalf("LoadRun: %v", err)
	}

	if data.RunID != "run-123" {
		t.Fatalf("RunID=%q, want %q", data.RunID, "run-123")
	}

	if got := data.EventCounts["ref_tick"]; got != 1 {
		t.Fatalf("EventCounts[ref_tick]=%d, want 1", got)
	}
	if got := data.EventCounts["pm_book"]; got != 1 {
		t.Fatalf("EventCounts[pm_book]=%d, want 1", got)
	}
	if got := data.EventCounts["pm_bba"]; got != 1 {
		t.Fatalf("EventCounts[pm_bba]=%d, want 1", got)
	}

	if len(data.RefTicks) != 1 {
		t.Fatalf("len(RefTicks)=%d, want 1", len(data.RefTicks))
	}
	if len(data.PolyBooks) != 1 {
		t.Fatalf("len(PolyBooks)=%d, want 1", len(data.PolyBooks))
	}
	if len(data.PolyBBAs) != 1 {
		t.Fatalf("len(PolyBBAs)=%d, want 1", len(data.PolyBBAs))
	}

	if data.PolyBooks[0].Mid != (0.48+0.52)/2 {
		t.Fatalf("PolyBooks[0].Mid=%v, want %v", data.PolyBooks[0].Mid, 0.5)
	}
}

func TestLoadRun_FallsBackToDirNameWhenMetaMissing(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "some-run-dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// Minimal events.jsonl.
	t0 := time.Date(2026, 2, 21, 12, 0, 0, 0, time.UTC)
	line := `{"run_id":"x","event_type":"ref_tick","source":"binance","ts_source":"` + t0.Format(time.RFC3339Nano) + `","ts_recv":"` + t0.Add(10*time.Millisecond).Format(time.RFC3339Nano) + `","payload":{"symbol":"BTCUSDT","bid":100,"ask":101,"mid":100.5,"last":100.4}}`
	writeLines(t, filepath.Join(dir, "events.jsonl"), []string{line})

	data, err := LoadRun(dir)
	if err != nil {
		t.Fatalf("LoadRun: %v", err)
	}
	if data.RunID != "some-run-dir" {
		t.Fatalf("RunID=%q, want %q", data.RunID, "some-run-dir")
	}
}

