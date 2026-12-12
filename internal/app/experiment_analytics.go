package app

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/marketdata"
	"lazyoption/internal/store"
)

// ExperimentExitStat summarizes trade count and realized PnL by close reason.
type ExperimentExitStat struct {
	Reason  string  `json:"reason"`
	Count   int     `json:"count"`
	Wins    int     `json:"wins"`
	TotalPL float64 `json:"total_pl"`
}

// ExperimentTradeSummary aggregates trade-level statistics for an experiment.
type ExperimentTradeSummary struct {
	TotalScans     int                  `json:"total_scans"`
	TotalSignals   int                  `json:"total_signals"`
	TotalOrders    int                  `json:"total_orders"`
	FilledEntries  int                  `json:"filled_entries"`
	MissedEntries  int                  `json:"missed_entries"`
	ClosedTrades   int                  `json:"closed_trades"`
	OpenTrades     int                  `json:"open_trades"`
	Wins           int                  `json:"wins"`
	Losses         int                  `json:"losses"`
	WinRate        float64              `json:"win_rate"`
	ProfitFactor   float64              `json:"profit_factor"`
	AvgWin         float64              `json:"avg_win"`
	AvgLoss        float64              `json:"avg_loss"`
	AvgHoldMinutes float64              `json:"avg_hold_minutes"`
	ExitBreakdown  []ExperimentExitStat `json:"exit_breakdown"`
}

// ExperimentTradeItem links a trade group to its originating signal, entry/close orders, and ledger events.
type ExperimentTradeItem struct {
	TradeGroup   store.TradeGroupRecord    `json:"trade_group"`
	Signal       *store.SignalRecord       `json:"signal,omitempty"`
	EntryOrder   *store.TradeOrderRecord   `json:"entry_order,omitempty"`
	CloseOrders  []store.TradeOrderRecord  `json:"close_orders"`
	LedgerEvents []store.LedgerEventRecord `json:"ledger_events"`
	HoldMinutes  float64                   `json:"hold_minutes"`
	PLPct        float64                   `json:"pl_pct"`
}

// ExperimentLifecycleEntry represents one scan run and the full causal chain of signals, orders, and trades it produced.
type ExperimentLifecycleEntry struct {
	ScanRun           store.ScanRunRecord      `json:"scan_run"`
	StrategyName      string                   `json:"strategy_name"`
	Signals           []store.SignalRecord     `json:"signals"`
	SelectedSignalIDs []int64                  `json:"selected_signal_ids"`
	EntryOrders       []store.TradeOrderRecord `json:"entry_orders"`
	TradeGroups       []ExperimentTradeItem    `json:"trade_groups"`
}

// ExperimentTimeline is the unified causal view of an experiment.
type ExperimentTimeline struct {
	ExperimentID int64                      `json:"experiment_id"`
	Summary      ExperimentTradeSummary     `json:"summary"`
	Trades       []ExperimentTradeItem      `json:"trades"`
	Entries      []ExperimentLifecycleEntry `json:"entries"`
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
	Points       []TradeTrackPoint        `json:"points"`
	FillQuotes   []OrderFillQuoteSnapshot `json:"fill_quotes"`
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func parseFlexibleTimestamp(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
	} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func isSettledTradeGroupStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "closed", "expired", "assigned":
		return true
	default:
		return false
	}
}

func normalizeExitReason(tg store.TradeGroupRecord) string {
	if !isSettledTradeGroupStatus(tg.Status) {
		return "open"
	}
	r := strings.ToLower(strings.TrimSpace(tg.CloseReason))
	if r == "" {
		return strings.ToLower(strings.TrimSpace(tg.Status))
	}
	return r
}

func ledgerContractMatchesLegs(contractSymbol string, legSyms map[string]bool) bool {
	sym := strings.TrimSpace(contractSymbol)
	if sym == "" || len(legSyms) == 0 {
		return true
	}
	if legSyms[sym] {
		return true
	}
	parts := strings.Split(sym, "/")
	if len(parts) <= 1 {
		return false
	}
	matched := 0
	for _, p := range parts {
		part := strings.TrimSpace(p)
		if part == "" {
			continue
		}
		if !legSyms[part] {
			return false
		}
		matched++
	}
	return matched > 0
}

