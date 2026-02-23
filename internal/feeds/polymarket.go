package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// --- Gamma REST API (market discovery) ---

type gammaEvent struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Slug        string        `json:"slug"`
	Active      bool          `json:"active"`
	Closed      bool          `json:"closed"`
	EndDateISO  string        `json:"endDateIso"`
	Markets     []gammaMarket `json:"markets"`
}

type gammaMarket struct {
	ID              string `json:"id"`
	ConditionID     string `json:"conditionID"`
	Question        string `json:"question"`
	Slug            string `json:"slug"`
	Active          bool   `json:"active"`
	Closed          bool   `json:"closed"`
	EndDate         string `json:"endDate"`       // full RFC3339: "2026-02-23T03:05:00Z"
	EndDateISO      string `json:"endDateIso"`     // short date: "2026-02-23"
	OutcomePrices   string `json:"outcomePrices"` // stringified JSON: "[\"0.55\",\"0.45\"]"
	ClobTokenIds    string `json:"clobTokenIds"`  // stringified JSON: "[\"id1\",\"id2\"]"
	BestBid         float64
	BestAsk         float64
}

func DiscoverMarkets(ctx context.Context, gammaURL string) ([]MarketSnapshot, error) {
	url := gammaURL + "/events?active=true&closed=false&limit=50&tag=crypto"

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("polymarket discover: %w", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("polymarket discover: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("polymarket read body: %w", err)
	}

	var events []gammaEvent
	if err := json.Unmarshal(body, &events); err != nil {
		return nil, fmt.Errorf("polymarket parse events: %w", err)
	}

	var snapshots []MarketSnapshot
	now := time.Now()

	for _, ev := range events {
		for _, m := range ev.Markets {
			q := strings.ToLower(m.Question)
			// Filter for BTC short-term markets.
			if !strings.Contains(q, "btc") && !strings.Contains(q, "bitcoin") {
				continue
			}

			if m.Closed || !m.Active {
				continue
			}

			expiry, _ := time.Parse(time.RFC3339, m.EndDateISO)
			if expiry.IsZero() {
				expiry, _ = time.Parse("2006-01-02", m.EndDateISO)
			}

			// Parse outcome prices — stringified JSON array of strings.
			var yesBid, yesAsk float64
			var prices []string
			if err := json.Unmarshal([]byte(m.OutcomePrices), &prices); err == nil && len(prices) >= 1 {
				if yesPrice, ok := parsePrice(prices[0], "polymarket.discovery.yes"); ok {
					yesBid = yesPrice
				}
				if len(prices) >= 2 {
					if noPrice, ok := parsePrice(prices[1], "polymarket.discovery.no"); ok {
						yesAsk = 1 - noPrice
					}
				}
			}

			// Parse CLOB token IDs — stringified JSON array of strings.
			var tokenIDs []string
			json.Unmarshal([]byte(m.ClobTokenIds), &tokenIDs)

			assetID := ""
			if len(tokenIDs) > 0 {
				assetID = tokenIDs[0] // YES token
			}

			snap := MarketSnapshot{
				Source:      "polymarket",
				ConditionID: m.ConditionID,
				Question:    m.Question,
				Slug:        m.Slug,
				BestBid:     yesBid,
				BestAsk:     yesAsk,
				LastPrice:   yesBid,
				ExpiresAt:   expiry,
				Active:      m.Active,
				LocalTS:     now,
				AssetID:     assetID,
			}
			snapshots = append(snapshots, snap)
		}
	}

	slog.Info("polymarket discovery complete", "markets", len(snapshots))
	return snapshots, nil
}

// Discover5mMarket finds the current or next active "Bitcoin Up or Down" 5-minute
// market by probing Gamma API with the predictable slug pattern.
func Discover5mMarket(ctx context.Context, gammaURL string) (*MarketSnapshot, error) {
	now := time.Now()
	slot := now.Unix() - (now.Unix() % 300)

	// Probe current slot and next few upcoming slots.
	for offset := int64(0); offset <= 3; offset++ {
		ts := slot + (offset * 300)
		slug := fmt.Sprintf("btc-updown-5m-%d", ts)

		url := gammaURL + "/events?slug=" + slug
		req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
		if err != nil {
			continue
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			continue
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			continue
		}

		var events []gammaEvent
		if err := json.Unmarshal(body, &events); err != nil || len(events) == 0 {
			continue
		}

		ev := events[0]
		if !ev.Active || ev.Closed || len(ev.Markets) == 0 {
			continue
		}

		m := ev.Markets[0]
		if m.Closed || !m.Active {
			continue
		}

		// Parse endDate — prefer the full RFC3339 endDate over endDateIso.
		expiry, _ := time.Parse(time.RFC3339, m.EndDate)
		if expiry.IsZero() {
			expiry, _ = time.Parse(time.RFC3339, m.EndDateISO)
		}
		if expiry.IsZero() {
			expiry, _ = time.Parse("2006-01-02", m.EndDateISO)
		}

		// Parse token IDs.
		var tokenIDs []string
		json.Unmarshal([]byte(m.ClobTokenIds), &tokenIDs)
		assetID := ""
		if len(tokenIDs) > 0 {
			assetID = tokenIDs[0]
		}

		// Parse outcome prices.
		var yesBid float64
		var prices []string
		if err := json.Unmarshal([]byte(m.OutcomePrices), &prices); err == nil && len(prices) >= 1 {
			if v, ok := parsePrice(prices[0], "polymarket.5m.yes"); ok {
				yesBid = v
			}
		}

		// The actual close time for the 5-minute window is ts+300.
		closeTime := time.Unix(ts+300, 0)

		snap := &MarketSnapshot{
			Source:      "polymarket",
			ConditionID: m.ConditionID,
			Question:    m.Question,
			Slug:        m.Slug,
			BestBid:     yesBid,
			BestAsk:     0,
			ExpiresAt:   closeTime,
			Active:      true,
			LocalTS:     now,
			AssetID:     assetID,
		}

		// If the market endDate from Gamma is more precise, prefer it.
		if !expiry.IsZero() {
			snap.ExpiresAt = expiry
		}

		slog.Info("discovered 5m market",
			"slug", slug,
			"question", m.Question,
			"assetID", assetID,
			"closeTime", snap.ExpiresAt.Format(time.RFC3339),
		)

		return snap, nil
	}

	return nil, fmt.Errorf("no active btc-updown-5m market found (probed %d slots)", 4)
}

// --- CLOB WebSocket (live data) ---

type PolymarketFeed struct {
	wsURL         string
	assetIDs      []string
	subscribedIDs map[string]bool // fast lookup for filtering unsolicited tokens

	mu         sync.RWMutex
	conn       *websocket.Conn
	health     FeedHealth
	lastUpdate time.Time
	latest     map[string]MarketSnapshot // keyed by asset ID
}

func NewPolymarketFeed(wsURL string, assetIDs []string) *PolymarketFeed {
	subs := make(map[string]bool, len(assetIDs))
	for _, id := range assetIDs {
		subs[id] = true
	}
	return &PolymarketFeed{
		wsURL:         wsURL,
		assetIDs:      assetIDs,
		subscribedIDs: subs,
		health:        FeedHealth{Source: "polymarket"},
		latest:        make(map[string]MarketSnapshot),
	}
}

// clobMessage matches the actual Polymarket CLOB WS wire format.
// All message types use "event_type", not "type".
type clobMessage struct {
	EventType string `json:"event_type"`
	AssetID   string `json:"asset_id"`
	Market    string `json:"market"`
	Timestamp string `json:"timestamp"`

	// book fields (top-level, not nested)
	Bids []clobBookEntry `json:"bids,omitempty"`
	Asks []clobBookEntry `json:"asks,omitempty"`

	// last_trade_price fields
	Price string `json:"price,omitempty"`
	Side  string `json:"side,omitempty"`
	Size  string `json:"size,omitempty"`

	// price_change fields
	PriceChanges []clobPriceChange `json:"price_changes,omitempty"`
}

type clobBookEntry struct {
	Price string `json:"price"`
	Size  string `json:"size"`
}

type clobPriceChange struct {
	AssetID string `json:"asset_id"`
	Price   string `json:"price"`
	Size    string `json:"size"`
	Side    string `json:"side"`
	BestBid string `json:"best_bid"`
	BestAsk string `json:"best_ask"`
}

// parseClobTimestamp parses a Polymarket CLOB unix-ms timestamp string.
func parseClobTimestamp(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	ms, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

func (f *PolymarketFeed) Connect(ctx context.Context) error {
	dialer := websocket.DefaultDialer
	dialer.HandshakeTimeout = 5 * time.Second

	conn, _, err := dialer.DialContext(ctx, f.wsURL, nil)
	if err != nil {
		return fmt.Errorf("polymarket dial: %w", err)
	}

	// Subscribe to all assets in one message.
	// Polymarket expects "assets_ids" (plural) with an array value.
	if len(f.assetIDs) > 0 {
		sub := map[string]interface{}{
			"type":                   "market",
			"assets_ids":             f.assetIDs,
			"custom_feature_enabled": true,
		}
		conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := conn.WriteJSON(sub); err != nil {
			conn.Close()
			return fmt.Errorf("polymarket subscribe: %w", err)
		}
	}

	f.mu.Lock()
	f.conn = conn
	f.health.Connected = true
	f.health.Error = ""
	f.mu.Unlock()

	slog.Info("polymarket connected", "assets", len(f.assetIDs))
	return nil
}

func (f *PolymarketFeed) Run(ctx context.Context, out chan<- MarketSnapshot) error {
	backoff := time.Second

	for {
		if err := f.Connect(ctx); err != nil {
			slog.Error("polymarket connect failed", "err", err, "backoff", backoff)
			f.mu.Lock()
			f.health.Connected = false
			f.health.Error = err.Error()
			f.mu.Unlock()

			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
				backoff = min(backoff*2, 30*time.Second)
				continue
			}
		}
		backoff = time.Second

		if err := f.readLoop(ctx, out); err != nil {
			slog.Warn("polymarket read loop ended", "err", err)
			f.mu.Lock()
			f.health.Connected = false
			f.health.Error = err.Error()
			if f.conn != nil {
				f.conn.Close()
				f.conn = nil
			}
			f.mu.Unlock()
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
			backoff = min(backoff*2, 30*time.Second)
		}
	}
}

func (f *PolymarketFeed) readLoop(ctx context.Context, out chan<- MarketSnapshot) error {
	// Start keepalive goroutine — text "PING" every 10s.
	keepCtx, keepCancel := context.WithCancel(ctx)
	defer keepCancel()

	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-keepCtx.Done():
				return
			case <-ticker.C:
				f.mu.RLock()
				conn := f.conn
				f.mu.RUnlock()
				if conn != nil {
					conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
					conn.WriteMessage(websocket.TextMessage, []byte("PING"))
				}
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		f.mu.RLock()
		conn := f.conn
		f.mu.RUnlock()
		if conn == nil {
			return fmt.Errorf("connection lost")
		}

		conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("read: %w", err)
		}

		text := string(msg)
		if text == "PONG" {
			continue
		}

		var cMsg clobMessage
		if err := json.Unmarshal(msg, &cMsg); err != nil {
			slog.Debug("polymarket unmarshal failed", "err", err, "raw", text)
			continue
		}

		now := time.Now()

		switch cMsg.EventType {
		case "book":
			if !f.subscribedIDs[cMsg.AssetID] {
				continue
			}

			f.mu.Lock()
			f.lastUpdate = now
			f.health.LastUpdate = now
			f.health.QuoteAge = 0
			f.health.Connected = true
			f.health.Error = ""

			snap, exists := f.latest[cMsg.AssetID]
			if !exists {
				snap = MarketSnapshot{
					Source:  "polymarket",
					AssetID: cMsg.AssetID,
					Active:  true,
				}
			}
			snap.LocalTS = now
			snap.SourceTS = parseClobTimestamp(cMsg.Timestamp)
			snap.MsgType = cMsg.EventType
			if len(cMsg.Bids) > 0 {
				if v, ok := parsePrice(cMsg.Bids[0].Price, "polymarket.book.bid"); ok {
					snap.BestBid = v
				}
			}
			if len(cMsg.Asks) > 0 {
				if v, ok := parsePrice(cMsg.Asks[0].Price, "polymarket.book.ask"); ok {
					snap.BestAsk = v
				}
			}
			f.latest[cMsg.AssetID] = snap
			f.mu.Unlock()

			select {
			case out <- snap:
			default:
			}

		case "price_change":
			f.mu.Lock()
			f.lastUpdate = now
			f.health.LastUpdate = now
			f.health.QuoteAge = 0
			f.health.Connected = true
			f.health.Error = ""

			for _, pc := range cMsg.PriceChanges {
				if !f.subscribedIDs[pc.AssetID] {
					continue
				}
				snap, exists := f.latest[pc.AssetID]
				if !exists {
					snap = MarketSnapshot{
						Source:  "polymarket",
						AssetID: pc.AssetID,
						Active:  true,
					}
				}
				snap.LocalTS = now
				snap.SourceTS = parseClobTimestamp(cMsg.Timestamp)
				snap.MsgType = cMsg.EventType
				if pc.BestBid != "" {
					if v, ok := parsePrice(pc.BestBid, "polymarket.price_change.bid"); ok {
						snap.BestBid = v
					}
				}
				if pc.BestAsk != "" {
					if v, ok := parsePrice(pc.BestAsk, "polymarket.price_change.ask"); ok {
						snap.BestAsk = v
					}
				}
				f.latest[pc.AssetID] = snap

				select {
				case out <- snap:
				default:
				}
			}
			f.mu.Unlock()

		case "last_trade_price":
			if !f.subscribedIDs[cMsg.AssetID] {
				continue
			}

			f.mu.Lock()
			f.lastUpdate = now
			f.health.LastUpdate = now
			f.health.QuoteAge = 0
			f.health.Connected = true
			f.health.Error = ""

			snap, exists := f.latest[cMsg.AssetID]
			if !exists {
				snap = MarketSnapshot{
					Source:  "polymarket",
					AssetID: cMsg.AssetID,
					Active:  true,
				}
			}
			snap.LocalTS = now
			snap.SourceTS = parseClobTimestamp(cMsg.Timestamp)
			snap.MsgType = cMsg.EventType
			if cMsg.Price != "" {
				if v, ok := parsePrice(cMsg.Price, "polymarket.last_trade.price"); ok {
					snap.LastPrice = v
				}
			}
			f.latest[cMsg.AssetID] = snap
			f.mu.Unlock()

			select {
			case out <- snap:
			default:
			}

		default:
			slog.Debug("polymarket unknown event_type", "event_type", cMsg.EventType, "raw", text)
		}
	}
}

func (f *PolymarketFeed) Health() FeedHealth {
	f.mu.RLock()
	defer f.mu.RUnlock()
	h := f.health
	if !h.LastUpdate.IsZero() {
		h.QuoteAge = time.Since(h.LastUpdate)
	}
	return h
}

func (f *PolymarketFeed) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.conn != nil {
		f.conn.Close()
		f.conn = nil
	}
	f.health.Connected = false
}

// ConnectOnce connects, reads one message, and disconnects. Used by doctor.
func (f *PolymarketFeed) ConnectOnce(ctx context.Context) (string, time.Duration, error) {
	start := time.Now()

	if err := f.Connect(ctx); err != nil {
		return "", 0, err
	}
	defer f.Close()

	f.mu.RLock()
	conn := f.conn
	f.mu.RUnlock()

	conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		return "", 0, fmt.Errorf("read: %w", err)
	}

	return string(msg), time.Since(start), nil
}
