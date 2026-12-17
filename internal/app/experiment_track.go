package app

import (
	"math"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/domain"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/store"
)

// TradeGroupTrackQuery configures point resolution for GetExperimentTradeGroupTrack.
type TradeGroupTrackQuery struct {
	MaxPoints     int   `json:"max_points,omitempty"`     // <=0 defaults to 450; >0 downsamples preserving first/last/min/max PnL
	IncludePoints *bool `json:"include_points,omitempty"` // nil or true includes points; false returns fill quotes & metadata only
}

// TradeTrackPoint is one point-in-time snapshot of a position's mark-to-market PnL and underlying price.
type TradeTrackPoint struct {
	Timestamp       string  `json:"timestamp"`
	UnderlyingPrice float64 `json:"underlying_price"`
	MarkCloseCost   float64 `json:"mark_close_cost"`
	UnrealizedPL    float64 `json:"unrealized_pl"`
	PLPct           float64 `json:"pl_pct"`
}

// OrderFillLegQuote captures the live quote book of a single option leg at the moment an order filled.
type OrderFillLegQuote struct {
	Action         string  `json:"action"`
	ContractSymbol string  `json:"contract_symbol"`
	OptionType     string  `json:"option_type"`
	Strike         float64 `json:"strike"`
	Quantity       int     `json:"quantity"`
	Bid            float64 `json:"bid"`
	Ask            float64 `json:"ask"`
	Mid            float64 `json:"mid"`
}

// OrderFillQuoteSnapshot captures the exact quote book and underlying spot at an order's fill timestamp.
type OrderFillQuoteSnapshot struct {
	OrderID         int64               `json:"order_id"`
	OrderIntent     string              `json:"order_intent"`
	FilledAt        string              `json:"filled_at"`
	UnderlyingPrice float64             `json:"underlying_price"`
	NetMid          float64             `json:"net_mid"`
	NetNatural      float64             `json:"net_natural"`
	Legs            []OrderFillLegQuote `json:"legs"`
}

// TradeGroupTrack holds the minute-by-minute P&L and underlying price lifecycle of a single trade group.
type TradeGroupTrack struct {
	ExperimentID int64                    `json:"experiment_id"`
	TradeGroupID int64                    `json:"trade_group_id"`
	Symbol       string                   `json:"symbol"`
	Structure    string                   `json:"structure"`
	Expiration   string                   `json:"expiration"`
	OpenedAt     string                   `json:"opened_at"`
	ClosedAt     string                   `json:"closed_at"`
	CloseReason  string                   `json:"close_reason"`
	EntryCredit  float64                  `json:"entry_credit"`
	RealizedPL   float64                  `json:"realized_pl"`
	EntrySpot    float64                  `json:"entry_spot"`
	ShortStrikes []float64                `json:"short_strikes"`
	Breakevens   []float64                `json:"breakevens"`
	TPTargetPL   *float64                 `json:"tp_target_pl,omitempty"`
	SLTargetPL   *float64                 `json:"sl_target_pl,omitempty"`
	TotalPoints  int                      `json:"total_points"`
	Points       []TradeTrackPoint        `json:"points"`
	FillQuotes   []OrderFillQuoteSnapshot `json:"fill_quotes"`
}

