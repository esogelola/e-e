package feeds

import (
	"log/slog"
	"strconv"
	"time"
)

type PriceUpdate struct {
	Source   string    `json:"source"`
	Symbol   string    `json:"symbol"`
	Bid      float64   `json:"bid"`
	Ask      float64   `json:"ask"`
	Mid      float64   `json:"mid"`
	Last     float64   `json:"last"`
	SourceTS time.Time `json:"source_ts"`
	LocalTS  time.Time `json:"local_ts"`
}

type MarketSnapshot struct {
	Source      string    `json:"source"`
	ConditionID string   `json:"condition_id"`
	Question    string    `json:"question"`
	Slug        string    `json:"slug"`
	BestBid     float64   `json:"best_bid"`
	BestAsk     float64   `json:"best_ask"`
	LastPrice   float64   `json:"last_price"`
	ExpiresAt   time.Time `json:"expires_at"`
	Active      bool      `json:"active"`
	LocalTS     time.Time `json:"local_ts"`
	SourceTS    time.Time `json:"source_ts"`    // venue timestamp (zero if unavailable)
	AssetID     string    `json:"asset_id"`
	MsgType     string    `json:"msg_type,omitempty"` // "book", "price_change", "last_trade_price"
}

// parsePrice converts a price string to float64.
// Returns false and logs a warning if the string is empty or malformed.
func parsePrice(s string, field string) (float64, bool) {
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		slog.Warn("price parse failed", "field", field, "value", s, "err", err)
		return 0, false
	}
	return v, true
}

type FeedHealth struct {
	Source    string        `json:"source"`
	Connected bool         `json:"connected"`
	LastUpdate time.Time   `json:"last_update"`
	QuoteAge   time.Duration `json:"quote_age"`
	Error      string      `json:"error"`
}
