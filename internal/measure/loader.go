package measure

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// envelope is the two-phase unmarshal target: typed envelope with raw payload.
type envelope struct {
	RunID     string          `json:"run_id"`
	EventType string          `json:"event_type"`
	Source    string          `json:"source"`
	TSSource time.Time        `json:"ts_source"`
	TSRecv   time.Time        `json:"ts_recv"`
	Payload  json.RawMessage  `json:"payload"`
}

type refTickPayload struct {
	Symbol string  `json:"symbol"`
	Bid    float64 `json:"bid"`
	Ask    float64 `json:"ask"`
	Mid    float64 `json:"mid"`
	Last   float64 `json:"last"`
}

type pmBookPayload struct {
	AssetID string  `json:"asset_id"`
	BestBid float64 `json:"best_bid"`
	BestAsk float64 `json:"best_ask"`
}

type pmBBAPayload struct {
	AssetID string  `json:"asset_id"`
	BestBid float64 `json:"best_bid"`
	BestAsk float64 `json:"best_ask"`
	PrevBid float64 `json:"prev_bid"`
	PrevAsk float64 `json:"prev_ask"`
}

// LoadRun streams events.jsonl from a run directory into typed time series.
func LoadRun(runDir string) (*RunData, error) {
	eventsPath := filepath.Join(runDir, "events.jsonl")
	f, err := os.Open(eventsPath)
	if err != nil {
		return nil, fmt.Errorf("open events: %w", err)
	}
	defer f.Close()

	// Read run_id from meta.json.
	runID, err := readRunID(runDir)
	if err != nil {
		runID = filepath.Base(runDir)
	}

	data := &RunData{
		RunID:       runID,
		EventCounts: make(map[string]int64),
	}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024) // 1MB line buffer

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var env envelope
		if err := json.Unmarshal(line, &env); err != nil {
			continue // skip malformed lines
		}

		data.EventCounts[env.EventType]++

		switch env.EventType {
		case "ref_tick":
			var p refTickPayload
			if err := json.Unmarshal(env.Payload, &p); err != nil {
				continue
			}
			data.RefTicks = append(data.RefTicks, RefPoint{
				TSRecv:   env.TSRecv,
				TSSource: env.TSSource,
				Mid:      p.Mid,
				Bid:      p.Bid,
				Ask:      p.Ask,
			})

		case "pm_book":
			var p pmBookPayload
			if err := json.Unmarshal(env.Payload, &p); err != nil {
				continue
			}
			mid := (p.BestBid + p.BestAsk) / 2
			data.PolyBooks = append(data.PolyBooks, PolyPoint{
				TSRecv:   env.TSRecv,
				TSSource: env.TSSource,
				Mid:      mid,
				BestBid:  p.BestBid,
				BestAsk:  p.BestAsk,
				AssetID:  p.AssetID,
			})

		case "pm_bba":
			var p pmBBAPayload
			if err := json.Unmarshal(env.Payload, &p); err != nil {
				continue
			}
			mid := (p.BestBid + p.BestAsk) / 2
			data.PolyBBAs = append(data.PolyBBAs, PolyPoint{
				TSRecv:   env.TSRecv,
				TSSource: env.TSSource,
				Mid:      mid,
				BestBid:  p.BestBid,
				BestAsk:  p.BestAsk,
				AssetID:  p.AssetID,
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan events: %w", err)
	}

	return data, nil
}

// readRunID extracts the run_id from meta.json.
func readRunID(runDir string) (string, error) {
	metaPath := filepath.Join(runDir, "meta.json")
	data, err := os.ReadFile(metaPath)
	if err != nil {
		return "", err
	}
	var meta struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return "", err
	}
	return meta.RunID, nil
}
