package strategy

import (
	"math"
	"time"
)

// Maker is a rebate-first symmetric market-making strategy
// for Polymarket BTC up/down markets.
//
// It computes a fair probability from the Binance reference price,
// quotes both sides with a volatility-scaled spread, and skews
// quotes when inventory is imbalanced.
type Maker struct {
	// --- Configuration (set before Init) ---

	// Spread multiplier applied to sigma * sqrt(T_risk).
	// Higher = wider quotes = safer but fewer fills.
	// Start around 1.5-2.0 and tune from markout data.
	SpreadK float64

	// How long (seconds) we're exposed per quote cycle.
	// Includes cancel/replace latency + feed lag allowance.
	// e.g. 0.15 for 150ms total risk window.
	RiskWindowSec float64

	// Size in USDC per quote level.
	QuoteSize float64

	// Min fair-value move (in probability) to trigger a re-quote.
	RequoteThreshold float64

	// Inventory skew: how aggressively to bias quotes toward
	// rebalancing. 0 = no skew, 1.0 = full delta offset.
	SkewIntensity float64

	// Maximum inventory imbalance (YES or NO) before we stop
	// quoting the side that would increase it.
	MaxInventory float64

	// --- Internal state (managed by Init / OnEvent) ---

	market    MarketContext
	sigma     volEstimator
	lastFair  float64
	lastQuote time.Time
	ready     bool // true once we have both ref price and book
	refPrice  float64
	bookBid   float64
	bookAsk   float64
}

func NewMaker() *Maker {
	return &Maker{
		SpreadK:          1.8,
		RiskWindowSec:    0.15,
		QuoteSize:        50,
		RequoteThreshold: 0.005,
		SkewIntensity:    0.5,
		MaxInventory:     500,
	}
}

func (s *Maker) Init(ctx MarketContext) {
	s.market = ctx
	s.sigma = volEstimator{}
	s.lastFair = 0
	s.lastQuote = time.Time{}
	s.ready = false
	s.refPrice = 0
	s.bookBid = 0
	s.bookAsk = 0
}

func (s *Maker) OnEvent(e Event, acct AccountState) []Action {
	switch e.Kind {

	case EventRefPrice:
		s.sigma.observe(e.RefPrice, e.Time)
		s.refPrice = e.RefPrice
		s.ready = s.ready || (s.bookBid > 0)
		return s.maybeRequote(e.Time, acct)

	case EventBookUpdate:
		s.bookBid = e.BestBid
		s.bookAsk = e.BestAsk
		s.ready = s.ready || (s.refPrice > 0)
		return nil // don't chase book moves, wait for ref price

	case EventFill:
		return s.maybeRequote(e.Time, acct)

	case EventTimer:
		return s.maybeRequote(e.Time, acct)

	case EventMarketClose:
		return s.cancelAll(acct)

	default:
		return nil
	}
}

// --- Core logic ---

// fairValue computes P(BTC finishes above open) using phi(r / (sigma*sqrt(tau))).
func (s *Maker) fairValue(now time.Time) float64 {
	if s.market.OpenPrice <= 0 || s.refPrice <= 0 {
		return 0.5
	}

	tau := s.market.CloseTime.Sub(now).Seconds()
	if tau <= 0 {
		// At or past expiry: if price > open, YES is ~1.
		if s.refPrice > s.market.OpenPrice {
			return 0.99
		}
		return 0.01
	}

	r := math.Log(s.refPrice / s.market.OpenPrice)
	sig := s.sigma.current()
	if sig <= 0 {
		sig = 0.001 // fallback: ~0.1% per-tick vol
	}

	z := r / (sig * math.Sqrt(tau))
	p := phi(z)

	return clampProb(p)
}

// spread computes delta = k * sigma * sqrt(T_risk).
func (s *Maker) spread() float64 {
	sig := s.sigma.current()
	if sig <= 0 {
		sig = 0.001
	}
	delta := s.SpreadK * sig * math.Sqrt(s.RiskWindowSec)
	if delta < s.market.TickSize {
		delta = s.market.TickSize
	}
	return delta
}

