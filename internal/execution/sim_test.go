package execution

import (
	"math"
	"testing"
	"time"

	"github.com/sogemman/e-e/internal/strategy"
)

func TestPlaceOrder_ReservesUSDC(t *testing.T) {
	sim := NewSimExecutor(1000)

	id, err := sim.PlaceOrder(strategy.SideBuy, 0.50, 100)
	if err != nil {
		t.Fatal(err)
	}
	if id == "" {
		t.Fatal("expected non-empty order ID")
	}

	acct := sim.AccountState()
	if acct.Inventory.USDC != 950 {
		t.Fatalf("USDC = %.2f, want 950", acct.Inventory.USDC)
	}
	if len(acct.OpenOrders) != 1 {
		t.Fatalf("open orders = %d, want 1", len(acct.OpenOrders))
	}
}

func TestPlaceOrder_ReservesYES(t *testing.T) {
	sim := NewSimExecutor(1000)
	// Give some YES tokens first via a buy fill.
	sim.inv.Yes = 200

	id, err := sim.PlaceOrder(strategy.SideSell, 0.60, 100)
	if err != nil {
		t.Fatal(err)
	}
	if id == "" {
		t.Fatal("expected non-empty order ID")
	}

	acct := sim.AccountState()
	if acct.Inventory.Yes != 100 {
		t.Fatalf("YES = %.2f, want 100", acct.Inventory.Yes)
	}
}

func TestPlaceOrder_InsufficientFunds(t *testing.T) {
	sim := NewSimExecutor(10)

	_, err := sim.PlaceOrder(strategy.SideBuy, 0.50, 100)
	if err == nil {
		t.Fatal("expected error for insufficient USDC")
	}
}

func TestPlaceOrder_InsufficientYES(t *testing.T) {
	sim := NewSimExecutor(1000)

	_, err := sim.PlaceOrder(strategy.SideSell, 0.50, 100)
	if err == nil {
		t.Fatal("expected error for insufficient YES")
	}
}

func TestCancelOrder_ReturnsCollateral(t *testing.T) {
	sim := NewSimExecutor(1000)

	id, _ := sim.PlaceOrder(strategy.SideBuy, 0.50, 100)
	if sim.inv.USDC != 950 {
		t.Fatalf("USDC after place = %.2f, want 950", sim.inv.USDC)
	}

	err := sim.CancelOrder(id)
	if err != nil {
		t.Fatal(err)
	}

	if sim.inv.USDC != 1000 {
		t.Fatalf("USDC after cancel = %.2f, want 1000", sim.inv.USDC)
	}
	if len(sim.orders) != 0 {
		t.Fatalf("orders remaining = %d, want 0", len(sim.orders))
	}
}

func TestCancelOrder_SellReturnsYES(t *testing.T) {
	sim := NewSimExecutor(1000)
	sim.inv.Yes = 200

	id, _ := sim.PlaceOrder(strategy.SideSell, 0.60, 100)
	if sim.inv.Yes != 100 {
		t.Fatalf("YES after place = %.2f, want 100", sim.inv.Yes)
	}

	err := sim.CancelOrder(id)
	if err != nil {
		t.Fatal(err)
	}
	if sim.inv.Yes != 200 {
		t.Fatalf("YES after cancel = %.2f, want 200", sim.inv.Yes)
	}
}

func TestCancelOrder_NotFound(t *testing.T) {
	sim := NewSimExecutor(1000)
	err := sim.CancelOrder("nonexistent")
	if err == nil {
		t.Fatal("expected error for unknown order")
	}
}

func TestCheckFills_BuyFill(t *testing.T) {
	sim := NewSimExecutor(1000)
	sim.PlaceOrder(strategy.SideBuy, 0.50, 100)

	now := time.Now()
	// Market ask at 0.49 <= order price 0.50 → fill.
	fills := sim.CheckFills(0.48, 0.49, now)
	if len(fills) != 1 {
		t.Fatalf("fills = %d, want 1", len(fills))
	}
	if fills[0].Side != strategy.SideBuy {
		t.Fatalf("fill side = %v, want SideBuy", fills[0].Side)
	}
	if fills[0].Price != 0.50 {
		t.Fatalf("fill price = %.4f, want 0.50", fills[0].Price)
	}

	// YES tokens credited.
	if sim.inv.Yes != 100 {
		t.Fatalf("YES = %.2f, want 100", sim.inv.Yes)
	}
	// Locked USDC should be zero.
	if sim.lockedUSDC != 0 {
		t.Fatalf("lockedUSDC = %.2f, want 0", sim.lockedUSDC)
	}
}

