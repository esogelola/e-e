package recorder

import (
	"sync"
	"time"

	"github.com/sogemman/e-e/internal/feeds"
)

// Recorder orchestrates event recording: ties writer + BBA state tracking.
type Recorder struct {
	writer  *Writer
	prevBBA map[string]*feeds.MarketSnapshot // BBA tracking per asset
	mu      sync.Mutex
}

// New creates a Recorder with a new run directory.
func New(baseDir string, meta RunMeta) (*Recorder, error) {
	w, err := NewWriter(baseDir, meta)
	if err != nil {
		return nil, err
	}
	return &Recorder{
		writer:  w,
		prevBBA: make(map[string]*feeds.MarketSnapshot),
	}, nil
}

// RecordPrice records a ref_tick event from a PriceUpdate.
func (r *Recorder) RecordPrice(p feeds.PriceUpdate) error {
	event := MapPriceUpdate(r.writer.RunID(), p)
	return r.writer.WriteEvent(event)
}

// RecordMarket records pm_book/pm_trade events from a MarketSnapshot,
// plus pm_bba if the best bid/ask changed.
func (r *Recorder) RecordMarket(m feeds.MarketSnapshot) error {
	r.mu.Lock()
	prev := r.prevBBA[m.AssetID]
	events := MapMarketSnapshot(r.writer.RunID(), m, prev)
	// Update prev BBA state.
	cp := m
	r.prevBBA[m.AssetID] = &cp
	r.mu.Unlock()

	for _, ev := range events {
		if err := r.writer.WriteEvent(ev); err != nil {
			return err
		}
	}
	return nil
}

// RecordMeta writes a meta event (run_start, run_stop, discovery).
func (r *Recorder) RecordMeta(kind string, detail any) error {
	return r.writer.WriteEvent(RunEvent{
		RunID:          r.writer.RunID(),
		EventType:      "meta",
		Source:         "",
		TSSource:       time.Time{},
		TSRecv:         time.Now(),
		PayloadVersion: 1,
		Payload: MetaPayload{
			Kind:   kind,
			Detail: detail,
		},
	})
}

func (r *Recorder) Close() error      { return r.writer.Close() }
func (r *Recorder) RunID() string      { return r.writer.RunID() }
func (r *Recorder) Dir() string        { return r.writer.Dir() }
func (r *Recorder) EventCount() int64  { return r.writer.EventCount() }