// inventorySkew returns a probability offset to bias quotes
// toward reducing the larger side of inventory.
// Positive = shift quotes up (want to sell YES / buy NO).
func (s *Maker) inventorySkew(acct AccountState) float64 {
	imbalance := acct.Inventory.Yes - acct.Inventory.No
	// Normalize by max inventory so skew is in [-SkewIntensity, +SkewIntensity].
	if s.MaxInventory <= 0 {
		return 0
	}
	normed := imbalance / s.MaxInventory
	if normed > 1 {
		normed = 1
	} else if normed < -1 {
		normed = -1
	}
	return s.SkewIntensity * normed * s.spread()
}

func (s *Maker) maybeRequote(now time.Time, acct AccountState) []Action {
	if !s.ready {
		return nil
	}

	fair := s.fairValue(now)

	moved := math.Abs(fair-s.lastFair) >= s.RequoteThreshold
	stale := now.Sub(s.lastQuote) > 500*time.Millisecond

	if !moved && !stale {
		return nil
	}

	s.lastFair = fair
	s.lastQuote = now

	delta := s.spread()
	skew := s.inventorySkew(acct)

	bid := roundToTick(fair-delta+skew, s.market.TickSize)
	ask := roundToTick(fair+delta+skew, s.market.TickSize)

	bid = clampProb(bid)
	ask = clampProb(ask)

	if ask <= bid {
		ask = bid + s.market.TickSize
	}

	var actions []Action

	// Cancel all existing orders first.
	for _, o := range acct.OpenOrders {
		actions = append(actions, Action{
			Kind:    ActionCancel,
			OrderID: o.ID,
			Reason:  "requote",
		})
	}

	// Place new bid (if inventory allows).
	if acct.Inventory.Yes < s.MaxInventory {
		actions = append(actions, Action{
			Kind:   ActionPlace,
			Side:   SideBuy,
			Price:  bid,
			Size:   s.QuoteSize,
			Reason: "quote-bid",
		})
	}

	// Place new ask (if inventory allows).
	if acct.Inventory.No < s.MaxInventory {
		actions = append(actions, Action{
			Kind:   ActionPlace,
			Side:   SideSell,
			Price:  ask,
			Size:   s.QuoteSize,
			Reason: "quote-ask",
		})
	}

	return actions
}

func (s *Maker) cancelAll(acct AccountState) []Action {
	var actions []Action
	for _, o := range acct.OpenOrders {
		actions = append(actions, Action{
			Kind:    ActionCancel,
			OrderID: o.ID,
			Reason:  "market-close",
		})
	}
	return actions
}

// --- Volatility estimator ---

// volEstimator tracks short-term realized volatility using
// exponentially weighted log returns (EWMA).
type volEstimator struct {
	lastPrice float64
	lastTime  time.Time
	variance  float64
	n         int
}

const ewmaAlpha = 0.1 // decay factor

func (v *volEstimator) observe(price float64, t time.Time) {
	if v.n == 0 {
		v.lastPrice = price
		v.lastTime = t
		v.n = 1
		return
	}

	if price <= 0 || v.lastPrice <= 0 {
		return
	}

	dt := t.Sub(v.lastTime).Seconds()
	if dt <= 0 {
		return
	}

	logReturn := math.Log(price / v.lastPrice)

	// Normalize to per-second variance.
	instVar := (logReturn * logReturn) / dt

	if v.n == 1 {
		v.variance = instVar
	} else {
		v.variance = ewmaAlpha*instVar + (1-ewmaAlpha)*v.variance
	}

	v.lastPrice = price
	v.lastTime = t
	v.n++
}

// current returns sigma (per-second standard deviation).
func (v *volEstimator) current() float64 {
	if v.n < 2 {
		return 0
	}
	return math.Sqrt(v.variance)
}

// --- Math helpers ---

// phi is the standard normal CDF: phi(x) = 0.5 * erfc(-x / sqrt(2)).
func phi(x float64) float64 {
	return 0.5 * math.Erfc(-x/math.Sqrt2)
}

func clampProb(p float64) float64 {
	if p < 0.01 {
		return 0.01
	}
	if p > 0.99 {
		return 0.99
	}
	return p
}

func roundToTick(price, tick float64) float64 {
	if tick <= 0 {
		return price
	}
	return math.Round(price/tick) * tick
}
