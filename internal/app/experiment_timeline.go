package app

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/store"
)

// ExperimentExitStat summarizes trade count and realized PnL by close reason.
type ExperimentExitStat struct {
	Reason  string  `json:"reason"`
	Count   int     `json:"count"`
	Wins    int     `json:"wins"`
	TotalPL float64 `json:"total_pl"`
}

// ExperimentMonthlyStat summarizes trade count, wins, and realized PnL for a calendar month (YYYY-MM).
type ExperimentMonthlyStat struct {
	Month      string  `json:"month"`
	Trades     int     `json:"trades"`
	Wins       int     `json:"wins"`
	RealizedPL float64 `json:"realized_pl"`
}

// ExperimentTradeSummary aggregates trade-level statistics for an experiment.
type ExperimentTradeSummary struct {
	TotalScans           int                     `json:"total_scans"`
	TotalSignals         int                     `json:"total_signals"`
	TotalOrders          int                     `json:"total_orders"`
	FilledEntries        int                     `json:"filled_entries"`
	MissedEntries        int                     `json:"missed_entries"`
	ClosedTrades         int                     `json:"closed_trades"`
	OpenTrades           int                     `json:"open_trades"`
	Wins                 int                     `json:"wins"`
	Losses               int                     `json:"losses"`
	WinRate              float64                 `json:"win_rate"`
	ProfitFactor         *float64                `json:"profit_factor"`
	ProfitFactorInfinite bool                    `json:"profit_factor_infinite,omitempty"`
	AvgWin               float64                 `json:"avg_win"`
	AvgLoss              float64                 `json:"avg_loss"`
	AvgHoldMinutes       float64                 `json:"avg_hold_minutes"`
	RealizedPL           float64                 `json:"realized_pl"`
	TotalReturnPct       float64                 `json:"total_return_pct"`
	MaxDrawdownPct       float64                 `json:"max_drawdown_pct"`
	SizingMode           string                  `json:"sizing_mode,omitempty"`
	PeakCollateral       float64                 `json:"peak_collateral"`
	MaxDrawdownUSD       float64                 `json:"max_drawdown_usd"`
	RequiredCapital      float64                 `json:"required_capital"`
	RoMCPct              float64                 `json:"romc_pct"`
	AnnRoMCPct           float64                 `json:"ann_romc_pct"`
	RoRCPct              float64                 `json:"rorc_pct"`
	MaxDDMarginPct       float64                 `json:"max_dd_margin_pct"`
	RoMaD                float64                 `json:"romad"`
	AvgRoRPct            float64                 `json:"avg_ror_pct"`
	SharpeRatio          float64                 `json:"sharpe_ratio"`
	SortinoRatio         float64                 `json:"sortino_ratio"`
	CalmarRatio          float64                 `json:"calmar_ratio"`
	Expectancy           float64                 `json:"expectancy"`
	MaxConsecutiveLosses int                     `json:"max_consecutive_losses"`
	LongestDrawdownDays  int                     `json:"longest_drawdown_days"`
	WorstDayPL           float64                 `json:"worst_day_pl"`
	CVaR95               float64                 `json:"cvar_95"`
	PinRiskTrades        int                     `json:"pin_risk_trades"`
	NearPinTrades        int                     `json:"near_pin_trades"`
	FullITMTrades        int                     `json:"full_itm_trades"`
	PinRiskRuns          int                     `json:"pin_risk_runs"`
	Benchmark            *BenchmarkMetrics       `json:"benchmark,omitempty"`
	MarginBenchmark      *BenchmarkMetrics       `json:"margin_benchmark,omitempty"`
	ExitBreakdown        []ExperimentExitStat    `json:"exit_breakdown"`
	MonthlyBreakdown     []ExperimentMonthlyStat `json:"monthly_breakdown,omitempty"`
}

// ExperimentChartTrade is a compact per-trade summary used to render overview P&L charts
// without duplicating full multi-leg orders and ledger histories in the timeline payload.
type ExperimentChartTrade struct {
	TradeGroupID        int64   `json:"trade_group_id"`
	Symbol              string  `json:"symbol"`
	Expiration          string  `json:"expiration"`
	LegsSummary         string  `json:"legs_summary"`
	RealizedPL          float64 `json:"realized_pl"`
	PLPct               float64 `json:"pl_pct"`
	CloseReason         string  `json:"close_reason"`
	HoldMinutes         float64 `json:"hold_minutes"`
	Status              string  `json:"status"`
	AssignmentRiskLevel string  `json:"assignment_risk_level,omitempty"`
}

// ExperimentTimelineQuery configures backend filtering, sorting, and pagination for an experiment timeline.
type ExperimentTimelineQuery struct {
	Filter             string `json:"filter,omitempty"`    // all (default), filled, missed, winners, losers, assignment_risk, pin_risk, near_pin, full_itm, take_profit, stop_loss, trailing_stop, breakeven, underlying_breach, delta_exit, time_exit, dte_exit, expired, assigned
	FromDate           string `json:"from_date,omitempty"` // Inclusive YYYY-MM-DD (US Eastern)
	ToDate             string `json:"to_date,omitempty"`   // Inclusive YYYY-MM-DD (US Eastern)
	StrategyID         *int64 `json:"strategy_id,omitempty"`
	SortBy             string `json:"sort_by,omitempty"`  // time (default), realized_pl, pl_pct, hold_minutes
	SortDir            string `json:"sort_dir,omitempty"` // asc or desc
	TradeGroupID       int64  `json:"trade_group_id,omitempty"`
	Limit              int    `json:"limit,omitempty"`
	Offset             int    `json:"offset,omitempty"`
	IncludeSummary     *bool  `json:"include_summary,omitempty"`
	IncludeChartTrades bool   `json:"include_chart_trades,omitempty"`
}

