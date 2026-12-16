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

// AssignmentRiskInfo captures expiration assignment / pin-risk exposure for a trade group
// held to expiration or assigned.
type AssignmentRiskInfo struct {
	Level           string  `json:"level"`                       // "assigned", "pin_risk", "full_itm", "near_pin"
	SettlementSpot  float64 `json:"settlement_spot,omitempty"`   // Underlying spot at expiration settlement
	BreachedStrike  float64 `json:"breached_strike,omitempty"`   // Breached or nearest short strike
	DistanceToShort float64 `json:"distance_to_short,omitempty"` // Distance in USD from spot to nearest short strike
	Summary         string  `json:"summary,omitempty"`           // Human-readable explanation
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
	ProfitFactor         float64                 `json:"profit_factor"`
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

// TradeGroupTrackQuery configures point resolution for GetExperimentTradeGroupTrack.
type TradeGroupTrackQuery struct {
	MaxPoints     int   `json:"max_points,omitempty"`     // <=0 defaults to 450; >0 downsamples preserving first/last/min/max PnL
	IncludePoints *bool `json:"include_points,omitempty"` // nil or true includes points; false returns fill quotes & metadata only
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

// ExperimentLifecycleEntry represents one scan run and the full causal chain of signals, orders, and trades it produced.
type ExperimentLifecycleEntry struct {
	ScanRun           store.ScanRunRecord      `json:"scan_run"`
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

const nearPinThresholdUSD = 1.0

// assessAssignmentRisk evaluates expiration assignment / pin-risk exposure for a settled trade group.
// Returns nil when the position was closed intraday or expired safely OTM beyond nearPinThresholdUSD.
func assessAssignmentRisk(
	tg store.TradeGroupRecord,
	entryOrder *store.TradeOrderRecord,
	ledgerEvents []store.LedgerEventRecord,
) *AssignmentRiskInfo {
	return assessAssignmentRiskWithSpot(tg, entryOrder, ledgerEvents, 0)
}

func assessAssignmentRiskWithSpot(
	tg store.TradeGroupRecord,
	entryOrder *store.TradeOrderRecord,
	ledgerEvents []store.LedgerEventRecord,
	fallbackSpot float64,
) *AssignmentRiskInfo {
	status := strings.ToLower(strings.TrimSpace(tg.Status))
	if status != "expired" && status != "assigned" {
		return nil
	}

	var spot float64
	var assignedPut, assignedCall bool
	for _, ev := range ledgerEvents {
		et := strings.ToLower(strings.TrimSpace(ev.EventType))
		switch et {
		case "spread_settle", "expire_otm", "expire_long", "assign_put", "assign_call":
			if spot == 0 && ev.UnderlyingPrice > 0 {
				spot = ev.UnderlyingPrice
			}
			if et == "assign_put" {
				assignedPut = true
			} else if et == "assign_call" {
				assignedCall = true
			}
		}
	}
	if spot == 0 && fallbackSpot > 0 {
		spot = fallbackSpot
	}

	legs := tg.Legs
	if len(legs) == 0 && entryOrder != nil {
		legs = entryOrder.Legs
	}

	var (
		hasShortPut, hasLongPut   bool
		hasShortCall, hasLongCall bool
		shortPut, longPut         float64
		shortCall, longCall       float64
	)
	for _, leg := range legs {
		ot := strings.ToLower(strings.TrimSpace(leg.OptionType))
		act := strings.ToLower(strings.TrimSpace(leg.Action))
		isSell := strings.HasPrefix(act, "sell")
		switch ot {
		case "put":
			if isSell {
				if !hasShortPut || leg.Strike > shortPut {
					shortPut = leg.Strike
					hasShortPut = true
				}
			} else {
				if !hasLongPut || leg.Strike < longPut {
					longPut = leg.Strike
					hasLongPut = true
				}
			}
		case "call":
			if isSell {
				if !hasShortCall || leg.Strike < shortCall {
					shortCall = leg.Strike
					hasShortCall = true
				}
			} else {
				if !hasLongCall || leg.Strike > longCall {
					longCall = leg.Strike
					hasLongCall = true
				}
			}
		}
	}

	if status == "assigned" {
		var breached float64
		var side string
		switch {
		case assignedCall && !assignedPut && hasShortCall:
			breached = shortCall
			side = "C"
		case assignedPut && !assignedCall && hasShortPut:
			breached = shortPut
			side = "P"
		case hasShortCall && (!hasShortPut || (spot > 0 && spot > shortCall && !(spot < shortPut))):
			breached = shortCall
			side = "C"
		case hasShortPut:
			breached = shortPut
			side = "P"
		case hasShortCall:
			breached = shortCall
			side = "C"
		}
		dist := 0.0
		if spot > 0 && breached > 0 {
			dist = math.Round(math.Abs(spot-breached)*100) / 100
		}
		summary := fmt.Sprintf("Short $%.2f%s assigned at $%.2f spot (100 shares/contract)", breached, side, spot)
		if spot <= 0 || breached <= 0 {
			summary = "Short option assigned at expiration"
		}
		return &AssignmentRiskInfo{
			Level:           "assigned",
			SettlementSpot:  spot,
			BreachedStrike:  breached,
			DistanceToShort: dist,
			Summary:         summary,
		}
	}

	if spot <= 0 {
		return nil
	}

	// 1. Pin Risk: short leg ITM while protective long wing is OTM (or naked short ITM).
	if hasShortPut && spot < shortPut && (!hasLongPut || spot >= longPut) {
		dist := math.Round((shortPut-spot)*100) / 100
		summary := fmt.Sprintf("Pin Risk: spot $%.2f settled between short $%.0fP and long $%.0fP (short ITM by $%.2f, long OTM — ETF assignment exposure)", spot, shortPut, longPut, dist)
		if !hasLongPut {
			summary = fmt.Sprintf("Pin Risk: spot $%.2f settled below short $%.0fP by $%.2f (assignment exposure)", spot, shortPut, dist)
		}
		return &AssignmentRiskInfo{
			Level:           "pin_risk",
			SettlementSpot:  spot,
			BreachedStrike:  shortPut,
			DistanceToShort: dist,
			Summary:         summary,
		}
	}
	if hasShortCall && spot > shortCall && (!hasLongCall || spot <= longCall) {
		dist := math.Round((spot-shortCall)*100) / 100
		summary := fmt.Sprintf("Pin Risk: spot $%.2f settled between short $%.0fC and long $%.0fC (short ITM by $%.2f, long OTM — ETF assignment exposure)", spot, shortCall, longCall, dist)
		if !hasLongCall {
			summary = fmt.Sprintf("Pin Risk: spot $%.2f settled above short $%.0fC by $%.2f (assignment exposure)", spot, shortCall, dist)
		}
		return &AssignmentRiskInfo{
			Level:           "pin_risk",
			SettlementSpot:  spot,
			BreachedStrike:  shortCall,
			DistanceToShort: dist,
			Summary:         summary,
		}
	}

	// 2. Full ITM: both short and long legs ITM (auto-offsetting exercise/assignment).
	if hasShortPut && hasLongPut && spot < shortPut && spot < longPut {
		dist := math.Round((shortPut-spot)*100) / 100
		return &AssignmentRiskInfo{
			Level:           "full_itm",
			SettlementSpot:  spot,
			BreachedStrike:  shortPut,
			DistanceToShort: dist,
			Summary:         fmt.Sprintf("Full ITM: spot $%.2f breached both short $%.0fP and long $%.0fP (offsetting exercise/assignment)", spot, shortPut, longPut),
		}
	}
	if hasShortCall && hasLongCall && spot > shortCall && spot > longCall {
		dist := math.Round((spot-shortCall)*100) / 100
		return &AssignmentRiskInfo{
			Level:           "full_itm",
			SettlementSpot:  spot,
			BreachedStrike:  shortCall,
			DistanceToShort: dist,
			Summary:         fmt.Sprintf("Full ITM: spot $%.2f breached both short $%.0fC and long $%.0fC (offsetting exercise/assignment)", spot, shortCall, longCall),
		}
	}

	// 3. Near Pin: expired OTM at 16:00 ET, but within $1.00 of nearest short strike (after-hours exercise window).
	nearestDist := math.MaxFloat64
	nearestStrike := 0.0
	nearestSide := ""
	if hasShortPut {
		if d := spot - shortPut; d >= 0 && d < nearestDist {
			nearestDist = d
			nearestStrike = shortPut
			nearestSide = "P"
		}
	}
	if hasShortCall {
		if d := shortCall - spot; d >= 0 && d < nearestDist {
			nearestDist = d
			nearestStrike = shortCall
			nearestSide = "C"
		}
	}
	if nearestDist <= nearPinThresholdUSD {
		dist := math.Round(nearestDist*100) / 100
		return &AssignmentRiskInfo{
			Level:           "near_pin",
			SettlementSpot:  spot,
			BreachedStrike:  nearestStrike,
			DistanceToShort: dist,
			Summary:         fmt.Sprintf("Near Pin: spot $%.2f closed only $%.2f from short $%.0f%s (after-hours 16:00–17:30 ET exercise risk)", spot, dist, nearestStrike, nearestSide),
		}
	}

	return nil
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

func entryDateET(entry ExperimentLifecycleEntry, loc *time.Location) string {
	if t, ok := parseFlexibleTimestamp(entry.ScanRun.StartedAt); ok {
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
		matched := entry.ScanRun.StrategyID != nil && *entry.ScanRun.StrategyID == *q.StrategyID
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
		return float64(entry.ScanRun.ID)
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

func hydrateTimelineSignals(scoped *store.SQLiteStore, items []ExperimentLifecycleEntry) error {
	if len(items) == 0 {
		return nil
	}
	runIDs := make([]int64, 0, len(items))
	runIDSet := make(map[int64]struct{}, len(items))
	for _, entry := range items {
		if entry.ScanRun.ID > 0 {
			if _, ok := runIDSet[entry.ScanRun.ID]; !ok {
				runIDSet[entry.ScanRun.ID] = struct{}{}
				runIDs = append(runIDs, entry.ScanRun.ID)
			}
		}
	}
	sigsByRun := make(map[int64][]store.SignalRecord, len(runIDs))
	if len(runIDs) > 0 {
		pageSignals, err := scoped.ListSignals(store.SignalFilter{RunIDs: runIDs})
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
		if items[i].ScanRun.ID > 0 {
			if sigs := sigsByRun[items[i].ScanRun.ID]; sigs != nil {
				items[i].Signals = sigs
			} else {
				items[i].Signals = []store.SignalRecord{}
			}
		} else {
			for j := range items[i].TradeGroups {
				eo := items[i].TradeGroups[j].EntryOrder
				if eo != nil && eo.SignalID != nil && items[i].TradeGroups[j].Signal == nil {
					if sig, err := scoped.GetSignalByID(*eo.SignalID); err == nil && sig != nil {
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
			pageItems, err := s.buildPageTimelineEntries(id, rec, scoped, pageRuns)
			if err != nil {
				return ExperimentTimeline{}, err
			}
			if err := hydrateTimelineSignals(scoped, pageItems); err != nil {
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

	runs, err := scoped.ListScanRuns(maxExperimentInternalFetch)
	if err != nil {
		return ExperimentTimeline{}, err
	}
	totalSignals, err := scoped.CountSignals(store.SignalFilter{})
	if err != nil {
		return ExperimentTimeline{}, err
	}
	orders, err := scoped.ListTradeOrders(store.TradeOrderFilter{Limit: maxExperimentInternalFetch})
	if err != nil {
		return ExperimentTimeline{}, err
	}
	groups, err := scoped.ListTradeGroups(store.TradeGroupFilter{Limit: maxExperimentInternalFetch})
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
		summary.ProfitFactor = math.Round((grossWin/grossLoss)*100) / 100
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

		entries = append(entries, ExperimentLifecycleEntry{
			ScanRun:           run,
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
			ScanRun: store.ScanRunRecord{
				ID:         -item.TradeGroup.ID,
				StrategyID: item.TradeGroup.StrategyID,
				Status:     item.TradeGroup.Status,
				StartedAt:  item.TradeGroup.OpenedAt,
			},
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
				return filteredEntries[i].ScanRun.ID > filteredEntries[j].ScanRun.ID
			}
			return filteredEntries[i].ScanRun.ID < filteredEntries[j].ScanRun.ID
		}
		vi := timelineEntryMetric(filteredEntries[i], sortBy)
		vj := timelineEntryMetric(filteredEntries[j], sortBy)
		if vi == vj {
			if sortDir == "desc" {
				return filteredEntries[i].ScanRun.ID > filteredEntries[j].ScanRun.ID
			}
			return filteredEntries[i].ScanRun.ID < filteredEntries[j].ScanRun.ID
		}
		if sortDir == "desc" {
			return vi > vj
		}
		return vi < vj
	})

	pageItems, total, pageLimit, pageOffset, hasMore := paginateExperimentSlice(filteredEntries, q.Limit, q.Offset)
	if err := hydrateTimelineSignals(scoped, pageItems); err != nil {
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
	scoped *store.SQLiteStore,
	pageRuns []store.ScanRunRecord,
) ([]ExperimentLifecycleEntry, error) {
	if len(pageRuns) == 0 {
		return []ExperimentLifecycleEntry{}, nil
	}
	pageRunIDs := make([]int64, 0, len(pageRuns))
	for _, r := range pageRuns {
		pageRunIDs = append(pageRunIDs, r.ID)
	}

	entryOrders, err := scoped.ListTradeOrders(store.TradeOrderFilter{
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
		groups, err = scoped.ListTradeGroups(store.TradeGroupFilter{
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

		closeOrders, err := scoped.ListTradeOrders(store.TradeOrderFilter{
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
		entries = append(entries, ExperimentLifecycleEntry{
			ScanRun:           run,
			StrategyName:      stratName,
			Signals:           []store.SignalRecord{},
			SelectedSignalIDs: selectedIDs,
			EntryOrders:       runOrders,
			TradeGroups:       runTrades,
		})
	}
	return entries, nil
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
	sq, err := s.sqliteStore()
	if err != nil {
		return TradeGroupTrack{}, err
	}
	scoped := sq.ForExperiment(expID, nil, rec.StrategiesSnapshot)
	tg, err := scoped.GetTradeGroup(groupID)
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
		if eo, oErr := scoped.GetTradeOrder(*tg.OpenOrderID); oErr == nil && eo != nil {
			groupOrders = append(groupOrders, *eo)
			seenOrderIDs[eo.ID] = true
		}
	}
	if linkedOrders, oErr := scoped.ListTradeOrders(store.TradeOrderFilter{TradeGroupID: &tg.ID, Limit: 200}); oErr == nil {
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

type equityRiskMetrics struct {
	sharpeRatio         float64
	sortinoRatio        float64
	calmarRatio         float64
	longestDrawdownDays int
	worstDayPL          float64
	cvar95              float64
}

func computeEquityRiskMetrics(
	points []store.EquityPointRecord,
	initialEquity float64,
	annualizedReturnPct float64,
	maxDrawdownPct float64,
) equityRiskMetrics {
	var out equityRiskMetrics
	if maxDrawdownPct > 1e-9 {
		out.calmarRatio = math.Round((annualizedReturnPct/maxDrawdownPct)*100) / 100
	}
	if len(points) == 0 {
		return out
	}

	// Longest underwater drawdown duration in trading days.
	peak := initialEquity
	if peak <= 0 {
		peak = points[0].TotalEquity
	}
	curDD := 0
	for _, pt := range points {
		if pt.TotalEquity >= peak-1e-9 {
			peak = pt.TotalEquity
			curDD = 0
		} else {
			curDD++
			if curDD > out.longestDrawdownDays {
				out.longestDrawdownDays = curDD
			}
		}
	}

	// Daily simple returns (rf = 0, standard for unfunded/margin option overlay backtests
	// where idle cash earns 0% in simulation) and daily USD P&L.
	startIdx := 0
	prevEq := initialEquity
	if prevEq <= 0 {
		prevEq = points[0].TotalEquity
		startIdx = 1
	}
	dailyReturns := make([]float64, 0, len(points))
	dailyPLs := make([]float64, 0, len(points))
	for i := startIdx; i < len(points); i++ {
		eq := points[i].TotalEquity
		if prevEq > 1e-9 {
			dPL := eq - prevEq
			dailyPLs = append(dailyPLs, dPL)
			dailyReturns = append(dailyReturns, dPL/prevEq)
		}
		prevEq = eq
	}

	if n := len(dailyReturns); n >= 2 {
		sum := 0.0
		for _, x := range dailyReturns {
			sum += x
		}
		mean := sum / float64(n)

		varSq := 0.0
		downsideSq := 0.0
		for _, x := range dailyReturns {
			diff := x - mean
			varSq += diff * diff
			if x < 0 {
				downsideSq += x * x
			}
		}
		std := math.Sqrt(varSq / float64(n-1))
		if std > 1e-12 {
			out.sharpeRatio = math.Round(((mean/std)*math.Sqrt(252.0))*100) / 100
		}
		downsideDev := math.Sqrt(downsideSq / float64(n))
		if downsideDev > 1e-12 {
			out.sortinoRatio = math.Round(((mean/downsideDev)*math.Sqrt(252.0))*100) / 100
		}
	}

	if n := len(dailyPLs); n > 0 {
		sort.Float64s(dailyPLs)
		out.worstDayPL = math.Round(dailyPLs[0]*100) / 100
		tailCount := int(math.Ceil(0.05 * float64(n)))
		if tailCount < 1 {
			tailCount = 1
		}
		if tailCount > n {
			tailCount = n
		}
		tailSum := 0.0
		for i := 0; i < tailCount; i++ {
			tailSum += dailyPLs[i]
		}
		out.cvar95 = math.Round((tailSum/float64(tailCount))*100) / 100
	}

	return out
}

type marginNormalizedMetrics struct {
	requiredCapital float64
	romcPct         float64
	annRoMCPct      float64
	rorcPct         float64
	maxDDMarginPct  float64
	romad           float64
}

func inferExperimentSizingMode(strategies []store.StrategyRecord) string {
	if len(strategies) == 0 {
		return "fixed"
	}
	hasFixed := false
	hasRiskPct := false
	for _, st := range strategies {
		if strings.EqualFold(strings.TrimSpace(st.Spec.Sizing.Mode), "risk_pct") {
			hasRiskPct = true
		} else {
			hasFixed = true
		}
	}
	if hasFixed && hasRiskPct {
		return "mixed"
	}
	if hasRiskPct {
		return "risk_pct"
	}
	return "fixed"
}

func computeTradeGroupRiskUSD(tg store.TradeGroupRecord, openOrder *store.TradeOrderRecord) float64 {
	if openOrder != nil {
		if openOrder.Collateral > 1e-9 {
			return openOrder.Collateral
		}
		if openOrder.MaxLoss > 1e-9 {
			return openOrder.MaxLoss
		}
	}
	if tg.Collateral > 1e-9 {
		return tg.Collateral
	}
	qty := tg.OpenQuantity
	if qty < 1 {
		qty = 1
	}
	return math.Abs(tg.EntryCredit) * float64(qty) * 100.0
}

func computeMaxDrawdownUSDFromPoints(points []store.EquityPointRecord, initialEquity float64) float64 {
	if len(points) == 0 {
		return 0
	}
	peak := initialEquity
	if peak <= 0 {
		peak = points[0].TotalEquity
	}
	maxDD := 0.0
	for _, pt := range points {
		if pt.TotalEquity > peak {
			peak = pt.TotalEquity
		}
		if dd := peak - pt.TotalEquity; dd > maxDD {
			maxDD = dd
		}
	}
	return math.Round(maxDD*100) / 100
}

func computeMarginNormalizedMetrics(netPL, peakCollateral, maxDDUSD float64, tradingDays int, calendarDays float64) marginNormalizedMetrics {
	var out marginNormalizedMetrics
	reqCap := peakCollateral + maxDDUSD
	out.requiredCapital = math.Round(reqCap*100) / 100
	if peakCollateral > 1e-9 {
		romc := (netPL / peakCollateral) * 100.0
		out.romcPct = math.Round(romc*100) / 100
		out.maxDDMarginPct = math.Round(((maxDDUSD/peakCollateral)*100.0)*100) / 100
		if tradingDays > 0 {
			out.annRoMCPct = math.Round((romc*(252.0/float64(tradingDays)))*100) / 100
		} else if calendarDays >= 1 {
			out.annRoMCPct = math.Round((romc*(365.0/calendarDays))*100) / 100
		}
	}
	if reqCap > 1e-9 {
		out.rorcPct = math.Round(((netPL/reqCap)*100.0)*100) / 100
	}
	if maxDDUSD > 1e-9 {
		out.romad = math.Round((netPL/maxDDUSD)*100) / 100
	}
	return out
}

func buildMarginDailyReturns(points []store.EquityPointRecord, initialEquity, peakCollateral float64) map[string]float64 {
	daily := make(map[string]float64, len(points))
	if len(points) == 0 || peakCollateral <= 1e-9 {
		return daily
	}
	prevEq := initialEquity
	startIdx := 0
	if prevEq <= 1e-9 {
		prevEq = points[0].TotalEquity
		startIdx = 1
	}
	for i := startIdx; i < len(points); i++ {
		eq := points[i].TotalEquity
		d := equityPointDate(points[i].Timestamp)
		if d != "" {
			daily[d] = (eq - prevEq) / peakCollateral
		}
		prevEq = eq
	}
	return daily
}

type tradeGroupScalarSummary struct {
	closedTrades int
	wins         int
	losses       int
	winRate      float64
	profitFactor float64
	expectancy   float64
	avgRoRPct    float64
}

func computeTradeGroupScalarSummary(groups []store.TradeGroupRecord, orders []store.TradeOrderRecord) tradeGroupScalarSummary {
	orderByID := make(map[int64]store.TradeOrderRecord, len(orders))
	for _, o := range orders {
		orderByID[o.ID] = o
	}
	var (
		out          tradeGroupScalarSummary
		grossWin     float64
		grossLoss    float64
		settledPLSum float64
		rorPctSum    float64
		rorCount     int
	)
	for _, tg := range groups {
		if !isSettledTradeGroupStatus(tg.Status) {
			continue
		}
		out.closedTrades++
		settledPLSum += tg.RealizedPL
		if tg.RealizedPL > 0 {
			out.wins++
			grossWin += tg.RealizedPL
		} else if tg.RealizedPL < 0 {
			out.losses++
			grossLoss += -tg.RealizedPL
		}
		var openOrd *store.TradeOrderRecord
		if tg.OpenOrderID != nil {
			if eo, ok := orderByID[*tg.OpenOrderID]; ok {
				eoCopy := eo
				openOrd = &eoCopy
			}
		}
		if riskUSD := computeTradeGroupRiskUSD(tg, openOrd); riskUSD > 1e-9 {
			rorPctSum += (tg.RealizedPL / riskUSD) * 100.0
			rorCount++
		}
	}
	if out.closedTrades > 0 {
		out.winRate = math.Round((float64(out.wins)/float64(out.closedTrades))*10000) / 10000
		out.expectancy = math.Round((settledPLSum/float64(out.closedTrades))*100) / 100
	}
	if grossLoss > 0 {
		out.profitFactor = math.Round((grossWin/grossLoss)*100) / 100
	}
	if rorCount > 0 {
		out.avgRoRPct = math.Round((rorPctSum/float64(rorCount))*100) / 100
	}
	return out
}

func computeRiskMetricsFromDailyReturns(
	dailyReturns []float64,
	dailyPLs []float64,
	points []store.EquityPointRecord,
	initialEquity float64,
	annualizedReturnPct float64,
	maxDrawdownPct float64,
) equityRiskMetrics {
	var out equityRiskMetrics
	if maxDrawdownPct > 1e-9 {
		out.calmarRatio = math.Round((annualizedReturnPct/maxDrawdownPct)*100) / 100
	}
	if len(points) > 0 {
		peak := initialEquity
		if peak <= 0 {
			peak = points[0].TotalEquity
		}
		curDD := 0
		for _, pt := range points {
			if pt.TotalEquity >= peak-1e-9 {
				peak = pt.TotalEquity
				curDD = 0
			} else {
				curDD++
				if curDD > out.longestDrawdownDays {
					out.longestDrawdownDays = curDD
				}
			}
		}
	}
	if n := len(dailyReturns); n >= 2 {
		sum := 0.0
		for _, x := range dailyReturns {
			sum += x
		}
		mean := sum / float64(n)
		varSq := 0.0
		downsideSq := 0.0
		for _, x := range dailyReturns {
			diff := x - mean
			varSq += diff * diff
			if x < 0 {
				downsideSq += x * x
			}
		}
		std := math.Sqrt(varSq / float64(n-1))
		if std > 1e-12 {
			out.sharpeRatio = math.Round(((mean/std)*math.Sqrt(252.0))*100) / 100
		}
		downsideDev := math.Sqrt(downsideSq / float64(n))
		if downsideDev > 1e-12 {
			out.sortinoRatio = math.Round(((mean/downsideDev)*math.Sqrt(252.0))*100) / 100
		}
	}
	if n := len(dailyPLs); n > 0 {
		sortedPLs := append([]float64(nil), dailyPLs...)
		sort.Float64s(sortedPLs)
		out.worstDayPL = math.Round(sortedPLs[0]*100) / 100
		tailCount := int(math.Ceil(0.05 * float64(n)))
		if tailCount < 1 {
			tailCount = 1
		}
		if tailCount > n {
			tailCount = n
		}
		tailSum := 0.0
		for i := 0; i < tailCount; i++ {
			tailSum += sortedPLs[i]
		}
		out.cvar95 = math.Round((tailSum/float64(tailCount))*100) / 100
	}
	return out
}

var _ = fmt.Sprintf
