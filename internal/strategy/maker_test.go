package strategy

import (
	"math"
	"testing"
	"time"
)

func isTickMultiple(x, tick float64) bool {
	if tick <= 0 {
		return true
	}
	// Allow a tiny float epsilon.
	k := x / tick
	return math.Abs(k-math.Round(k)) < 1e-9
}

func TestMaker_QuotesOnlyAfterReady(t *testing.T) {
	s := NewMaker()

	openT := time.Date(2026, 2, 21, 12, 0, 0, 0, time.UTC)
	closeT := openT.Add(5 * time.Minute)
	s.Init(MarketContext{
		OpenPrice: 100_000,
		OpenTime:  openT,
		CloseTime: closeT,
		TokenID:   "tok",
		TickSize:  0.01,
	})

	acct := AccountState{Inventory: Inventory{USDC: 1000}}

	// Ref price without book => not ready => no actions.
	a := s.OnEvent(Event{Kind: EventRefPrice, RefPrice: 100_000, Time: openT.Add(1 * time.Second)}, acct)
	if len(a) != 0 {
		t.Fatalf("got %d actions, want 0 (not ready)", len(a))
	}

	// Book update makes it ready but does not quote on book updates.
	a = s.OnEvent(Event{Kind: EventBookUpdate, BestBid: 0.49, BestAsk: 0.51, Time: openT.Add(1100 * time.Millisecond)}, acct)
	if len(a) != 0 {
		t.Fatalf("got %d actions, want 0 (book updates don't trigger quoting)", len(a))
	}

	// Next ref price tick should trigger first quote (bid+ask).
	a = s.OnEvent(Event{Kind: EventRefPrice, RefPrice: 100_100, Time: openT.Add(1200 * time.Millisecond)}, acct)
	if len(a) != 2 {
		t.Fatalf("got %d actions, want 2 (bid+ask)", len(a))
	}

	var bid, ask *Action
	for i := range a {
		act := &a[i]
		if act.Kind != ActionPlace {
			t.Fatalf("action[%d].Kind=%v, want ActionPlace", i, act.Kind)
		}
		if act.Size != s.QuoteSize {
			t.Fatalf("action[%d].Size=%v, want %v", i, act.Size, s.QuoteSize)
		}
		if act.Reason == "quote-bid" {
			if act.Side != SideBuy {
				t.Fatalf("bid.Side=%v, want SideBuy", act.Side)
			}
			bid = act
		} else if act.Reason == "quote-ask" {
			if act.Side != SideSell {
				t.Fatalf("ask.Side=%v, want SideSell", act.Side)
			}
			ask = act
		} else {
			t.Fatalf("unexpected action reason: %q", act.Reason)
		}
		if act.Price < 0.01 || act.Price > 0.99 {
			t.Fatalf("action[%d].Price=%v out of [0.01, 0.99]", i, act.Price)
		}
		if !isTickMultiple(act.Price, 0.01) {
			t.Fatalf("action[%d].Price=%v not a tick multiple", i, act.Price)
		}
	}
	if bid == nil || ask == nil {
		t.Fatalf("expected both bid and ask actions, got bid=%v ask=%v", bid != nil, ask != nil)
	}
	if !(bid.Price < ask.Price) {
		t.Fatalf("expected bid.Price < ask.Price, got bid=%v ask=%v", bid.Price, ask.Price)
	}
}

func TestMaker_DoesNotChaseBookMoves(t *testing.T) {
	s := NewMaker()
	openT := time.Date(2026, 2, 21, 12, 0, 0, 0, time.UTC)
	closeT := openT.Add(5 * time.Minute)
	s.Init(MarketContext{OpenPrice: 100_000, OpenTime: openT, CloseTime: closeT, TickSize: 0.01})

	acct := AccountState{}

	// Make it ready.
	_ = s.OnEvent(Event{Kind: EventRefPrice, RefPrice: 100_000, Time: openT.Add(1 * time.Second)}, acct)
	_ = s.OnEvent(Event{Kind: EventBookUpdate, BestBid: 0.49, BestAsk: 0.51, Time: openT.Add(1100 * time.Millisecond)}, acct)

	// Quote once.
	a := s.OnEvent(Event{Kind: EventRefPrice, RefPrice: 100_050, Time: openT.Add(1200 * time.Millisecond)}, acct)
	if len(a) != 2 {
		t.Fatalf("got %d actions, want 2", len(a))
	}

	// Book updates should not trigger actions.
	a = s.OnEvent(Event{Kind: EventBookUpdate, BestBid: 0.48, BestAsk: 0.52, Time: openT.Add(1300 * time.Millisecond)}, acct)
	if len(a) != 0 {
		t.Fatalf("got %d actions, want 0", len(a))
	}
}

