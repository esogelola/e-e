package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type CoinbaseFeed struct {
	wsURL  string
	symbol string

	mu         sync.RWMutex
	conn       *websocket.Conn
	health     FeedHealth
	lastUpdate time.Time
	lastBid    float64
	lastAsk    float64
}

func NewCoinbaseFeed(wsURL, symbol string) *CoinbaseFeed {
	return &CoinbaseFeed{
		wsURL:  wsURL,
		symbol: symbol,
		health: FeedHealth{Source: "coinbase"},
	}
}

type coinbaseSubscribe struct {
	Type     string              `json:"type"`
	Channels []coinbaseChannel   `json:"channels"`
}

type coinbaseChannel struct {
	Name       string   `json:"name"`
	ProductIDs []string `json:"product_ids"`
}

type coinbaseTicker struct {
	Type      string `json:"type"`
	ProductID string `json:"product_id"`
	Price     string `json:"price"`
	BestBid   string `json:"best_bid"`
	BestAsk   string `json:"best_ask"`
	Time      string `json:"time"`
}

func (f *CoinbaseFeed) Connect(ctx context.Context) error {
	dialer := websocket.DefaultDialer
	dialer.HandshakeTimeout = 5 * time.Second

	conn, _, err := dialer.DialContext(ctx, f.wsURL, nil)
	if err != nil {
		return fmt.Errorf("coinbase dial: %w", err)
	}

	// Must subscribe within 5 seconds of connecting.
	sub := coinbaseSubscribe{
		Type: "subscribe",
		Channels: []coinbaseChannel{
			{Name: "ticker", ProductIDs: []string{f.symbol}},
		},
	}
	conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := conn.WriteJSON(sub); err != nil {
		conn.Close()
		return fmt.Errorf("coinbase subscribe: %w", err)
	}

	f.mu.Lock()
	f.conn = conn
	f.health.Connected = true
	f.health.Error = ""
	f.mu.Unlock()

	slog.Info("coinbase connected", "symbol", f.symbol)
	return nil
}

func (f *CoinbaseFeed) Run(ctx context.Context, out chan<- PriceUpdate) error {
	backoff := time.Second

	for {
		if err := f.Connect(ctx); err != nil {
			slog.Error("coinbase connect failed", "err", err, "backoff", backoff)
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
			slog.Warn("coinbase read loop ended", "err", err)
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

func (f *CoinbaseFeed) readLoop(ctx context.Context, out chan<- PriceUpdate) error {
	staleTimer := time.NewTimer(5 * time.Second)
	defer staleTimer.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-staleTimer.C:
			f.mu.Lock()
			f.health.Error = "stale: no message in 5s"
			f.mu.Unlock()
			return fmt.Errorf("stale feed")
		default:
		}

		f.mu.RLock()
		conn := f.conn
		f.mu.RUnlock()
		if conn == nil {
			return fmt.Errorf("connection lost")
		}

		conn.SetReadDeadline(time.Now().Add(6 * time.Second))
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("read: %w", err)
		}

		staleTimer.Reset(5 * time.Second)

		var ticker coinbaseTicker
		if err := json.Unmarshal(msg, &ticker); err != nil {
			continue
		}

		if ticker.Type != "ticker" {
			continue
		}

		bid, bidOK := parsePrice(ticker.BestBid, "coinbase.bid")
		ask, askOK := parsePrice(ticker.BestAsk, "coinbase.ask")
		if !bidOK || !askOK {
			continue
		}
		last, _ := parsePrice(ticker.Price, "coinbase.last")
		mid := (bid + ask) / 2

		sourceTS, _ := time.Parse(time.RFC3339Nano, ticker.Time)
		now := time.Now()

		update := PriceUpdate{
			Source:   "coinbase",
			Symbol:   ticker.ProductID,
			Bid:      bid,
			Ask:      ask,
			Mid:      mid,
			Last:     last,
			SourceTS: sourceTS,
			LocalTS:  now,
		}

		f.mu.Lock()
		f.lastUpdate = now
		f.health.LastUpdate = now
		f.health.QuoteAge = 0
		f.health.Connected = true
		f.health.Error = ""
		if bid == f.lastBid && ask == f.lastAsk {
			f.mu.Unlock()
			continue // skip duplicate — price unchanged
		}
		f.lastBid = bid
		f.lastAsk = ask
		f.mu.Unlock()

		select {
		case out <- update:
		default:
			// Drop if consumer is slow.
		}
	}
}

func (f *CoinbaseFeed) Health() FeedHealth {
	f.mu.RLock()
	defer f.mu.RUnlock()
	h := f.health
	if !h.LastUpdate.IsZero() {
		h.QuoteAge = time.Since(h.LastUpdate)
	}
	return h
}

func (f *CoinbaseFeed) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.conn != nil {
		f.conn.Close()
		f.conn = nil
	}
	f.health.Connected = false
}

// ConnectOnce connects and reads a single ticker message, then returns it. Used by doctor.
func (f *CoinbaseFeed) ConnectOnce(ctx context.Context) (*PriceUpdate, time.Duration, error) {
	start := time.Now()

	if err := f.Connect(ctx); err != nil {
		return nil, 0, err
	}
	defer f.Close()

	f.mu.RLock()
	conn := f.conn
	f.mu.RUnlock()

	conn.SetReadDeadline(time.Now().Add(10 * time.Second))

	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return nil, 0, fmt.Errorf("read: %w", err)
		}

		var ticker coinbaseTicker
		if err := json.Unmarshal(msg, &ticker); err != nil {
			continue
		}
		if ticker.Type != "ticker" {
			continue
		}

		bid, bidOK := parsePrice(ticker.BestBid, "coinbase.bid")
		ask, askOK := parsePrice(ticker.BestAsk, "coinbase.ask")
		if !bidOK || !askOK {
			continue
		}
		last, _ := parsePrice(ticker.Price, "coinbase.last")
		mid := (bid + ask) / 2
		sourceTS, _ := time.Parse(time.RFC3339Nano, ticker.Time)
		now := time.Now()

		return &PriceUpdate{
			Source:   "coinbase",
			Symbol:   ticker.ProductID,
			Bid:      bid,
			Ask:      ask,
			Mid:      mid,
			Last:     last,
			SourceTS: sourceTS,
			LocalTS:  now,
		}, time.Since(start), nil
	}
}