// ExperimentTradeItem links a trade group to its originating signal, entry/close orders, and ledger events.
type ExperimentTradeItem struct {
	TradeGroup     store.TradeGroupRecord    `json:"trade_group"`
	Signal         *store.SignalRecord       `json:"signal,omitempty"`
	EntryOrder     *store.TradeOrderRecord   `json:"entry_order,omitempty"`
	CloseOrders    []store.TradeOrderRecord  `json:"close_orders"`
	LedgerEvents   []store.LedgerEventRecord `json:"ledger_events"`
	HoldMinutes    float64                   `json:"hold_minutes"`
	PLPct          float64                   `json:"pl_pct"`
	AssignmentRisk *AssignmentRiskInfo       `json:"assignment_risk,omitempty"`
}

// ExperimentLifecycleEntry represents one scan run (or unlinked trade group) and the causal chain of signals, orders, and trades it produced.
type ExperimentLifecycleEntry struct {
	EntryKey          string                   `json:"entry_key"`
	ScanRun           *store.ScanRunRecord     `json:"scan_run,omitempty"`
	StrategyName      string                   `json:"strategy_name"`
	Signals           []store.SignalRecord     `json:"signals"`
	SelectedSignalIDs []int64                  `json:"selected_signal_ids"`
	EntryOrders       []store.TradeOrderRecord `json:"entry_orders"`
	TradeGroups       []ExperimentTradeItem    `json:"trade_groups"`
}

