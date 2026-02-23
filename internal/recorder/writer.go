package recorder

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// Writer manages a run directory with events.jsonl and meta.json.
type Writer struct {
	runID      string
	dir        string
	eventsFile *os.File
	metaPath   string
	meta       RunMeta
	mu         sync.Mutex
	count      atomic.Int64
}

// NewWriter creates a run directory under baseDir and initializes events.jsonl + meta.json.
func NewWriter(baseDir string, meta RunMeta) (*Writer, error) {
	// Generate run ID: timestamp + 4 random hex bytes.
	var rnd [4]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return nil, fmt.Errorf("generate run id: %w", err)
	}
	suffix := hex.EncodeToString(rnd[:])
	runID := time.Now().UTC().Format("2006-01-02T15-04-05Z") + "_" + suffix

	meta.RunID = runID

	dir := filepath.Join(baseDir, runID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create run dir: %w", err)
	}

	// Write initial meta.json.
	metaPath := filepath.Join(dir, "meta.json")
	metaBytes, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal meta: %w", err)
	}
	if err := os.WriteFile(metaPath, metaBytes, 0o644); err != nil {
		return nil, fmt.Errorf("write meta: %w", err)
	}

	// Open events.jsonl for append.
	eventsPath := filepath.Join(dir, "events.jsonl")
	f, err := os.OpenFile(eventsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open events file: %w", err)
	}

	return &Writer{
		runID:      runID,
		dir:        dir,
		eventsFile: f,
		metaPath:   metaPath,
		meta:       meta,
	}, nil
}

// WriteEvent appends a JSON-encoded event line to events.jsonl.
func (w *Writer) WriteEvent(event RunEvent) error {
	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}
	data = append(data, '\n')

	w.mu.Lock()
	_, err = w.eventsFile.Write(data)
	w.mu.Unlock()

	if err != nil {
		return fmt.Errorf("write event: %w", err)
	}

	w.count.Add(1)
	return nil
}

// Close finalizes the run: updates meta.json with EndTime and EventCount, closes the events file.
func (w *Writer) Close() error {
	w.meta.EndTime = time.Now().UTC()
	w.meta.EventCount = w.count.Load()

	// Atomic meta update: write tmp, rename.
	metaBytes, err := json.MarshalIndent(w.meta, "", "  ")
	if err != nil {
		w.eventsFile.Close()
		return fmt.Errorf("marshal final meta: %w", err)
	}

	tmpPath := w.metaPath + ".tmp"
	if err := os.WriteFile(tmpPath, metaBytes, 0o644); err != nil {
		w.eventsFile.Close()
		return fmt.Errorf("write final meta tmp: %w", err)
	}
	if err := os.Rename(tmpPath, w.metaPath); err != nil {
		w.eventsFile.Close()
		return fmt.Errorf("rename final meta: %w", err)
	}

	return w.eventsFile.Close()
}

func (w *Writer) RunID() string      { return w.runID }
func (w *Writer) Dir() string        { return w.dir }
func (w *Writer) EventCount() int64  { return w.count.Load() }
