package engine

import (
	"testing"
	"time"

	"github.com/sogemman/e-e/internal/execution"
	"github.com/sogemman/e-e/internal/feeds"
	"github.com/sogemman/e-e/internal/strategy"
)

// mockStrategy records all events it receives.
type mockStrategy struct {
	events  []strategy.Event
	actions []strategy.Action // returned on every OnEvent call
	inited  bool
	ctx     strategy.MarketContext
}

func (m *mockStrategy) Init(ctx strategy.MarketContext) {
	m.inited = true
	m.ctx = ctx
}

func (m *mockStrategy) OnEvent(e strategy.Event, acct strategy.AccountState) []strategy.Action {
	m.events = append(m.events, e)
	return m.actions
}

func TestEngine_DeferredInit(t *testing.T) {
	strat := &mockStrategy{}
	sim := execution.NewSimExecutor(1000)
	meta := feeds.MarketSnapshot{
		ExpiresAt: time.Now().Add(1 * time.Hour),
		AssetID:   "tok-123",
	}

	e := New(strat, sim, meta)

	priceCh := make(chan feeds.PriceUpdate, 10)
	marketCh := make(chan feeds.MarketSnapshot, 10)

	// Send a book update before any price — should NOT init strategy.
	marketCh <- feeds.MarketSnapshot{
		BestBid: 0.49,
		BestAsk: 0.51,
		MsgType: "book",
		LocalTS: time.Now(),
	}

	// Send a price update — should trigger init.
	now := time.Now()
	priceCh <- feeds.PriceUpdate{
		Mid:     100_000,
		LocalTS: now,
	}

	close(priceCh)
	close(marketCh)

	e.Run(priceCh, marketCh)

	if !strat.inited {
		t.Fatal("strategy should be initialized after first price update")
	}
	if strat.ctx.OpenPrice != 100_000 {
		t.Fatalf("OpenPrice = %v, want 100000", strat.ctx.OpenPrice)
	}
}

func TestEngine_BookUpdateBeforeInit(t *testing.T) {
	strat := &mockStrategy{}
	sim := execution.NewSimExecutor(1000)
	meta := feeds.MarketSnapshot{ExpiresAt: time.Now().Add(1 * time.Hour)}

	e := New(strat, sim, meta)

	priceCh := make(chan feeds.PriceUpdate, 10)
	marketCh := make(chan feeds.MarketSnapshot, 10)

	// Only book update, no price — strategy should not receive events.
	marketCh <- feeds.MarketSnapshot{
		BestBid: 0.49,
		BestAsk: 0.51,
		MsgType: "book",
		LocalTS: time.Now(),
	}

	close(priceCh)
	close(marketCh)

	e.Run(priceCh, marketCh)

	if strat.inited {
		t.Fatal("strategy should NOT be initialized without price update")
	}
	if len(strat.events) != 0 {
		t.Fatalf("expected 0 events, got %d", len(strat.events))
	}
}

func TestEngine_EventMapping_RefPrice(t *testing.T) {
	strat := &mockStrategy{}
	sim := execution.NewSimExecutor(1000)
	meta := feeds.MarketSnapshot{ExpiresAt: time.Now().Add(1 * time.Hour)}

	e := New(strat, sim, meta)

	priceCh := make(chan feeds.PriceUpdate, 10)
	marketCh := make(chan feeds.MarketSnapshot, 10)

	now := time.Now()
	priceCh <- feeds.PriceUpdate{Mid: 100_000, LocalTS: now}
	priceCh <- feeds.PriceUpdate{Mid: 100_050, LocalTS: now.Add(100 * time.Millisecond)}

	close(priceCh)
	close(marketCh)

	e.Run(priceCh, marketCh)

	// Should have 2 RefPrice events.
	refPriceCount := 0
	for _, ev := range strat.events {
		if ev.Kind == strategy.EventRefPrice {
			refPriceCount++
		}
	}
	if refPriceCount != 2 {
		t.Fatalf("RefPrice events = %d, want 2", refPriceCount)
	}
}