// GetExperimentTimeline builds the end-to-end causal chain (ScanRun -> Signals -> Orders -> TradeGroups -> Ledger)
// along with trade-level performance statistics for an experiment.
func (s *Service) GetExperimentTimeline(id int64) (ExperimentTimeline, error) {
	if id <= 0 {
		return ExperimentTimeline{}, invalidInput("invalid experiment id")
	}
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		return ExperimentTimeline{}, err
	}
	if rec == nil {
		return ExperimentTimeline{}, ErrNotFound
	}
	sq, err := s.sqliteStore()
	if err != nil {
		return ExperimentTimeline{}, err
	}

	scoped := sq.ForExperiment(id, nil, rec.StrategiesSnapshot)
	runs, err := scoped.ListScanRuns(2000)
	if err != nil {
		return ExperimentTimeline{}, err
	}
	signals, err := scoped.ListSignals(store.SignalFilter{})
	if err != nil {
		return ExperimentTimeline{}, err
	}
	orders, err := scoped.ListTradeOrders(store.TradeOrderFilter{Limit: 5000})
	if err != nil {
		return ExperimentTimeline{}, err
	}
	groups, err := scoped.ListTradeGroups(store.TradeGroupFilter{Limit: 2000})
	if err != nil {
		return ExperimentTimeline{}, err
	}
	ledger, err := s.store.ListExperimentLedger(id)
	if err != nil {
		return ExperimentTimeline{}, err
	}

	stratNameByID := make(map[int64]string, len(rec.StrategiesSnapshot))
	for _, st := range rec.StrategiesSnapshot {
		stratNameByID[st.ID] = st.Name
	}

	sigByID := make(map[int64]store.SignalRecord, len(signals))
	sigsByRun := make(map[int64][]store.SignalRecord)
	for _, sig := range signals {
		sigByID[sig.ID] = sig
		sigsByRun[sig.RunID] = append(sigsByRun[sig.RunID], sig)
	}
	for runID := range sigsByRun {
		sort.Slice(sigsByRun[runID], func(i, j int) bool {
			return sigsByRun[runID][i].ID < sigsByRun[runID][j].ID
		})
	}

	orderByID := make(map[int64]store.TradeOrderRecord, len(orders))
	entryOrdersByRun := make(map[int64][]store.TradeOrderRecord)
	closeOrdersByGroup := make(map[int64][]store.TradeOrderRecord)
	filledEntries := 0
	missedEntries := 0

	for _, o := range orders {
		orderByID[o.ID] = o
		isClose := strings.EqualFold(o.OrderIntent, "close")
		if isClose && o.TradeGroupID != nil {
			closeOrdersByGroup[*o.TradeGroupID] = append(closeOrdersByGroup[*o.TradeGroupID], o)
			continue
		}
		if o.RunID != nil {
			entryOrdersByRun[*o.RunID] = append(entryOrdersByRun[*o.RunID], o)
		}
		switch strings.ToLower(strings.TrimSpace(o.Status)) {
		case "filled":
			filledEntries++
		case "canceled", "expired", "rejected":
			missedEntries++
		}
	}
	for runID := range entryOrdersByRun {
		sort.Slice(entryOrdersByRun[runID], func(i, j int) bool {
			return entryOrdersByRun[runID][i].ID < entryOrdersByRun[runID][j].ID
		})
	}
	for gID := range closeOrdersByGroup {
		sort.Slice(closeOrdersByGroup[gID], func(i, j int) bool {
			return closeOrdersByGroup[gID][i].ID < closeOrdersByGroup[gID][j].ID
		})
	}

	// Build TradeItems sorted chronologically by ID.
	sort.Slice(groups, func(i, j int) bool { return groups[i].ID < groups[j].ID })

	trades := make([]ExperimentTradeItem, 0, len(groups))
	tradeByOpenOrder := make(map[int64]ExperimentTradeItem, len(groups))

	var (
		closedTrades int
		openTrades   int
		wins         int
		losses       int
		grossWin     float64
		grossLoss    float64
		holdMinSum   float64
		holdCount    int
	)
	exitStatsMap := make(map[string]*ExperimentExitStat)

	for _, tg := range groups {
		item := ExperimentTradeItem{
			TradeGroup:   tg,
			CloseOrders:  closeOrdersByGroup[tg.ID],
			LedgerEvents: []store.LedgerEventRecord{},
		}
		if item.CloseOrders == nil {
			item.CloseOrders = []store.TradeOrderRecord{}
		}
		if tg.OpenOrderID != nil {
			if eo, ok := orderByID[*tg.OpenOrderID]; ok {
				eoCopy := eo
				item.EntryOrder = &eoCopy
				if eo.SignalID != nil {
					if sig, ok := sigByID[*eo.SignalID]; ok {
						sigCopy := sig
						item.Signal = &sigCopy
					}
				}
			}
		}

		// Attach ledger events matching this trade group's contract symbols and time window.
		legSyms := make(map[string]bool, len(tg.Legs))
		for _, leg := range tg.Legs {
			if s := strings.TrimSpace(leg.ContractSymbol); s != "" {
				legSyms[s] = true
			}
		}
		openT, hasOpen := parseFlexibleTimestamp(tg.OpenedAt)
		closeT, hasClose := parseFlexibleTimestamp(derefString(tg.ClosedAt))
		if hasOpen && hasClose && !closeT.Before(openT) {
			item.HoldMinutes = math.Round(closeT.Sub(openT).Minutes()*10) / 10
			holdMinSum += item.HoldMinutes
			holdCount++
		}
		for _, ev := range ledger {
			if ev.Symbol != "" && !strings.EqualFold(ev.Symbol, tg.Symbol) {
				continue
			}
			if !ledgerContractMatchesLegs(ev.ContractSymbol, legSyms) {
				continue
			}
			evT, ok := parseFlexibleTimestamp(ev.Timestamp)
			if !ok {
				continue
			}
			if hasOpen && evT.Before(openT.Add(-time.Minute)) {
				continue
			}
			if hasClose && evT.After(closeT.Add(time.Minute)) {
				continue
			}
			item.LedgerEvents = append(item.LedgerEvents, ev)
		}

		denom := tg.EntryCredit * float64(tg.OpenQuantity) * 100.0
		if denom > 0 {
			item.PLPct = tg.RealizedPL / denom
		}

		reason := normalizeExitReason(tg)
		stat := exitStatsMap[reason]
		if stat == nil {
			stat = &ExperimentExitStat{Reason: reason}
			exitStatsMap[reason] = stat
		}
		stat.Count++
		stat.TotalPL += tg.RealizedPL

		if isSettledTradeGroupStatus(tg.Status) {
			closedTrades++
			if tg.RealizedPL > 0 {
				wins++
				grossWin += tg.RealizedPL
				stat.Wins++
			} else if tg.RealizedPL < 0 {
				losses++
				grossLoss += -tg.RealizedPL
			}
		} else {
			openTrades++
		}

		trades = append(trades, item)
		if tg.OpenOrderID != nil {
			tradeByOpenOrder[*tg.OpenOrderID] = item
		}
	}

	exitBreakdown := make([]ExperimentExitStat, 0, len(exitStatsMap))
	for _, st := range exitStatsMap {
		st.TotalPL = math.Round(st.TotalPL*100) / 100
		exitBreakdown = append(exitBreakdown, *st)
	}
	sort.Slice(exitBreakdown, func(i, j int) bool {
		if exitBreakdown[i].Count != exitBreakdown[j].Count {
			return exitBreakdown[i].Count > exitBreakdown[j].Count
		}
		return exitBreakdown[i].Reason < exitBreakdown[j].Reason
	})

	summary := ExperimentTradeSummary{
		TotalScans:    len(runs),
		TotalSignals:  len(signals),
		TotalOrders:   len(orders),
		FilledEntries: filledEntries,
		MissedEntries: missedEntries,
		ClosedTrades:  closedTrades,
		OpenTrades:    openTrades,
		Wins:          wins,
		Losses:        losses,
		ExitBreakdown: exitBreakdown,
	}
	if closedTrades > 0 {
		summary.WinRate = float64(wins) / float64(closedTrades)
	}
	if wins > 0 {
		summary.AvgWin = math.Round((grossWin/float64(wins))*100) / 100
	}
	if losses > 0 {
		summary.AvgLoss = -math.Round((grossLoss/float64(losses))*100) / 100
	}
	if grossLoss > 0 {
		summary.ProfitFactor = math.Round((grossWin/grossLoss)*100) / 100
	}
	if holdCount > 0 {
		summary.AvgHoldMinutes = math.Round((holdMinSum/float64(holdCount))*10) / 10
	}

	// Build ScanRun-grouped lifecycle entries in chronological order.
	sort.Slice(runs, func(i, j int) bool { return runs[i].ID < runs[j].ID })
	entries := make([]ExperimentLifecycleEntry, 0, len(runs))
	for _, run := range runs {
		runSigs := sigsByRun[run.ID]
		if runSigs == nil {
			runSigs = []store.SignalRecord{}
		}
		runOrders := entryOrdersByRun[run.ID]
		if runOrders == nil {
			runOrders = []store.TradeOrderRecord{}
		}
		selectedIDs := make([]int64, 0, len(runOrders))
		selectedSeen := make(map[int64]bool)
		runTrades := make([]ExperimentTradeItem, 0, len(runOrders))
		for _, o := range runOrders {
			if o.SignalID != nil && !selectedSeen[*o.SignalID] {
				selectedSeen[*o.SignalID] = true
				selectedIDs = append(selectedIDs, *o.SignalID)
			}
			if item, ok := tradeByOpenOrder[o.ID]; ok {
				runTrades = append(runTrades, item)
			}
		}

		stratName := ""
		if run.StrategyID != nil {
			stratName = stratNameByID[*run.StrategyID]
		}
		if stratName == "" && len(runOrders) > 0 {
			stratName = runOrders[0].StrategyName
		}

		entries = append(entries, ExperimentLifecycleEntry{
			ScanRun:           run,
			StrategyName:      stratName,
			Signals:           runSigs,
			SelectedSignalIDs: selectedIDs,
			EntryOrders:       runOrders,
			TradeGroups:       runTrades,
		})
	}

	return ExperimentTimeline{
		ExperimentID: id,
		Summary:      summary,
		Trades:       trades,
		Entries:      entries,
	}, nil
}