func TestMaker_RequotesCancelThenReplace(t *testing.T) {
	s := NewMaker()
	openT := time.Date(2026, 2, 21, 12, 0, 0, 0, time.UTC)
	closeT := openT.Add(5 * time.Minute)
	s.Init(MarketContext{OpenPrice: 100_000, OpenTime: openT, CloseTime: closeT, TickSize: 0.01})

	acct := AccountState{
		OpenOrders: []OpenOrder{
			{ID: "o1", Side: SideBuy, Price: 0.45, Size: 50},
			{ID: "o2", Side: SideSell, Price: 0.55, Size: 50},
		},
	}

	// Ready + initial quote.
	_ = s.OnEvent(Event{Kind: EventRefPrice, RefPrice: 100_000, Time: openT.Add(1 * time.Second)}, acct)
	_ = s.OnEvent(Event{Kind: EventBookUpdate, BestBid: 0.49, BestAsk: 0.51, Time: openT.Add(1100 * time.Millisecond)}, acct)
	_ = s.OnEvent(Event{Kind: EventRefPrice, RefPrice: 100_010, Time: openT.Add(1200 * time.Millisecond)}, acct)

	// Timer after staleness threshold should force re-quote, cancelling open orders.
	a := s.OnEvent(Event{Kind: EventTimer, Time: openT.Add(2 * time.Second)}, acct)
	if len(a) != 4 {
		t.Fatalf("got %d actions, want 4 (2 cancels + 2 places)", len(a))
	}

	for i := 0; i < 2; i++ {
		if a[i].Kind != ActionCancel || a[i].Reason != "requote" {
			t.Fatalf("action[%d]=%+v, want cancel with reason requote", i, a[i])
		}
	}
	for i := 2; i < 4; i++ {
		if a[i].Kind != ActionPlace {
			t.Fatalf("action[%d].Kind=%v, want ActionPlace", i, a[i].Kind)
		}
	}
}

func TestMaker_MarketCloseCancelsAll(t *testing.T) {
	s := NewMaker()
	openT := time.Date(2026, 2, 21, 12, 0, 0, 0, time.UTC)
	closeT := openT.Add(5 * time.Minute)
	s.Init(MarketContext{OpenPrice: 100_000, OpenTime: openT, CloseTime: closeT, TickSize: 0.01})

	acct := AccountState{
		OpenOrders: []OpenOrder{
			{ID: "o1", Side: SideBuy, Price: 0.45, Size: 50},
			{ID: "o2", Side: SideSell, Price: 0.55, Size: 50},
			{ID: "o3", Side: SideBuy, Price: 0.44, Size: 50},
		},
	}

	a := s.OnEvent(Event{Kind: EventMarketClose, Time: closeT}, acct)
	if len(a) != 3 {
		t.Fatalf("got %d actions, want 3 cancels", len(a))
	}
	for i := range a {
		if a[i].Kind != ActionCancel || a[i].Reason != "market-close" {
			t.Fatalf("action[%d]=%+v, want cancel with reason market-close", i, a[i])
		}
	}
}

func TestMaker_InventoryCapsDisableOneSide(t *testing.T) {
	s := NewMaker()
	openT := time.Date(2026, 2, 21, 12, 0, 0, 0, time.UTC)
	closeT := openT.Add(5 * time.Minute)
	s.Init(MarketContext{OpenPrice: 100_000, OpenTime: openT, CloseTime: closeT, TickSize: 0.01})

	// Make it ready.
	baseAcct := AccountState{Inventory: Inventory{USDC: 1000}}
	_ = s.OnEvent(Event{Kind: EventRefPrice, RefPrice: 100_000, Time: openT.Add(1 * time.Second)}, baseAcct)
	_ = s.OnEvent(Event{Kind: EventBookUpdate, BestBid: 0.49, BestAsk: 0.51, Time: openT.Add(1100 * time.Millisecond)}, baseAcct)

	// If YES inventory is at/above MaxInventory, no bid.
	acctNoBid := AccountState{Inventory: Inventory{Yes: s.MaxInventory, USDC: 1000}}
	a := s.OnEvent(Event{Kind: EventRefPrice, RefPrice: 100_020, Time: openT.Add(1200 * time.Millisecond)}, acctNoBid)
	for _, act := range a {
		if act.Reason == "quote-bid" {
			t.Fatalf("unexpected bid quote while YES inventory capped: %+v", act)
		}
	}

	// If NO inventory is at/above MaxInventory, no ask.
	acctNoAsk := AccountState{Inventory: Inventory{No: s.MaxInventory, USDC: 1000}}
	a = s.OnEvent(Event{Kind: EventRefPrice, RefPrice: 100_040, Time: openT.Add(1300 * time.Millisecond)}, acctNoAsk)
	for _, act := range a {
		if act.Reason == "quote-ask" {
			t.Fatalf("unexpected ask quote while NO inventory capped: %+v", act)
		}
	}
}