// ExperimentTimeline is the unified causal view of an experiment with backend filtering, sorting, and pagination.
type ExperimentTimeline struct {
	ExperimentID int64                      `json:"experiment_id"`
	Summary      ExperimentTradeSummary     `json:"summary"`
	ChartTrades  []ExperimentChartTrade     `json:"chart_trades,omitempty"`
	Items        []ExperimentLifecycleEntry `json:"items"`
	Total        int                        `json:"total"`
	TotalAll     int                        `json:"total_all"`
	Limit        int                        `json:"limit"`
	Offset       int                        `json:"offset"`
	HasMore      bool                       `json:"has_more"`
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

func formatChartLegsSummary(legs []store.SignalLegRecord) string {
	if len(legs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(legs))
	for _, l := range legs {
		side := "B"
		if strings.Contains(strings.ToLower(l.Action), "sell") {
			side = "S"
		}
		cp := "C"
		if strings.EqualFold(l.OptionType, "put") {
			cp = "P"
		}
		strikeStr := fmt.Sprintf("%.0f", l.Strike)
		if l.Strike != math.Trunc(l.Strike) {
			strikeStr = fmt.Sprintf("%.2f", l.Strike)
		}
		parts = append(parts, fmt.Sprintf("%s %s%s", side, strikeStr, cp))
	}
	return strings.Join(parts, " / ")
}

func timelineEntryTimestamp(entry ExperimentLifecycleEntry) string {
	if entry.ScanRun != nil && strings.TrimSpace(entry.ScanRun.StartedAt) != "" {
		return entry.ScanRun.StartedAt
	}
	if len(entry.TradeGroups) > 0 {
		return entry.TradeGroups[0].TradeGroup.OpenedAt
	}
	return ""
}

func timelineEntryLessID(a, b ExperimentLifecycleEntry) bool {
	if a.ScanRun != nil && b.ScanRun != nil {
		return a.ScanRun.ID < b.ScanRun.ID
	}
	if a.ScanRun != nil {
		return true
	}
	if b.ScanRun != nil {
		return false
	}
	return a.EntryKey < b.EntryKey
}

func entryDateET(entry ExperimentLifecycleEntry, loc *time.Location) string {
	if t, ok := parseFlexibleTimestamp(timelineEntryTimestamp(entry)); ok {
		return t.In(loc).Format("2006-01-02")
	}
	if len(entry.TradeGroups) > 0 {
		if exp := strings.TrimSpace(entry.TradeGroups[0].TradeGroup.Expiration); len(exp) >= 10 {
			return exp[:10]
		}
	}
	return ""
}

func matchesTimelineFilter(entry ExperimentLifecycleEntry, q ExperimentTimelineQuery, loc *time.Location) bool {
	if q.TradeGroupID > 0 {
		for _, t := range entry.TradeGroups {
			if t.TradeGroup.ID == q.TradeGroupID {
				return true
			}
		}
		return false
	}

	if q.StrategyID != nil {
		matched := entry.ScanRun != nil && entry.ScanRun.StrategyID != nil && *entry.ScanRun.StrategyID == *q.StrategyID
		if !matched {
			for _, t := range entry.TradeGroups {
				if t.TradeGroup.StrategyID != nil && *t.TradeGroup.StrategyID == *q.StrategyID {
					matched = true
					break
				}
			}
		}
		if !matched {
			return false
		}
	}

	fromDate := strings.TrimSpace(q.FromDate)
	toDate := strings.TrimSpace(q.ToDate)
	if fromDate != "" || toDate != "" {
		d := entryDateET(entry, loc)
		if d == "" {
			return false
		}
		if fromDate != "" && d < fromDate {
			return false
		}
		if toDate != "" && d > toDate {
			return false
		}
	}

	hasFilledTrade := len(entry.TradeGroups) > 0
	hasMissedOrder := false
	if !hasFilledTrade {
		for _, o := range entry.EntryOrders {
			switch strings.ToLower(strings.TrimSpace(o.Status)) {
			case "canceled", "expired", "rejected":
				hasMissedOrder = true
			}
		}
	}
	totalPL := 0.0
	for _, t := range entry.TradeGroups {
		totalPL += t.TradeGroup.RealizedPL
	}

	filter := strings.ToLower(strings.TrimSpace(q.Filter))
	switch filter {
	case "", "all":
		return true
	case "filled":
		return hasFilledTrade
	case "missed":
		return hasMissedOrder
	case "winners":
		return hasFilledTrade && totalPL > 0
	case "losers":
		return hasFilledTrade && totalPL < 0
	case "assignment_risk":
		for _, t := range entry.TradeGroups {
			if t.AssignmentRisk != nil {
				return true
			}
		}
		return false
	case "pin_risk":
		for _, t := range entry.TradeGroups {
			if t.AssignmentRisk != nil && (t.AssignmentRisk.Level == "pin_risk" || t.AssignmentRisk.Level == "assigned") {
				return true
			}
		}
		return false
	case "near_pin", "full_itm":
		for _, t := range entry.TradeGroups {
			if t.AssignmentRisk != nil && t.AssignmentRisk.Level == filter {
				return true
			}
		}
		return false
	case "take_profit", "stop_loss", "trailing_stop", "breakeven", "underlying_breach", "delta_exit", "time_exit", "dte_exit", "expired", "assigned":
		for _, t := range entry.TradeGroups {
			if strings.EqualFold(normalizeExitReason(t.TradeGroup), filter) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func timelineEntryMetric(entry ExperimentLifecycleEntry, sortBy string) float64 {
	if len(entry.TradeGroups) == 0 {
		return 0
	}
	switch sortBy {
	case "realized_pl":
		sum := 0.0
		for _, t := range entry.TradeGroups {
			sum += t.TradeGroup.RealizedPL
		}
		return sum
	case "pl_pct":
		sum := 0.0
		for _, t := range entry.TradeGroups {
			sum += t.PLPct
		}
		return sum / float64(len(entry.TradeGroups))
	case "hold_minutes":
		maxHold := 0.0
		for _, t := range entry.TradeGroups {
			if t.HoldMinutes > maxHold {
				maxHold = t.HoldMinutes
			}
		}
		return maxHold
	default:
		if entry.ScanRun != nil {
			return float64(entry.ScanRun.ID)
		}
		return 0
	}
}

func canPushdownTimelineSQL(q ExperimentTimelineQuery, wantSummary bool) bool {
	if wantSummary || q.IncludeChartTrades {
		return false
	}
	if strings.TrimSpace(q.FromDate) != "" || strings.TrimSpace(q.ToDate) != "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(q.Filter)) {
	case "assignment_risk", "pin_risk", "near_pin", "full_itm":
		return false
	default:
		return true
	}
}

func (s *Service) hydrateTimelineSignals(experimentID int64, items []ExperimentLifecycleEntry) error {
	if len(items) == 0 {
		return nil
	}
	runIDs := make([]int64, 0, len(items))
	runIDSet := make(map[int64]struct{}, len(items))
	for _, entry := range items {
		if entry.ScanRun != nil && entry.ScanRun.ID > 0 {
			if _, ok := runIDSet[entry.ScanRun.ID]; !ok {
				runIDSet[entry.ScanRun.ID] = struct{}{}
				runIDs = append(runIDs, entry.ScanRun.ID)
			}
		}
	}
	sigsByRun := make(map[int64][]store.SignalRecord, len(runIDs))
	if len(runIDs) > 0 {
		pageSignals, _, err := s.store.QueryExperimentSignals(experimentID, store.SignalFilter{RunIDs: runIDs})
		if err != nil {
			return err
		}
		for _, sig := range pageSignals {
			sigsByRun[sig.RunID] = append(sigsByRun[sig.RunID], sig)
		}
		for runID := range sigsByRun {
			sort.Slice(sigsByRun[runID], func(i, j int) bool {
				return sigsByRun[runID][i].ID < sigsByRun[runID][j].ID
			})
		}
	}
	for i := range items {
		if items[i].ScanRun != nil && items[i].ScanRun.ID > 0 {
			if sigs := sigsByRun[items[i].ScanRun.ID]; sigs != nil {
				items[i].Signals = sigs
			} else {
				items[i].Signals = []store.SignalRecord{}
			}
		} else {
			for j := range items[i].TradeGroups {
				eo := items[i].TradeGroups[j].EntryOrder
				if eo != nil && eo.SignalID != nil && items[i].TradeGroups[j].Signal == nil {
					if sig, err := s.store.GetExperimentSignal(experimentID, *eo.SignalID); err == nil && sig != nil {
						sigCopy := *sig
						items[i].TradeGroups[j].Signal = &sigCopy
					}
				}
			}
		}
	}
	return nil
}

// GetExperimentTimeline builds the end-to-end causal chain (ScanRun -> Signals -> Orders -> TradeGroups -> Ledger)
// along with trade-level performance statistics, SQL-pushed filtering/sorting/pagination, and page-scoped signal loading.
func (s *Service) GetExperimentTimeline(id int64, q ExperimentTimelineQuery) (ExperimentTimeline, error) {
	if id <= 0 {
		return ExperimentTimeline{}, invalidInput("invalid experiment id")
	}
	if q.StrategyID != nil && *q.StrategyID <= 0 {
		return ExperimentTimeline{}, invalidInput("invalid strategy_id")
	}
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		return ExperimentTimeline{}, err
	}
	if rec == nil {
		return ExperimentTimeline{}, ErrNotFound
	}

	wantSummary := q.IncludeSummary == nil || *q.IncludeSummary
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultExperimentPageLimit
	}
	if limit > MaxExperimentPageLimit {
		limit = MaxExperimentPageLimit
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}

	// Fast SQLite pushdown path: skip summary, equity curve, benchmark Parquet reads,
	// and full scan_runs/signals scans; push WHERE/ORDER BY/COUNT/LIMIT/OFFSET to SQLite.
	if canPushdownTimelineSQL(q, wantSummary) {
		pageRuns, total, totalAll, err := s.store.QueryExperimentTimelineRuns(id, store.ExperimentTimelineRunQuery{
			StrategyID:   q.StrategyID,
			TradeGroupID: q.TradeGroupID,
			Filter:       q.Filter,
			SortBy:       q.SortBy,
			SortDir:      q.SortDir,
			Limit:        limit,
			Offset:       offset,
		})
		if err != nil {
			return ExperimentTimeline{}, err
		}
		if totalAll > 0 && (q.TradeGroupID <= 0 || total > 0) {
			if len(pageRuns) == 0 {
				return ExperimentTimeline{
					ExperimentID: id,
					Items:        []ExperimentLifecycleEntry{},
					Total:        total,
					TotalAll:     totalAll,
					Limit:        limit,
					Offset:       offset,
					HasMore:      false,
				}, nil
			}
			pageItems, err := s.buildPageTimelineEntries(id, rec, pageRuns)
			if err != nil {
				return ExperimentTimeline{}, err
			}
			if err := s.hydrateTimelineSignals(id, pageItems); err != nil {
				return ExperimentTimeline{}, err
			}
			return ExperimentTimeline{
				ExperimentID: id,
				Items:        pageItems,
				Total:        total,
				TotalAll:     totalAll,
				Limit:        limit,
				Offset:       offset,
				HasMore:      offset+len(pageItems) < total,
			}, nil
		}
	}

	runs, err := s.store.ListExperimentScanRuns(id, maxExperimentInternalFetch)
	if err != nil {
		return ExperimentTimeline{}, err
	}
	_, totalSignals, err := s.store.QueryExperimentSignals(id, store.SignalFilter{Limit: 1})
	if err != nil {
		return ExperimentTimeline{}, err
	}
	orders, _, err := s.store.QueryExperimentOrders(id, store.TradeOrderFilter{Limit: maxExperimentInternalFetch})
	if err != nil {
		return ExperimentTimeline{}, err
	}
	groups, err := s.store.ListExperimentTradeGroups(id, store.TradeGroupFilter{Limit: maxExperimentInternalFetch})
	if err != nil {
		return ExperimentTimeline{}, err
	}
	ledger, err := s.store.ListExperimentLedger(id)
	if err != nil {
		return ExperimentTimeline{}, err
	}
	var equityPoints []store.EquityPointRecord
	if wantSummary {
		equityPoints, err = s.store.ListExperimentEquityPoints(id)
		if err != nil {
			return ExperimentTimeline{}, err
		}
	}

	stratNameByID := make(map[int64]string, len(rec.StrategiesSnapshot))
	for _, st := range rec.StrategiesSnapshot {
		stratNameByID[st.ID] = st.Name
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

	// Pre-parse ledger timestamps and index by individual contract symbol once (O(L))
	// so TradeGroup ledger matching runs in O(G + L) instead of O(G * L).
	type indexedLedgerEvent struct {
		ev store.LedgerEventRecord
		ts time.Time
	}
	parsedLedger := make([]indexedLedgerEvent, 0, len(ledger))
	ledgerByContract := make(map[string][]int, len(ledger)*2)
	var ledgerNoContract []int
	for _, ev := range ledger {
		evT, ok := parseFlexibleTimestamp(ev.Timestamp)
		if !ok {
			continue
		}
		idx := len(parsedLedger)
		parsedLedger = append(parsedLedger, indexedLedgerEvent{ev: ev, ts: evT})
		sym := strings.TrimSpace(ev.ContractSymbol)
		if sym == "" {
			ledgerNoContract = append(ledgerNoContract, idx)
			continue
		}
		parts := strings.Split(sym, "/")
		for _, p := range parts {
			if clean := strings.TrimSpace(p); clean != "" {
				ledgerByContract[clean] = append(ledgerByContract[clean], idx)
			}
		}
	}

	// Build TradeItems sorted chronologically by ID.
	sort.Slice(groups, func(i, j int) bool { return groups[i].ID < groups[j].ID })

	trades := make([]ExperimentTradeItem, 0, len(groups))
	tradeByOpenOrder := make(map[int64]ExperimentTradeItem, len(groups))

	var (
		closedTrades      int
		openTrades        int
		wins              int
		losses            int
		grossWin          float64
		grossLoss         float64
		settledPLSum      float64
		rorPctSum         float64
		rorCount          int
		currentLossStreak int
		maxLossStreak     int
		holdMinSum        float64
		holdCount         int
		pinRiskCount      int
		nearPinCount      int
		fullITMCount      int
	)
	exitStatsMap := make(map[string]*ExperimentExitStat)
	monthlyStatsMap := make(map[string]*ExperimentMonthlyStat)
	loc := nyLocation()
	settlementSpotBySymDate := make(map[string]float64)
	for _, pe := range parsedLedger {
		if pe.ev.UnderlyingPrice <= 0 || pe.ev.Symbol == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(pe.ev.EventType)) {
		case "spread_settle", "expire_otm", "expire_long", "assign_put", "assign_call":
			if !pe.ts.IsZero() {
				key := strings.ToUpper(strings.TrimSpace(pe.ev.Symbol)) + "|" + pe.ts.In(loc).Format("2006-01-02")
				if settlementSpotBySymDate[key] == 0 {
					settlementSpotBySymDate[key] = pe.ev.UnderlyingPrice
				}
			}
		}
	}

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
			}
		}

		// Attach ledger events matching this trade group's contract symbols and time window via pre-built index.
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
		seenLedgerIdx := make(map[int]bool)
		candidateIndices := make([]int, 0, 8)
		if len(legSyms) == 0 {
			for i := range parsedLedger {
				candidateIndices = append(candidateIndices, i)
			}
		} else {
			for sym := range legSyms {
				for _, idx := range ledgerByContract[sym] {
					if !seenLedgerIdx[idx] {
						seenLedgerIdx[idx] = true
						candidateIndices = append(candidateIndices, idx)
					}
				}
			}
			for _, idx := range ledgerNoContract {
				if !seenLedgerIdx[idx] {
					seenLedgerIdx[idx] = true
					candidateIndices = append(candidateIndices, idx)
				}
			}
			sort.Ints(candidateIndices)
		}
		var fallbackSettleSpot float64
		for _, idx := range candidateIndices {
			pe := parsedLedger[idx]
			ev := pe.ev
			if ev.Symbol != "" && !strings.EqualFold(ev.Symbol, tg.Symbol) {
				continue
			}
			if hasOpen && pe.ts.Before(openT.Add(-time.Minute)) {
				continue
			}
			if hasClose && pe.ts.After(closeT.Add(time.Minute)) {
				continue
			}
			if fallbackSettleSpot == 0 && ev.UnderlyingPrice > 0 {
				switch strings.ToLower(strings.TrimSpace(ev.EventType)) {
				case "spread_settle", "expire_otm", "expire_long", "assign_put", "assign_call":
					fallbackSettleSpot = ev.UnderlyingPrice
				}
			}
			if !ledgerContractMatchesLegs(ev.ContractSymbol, legSyms) {
				continue
			}
			item.LedgerEvents = append(item.LedgerEvents, ev)
		}
		if fallbackSettleSpot == 0 && tg.Expiration != "" && tg.Symbol != "" {
			fallbackSettleSpot = settlementSpotBySymDate[strings.ToUpper(strings.TrimSpace(tg.Symbol))+"|"+strings.TrimSpace(tg.Expiration)]
		}

		denom := math.Abs(tg.EntryCredit) * float64(tg.OpenQuantity) * 100.0
		if denom > 0 {
			item.PLPct = tg.RealizedPL / denom
		}

		item.AssignmentRisk = assessAssignmentRiskWithSpot(tg, item.EntryOrder, item.LedgerEvents, fallbackSettleSpot)
		if item.AssignmentRisk != nil {
			switch item.AssignmentRisk.Level {
			case "pin_risk", "assigned":
				pinRiskCount++
			case "near_pin":
				nearPinCount++
			case "full_itm":
				fullITMCount++
			}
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
			settledPLSum += tg.RealizedPL
			if riskUSD := computeTradeGroupRiskUSD(tg, item.EntryOrder); riskUSD > 1e-9 {
				rorPctSum += (tg.RealizedPL / riskUSD) * 100.0
				rorCount++
			}
			if tg.RealizedPL > 0 {
				wins++
				grossWin += tg.RealizedPL
				stat.Wins++
				currentLossStreak = 0
			} else if tg.RealizedPL < 0 {
				losses++
				grossLoss += -tg.RealizedPL
				currentLossStreak++
				if currentLossStreak > maxLossStreak {
					maxLossStreak = currentLossStreak
				}
			} else {
				currentLossStreak = 0
			}
			monthKey := ""
			if hasClose {
				monthKey = closeT.In(loc).Format("2006-01")
			} else if hasOpen {
				monthKey = openT.In(loc).Format("2006-01")
			} else if exp := strings.TrimSpace(tg.Expiration); len(exp) >= 7 {
				monthKey = exp[:7]
			}
			if monthKey != "" {
				ms := monthlyStatsMap[monthKey]
				if ms == nil {
					ms = &ExperimentMonthlyStat{Month: monthKey}
					monthlyStatsMap[monthKey] = ms
				}
				ms.Trades++
				if tg.RealizedPL > 0 {
					ms.Wins++
				}
				ms.RealizedPL += tg.RealizedPL
			}
		} else {
			openTrades++
		}

		trades = append(trades, item)
		if tg.OpenOrderID != nil {
			tradeByOpenOrder[*tg.OpenOrderID] = item
		}
	}

	monthlyBreakdown := make([]ExperimentMonthlyStat, 0, len(monthlyStatsMap))
	for _, ms := range monthlyStatsMap {
		ms.RealizedPL = math.Round(ms.RealizedPL*100) / 100
		monthlyBreakdown = append(monthlyBreakdown, *ms)
	}
	sort.Slice(monthlyBreakdown, func(i, j int) bool {
		return monthlyBreakdown[i].Month < monthlyBreakdown[j].Month
	})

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

	eqMetrics := computeEquityRiskMetrics(
		equityPoints,
		rec.InitialEquity,
		rec.AnnualizedReturnPct,
		rec.MaxDrawdownPct,
	)

	maxDDUSD := rec.MaxDrawdownUSD
	if maxDDUSD <= 0 && len(equityPoints) > 0 {
		maxDDUSD = computeMaxDrawdownUSDFromPoints(equityPoints, rec.InitialEquity)
	}
	netPL := rec.FinalEquity - rec.InitialEquity
	if rec.InitialEquity <= 0 {
		netPL = rec.RealizedPL + rec.UnrealizedPL
	}
	calDays := 0.0
	if fromD, err1 := time.Parse("2006-01-02", rec.FromDate); err1 == nil {
		if toD, err2 := time.Parse("2006-01-02", rec.ToDate); err2 == nil {
			calDays = toD.Sub(fromD).Hours()/24.0 + 1
		}
	}
	marginM := computeMarginNormalizedMetrics(netPL, rec.PeakCollateral, maxDDUSD, len(equityPoints), calDays)
	sizingMode := rec.SizingMode
	if sizingMode == "" {
		sizingMode = inferExperimentSizingMode(rec.StrategiesSnapshot)
	}

	var expBench *BenchmarkMetrics
	var expMarginBench *BenchmarkMetrics
	if len(equityPoints) >= 2 {
		dRet, _ := buildDailyAndCumReturns(equityPoints, rec.InitialEquity)
		dates := make([]string, 0, len(equityPoints))
		seenD := make(map[string]struct{}, len(equityPoints))
		for _, pt := range equityPoints {
			if d := equityPointDate(pt.Timestamp); d != "" {
				if _, ok := seenD[d]; !ok {
					seenD[d] = struct{}{}
					dates = append(dates, d)
				}
			}
		}
		sort.Strings(dates)
		benchSeries := s.loadBenchmarkSeries(DefaultBenchmarkSymbol, dates)
		bm := computeBenchmarkMetrics(dRet, dates, rec.TotalReturnPct, benchSeries)
		expBench = &bm
		if rec.PeakCollateral > 1e-9 {
			marginDRet := buildMarginDailyReturns(equityPoints, rec.InitialEquity, rec.PeakCollateral)
			mbm := computeBenchmarkMetrics(marginDRet, dates, marginM.romcPct, benchSeries)
			expMarginBench = &mbm
		}
	}

	summary := ExperimentTradeSummary{
		TotalScans:           len(runs),
		TotalSignals:         totalSignals,
		TotalOrders:          len(orders),
		FilledEntries:        filledEntries,
		MissedEntries:        missedEntries,
		ClosedTrades:         closedTrades,
		OpenTrades:           openTrades,
		Wins:                 wins,
		Losses:               losses,
		RealizedPL:           math.Round(rec.RealizedPL*100) / 100,
		TotalReturnPct:       math.Round(rec.TotalReturnPct*10000) / 10000,
		MaxDrawdownPct:       math.Round(rec.MaxDrawdownPct*10000) / 10000,
		SizingMode:           sizingMode,
		PeakCollateral:       math.Round(rec.PeakCollateral*100) / 100,
		MaxDrawdownUSD:       math.Round(maxDDUSD*100) / 100,
		RequiredCapital:      marginM.requiredCapital,
		RoMCPct:              marginM.romcPct,
		AnnRoMCPct:           marginM.annRoMCPct,
		RoRCPct:              marginM.rorcPct,
		MaxDDMarginPct:       marginM.maxDDMarginPct,
		RoMaD:                marginM.romad,
		SharpeRatio:          eqMetrics.sharpeRatio,
		SortinoRatio:         eqMetrics.sortinoRatio,
		CalmarRatio:          eqMetrics.calmarRatio,
		MaxConsecutiveLosses: maxLossStreak,
		LongestDrawdownDays:  eqMetrics.longestDrawdownDays,
		WorstDayPL:           eqMetrics.worstDayPL,
		CVaR95:               eqMetrics.cvar95,
		PinRiskTrades:        pinRiskCount,
		NearPinTrades:        nearPinCount,
		FullITMTrades:        fullITMCount,
		Benchmark:            expBench,
		MarginBenchmark:      expMarginBench,
		ExitBreakdown:        exitBreakdown,
		MonthlyBreakdown:     monthlyBreakdown,
	}
	if closedTrades > 0 {
		summary.WinRate = float64(wins) / float64(closedTrades)
		summary.Expectancy = math.Round((settledPLSum/float64(closedTrades))*100) / 100
	}
	if rorCount > 0 {
		summary.AvgRoRPct = math.Round((rorPctSum/float64(rorCount))*100) / 100
	}
	if wins > 0 {
		summary.AvgWin = math.Round((grossWin/float64(wins))*100) / 100
	}
	if losses > 0 {
		summary.AvgLoss = -math.Round((grossLoss/float64(losses))*100) / 100
	}
	if grossLoss > 0 {
		pf := math.Round((grossWin/grossLoss)*100) / 100
		summary.ProfitFactor = &pf
	} else if grossWin > 0 {
		summary.ProfitFactorInfinite = true
	}
	if holdCount > 0 {
		summary.AvgHoldMinutes = math.Round((holdMinSum/float64(holdCount))*10) / 10
	}

	// Build ScanRun-grouped lifecycle entries in chronological order.
	sort.Slice(runs, func(i, j int) bool { return runs[i].ID < runs[j].ID })
	entries := make([]ExperimentLifecycleEntry, 0, len(runs))
	attachedTradeIDs := make(map[int64]bool, len(trades))
	for _, run := range runs {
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
				// Avoid duplicating full Signal & EntryOrder already present on entry.Signals / entry.EntryOrders.
				compact := item
				compact.Signal = nil
				compact.EntryOrder = nil
				runTrades = append(runTrades, compact)
				attachedTradeIDs[item.TradeGroup.ID] = true
			}
		}

		stratName := ""
		if run.StrategyID != nil {
			stratName = stratNameByID[*run.StrategyID]
		}
		if stratName == "" && len(runOrders) > 0 {
			stratName = runOrders[0].StrategyName
		}

		runCopy := run
		entries = append(entries, ExperimentLifecycleEntry{
			EntryKey:          fmt.Sprintf("run:%d", run.ID),
			ScanRun:           &runCopy,
			StrategyName:      stratName,
			Signals:           []store.SignalRecord{},
			SelectedSignalIDs: selectedIDs,
			EntryOrders:       runOrders,
			TradeGroups:       runTrades,
		})
	}
	// Preserve any trade groups without an associated scan run so timeline items never drop trades.
	for _, item := range trades {
		if attachedTradeIDs[item.TradeGroup.ID] {
			continue
		}
		entries = append(entries, ExperimentLifecycleEntry{
			EntryKey:          fmt.Sprintf("trade:%d", item.TradeGroup.ID),
			ScanRun:           nil,
			StrategyName:      item.TradeGroup.StrategyName,
			Signals:           []store.SignalRecord{},
			SelectedSignalIDs: []int64{},
			EntryOrders:       []store.TradeOrderRecord{},
			TradeGroups:       []ExperimentTradeItem{item},
		})
	}

	pinRiskRuns := 0
	for _, entry := range entries {
		for _, t := range entry.TradeGroups {
			if t.AssignmentRisk != nil {
				pinRiskRuns++
				break
			}
		}
	}
	summary.PinRiskRuns = pinRiskRuns

	filteredEntries := make([]ExperimentLifecycleEntry, 0, len(entries))
	for _, entry := range entries {
		if matchesTimelineFilter(entry, q, loc) {
			filteredEntries = append(filteredEntries, entry)
		}
	}

	sortBy := strings.ToLower(strings.TrimSpace(q.SortBy))
	sortDir := strings.ToLower(strings.TrimSpace(q.SortDir))
	if sortDir != "asc" && sortDir != "desc" {
		if sortBy == "" || sortBy == "time" {
			sortDir = "asc"
		} else {
			sortDir = "desc"
		}
	}
	sort.Slice(filteredEntries, func(i, j int) bool {
		if sortBy == "" || sortBy == "time" {
			if sortDir == "desc" {
				return timelineEntryLessID(filteredEntries[j], filteredEntries[i])
			}
			return timelineEntryLessID(filteredEntries[i], filteredEntries[j])
		}
		vi := timelineEntryMetric(filteredEntries[i], sortBy)
		vj := timelineEntryMetric(filteredEntries[j], sortBy)
		if vi == vj {
			if sortDir == "desc" {
				return timelineEntryLessID(filteredEntries[j], filteredEntries[i])
			}
			return timelineEntryLessID(filteredEntries[i], filteredEntries[j])
		}
		if sortDir == "desc" {
			return vi > vj
		}
		return vi < vj
	})

	pageItems, total, pageLimit, pageOffset, hasMore := paginateExperimentSlice(filteredEntries, q.Limit, q.Offset)
	if err := s.hydrateTimelineSignals(id, pageItems); err != nil {
		return ExperimentTimeline{}, err
	}

	var chartTrades []ExperimentChartTrade
	if q.IncludeChartTrades {
		chartTrades = make([]ExperimentChartTrade, 0, len(trades))
		for _, t := range trades {
			riskLvl := ""
			if t.AssignmentRisk != nil {
				riskLvl = t.AssignmentRisk.Level
			}
			chartTrades = append(chartTrades, ExperimentChartTrade{
				TradeGroupID:        t.TradeGroup.ID,
				Symbol:              t.TradeGroup.Symbol,
				Expiration:          t.TradeGroup.Expiration,
				LegsSummary:         formatChartLegsSummary(t.TradeGroup.Legs),
				RealizedPL:          t.TradeGroup.RealizedPL,
				PLPct:               t.PLPct,
				CloseReason:         normalizeExitReason(t.TradeGroup),
				HoldMinutes:         t.HoldMinutes,
				Status:              t.TradeGroup.Status,
				AssignmentRiskLevel: riskLvl,
			})
		}
	}

	var outSummary ExperimentTradeSummary
	if wantSummary {
		outSummary = summary
	}

	return ExperimentTimeline{
		ExperimentID: id,
		Summary:      outSummary,
		ChartTrades:  chartTrades,
		Items:        pageItems,
		Total:        total,
		TotalAll:     len(entries),
		Limit:        pageLimit,
		Offset:       pageOffset,
		HasMore:      hasMore,
	}, nil
}