func TestEngine_EventMapping_BookUpdate(t *testing.T) {
	strat := &mockStrategy{}
	sim := execution.NewSimExecutor(1000)
	meta := feeds.MarketSnapshot{ExpiresAt: time.Now().Add(1 * time.Hour)}

	e := New(strat, sim, meta)

	priceCh := make(chan feeds.PriceUpdate, 10)
	marketCh := make(chan feeds.MarketSnapshot, 10)

	now := time.Now()
	// Init with price first.
	priceCh <- feeds.PriceUpdate{Mid: 100_000, LocalTS: now}
	// Then book update.
	marketCh <- feeds.MarketSnapshot{
		BestBid: 0.49,
		BestAsk: 0.51,
		MsgType: "book",
		LocalTS: now.Add(50 * time.Millisecond),
	}

	close(priceCh)
	close(marketCh)

	e.Run(priceCh, marketCh)

	bookCount := 0
	for _, ev := range strat.events {
		if ev.Kind == strategy.EventBookUpdate {
			bookCount++
			if ev.BestBid != 0.49 || ev.BestAsk != 0.51 {
				t.Fatalf("book event bid/ask = %.2f/%.2f, want 0.49/0.51", ev.BestBid, ev.BestAsk)
			}
		}
	}
	if bookCount != 1 {
		t.Fatalf("BookUpdate events = %d, want 1", bookCount)
	}
}

func TestEngine_LastTradePriceIgnored(t *testing.T) {
	strat := &mockStrategy{}
	sim := execution.NewSimExecutor(1000)
	meta := feeds.MarketSnapshot{ExpiresAt: time.Now().Add(1 * time.Hour)}

	e := New(strat, sim, meta)

	priceCh := make(chan feeds.PriceUpdate, 10)
	marketCh := make(chan feeds.MarketSnapshot, 10)

	now := time.Now()
	priceCh <- feeds.PriceUpdate{Mid: 100_000, LocalTS: now}
	marketCh <- feeds.MarketSnapshot{
		MsgType:   "last_trade_price",
		LastPrice: 0.55,
		LocalTS:   now.Add(50 * time.Millisecond),
	}

	close(priceCh)
	close(marketCh)

	e.Run(priceCh, marketCh)

	for _, ev := range strat.events {
		if ev.Kind == strategy.EventBookUpdate {
			t.Fatal("last_trade_price should not generate a BookUpdate event")
		}
	}
}

func TestEngine_FillBeforeDispatch(t *testing.T) {
	// Strategy that places a buy order on first price event.
	strat := &mockStrategy{
		actions: []strategy.Action{
			{Kind: strategy.ActionPlace, Side: strategy.SideBuy, Price: 0.50, Size: 100},
		},
	}
	sim := execution.NewSimExecutor(1000)
	meta := feeds.MarketSnapshot{ExpiresAt: time.Now().Add(1 * time.Hour)}

	e := New(strat, sim, meta)

	// Use separate phases to ensure deterministic ordering:
	// Phase 1: price event initializes + places the order.
	priceCh1 := make(chan feeds.PriceUpdate, 10)
	marketCh1 := make(chan feeds.MarketSnapshot)

	now := time.Now()
	priceCh1 <- feeds.PriceUpdate{Mid: 100_000, LocalTS: now}
	close(priceCh1)
	close(marketCh1)

	e.Run(priceCh1, marketCh1)

	// Stop placing after init.
	strat.actions = nil

	// Phase 2: book update triggers a fill (ask <= 0.50).
	priceCh2 := make(chan feeds.PriceUpdate)
	marketCh2 := make(chan feeds.MarketSnapshot, 10)

	marketCh2 <- feeds.MarketSnapshot{
		BestBid: 0.48,
		BestAsk: 0.49,
		MsgType: "book",
		LocalTS: now.Add(100 * time.Millisecond),
	}
	close(priceCh2)
	close(marketCh2)

	e.Run(priceCh2, marketCh2)

	// Check that a fill event was dispatched.
	fillCount := 0
	for _, ev := range strat.events {
		if ev.Kind == strategy.EventFill {
			fillCount++
			if ev.FillSide != strategy.SideBuy {
				t.Fatalf("fill side = %v, want SideBuy", ev.FillSide)
			}
		}
	}
	if fillCount != 1 {
		t.Fatalf("Fill events = %d, want 1", fillCount)
	}
}

func TestEngine_RunExitsWhenBothChannelsClosed(t *testing.T) {
	strat := &mockStrategy{}
	sim := execution.NewSimExecutor(1000)
	meta := feeds.MarketSnapshot{}

	e := New(strat, sim, meta)

	priceCh := make(chan feeds.PriceUpdate)
	marketCh := make(chan feeds.MarketSnapshot)

	done := make(chan struct{})
	go func() {
		e.Run(priceCh, marketCh)
		close(done)
	}()

	close(priceCh)
	close(marketCh)

	select {
	case <-done:
		// success
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not exit after both channels closed")
	}
}
