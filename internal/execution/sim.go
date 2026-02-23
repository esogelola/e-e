package execution

import (
	"fmt"
	"sync/atomic"
	"time"

	"github.com/sogemman/e-e/internal/strategy"
)

type simOrder struct {
	ID    string
	Side  strategy.Side
	Price float64
	Size  float64
}

// FillEvent is emitted when a resting order gets filled.
type FillEvent struct {
	OrderID string
	Side    strategy.Side
	Price   float64
	Size    float64
	Time    time.Time
}

// PnLSummary is the final report from the simulation.
type PnLSummary struct {
	InitialUSDC float64
	FinalUSDC   float64
	LockedUSDC  float64
	YesTokens   float64
	LastMid     float64
	TotalValue  float64
	NetPnL      float64
	RealizedPnL float64
	FillCount   int
	PlaceCount  int
	CancelCount int
	OpenOrders  int
}

// SimExecutor simulates an exchange. Called only from a single goroutine — no mutex.
type SimExecutor struct {
	inv         strategy.Inventory
	lockedUSDC  float64
	orders      map[string]*simOrder
	nextID      atomic.Uint64
	initialUSDC float64

	realizedPnL float64
	fillCount   int
	placeCount  int
	cancelCount int
}

func NewSimExecutor(initialUSDC float64) *SimExecutor {
	return &SimExecutor{
		inv:         strategy.Inventory{USDC: initialUSDC},
		orders:      make(map[string]*simOrder),
		initialUSDC: initialUSDC,
	}
}

// PlaceOrder places a resting order, reserving collateral.
// Buy locks price*size USDC. Sell locks size YES tokens.
func (s *SimExecutor) PlaceOrder(side strategy.Side, price, size float64) (string, error) {
	if side == strategy.SideBuy {
		cost := price * size
		if cost > s.inv.USDC {
			return "", fmt.Errorf("insufficient USDC: need %.2f, have %.2f", cost, s.inv.USDC)
		}
		s.inv.USDC -= cost
		s.lockedUSDC += cost
	} else {
		if size > s.inv.Yes {
			return "", fmt.Errorf("insufficient YES tokens: need %.2f, have %.2f", size, s.inv.Yes)
		}
		s.inv.Yes -= size
	}

	id := fmt.Sprintf("sim-%d", s.nextID.Add(1))
	s.orders[id] = &simOrder{
		ID:    id,
		Side:  side,
		Price: price,
		Size:  size,
	}
	s.placeCount++
	return id, nil
}

// CancelOrder returns reserved collateral and removes the order.
func (s *SimExecutor) CancelOrder(orderID string) error {
	o, ok := s.orders[orderID]
	if !ok {
		return fmt.Errorf("order %s not found", orderID)
	}

	if o.Side == strategy.SideBuy {
		cost := o.Price * o.Size
		s.lockedUSDC -= cost
		s.inv.USDC += cost
	} else {
		s.inv.Yes += o.Size
	}

	delete(s.orders, orderID)
	s.cancelCount++
	return nil
}

// CheckFills iterates resting orders and fills them against market prices.
// Buy fills when marketAsk > 0 && marketAsk <= order.Price.
// Sell fills when marketBid > 0 && marketBid >= order.Price.
func (s *SimExecutor) CheckFills(marketBid, marketAsk float64, now time.Time) []FillEvent {
	var fills []FillEvent

	for id, o := range s.orders {
		var filled bool

		switch o.Side {
		case strategy.SideBuy:
			if marketAsk > 0 && marketAsk <= o.Price {
				// Filled buy: we paid o.Price per token, receive YES tokens.
				cost := o.Price * o.Size
				s.lockedUSDC -= cost
				s.inv.Yes += o.Size
				s.realizedPnL -= cost // outflow
				filled = true
			}
		case strategy.SideSell:
			if marketBid > 0 && marketBid >= o.Price {
				// Filled sell: we sold YES tokens at o.Price.
				revenue := o.Price * o.Size
				s.inv.USDC += revenue
				s.realizedPnL += revenue // inflow
				filled = true
			}
		}

		if filled {
			fills = append(fills, FillEvent{
				OrderID: id,
				Side:    o.Side,
				Price:   o.Price,
				Size:    o.Size,
				Time:    now,
			})
			delete(s.orders, id)
			s.fillCount++
		}
	}

	return fills
}

// ExecuteActions dispatches a batch of strategy actions.
func (s *SimExecutor) ExecuteActions(actions []strategy.Action) (placedIDs []string, errors []error) {
	for _, a := range actions {
		switch a.Kind {
		case strategy.ActionPlace:
			id, err := s.PlaceOrder(a.Side, a.Price, a.Size)
			if err != nil {
				errors = append(errors, fmt.Errorf("place %s@%.4f: %w", sideStr(a.Side), a.Price, err))
			} else {
				placedIDs = append(placedIDs, id)
			}
		case strategy.ActionCancel:
			if err := s.CancelOrder(a.OrderID); err != nil {
				errors = append(errors, fmt.Errorf("cancel %s: %w", a.OrderID, err))
			}
		}
	}
	return
}

// AccountState returns the current state for the strategy.
func (s *SimExecutor) AccountState() strategy.AccountState {
	openOrders := make([]strategy.OpenOrder, 0, len(s.orders))
	for _, o := range s.orders {
		openOrders = append(openOrders, strategy.OpenOrder{
			ID:    o.ID,
			Side:  o.Side,
			Price: o.Price,
			Size:  o.Size,
		})
	}
	return strategy.AccountState{
		Inventory:  s.inv,
		OpenOrders: openOrders,
	}
}

// Summary computes mark-to-market P&L.
// TotalValue = USDC + lockedUSDC + Yes*lastMid. Net P&L = TotalValue - initialUSDC.
func (s *SimExecutor) Summary(lastMid float64) PnLSummary {
	totalValue := s.inv.USDC + s.lockedUSDC + s.inv.Yes*lastMid
	return PnLSummary{
		InitialUSDC: s.initialUSDC,
		FinalUSDC:   s.inv.USDC,
		LockedUSDC:  s.lockedUSDC,
		YesTokens:   s.inv.Yes,
		LastMid:     lastMid,
		TotalValue:  totalValue,
		NetPnL:      totalValue - s.initialUSDC,
		RealizedPnL: s.realizedPnL,
		FillCount:   s.fillCount,
		PlaceCount:  s.placeCount,
		CancelCount: s.cancelCount,
		OpenOrders:  len(s.orders),
	}
}

func sideStr(s strategy.Side) string {
	if s == strategy.SideBuy {
		return "BUY"
	}
	return "SELL"
}