// buildPageTimelineEntries hydrates only the SQL-selected page of scan runs with their orders,
// trade groups, ledger events, and assignment-risk assessments.
func (s *Service) buildPageTimelineEntries(
	id int64,
	rec *store.ExperimentRecord,
	pageRuns []store.ScanRunRecord,
) ([]ExperimentLifecycleEntry, error) {
	if len(pageRuns) == 0 {
		return []ExperimentLifecycleEntry{}, nil
	}
	pageRunIDs := make([]int64, 0, len(pageRuns))
	for _, r := range pageRuns {
		pageRunIDs = append(pageRunIDs, r.ID)
	}

	entryOrders, _, err := s.store.QueryExperimentOrders(id, store.TradeOrderFilter{
		RunIDs:      pageRunIDs,
		OrderIntent: "open",
		Limit:       maxExperimentInternalFetch,
	})
	if err != nil {
		return nil, err
	}

	entryOrdersByRun := make(map[int64][]store.TradeOrderRecord, len(pageRuns))
	pageOpenOrderSet := make(map[int64]store.TradeOrderRecord, len(entryOrders))
	pageOpenOrderIDs := make([]int64, 0, len(entryOrders))
	for _, o := range entryOrders {
		if o.RunID != nil {
			entryOrdersByRun[*o.RunID] = append(entryOrdersByRun[*o.RunID], o)
			pageOpenOrderSet[o.ID] = o
			pageOpenOrderIDs = append(pageOpenOrderIDs, o.ID)
		}
	}
	for runID := range entryOrdersByRun {
		sort.Slice(entryOrdersByRun[runID], func(i, j int) bool {
			return entryOrdersByRun[runID][i].ID < entryOrdersByRun[runID][j].ID
		})
	}

	var groups []store.TradeGroupRecord
	if len(pageOpenOrderIDs) > 0 {
		groups, err = s.store.ListExperimentTradeGroups(id, store.TradeGroupFilter{
			OpenOrderIDs: pageOpenOrderIDs,
			Limit:        maxExperimentInternalFetch,
		})
		if err != nil {
			return nil, err
		}
	}

	closeOrdersByGroup := make(map[int64][]store.TradeOrderRecord, len(groups))
	var ledger []store.LedgerEventRecord
	if len(groups) > 0 {
		pageGroupIDs := make([]int64, 0, len(groups))
		var (
			minOpen   time.Time
			maxEnd    time.Time
			allOpened = true
			allClosed = true
		)
		for _, g := range groups {
			pageGroupIDs = append(pageGroupIDs, g.ID)
			if ot, ok := parseFlexibleTimestamp(g.OpenedAt); ok {
				if minOpen.IsZero() || ot.Before(minOpen) {
					minOpen = ot
				}
			} else {
				allOpened = false
			}
			if ct, ok := parseFlexibleTimestamp(derefString(g.ClosedAt)); ok {
				if maxEnd.IsZero() || ct.After(maxEnd) {
					maxEnd = ct
				}
			} else {
				allClosed = false
			}
			if expStr := strings.TrimSpace(g.Expiration); expStr != "" {
				if expT, err := time.Parse("2006-01-02", expStr); err == nil {
					expEnd := expT.Add(24 * time.Hour)
					if maxEnd.IsZero() || expEnd.After(maxEnd) {
						maxEnd = expEnd
					}
				}
			}
		}

		closeOrders, _, err := s.store.QueryExperimentOrders(id, store.TradeOrderFilter{
			TradeGroupIDs: pageGroupIDs,
			OrderIntent:   "close",
			Limit:         maxExperimentInternalFetch,
		})
		if err != nil {
			return nil, err
		}
		for _, o := range closeOrders {
			if o.TradeGroupID != nil {
				closeOrdersByGroup[*o.TradeGroupID] = append(closeOrdersByGroup[*o.TradeGroupID], o)
			}
		}

		ledgerFilter := store.LedgerEventFilter{
			SortDir: "asc",
			Limit:   maxExperimentInternalFetch,
		}
		if allOpened && !minOpen.IsZero() {
			ledgerFilter.FromTS = minOpen.Add(-2 * time.Minute).UTC().Format(time.RFC3339)
		}
		if allClosed && !maxEnd.IsZero() {
			ledgerFilter.ToTS = maxEnd.Add(2 * time.Minute).UTC().Format(time.RFC3339)
		}
		ledger, _, err = s.store.QueryExperimentLedger(id, ledgerFilter)
		if err != nil {
			return nil, err
		}
	}

	stratNameByID := make(map[int64]string, len(rec.StrategiesSnapshot))
	for _, st := range rec.StrategiesSnapshot {
		stratNameByID[st.ID] = st.Name
	}

	type indexedLedgerEvent struct {
		ev store.LedgerEventRecord
		ts time.Time
	}
	loc := nyLocation()
	parsedLedger := make([]indexedLedgerEvent, 0, len(ledger))
	ledgerByContract := make(map[string][]int, len(ledger)*2)
	var ledgerNoContract []int
	settlementSpotBySymDate := make(map[string]float64)
	for _, ev := range ledger {
		evT, ok := parseFlexibleTimestamp(ev.Timestamp)
		if !ok {
			continue
		}
		idx := len(parsedLedger)
		parsedLedger = append(parsedLedger, indexedLedgerEvent{ev: ev, ts: evT})
		if ev.UnderlyingPrice > 0 && ev.Symbol != "" {
			switch strings.ToLower(strings.TrimSpace(ev.EventType)) {
			case "spread_settle", "expire_otm", "expire_long", "assign_put", "assign_call":
				key := strings.ToUpper(strings.TrimSpace(ev.Symbol)) + "|" + evT.In(loc).Format("2006-01-02")
				if settlementSpotBySymDate[key] == 0 {
					settlementSpotBySymDate[key] = ev.UnderlyingPrice
				}
			}
		}
		sym := strings.TrimSpace(ev.ContractSymbol)
		if sym == "" {
			ledgerNoContract = append(ledgerNoContract, idx)
			continue
		}
		for _, p := range strings.Split(sym, "/") {
			if clean := strings.TrimSpace(p); clean != "" {
				ledgerByContract[clean] = append(ledgerByContract[clean], idx)
			}
		}
	}

	tradeByOpenOrder := make(map[int64]ExperimentTradeItem, len(pageOpenOrderSet))
	for _, tg := range groups {
		if tg.OpenOrderID == nil {
			continue
		}
		eo, ok := pageOpenOrderSet[*tg.OpenOrderID]
		if !ok {
			continue
		}
		eoCopy := eo
		closeOrds := closeOrdersByGroup[tg.ID]
		if closeOrds == nil {
			closeOrds = []store.TradeOrderRecord{}
		} else {
			sort.Slice(closeOrds, func(i, j int) bool { return closeOrds[i].ID < closeOrds[j].ID })
		}
		item := ExperimentTradeItem{
			TradeGroup:   tg,
			CloseOrders:  closeOrds,
			LedgerEvents: []store.LedgerEventRecord{},
		}
		openT, hasOpen := parseFlexibleTimestamp(tg.OpenedAt)
		closeT, hasClose := parseFlexibleTimestamp(derefString(tg.ClosedAt))
		if hasOpen && hasClose && !closeT.Before(openT) {
			item.HoldMinutes = math.Round(closeT.Sub(openT).Minutes()*10) / 10
		}
		legSyms := make(map[string]bool, len(tg.Legs))
		for _, leg := range tg.Legs {
			if sym := strings.TrimSpace(leg.ContractSymbol); sym != "" {
				legSyms[sym] = true
			}
		}
		seenLedgerIdx := make(map[int]bool)
		candidateIndices := make([]int, 0, 8)
		if len(legSyms) == 0 {
			for i := range parsedLedger {
				candidateIndices = append(candidateIndices, i)
			}
		} else {
			for sym := range legSyms {
				for _, idx := range ledgerByContract[sym] {
					if !seenLedgerIdx[idx] {
						seenLedgerIdx[idx] = true
						candidateIndices = append(candidateIndices, idx)
					}
				}
			}
			for _, idx := range ledgerNoContract {
				if !seenLedgerIdx[idx] {
					seenLedgerIdx[idx] = true
					candidateIndices = append(candidateIndices, idx)
				}
			}
			sort.Ints(candidateIndices)
		}
		var fallbackSettleSpot float64
		for _, idx := range candidateIndices {
			pe := parsedLedger[idx]
			ev := pe.ev
			if tg.Symbol != "" && ev.Symbol != "" && !strings.EqualFold(ev.Symbol, tg.Symbol) {
				continue
			}
			if hasOpen && pe.ts.Before(openT.Add(-time.Minute)) {
				continue
			}
			if hasClose && pe.ts.After(closeT.Add(time.Minute)) {
				continue
			}
			if fallbackSettleSpot == 0 && ev.UnderlyingPrice > 0 {
				switch strings.ToLower(strings.TrimSpace(ev.EventType)) {
				case "spread_settle", "expire_otm", "expire_long", "assign_put", "assign_call":
					fallbackSettleSpot = ev.UnderlyingPrice
				}
			}
			if !ledgerContractMatchesLegs(ev.ContractSymbol, legSyms) {
				continue
			}
			item.LedgerEvents = append(item.LedgerEvents, ev)
		}
		if fallbackSettleSpot == 0 && tg.Expiration != "" && tg.Symbol != "" {
			fallbackSettleSpot = settlementSpotBySymDate[strings.ToUpper(strings.TrimSpace(tg.Symbol))+"|"+strings.TrimSpace(tg.Expiration)]
		}
		denom := math.Abs(tg.EntryCredit) * float64(tg.OpenQuantity) * 100.0
		if denom > 0 {
			item.PLPct = tg.RealizedPL / denom
		}
		item.AssignmentRisk = assessAssignmentRiskWithSpot(tg, &eoCopy, item.LedgerEvents, fallbackSettleSpot)
		tradeByOpenOrder[eo.ID] = item
	}

	entries := make([]ExperimentLifecycleEntry, 0, len(pageRuns))
	for _, run := range pageRuns {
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
		runCopy := run
		entries = append(entries, ExperimentLifecycleEntry{
			EntryKey:          fmt.Sprintf("run:%d", run.ID),
			ScanRun:           &runCopy,
			StrategyName:      stratName,
			Signals:           []store.SignalRecord{},
			SelectedSignalIDs: selectedIDs,
			EntryOrders:       runOrders,
			TradeGroups:       runTrades,
		})
	}
	return entries, nil
}
