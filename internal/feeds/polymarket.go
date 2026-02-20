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
	EndDateISO      string `json:"endDateIso"`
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

			// Parse outcome prices — stringified JSON array of strings.
			var yesBid, yesAsk float64
			var prices []string
			if err := json.Unmarshal([]byte(m.OutcomePrices), &prices); err == nil && len(prices) >= 1 {
				yesPrice, _ := strconv.ParseFloat(prices[0], 64)
				yesBid = yesPrice
				if len(prices) >= 2 {
					noPrice, _ := strconv.ParseFloat(prices[1], 64)
					yesAsk = 1 - noPrice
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

// --- CLOB WebSocket (live data) ---

type PolymarketFeed struct {
	wsURL    string
	assetIDs []string

	mu         sync.RWMutex
	conn       *websocket.Conn
	health     FeedHealth
	lastUpdate time.Time
	latest     map[string]MarketSnapshot // keyed by asset ID
}

func NewPolymarketFeed(wsURL string, assetIDs []string) *PolymarketFeed {
	return &PolymarketFeed{
		wsURL:    wsURL,
		assetIDs: assetIDs,
		health:   FeedHealth{Source: "polymarket"},
		latest:   make(map[string]MarketSnapshot),
	}
}

type clobMessage struct {
	Type  string          `json:"type"`
	Asset string          `json:"asset_id"`
	Data  json.RawMessage `json:"data"`
	// price_change fields
	Price string `json:"price"`
}

type clobBookEntry struct {
	Price string `json:"price"`
	Size  string `json:"size"`
}

type clobBook struct {
	Bids []clobBookEntry `json:"bids"`
	Asks []clobBookEntry `json:"asks"`
}

func (f *PolymarketFeed) Connect(ctx context.Context) error {
	dialer := websocket.DefaultDialer
	dialer.HandshakeTimeout = 5 * time.Second

	conn, _, err := dialer.DialContext(ctx, f.wsURL, nil)
	if err != nil {
		return fmt.Errorf("polymarket dial: %w", err)
	}

	// Subscribe to each asset.
	for _, id := range f.assetIDs {
		sub := map[string]interface{}{
			"type":      "market",
			"assets_id": id,
		}
		conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := conn.WriteJSON(sub); err != nil {
			conn.Close()
			return fmt.Errorf("polymarket subscribe %s: %w", id, err)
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
			continue
		}

		now := time.Now()
		f.mu.Lock()
		f.lastUpdate = now
		f.health.LastUpdate = now
		f.health.QuoteAge = 0
		f.health.Connected = true
		f.health.Error = ""

		snap, exists := f.latest[cMsg.Asset]
		if !exists {
			snap = MarketSnapshot{
				Source:  "polymarket",
				AssetID: cMsg.Asset,
				Active:  true,
			}
		}
		snap.LocalTS = now

		switch cMsg.Type {
		case "book":
			var book clobBook
			if err := json.Unmarshal(cMsg.Data, &book); err == nil {
				if len(book.Bids) > 0 {
					snap.BestBid, _ = strconv.ParseFloat(book.Bids[0].Price, 64)
				}
				if len(book.Asks) > 0 {
					snap.BestAsk, _ = strconv.ParseFloat(book.Asks[0].Price, 64)
				}
			}
		case "price_change":
			if cMsg.Price != "" {
				snap.LastPrice, _ = strconv.ParseFloat(cMsg.Price, 64)
			}
		case "last_trade_price":
			if cMsg.Price != "" {
				snap.LastPrice, _ = strconv.ParseFloat(cMsg.Price, 64)
			}
		}

		f.latest[cMsg.Asset] = snap
		f.mu.Unlock()

		select {
		case out <- snap:
		default:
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