func TestCheckFills_SellFill(t *testing.T) {
	sim := NewSimExecutor(1000)
	sim.inv.Yes = 200

	sim.PlaceOrder(strategy.SideSell, 0.60, 100)

	now := time.Now()
	// Market bid at 0.61 >= order price 0.60 → fill.
	fills := sim.CheckFills(0.61, 0.62, now)
	if len(fills) != 1 {
		t.Fatalf("fills = %d, want 1", len(fills))
	}
	if fills[0].Side != strategy.SideSell {
		t.Fatalf("fill side = %v, want SideSell", fills[0].Side)
	}

	// USDC credited: 0.60 * 100 = 60.
	if sim.inv.USDC != 1060 {
		t.Fatalf("USDC = %.2f, want 1060", sim.inv.USDC)
	}
}

func TestCheckFills_NoFillWhenPriceNotCrossed(t *testing.T) {
	sim := NewSimExecutor(1000)
	sim.PlaceOrder(strategy.SideBuy, 0.50, 100)

	now := time.Now()
	// Market ask at 0.55 > order price 0.50 → no fill.
	fills := sim.CheckFills(0.48, 0.55, now)
	if len(fills) != 0 {
		t.Fatalf("fills = %d, want 0", len(fills))
	}
}

func TestCheckFills_ZeroMarketPriceNoFill(t *testing.T) {
	sim := NewSimExecutor(1000)
	sim.PlaceOrder(strategy.SideBuy, 0.50, 100)

	fills := sim.CheckFills(0, 0, time.Now())
	if len(fills) != 0 {
		t.Fatalf("fills = %d, want 0 (zero market prices)", len(fills))
	}
}

func TestExecuteActions_Batch(t *testing.T) {
	sim := NewSimExecutor(1000)

	actions := []strategy.Action{
		{Kind: strategy.ActionPlace, Side: strategy.SideBuy, Price: 0.45, Size: 50},
		{Kind: strategy.ActionPlace, Side: strategy.SideBuy, Price: 0.48, Size: 50},
	}

	ids, errs := sim.ExecuteActions(actions)
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	if len(ids) != 2 {
		t.Fatalf("placed IDs = %d, want 2", len(ids))
	}

	// Cancel them.
	cancelActions := []strategy.Action{
		{Kind: strategy.ActionCancel, OrderID: ids[0]},
		{Kind: strategy.ActionCancel, OrderID: ids[1]},
	}
	_, errs = sim.ExecuteActions(cancelActions)
	if len(errs) != 0 {
		t.Fatalf("cancel errors: %v", errs)
	}
	if len(sim.orders) != 0 {
		t.Fatalf("remaining orders = %d, want 0", len(sim.orders))
	}
}

func TestSummary_MarkToMarket(t *testing.T) {
	sim := NewSimExecutor(1000)

	// Buy 100 YES at 0.50 → costs 50 USDC.
	sim.PlaceOrder(strategy.SideBuy, 0.50, 100)
	sim.CheckFills(0.48, 0.49, time.Now()) // fill

	// Now USDC = 950, YES = 100, locked = 0.
	summary := sim.Summary(0.55) // mark YES at 0.55

	// TotalValue = 950 + 0 + 100*0.55 = 1005.
	if math.Abs(summary.TotalValue-1005) > 0.01 {
		t.Fatalf("TotalValue = %.2f, want 1005", summary.TotalValue)
	}
	if math.Abs(summary.NetPnL-5) > 0.01 {
		t.Fatalf("NetPnL = %.2f, want 5", summary.NetPnL)
	}
	if summary.FillCount != 1 {
		t.Fatalf("FillCount = %d, want 1", summary.FillCount)
	}
	if summary.PlaceCount != 1 {
		t.Fatalf("PlaceCount = %d, want 1", summary.PlaceCount)
	}
}

func TestSummary_RoundTrip(t *testing.T) {
	sim := NewSimExecutor(1000)

	// Buy 100 YES at 0.50.
	sim.PlaceOrder(strategy.SideBuy, 0.50, 100)
	sim.CheckFills(0.48, 0.49, time.Now())

	// Sell 100 YES at 0.55.
	sim.PlaceOrder(strategy.SideSell, 0.55, 100)
	sim.CheckFills(0.56, 0.57, time.Now())

	// USDC = 950 + 55 = 1005. YES = 0.
	summary := sim.Summary(0.50)
	if math.Abs(summary.FinalUSDC-1005) > 0.01 {
		t.Fatalf("FinalUSDC = %.2f, want 1005", summary.FinalUSDC)
	}
	if math.Abs(summary.NetPnL-5) > 0.01 {
		t.Fatalf("NetPnL = %.2f, want 5", summary.NetPnL)
	}
	if summary.FillCount != 2 {
		t.Fatalf("FillCount = %d, want 2", summary.FillCount)
	}
}

func TestUniqueOrderIDs(t *testing.T) {
	sim := NewSimExecutor(10000)
	ids := make(map[string]bool)

	for i := 0; i < 100; i++ {
		id, err := sim.PlaceOrder(strategy.SideBuy, 0.01, 1)
		if err != nil {
			t.Fatal(err)
		}
		if ids[id] {
			t.Fatalf("duplicate order ID: %s", id)
		}
		ids[id] = true
	}
}
