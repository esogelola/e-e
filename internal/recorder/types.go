package recorder

import "time"

// RunEvent is a single line in events.jsonl (SPEC Section 7.2).
type RunEvent struct {
	RunID          string    `json:"run_id"`
	EventType      string    `json:"event_type"`      // ref_tick, pm_book, pm_bba, pm_trade, meta
	Source         string    `json:"source"`           // coinbase, polymarket, ""
	TSSource       time.Time `json:"ts_source"`        // venue timestamp (zero if unavailable)
	TSRecv         time.Time `json:"ts_recv"`          // local receipt time
	PayloadVersion int       `json:"payload_version"`  // 1
	Payload        any       `json:"payload"`
}

// RunMeta is written to meta.json.
type RunMeta struct {
	RunID      string       `json:"run_id"`
	StartTime  time.Time    `json:"start_time"`
	RefSource  string       `json:"ref_source"`
	RefSymbol  string       `json:"ref_symbol"`
	Markets    []MarketInfo `json:"markets"`
	EEVersion  string       `json:"ee_version"`
	EndTime    time.Time    `json:"end_time,omitempty"`
	EventCount int64        `json:"event_count,omitempty"`
}

type MarketInfo struct {
	AssetID     string `json:"asset_id"`
	ConditionID string `json:"condition_id"`
	Question    string `json:"question"`
}

// RefTickPayload is the payload for ref_tick events.
type RefTickPayload struct {
	Symbol string  `json:"symbol"`
	Bid    float64 `json:"bid"`
	Ask    float64 `json:"ask"`
	Mid    float64 `json:"mid"`
	Last   float64 `json:"last"`
}

// PMBookPayload is the payload for pm_book events.
type PMBookPayload struct {
	AssetID string  `json:"asset_id"`
	BestBid float64 `json:"best_bid"`
	BestAsk float64 `json:"best_ask"`
}

// PMBBAPayload is the payload for pm_bba events (BBA change detection).
type PMBBAPayload struct {
	AssetID string  `json:"asset_id"`
	BestBid float64 `json:"best_bid"`
	BestAsk float64 `json:"best_ask"`
	PrevBid float64 `json:"prev_bid"`
	PrevAsk float64 `json:"prev_ask"`
}

// PMTradePayload is the payload for pm_trade events.
type PMTradePayload struct {
	AssetID   string  `json:"asset_id"`
	LastPrice float64 `json:"last_price"`
	MsgType   string  `json:"msg_type"` // "price_change" or "last_trade_price"
}

// MetaPayload is the payload for meta events.
type MetaPayload struct {
	Kind   string `json:"kind"`             // "run_start", "run_stop", "discovery"
	Detail any    `json:"detail,omitempty"`
}
