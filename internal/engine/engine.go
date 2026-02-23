package engine

import (
	"log/slog"
	"time"

	"github.com/sogemman/e-e/internal/execution"
	"github.com/sogemman/e-e/internal/feeds"
	"github.com/sogemman/e-e/internal/strategy"
)

// Engine is a single-goroutine select loop that connects live feeds
// to a strategy and simulation executor. No mutex needed.
type Engine struct {
	strat strategy.Strategy
	sim   *execution.SimExecutor
	meta  feeds.MarketSnapshot // from discovery, for expiry/token info

	initialized  bool
	lastRefMid   float64
	lastBookBid  float64
	lastBookAsk  float64
	eventCount   int64
}

// New creates an engine for the given strategy and sim executor.
// meta provides market discovery metadata (ExpiresAt, AssetID, etc).
func New(strat strategy.Strategy, sim *execution.SimExecutor, meta feeds.MarketSnapshot) *Engine {
	return &Engine{
		strat: strat,
		sim:   sim,
		meta:  meta,
	}
}

// Run consumes PriceUpdate and MarketSnapshot channels until both are closed.
// It should be called from a single goroutine.
func (e *Engine) Run(priceCh <-chan feeds.PriceUpdate, marketCh <-chan feeds.MarketSnapshot) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for priceCh != nil || marketCh != nil {
		select {
		case p, ok := <-priceCh:
			if !ok {
				priceCh = nil
				continue
			}
			e.onPrice(p)

		case m, ok := <-marketCh:
			if !ok {
				marketCh = nil
				continue
			}
			e.onMarket(m)

		case now := <-ticker.C:
			if !e.initialized {
				continue
			}
			e.checkAndDispatchFills(now)
			e.dispatch(strategy.Event{
				Kind: strategy.EventTimer,
				Time: now,
			})
		}
	}
}

// EventCount returns the number of events dispatched to the strategy.
func (e *Engine) EventCount() int64 {
	return e.eventCount
}

func (e *Engine) onPrice(p feeds.PriceUpdate) {
	e.lastRefMid = p.Mid
	now := p.LocalTS

	if !e.initialized {
		// First price: init strategy with this as OpenPrice.
		closeTime := e.meta.ExpiresAt
		if closeTime.IsZero() {
			closeTime = now.Add(24 * time.Hour) // fallback
		}
		e.strat.Init(strategy.MarketContext{
			OpenPrice: p.Mid,
			OpenTime:  now,
			CloseTime: closeTime,
			TokenID:   e.meta.AssetID,
			TickSize:  0.01,
		})
		e.initialized = true
		slog.Info("engine initialized", "openPrice", p.Mid, "closeTime", closeTime.Format(time.RFC3339))
	}

	e.checkAndDispatchFills(now)
	e.dispatch(strategy.Event{
		Kind:     strategy.EventRefPrice,
		RefPrice: p.Mid,
		Time:     now,
	})
}

func (e *Engine) onMarket(m feeds.MarketSnapshot) {
	now := m.LocalTS

	switch m.MsgType {
	case "book", "price_change":
		e.lastBookBid = m.BestBid
		e.lastBookAsk = m.BestAsk

		if !e.initialized {
			return // buffer book data, wait for ref price
		}

		e.checkAndDispatchFills(now)
		e.dispatch(strategy.Event{
			Kind:    strategy.EventBookUpdate,
			BestBid: m.BestBid,
			BestAsk: m.BestAsk,
			Time:    now,
		})

	case "last_trade_price":
		// Ignored — we only care about book updates.
		return

	default:
		// Unknown msg type — treat as book update if it has bid/ask.
		if m.BestBid > 0 || m.BestAsk > 0 {
			e.lastBookBid = m.BestBid
			e.lastBookAsk = m.BestAsk

			if !e.initialized {
				return
			}

			e.checkAndDispatchFills(now)
			e.dispatch(strategy.Event{
				Kind:    strategy.EventBookUpdate,
				BestBid: m.BestBid,
				BestAsk: m.BestAsk,
				Time:    now,
			})
		}
	}
}

// checkAndDispatchFills checks for fills and dispatches EventFill to strategy.
func (e *Engine) checkAndDispatchFills(now time.Time) {
	fills := e.sim.CheckFills(e.lastBookBid, e.lastBookAsk, now)
	for _, f := range fills {
		slog.Info("fill",
			"orderID", f.OrderID,
			"side", sideStr(f.Side),
			"price", f.Price,
			"size", f.Size,
		)
		e.dispatch(strategy.Event{
			Kind:      strategy.EventFill,
			FillSide:  f.Side,
			FillPrice: f.Price,
			FillSize:  f.Size,
			OrderID:   f.OrderID,
			Time:      now,
		})
	}
}

// dispatch sends an event to the strategy and executes resulting actions.
func (e *Engine) dispatch(ev strategy.Event) {
	acct := e.sim.AccountState()
	actions := e.strat.OnEvent(ev, acct)
	e.eventCount++

	if len(actions) > 0 {
		ids, errs := e.sim.ExecuteActions(actions)
		for _, err := range errs {
			slog.Debug("action error", "err", err)
		}
		for _, id := range ids {
			slog.Debug("order placed", "id", id)
		}
	}
}

func sideStr(s strategy.Side) string {
	if s == strategy.SideBuy {
		return "BUY"
	}
	return "SELL"
}
