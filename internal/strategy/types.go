package strategy

import "time"

// --- Events (inputs to the strategy) ---

type EventKind int

const (
	EventRefPrice    EventKind = iota // Reference price update (Binance mid)
	EventBookUpdate                   // Polymarket best bid/ask changed
	EventFill                         // One of our maker orders got filled
	EventTimer                        // Periodic heartbeat
	EventMarketOpen                   // New 5-minute window started
	EventMarketClose                  // Window resolved
)

type Event struct {
	Kind EventKind
	Time time.Time

	// EventRefPrice
	RefPrice float64 // e.g. Binance BTC mid in USD

	// EventBookUpdate
	BestBid float64
	BestAsk float64

	// EventFill
	FillSide  Side
	FillPrice float64
	FillSize  float64
	OrderID   string
}

// --- Actions (outputs from the strategy) ---

type ActionKind int

const (
	ActionPlace  ActionKind = iota // Place a new maker order
	ActionCancel                   // Cancel an existing order
)

type Side int

const (
	SideBuy  Side = iota
	SideSell
)

type Action struct {
	Kind ActionKind

	// ActionPlace
	Side  Side
	Price float64
	Size  float64

	// ActionCancel
	OrderID string

	// Tag for logging / backtest attribution
	Reason string
}

// --- Account state (passed to strategy each tick) ---

type Inventory struct {
	Yes  float64 // YES token balance
	No   float64 // NO token balance
	USDC float64 // Free USDC (not locked in orders)
}

type OpenOrder struct {
	ID    string
	Side  Side
	Price float64
	Size  float64
}

type AccountState struct {
	Inventory  Inventory
	OpenOrders []OpenOrder
}

// --- Market context (static per window) ---

type MarketContext struct {
	OpenPrice float64   // BTC price at market open
	OpenTime  time.Time // Window start
	CloseTime time.Time // Window end (resolution)
	TokenID   string    // Polymarket token ID for order placement
	TickSize  float64   // Minimum price increment
}

// --- The interface ---

type Strategy interface {
	// Init is called once when a new market window opens.
	Init(ctx MarketContext)

	// OnEvent receives a market event and the current account state.
	// It returns zero or more actions to execute.
	OnEvent(e Event, acct AccountState) []Action
}
