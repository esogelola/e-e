package recorder

import (
	"time"

	"github.com/sogemman/e-e/internal/feeds"
)

// MapPriceUpdate converts a PriceUpdate to a ref_tick RunEvent.
func MapPriceUpdate(runID string, p feeds.PriceUpdate) RunEvent {
	return RunEvent{
		RunID:          runID,
		EventType:      "ref_tick",
		Source:         p.Source,
		TSSource:       p.SourceTS,
		TSRecv:         p.LocalTS,
		PayloadVersion: 1,
		Payload: RefTickPayload{
			Symbol: p.Symbol,
			Bid:    p.Bid,
			Ask:    p.Ask,
			Mid:    p.Mid,
			Last:   p.Last,
		},
	}
}

// MapMarketSnapshot converts a MarketSnapshot to 1-2 RunEvents.
// Returns pm_book or pm_trade as primary event.
// If BBA changed vs prev, also returns a pm_bba event.
func MapMarketSnapshot(runID string, m feeds.MarketSnapshot, prev *feeds.MarketSnapshot) []RunEvent {
	var events []RunEvent

	now := m.LocalTS
	if now.IsZero() {
		now = time.Now()
	}

	switch m.MsgType {
	case "book":
		events = append(events, RunEvent{
			RunID:          runID,
			EventType:      "pm_book",
			Source:         "polymarket",
			TSSource:       m.SourceTS,
			TSRecv:         now,
			PayloadVersion: 1,
			Payload: PMBookPayload{
				AssetID: m.AssetID,
				BestBid: m.BestBid,
				BestAsk: m.BestAsk,
			},
		})

		// BBA change detection.
		if prev != nil && (m.BestBid != prev.BestBid || m.BestAsk != prev.BestAsk) {
			events = append(events, RunEvent{
				RunID:          runID,
				EventType:      "pm_bba",
				Source:         "polymarket",
				TSSource:       m.SourceTS,
				TSRecv:         now,
				PayloadVersion: 1,
				Payload: PMBBAPayload{
					AssetID: m.AssetID,
					BestBid: m.BestBid,
					BestAsk: m.BestAsk,
					PrevBid: prev.BestBid,
					PrevAsk: prev.BestAsk,
				},
			})
		}

	case "price_change":
		// price_change carries BBA data, not trade data — treat like book.
		events = append(events, RunEvent{
			RunID:          runID,
			EventType:      "pm_book",
			Source:         "polymarket",
			TSSource:       m.SourceTS,
			TSRecv:         now,
			PayloadVersion: 1,
			Payload: PMBookPayload{
				AssetID: m.AssetID,
				BestBid: m.BestBid,
				BestAsk: m.BestAsk,
			},
		})

		if prev != nil && (m.BestBid != prev.BestBid || m.BestAsk != prev.BestAsk) {
			events = append(events, RunEvent{
				RunID:          runID,
				EventType:      "pm_bba",
				Source:         "polymarket",
				TSSource:       m.SourceTS,
				TSRecv:         now,
				PayloadVersion: 1,
				Payload: PMBBAPayload{
					AssetID: m.AssetID,
					BestBid: m.BestBid,
					BestAsk: m.BestAsk,
					PrevBid: prev.BestBid,
					PrevAsk: prev.BestAsk,
				},
			})
		}

	case "last_trade_price":
		events = append(events, RunEvent{
			RunID:          runID,
			EventType:      "pm_trade",
			Source:         "polymarket",
			TSSource:       m.SourceTS,
			TSRecv:         now,
			PayloadVersion: 1,
			Payload: PMTradePayload{
				AssetID:   m.AssetID,
				LastPrice: m.LastPrice,
				MsgType:   m.MsgType,
			},
		})

	default:
		// Unknown message type — emit as pm_book with what we have.
		events = append(events, RunEvent{
			RunID:          runID,
			EventType:      "pm_book",
			Source:         "polymarket",
			TSSource:       m.SourceTS,
			TSRecv:         now,
			PayloadVersion: 1,
			Payload: PMBookPayload{
				AssetID: m.AssetID,
				BestBid: m.BestBid,
				BestAsk: m.BestAsk,
			},
		})
	}

	return events
}