// GetExperimentTradeGroupTrack reconstructs minute-by-minute mark-to-market PnL and underlying price
// over the lifetime of a trade group using the locally cached Parquet market data.
func (s *Service) GetExperimentTradeGroupTrack(expID, groupID int64) (TradeGroupTrack, error) {
	if expID <= 0 || groupID <= 0 {
		return TradeGroupTrack{}, invalidInput("invalid experiment or trade group id")
	}
	rec, err := s.store.GetExperiment(expID)
	if err != nil {
		return TradeGroupTrack{}, err
	}
	if rec == nil {
		return TradeGroupTrack{}, ErrNotFound
	}
	sq, err := s.sqliteStore()
	if err != nil {
		return TradeGroupTrack{}, err
	}
	scoped := sq.ForExperiment(expID, nil, rec.StrategiesSnapshot)
	groups, err := scoped.ListTradeGroups(store.TradeGroupFilter{Limit: 2000})
	if err != nil {
		return TradeGroupTrack{}, err
	}
	var tg *store.TradeGroupRecord
	for i := range groups {
		if groups[i].ID == groupID {
			tg = &groups[i]
			break
		}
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
		if eo, oErr := scoped.GetTradeOrder(*tg.OpenOrderID); oErr == nil && eo != nil && eo.SignalID != nil {
			if sig, sErr := scoped.GetSignalByID(*eo.SignalID); sErr == nil && sig != nil {
				breakevens = sig.Breakevens
			}
		}
	}
	if breakevens == nil {
		breakevens = []float64{}
	}

	var tpTarget, slTarget *float64
	if tg.StrategyID != nil && tg.EntryCredit > 0 && tg.OpenQuantity > 0 {
		for _, st := range rec.StrategiesSnapshot {
			if st.ID == *tg.StrategyID && st.ExitEnabled {
				base := tg.EntryCredit * float64(tg.OpenQuantity) * 100.0
				if st.TakeProfitPct > 0 {
					v := math.Round(base*st.TakeProfitPct*100) / 100
					tpTarget = &v
				}
				if st.StopLossPct > 0 {
					v := -math.Round(base*st.StopLossPct*100) / 100
					slTarget = &v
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
	if allOrders, oErr := scoped.ListTradeOrders(store.TradeOrderFilter{Limit: 5000}); oErr == nil {
		ledgerFillByBrokerID := make(map[string]time.Time)
		if ledgerEvents, lErr := s.store.ListExperimentLedger(expID); lErr == nil {
			for _, ev := range ledgerEvents {
				if !strings.EqualFold(ev.EventType, "fill") {
					continue
				}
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
		for _, ord := range allOrders {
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
		sort.Slice(legQuotes, func(i, j int) bool { return legQuotes[i].TsNs < legQuotes[j].TsNs })

		qIdx := 0
		for _, b := range bars {
			// Advance option quotes up to this minute bar regardless of openNs so latestLegMid is primed.
			for qIdx < len(legQuotes) && legQuotes[qIdx].TsNs <= b.TsNs {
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
			if tg.EntryCredit > 0 {
				plPct = (tg.EntryCredit - markCost) / tg.EntryCredit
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

	// Downsample long multi-day tracks to <= 450 points while always preserving first and last points.
	const maxPoints = 450
	if len(points) > maxPoints {
		step := float64(len(points)-1) / float64(maxPoints-1)
		sampled := make([]TradeTrackPoint, 0, maxPoints)
		for i := 0; i < maxPoints-1; i++ {
			idx := int(math.Round(float64(i) * step))
			sampled = append(sampled, points[idx])
		}
		sampled = append(sampled, points[len(points)-1])
		points = sampled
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
		Points:       points,
		FillQuotes:   fillQuotes,
	}, nil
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
	return math.Max(0, total), true
}

// FormatTrackError formats an informative hint when cached market data is unavailable for a track.
func (t TradeGroupTrack) HasData() bool {
	return len(t.Points) > 0
}

var _ = fmt.Sprintf