// GetExperimentTradeGroupTrack reconstructs minute-by-minute mark-to-market PnL and underlying price
// over the lifetime of a trade group using the locally cached Parquet market data.
func (s *Service) GetExperimentTradeGroupTrack(expID, groupID int64, opts ...TradeGroupTrackQuery) (TradeGroupTrack, error) {
	if expID <= 0 || groupID <= 0 {
		return TradeGroupTrack{}, invalidInput("invalid experiment or trade group id")
	}
	var q TradeGroupTrackQuery
	if len(opts) > 0 {
		q = opts[0]
	}
	rec, err := s.store.GetExperiment(expID)
	if err != nil {
		return TradeGroupTrack{}, err
	}
	if rec == nil {
		return TradeGroupTrack{}, ErrNotFound
	}
	tg, err := s.store.GetExperimentTradeGroup(expID, groupID)
	if err != nil {
		return TradeGroupTrack{}, err
	}
	if tg == nil {
		return TradeGroupTrack{}, ErrNotFound
	}

	loc := nyLocation()
	openT, hasOpen := parseFlexibleTimestamp(tg.OpenedAt)
	if !hasOpen {
		return TradeGroupTrack{}, invalidInput("trade group missing opened_at timestamp")
	}
	closeT, hasClose := parseFlexibleTimestamp(derefString(tg.ClosedAt))
	if !hasClose {
		if toD, pErr := time.ParseInLocation("2006-01-02", rec.ToDate, loc); pErr == nil {
			closeT = time.Date(toD.Year(), toD.Month(), toD.Day(), 16, 0, 0, 0, loc).UTC()
		} else {
			closeT = openT.Add(6 * time.Hour)
		}
	}

	shortStrikes := make([]float64, 0, len(tg.Legs))
	for _, leg := range tg.Legs {
		if strings.EqualFold(leg.Action, "sell") {
			shortStrikes = append(shortStrikes, leg.Strike)
		}
	}

	var breakevens []float64
	if tg.OpenOrderID != nil {
		if eo, oErr := s.store.GetExperimentOrder(expID, *tg.OpenOrderID); oErr == nil && eo != nil && eo.SignalID != nil {
			if sig, sErr := s.store.GetExperimentSignal(expID, *eo.SignalID); sErr == nil && sig != nil {
				breakevens = sig.Breakevens
			}
		}
	}
	if breakevens == nil {
		breakevens = []float64{}
	}

	var tpTarget, slTarget *float64
	if tg.StrategyID != nil && tg.EntryCredit != 0 && tg.OpenQuantity > 0 {
		for _, st := range rec.StrategiesSnapshot {
			if st.ID == *tg.StrategyID && len(st.Spec.Exits) > 0 {
				base := math.Abs(tg.EntryCredit) * float64(tg.OpenQuantity) * 100.0
				for _, exRule := range st.Spec.Exits {
					switch exRule.Trigger.Type {
					case "profit_pct":
						if tpTarget == nil && exRule.Trigger.Value > 0 {
							v := math.Round(base*exRule.Trigger.Value*100) / 100
							tpTarget = &v
						}
					case "loss_pct":
						if slTarget == nil && exRule.Trigger.Value > 0 {
							v := -math.Round(base*exRule.Trigger.Value*100) / 100
							slTarget = &v
						}
					}
				}
				break
			}
		}
	}

	cache, err := s.openCacheStore()
	if err != nil {
		return TradeGroupTrack{}, err
	}

	legSymSet := make(map[string]bool, len(tg.Legs))
	for _, leg := range tg.Legs {
		legSymSet[leg.ContractSymbol] = true
	}

	openDateNY := openT.In(loc).Format("2006-01-02")
	closeDateNY := closeT.In(loc).Format("2006-01-02")
	openNs := openT.UnixNano()
	closeNs := closeT.UnixNano()

	startDay, _ := time.ParseInLocation("2006-01-02", openDateNY, loc)
	endDay, _ := time.ParseInLocation("2006-01-02", closeDateNY, loc)

	var points []TradeTrackPoint
	entrySpot := 0.0
	lastSpot := 0.0
	latestLegMid := make(map[string]float64, len(tg.Legs))
	latestLegQuote := make(map[string]marketdata.OptionQuote, len(tg.Legs))

	// Collect filled orders for this trade group so we can snapshot their exact fill-time quote book.
	type fillTarget struct {
		order  store.TradeOrderRecord
		fillTs time.Time
		done   bool
	}
	var fillTargets []fillTarget
	groupOrders := make([]store.TradeOrderRecord, 0, 4)
	seenOrderIDs := make(map[int64]bool, 4)
	if tg.OpenOrderID != nil {
		if eo, oErr := s.store.GetExperimentOrder(expID, *tg.OpenOrderID); oErr == nil && eo != nil {
			groupOrders = append(groupOrders, *eo)
			seenOrderIDs[eo.ID] = true
		}
	}
	if linkedOrders, _, oErr := s.store.QueryExperimentOrders(expID, store.TradeOrderFilter{TradeGroupID: &tg.ID, Limit: 200}); oErr == nil {
		for _, ord := range linkedOrders {
			if !seenOrderIDs[ord.ID] {
				groupOrders = append(groupOrders, ord)
				seenOrderIDs[ord.ID] = true
			}
		}
	}
	if len(groupOrders) > 0 {
		ledgerFillByBrokerID := make(map[string]time.Time)
		if ledgerEvents, _, lErr := s.store.QueryExperimentLedger(expID, store.LedgerEventFilter{EventType: "fill"}); lErr == nil {
			for _, ev := range ledgerEvents {
				evT, ok := parseFlexibleTimestamp(ev.Timestamp)
				if !ok {
					continue
				}
				// Ledger note format: "Order <broker_order_id> filled @ ..."
				if fields := strings.Fields(ev.Note); len(fields) >= 2 && strings.EqualFold(fields[0], "Order") {
					ledgerFillByBrokerID[fields[1]] = evT
				}
			}
		}
		for _, ord := range groupOrders {
			if !strings.EqualFold(ord.Status, "filled") {
				continue
			}
			isOpen := tg.OpenOrderID != nil && ord.ID == *tg.OpenOrderID
			isClose := strings.EqualFold(ord.OrderIntent, "close") && ord.TradeGroupID != nil && *ord.TradeGroupID == tg.ID
			if !isOpen && !isClose {
				continue
			}
			var fillT time.Time
			if ord.BrokerOrderID != "" {
				if lt, ok := ledgerFillByBrokerID[ord.BrokerOrderID]; ok {
					fillT = lt
				}
			}
			if fillT.IsZero() {
				if isOpen {
					fillT = openT
				} else if hasClose {
					fillT = closeT
				} else if ut, ok := parseFlexibleTimestamp(ord.CreatedAt); ok {
					fillT = ut
				}
			}
			if !fillT.IsZero() {
				fillTargets = append(fillTargets, fillTarget{order: ord, fillTs: fillT})
			}
		}
		sort.Slice(fillTargets, func(i, j int) bool {
			if fillTargets[i].fillTs.Equal(fillTargets[j].fillTs) {
				return fillTargets[i].order.ID < fillTargets[j].order.ID
			}
			return fillTargets[i].fillTs.Before(fillTargets[j].fillTs)
		})
	}

	fillQuotes := make([]OrderFillQuoteSnapshot, 0, len(fillTargets))
	captureFillTargetsUpTo := func(tsNs int64, spot float64) {
		for i := range fillTargets {
			if fillTargets[i].done || fillTargets[i].fillTs.UnixNano() > tsNs {
				continue
			}
			fillTargets[i].done = true
			fillQuotes = append(fillQuotes, buildOrderFillQuoteSnapshot(
				fillTargets[i].order,
				tg.Legs,
				fillTargets[i].fillTs.In(loc),
				spot,
				latestLegQuote,
			))
		}
	}

	var officialCloseByDate map[string]float64
	if series, scale, ok := domain.SettlementCloseMapping(tg.Symbol); ok {
		if rows, rErr := cache.ReadIndexDailyCloses(series); rErr == nil && len(rows) > 0 {
			officialCloseByDate = make(map[string]float64, len(rows))
			for _, r := range rows {
				if r.Date != "" && r.Close > 0 {
					officialCloseByDate[r.Date] = marketdata.ScaleIndexClose(r.Close, scale)
				}
			}
		}
	}

	for day := startDay; !day.After(endDay); day = day.AddDate(0, 0, 1) {
		dateStr := day.Format("2006-01-02")
		bars, err := cache.ReadUnderlyingBars(tg.Symbol, dateStr)
		if err != nil {
			return TradeGroupTrack{}, err
		}
		if len(bars) == 0 {
			continue
		}
		sort.Slice(bars, func(i, j int) bool { return bars[i].TsNs < bars[j].TsNs })
		if officialClose := officialCloseByDate[dateStr]; officialClose > 0 {
			bars = marketdata.CalibrateIndexClosingBar(dateStr, bars, officialClose)
		}

		rawQuotes, err := cache.ReadOptionExpirationQuotes(tg.Symbol, dateStr, tg.Expiration)
		if err != nil {
			return TradeGroupTrack{}, err
		}
		// Keep only quotes belonging to this trade group's legs.
		legQuotes := make([]marketdata.OptionQuote, 0, len(bars)*len(tg.Legs))
		for _, q := range rawQuotes {
			if legSymSet[q.RawSymbol] {
				legQuotes = append(legQuotes, q)
			}
		}
		sort.Slice(legQuotes, func(i, j int) bool { return legQuotes[i].TsRecvNs < legQuotes[j].TsRecvNs })

		qIdx := 0
		for _, b := range bars {
			// Advance option quotes up to this minute bar regardless of openNs so latestLegMid is primed.
			for qIdx < len(legQuotes) && legQuotes[qIdx].TsRecvNs <= b.TsNs {
				q := legQuotes[qIdx]
				qIdx++
				latestLegQuote[q.RawSymbol] = q
				mid := optionQuoteMid(q)
				if mid > 0 {
					latestLegMid[q.RawSymbol] = mid
				}
			}
			if b.Close > 0 {
				lastSpot = b.Close
			}
			captureFillTargetsUpTo(b.TsNs, lastSpot)
			if b.TsNs < openNs || b.TsNs > closeNs {
				continue
			}
			if entrySpot == 0 && lastSpot > 0 {
				entrySpot = lastSpot
			}

			markCost, ok := computeLegsCloseMid(tg.Legs, latestLegMid)
			if !ok {
				continue
			}
			unrealPL := (tg.EntryCredit - markCost) * float64(tg.OpenQuantity) * 100.0
			plPct := 0.0
			if math.Abs(tg.EntryCredit) > 1e-9 {
				plPct = (tg.EntryCredit - markCost) / math.Abs(tg.EntryCredit)
			}
			points = append(points, TradeTrackPoint{
				Timestamp:       time.Unix(0, b.TsNs).In(loc).Format(time.RFC3339),
				UnderlyingPrice: math.Round(lastSpot*100) / 100,
				MarkCloseCost:   math.Round(markCost*1000) / 1000,
				UnrealizedPL:    math.Round(unrealPL*100) / 100,
				PLPct:           math.Round(plPct*10000) / 10000,
			})
		}
	}
	// Capture any remaining fill target whose timestamp fell after the last bar on endDay.
	captureFillTargetsUpTo(math.MaxInt64, lastSpot)

	totalPoints := len(points)
	if q.IncludePoints != nil && !*q.IncludePoints {
		points = []TradeTrackPoint{}
	} else {
		maxPoints := q.MaxPoints
		if maxPoints <= 0 {
			maxPoints = 450
		}
		if len(points) > maxPoints {
			points = downsampleTrackPoints(points, maxPoints)
		}
	}
	if points == nil {
		points = []TradeTrackPoint{}
	}

	return TradeGroupTrack{
		ExperimentID: expID,
		TradeGroupID: groupID,
		Symbol:       tg.Symbol,
		Structure:    tg.Structure,
		Expiration:   tg.Expiration,
		OpenedAt:     tg.OpenedAt,
		ClosedAt:     derefString(tg.ClosedAt),
		CloseReason:  tg.CloseReason,
		EntryCredit:  tg.EntryCredit,
		RealizedPL:   tg.RealizedPL,
		EntrySpot:    entrySpot,
		ShortStrikes: shortStrikes,
		Breakevens:   breakevens,
		TPTargetPL:   tpTarget,
		SLTargetPL:   slTarget,
		TotalPoints:  totalPoints,
		Points:       points,
		FillQuotes:   fillQuotes,
	}, nil
}

// downsampleTrackPoints reduces a minute-level track to at most maxPoints while preserving
// the first point, last point, minimum unrealized PnL point, and maximum unrealized PnL point.
func downsampleTrackPoints(pts []TradeTrackPoint, maxPoints int) []TradeTrackPoint {
	n := len(pts)
	if maxPoints <= 0 || n <= maxPoints {
		return pts
	}
	if maxPoints == 1 {
		return []TradeTrackPoint{pts[n-1]}
	}
	keep := make(map[int]bool, maxPoints)
	keep[0] = true
	keep[n-1] = true
	minIdx, maxIdx := 0, 0
	for i := 1; i < n; i++ {
		if pts[i].UnrealizedPL < pts[minIdx].UnrealizedPL {
			minIdx = i
		}
		if pts[i].UnrealizedPL > pts[maxIdx].UnrealizedPL {
			maxIdx = i
		}
	}
	if len(keep) < maxPoints {
		keep[minIdx] = true
	}
	if len(keep) < maxPoints {
		keep[maxIdx] = true
	}

	if remaining := maxPoints - len(keep); remaining > 0 {
		step := float64(n-1) / float64(remaining+1)
		for i := 1; i <= remaining; i++ {
			idx := int(math.Round(float64(i) * step))
			if idx < 0 {
				idx = 0
			} else if idx >= n {
				idx = n - 1
			}
			keep[idx] = true
		}
	}

	indices := make([]int, 0, len(keep))
	for idx := range keep {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	out := make([]TradeTrackPoint, 0, len(indices))
	for _, idx := range indices {
		out = append(out, pts[idx])
	}
	return out
}

func buildOrderFillQuoteSnapshot(
	ord store.TradeOrderRecord,
	fallbackLegs []store.SignalLegRecord,
	filledAt time.Time,
	spot float64,
	latest map[string]marketdata.OptionQuote,
) OrderFillQuoteSnapshot {
	legs := ord.Legs
	if len(legs) == 0 {
		legs = fallbackLegs
	}
	isClose := strings.EqualFold(ord.OrderIntent, "close")
	orderQty := ord.Quantity
	if orderQty < 1 {
		orderQty = 1
	}
	outLegs := make([]OrderFillLegQuote, 0, len(legs))
	netMid := 0.0
	netNatural := 0.0
	for _, leg := range legs {
		q := latest[leg.ContractSymbol]
		mid := 0.0
		if q.Bid > 0 && q.Ask > 0 {
			mid = 0.5 * (q.Bid + q.Ask)
		} else if q.Ask > 0 {
			mid = 0.5 * q.Ask
		}
		qty := leg.Quantity
		if qty <= 0 {
			qty = 1
		}
		unitQty := qty / orderQty
		if unitQty < 1 {
			unitQty = 1
		}
		act := strings.ToLower(strings.TrimSpace(leg.Action))
		isBuy := strings.HasPrefix(act, "buy")
		if isClose {
			// Close orders are debit-oriented: buy legs cost money (+), sell legs receive money (-).
			if isBuy {
				netMid += mid * float64(unitQty)
				netNatural += q.Ask * float64(unitQty)
			} else {
				netMid -= mid * float64(unitQty)
				netNatural -= q.Bid * float64(unitQty)
			}
		} else {
			// Open orders are credit-oriented: sell legs receive money (+), buy legs cost money (-).
			if isBuy {
				netMid -= mid * float64(unitQty)
				netNatural -= q.Ask * float64(unitQty)
			} else {
				netMid += mid * float64(unitQty)
				netNatural += q.Bid * float64(unitQty)
			}
		}
		outLegs = append(outLegs, OrderFillLegQuote{
			Action:         leg.Action,
			ContractSymbol: leg.ContractSymbol,
			OptionType:     leg.OptionType,
			Strike:         leg.Strike,
			Quantity:       qty,
			Bid:            math.Round(q.Bid*10000) / 10000,
			Ask:            math.Round(q.Ask*10000) / 10000,
			Mid:            math.Round(mid*10000) / 10000,
		})
	}
	return OrderFillQuoteSnapshot{
		OrderID:         ord.ID,
		OrderIntent:     ord.OrderIntent,
		FilledAt:        filledAt.Format(time.RFC3339),
		UnderlyingPrice: math.Round(spot*100) / 100,
		NetMid:          math.Round(netMid*10000) / 10000,
		NetNatural:      math.Round(netNatural*10000) / 10000,
		Legs:            outLegs,
	}
}

func optionQuoteMid(q marketdata.OptionQuote) float64 {
	if q.Bid > 0 && q.Ask > 0 {
		return 0.5 * (q.Bid + q.Ask)
	}
	if q.Last > 0 {
		return q.Last
	}
	if q.Ask > 0 {
		return q.Ask
	}
	if q.Bid > 0 {
		return q.Bid
	}
	return 0
}

func computeLegsCloseMid(legs []store.SignalLegRecord, legMids map[string]float64) (float64, bool) {
	if len(legs) == 0 {
		return 0, false
	}
	total := 0.0
	for _, leg := range legs {
		mid, ok := legMids[leg.ContractSymbol]
		if !ok {
			return 0, false
		}
		qty := leg.Quantity
		if qty <= 0 {
			qty = 1
		}
		if strings.EqualFold(leg.Action, "sell") {
			total += mid * float64(qty)
		} else {
			total -= mid * float64(qty)
		}
	}
	return total, true
}

// FormatTrackError formats an informative hint when cached market data is unavailable for a track.
func (t TradeGroupTrack) HasData() bool {
	return len(t.Points) > 0
}
