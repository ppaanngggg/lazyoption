package engine

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"lazyoption/internal/domain"
	"lazyoption/internal/marketclock"
)

// StrategySpec is the declarative specification for an option strategy.
// Each concept belongs to exactly one layer with zero outer-override semantics.
type StrategySpec struct {
	Symbols          []string        `json:"symbols"`
	Schedule         ScheduleSpec    `json:"schedule"`
	Filters          []FilterSpec    `json:"filters,omitempty"`
	Legs             []LegSpec       `json:"legs"`
	Constraints      CandidatePolicy `json:"constraints"`
	Sizing           SizingSpec      `json:"sizing"`
	Entry            EntrySpec       `json:"entry"`
	Exits            []ExitRuleSpec  `json:"exits,omitempty"`
	MaxOpenPositions int             `json:"max_open_positions,omitempty"`
}

// PortfolioRiskSpec defines cross-strategy position and trade caps owned by a
// BrokerAccount (live/paper) or Experiment (backtest).
type PortfolioRiskSpec struct {
	MaxOpenPositions int `json:"max_open_positions,omitempty"`
	MaxTradesPerDay  int `json:"max_trades_per_day,omitempty"`
}

// TimeWindow restricts intraday execution to [Start, End] in 24h US Eastern HH:MM.
type TimeWindow struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// ScheduleSpec defines when a strategy scans for signals.
type ScheduleSpec struct {
	Mode           string      `json:"mode"` // "fixed_times" | "interval"
	FixedTimes     []string    `json:"fixed_times,omitempty"`
	IntervalMin    int         `json:"interval_min,omitempty"`
	EntryWindow    *TimeWindow `json:"entry_window,omitempty"`
	Weekdays       []int       `json:"weekdays,omitempty"`        // 1=Mon .. 5=Fri (empty = all weekdays)
	BlackoutEvents []string    `json:"blackout_events,omitempty"` // event types whose dates cannot overlap [entry, latest leg expiration] (currently "FOMC")
}

// FilterSpec configures a single strategy-level market regime gate.
type FilterSpec struct {
	Type      string  `json:"type"` // "orb" | "trend" | "gap" | "vol_regime" | "intraday_momentum"
	WindowMin int     `json:"window_min,omitempty"`
	Mode      string  `json:"mode,omitempty"`      // orb: "breakout_up" | "breakout_down" | "inside_range"
	Indicator string  `json:"indicator,omitempty"` // trend: "vwap"
	Relation  string  `json:"relation,omitempty"`  // trend: "above" | "below"
	Metric    string  `json:"metric,omitempty"`    // vol_regime: "atm_iv" | "expected_move_pct"; intraday_momentum: "session_move_pct" | "rolling_return_pct" | "range_to_em"
	Min       float64 `json:"min,omitempty"`
	Max       float64 `json:"max,omitempty"`
	HasMin    bool    `json:"has_min,omitempty"`
	HasMax    bool    `json:"has_max,omitempty"`

	// Optional absolute fractional distance bounds from VWAP for trend filters
	// (e.g. 0.005 = 0.5% away from VWAP). Omitted/disabled bounds preserve legacy behavior.
	MinDistance    float64 `json:"min_distance,omitempty"`
	MaxDistance    float64 `json:"max_distance,omitempty"`
	HasMinDistance bool    `json:"has_min_distance,omitempty"`
	HasMaxDistance bool    `json:"has_max_distance,omitempty"`
}

// DTERange defines inclusive [Min, Max] days-to-expiration for a single leg.
type DTERange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// LegSelector defines how a leg selects its strike from the option chain.
type LegSelector struct {
	Mode         string  `json:"mode"` // "delta" | "atm" | "offset_from" | "delta_from"
	MinDelta     float64 `json:"min_delta,omitempty"`
	MaxDelta     float64 `json:"max_delta,omitempty"`
	AnchorLegID  string  `json:"anchor_leg_id,omitempty"`
	StrikeOffset float64 `json:"strike_offset,omitempty"` // signed USD offset from anchor strike (e.g. -5 or +5)
	MaxTolerance float64 `json:"max_tolerance,omitempty"` // max allowed |actualOffset - StrikeOffset|; 0 = exact
}

// LegLiquidity defines per-leg quote quality requirements.
type LegLiquidity struct {
	MaxSpreadPct float64 `json:"max_spread_pct,omitempty"` // relative (ask-bid)/mid
	MaxSpreadAbs float64 `json:"max_spread_abs,omitempty"` // absolute (ask-bid) in USD per share
	MinVolume    int64   `json:"min_volume,omitempty"`
}

// LegSpec declares a single option leg in a strategy blueprint.
type LegSpec struct {
	ID        string       `json:"id"`
	Side      string       `json:"side"`  // "sell" | "buy"
	Right     string       `json:"right"` // "put" | "call"
	QtyRatio  int          `json:"qty_ratio,omitempty"`
	DTE       DTERange     `json:"dte"`
	Selector  LegSelector  `json:"selector"`
	Liquidity LegLiquidity `json:"liquidity,omitempty"`
}

// CandidatePolicy defines combination-level filtering and ranking in internal/engine.
type CandidatePolicy struct {
	MinNetCredit     float64 `json:"min_net_credit,omitempty"`      // per-share USD (credit strategies)
	MaxNetDebit      float64 `json:"max_net_debit,omitempty"`       // per-share USD (debit strategies, positive)
	MinCreditToWidth float64 `json:"min_credit_to_width,omitempty"` // net_credit / max_wing_width
	MinAnnualReturn  float64 `json:"min_annual_return,omitempty"`
	MinPOP           float64 `json:"min_pop,omitempty"`
	AboveCostBasis   bool    `json:"above_cost_basis,omitempty" jsonschema:"Covered Call only: require call strike >= the target account's average share cost basis (enforced per account in executor)."`
	RankBy           RankBy  `json:"rank_by,omitempty"`
}

// SizingSpec defines single-strategy position sizing evaluated in internal/executor.
type SizingSpec struct {
	Mode     string  `json:"mode"` // "fixed" | "risk_pct"
	Quantity int     `json:"quantity,omitempty"`
	RiskPct  float64 `json:"risk_pct,omitempty"` // decimal fraction of account equity (e.g. 0.01 = 1%)
	MinQty   int     `json:"min_qty,omitempty"`
	MaxQty   int     `json:"max_qty,omitempty"`
}

// EntrySpec defines entry order parameters evaluated in internal/executor.
type EntrySpec struct {
	OrderType        string        `json:"order_type"`     // "limit" | "market"
	ValuationMode    ValuationMode `json:"valuation_mode"` // "mid" | "natural" (scan-time signal valuation; default mid)
	PriceConcession  float64       `json:"price_concession,omitempty" jsonschema:"Optional fraction in [0, 1] shifting a limit entry price from mid toward natural (0 = exact mid, 0.5 = halfway between mid and natural, 1 = natural). Requires order_type=limit."`
	CancelAfterMin   int           `json:"cancel_after_min,omitempty"`
	FallbackToMarket bool          `json:"fallback_to_market,omitempty" jsonschema:"When true and a limit entry order expires at cancel_after_min, automatically cancel the resting order and submit a market order for any remaining unfilled quantity. Requires order_type=limit and cancel_after_min > 0."`
}

// ExitTrigger defines when an ExitRuleSpec fires.
type ExitTrigger struct {
	Type                 string  `json:"type"` // "profit_pct" | "loss_pct" | "trailing_stop" | "breakeven" | "underlying_breach" | "short_delta_gte" | "time_before_close" | "dte_lte"
	Value                float64 `json:"value"`
	ArmAt                float64 `json:"arm_at,omitempty"` // profit_pct threshold to arm trailing_stop / breakeven
	Buffer               float64 `json:"buffer,omitempty"` // USD buffer for underlying_breach (positive = trigger before strike)
	OnlyWithinMinOfClose float64 `json:"only_within_min_of_close,omitempty" jsonschema:"Optional EOD gate (1..389 minutes before NYSE session close on expiration day): when > 0, this exit rule is only evaluated during the final N minutes before close (e.g. conditional pin-risk guard). Cannot be combined with type=time_before_close."`
}

// ExitRuleSpec defines a self-contained whole-group exit rule with its own explicit OrderType.
type ExitRuleSpec struct {
	Name      string      `json:"name,omitempty"`
	Trigger   ExitTrigger `json:"trigger"`
	OrderType string      `json:"order_type"` // REQUIRED: "limit" | "market" (no outer default override)
}

// NormalizeSpec fills canonical defaults and trims/lowercases enum fields without altering semantics.
func NormalizeSpec(spec StrategySpec) StrategySpec {
	out := spec
	if len(spec.Symbols) > 0 {
		seen := make(map[string]struct{}, len(spec.Symbols))
		syms := make([]string, 0, len(spec.Symbols))
		for _, raw := range spec.Symbols {
			clean := strings.ToUpper(strings.TrimSpace(raw))
			if clean == "" {
				continue
			}
			if _, ok := seen[clean]; ok {
				continue
			}
			seen[clean] = struct{}{}
			syms = append(syms, clean)
		}
		out.Symbols = syms
	}

	out.Schedule.Mode = strings.ToLower(strings.TrimSpace(out.Schedule.Mode))
	if out.Schedule.Mode == "" {
		if out.Schedule.IntervalMin > 0 && len(out.Schedule.FixedTimes) == 0 {
			out.Schedule.Mode = "interval"
		} else {
			out.Schedule.Mode = "fixed_times"
			if len(out.Schedule.FixedTimes) == 0 {
				out.Schedule.FixedTimes = []string{"10:00"}
			}
		}
	}
	if out.Schedule.Mode == "interval" && out.Schedule.IntervalMin <= 0 {
		out.Schedule.IntervalMin = 15
	}
	if len(spec.Schedule.FixedTimes) > 0 {
		times := make([]string, 0, len(spec.Schedule.FixedTimes))
		for _, t := range spec.Schedule.FixedTimes {
			if clean := normalizeClockHHMM(t); clean != "" {
				times = append(times, clean)
			}
		}
		out.Schedule.FixedTimes = times
	}
	if spec.Schedule.EntryWindow != nil {
		ew := TimeWindow{
			Start: normalizeClockHHMM(spec.Schedule.EntryWindow.Start),
			End:   normalizeClockHHMM(spec.Schedule.EntryWindow.End),
		}
		if ew.Start == "" && ew.End == "" {
			out.Schedule.EntryWindow = nil
		} else {
			out.Schedule.EntryWindow = &ew
		}
	}

	if len(spec.Schedule.BlackoutEvents) > 0 {
		seen := make(map[string]struct{}, len(spec.Schedule.BlackoutEvents))
		events := make([]string, 0, len(spec.Schedule.BlackoutEvents))
		for _, raw := range spec.Schedule.BlackoutEvents {
			ev := strings.ToUpper(strings.TrimSpace(raw))
			if ev == "" {
				continue
			}
			if _, dup := seen[ev]; dup {
				continue
			}
			seen[ev] = struct{}{}
			events = append(events, ev)
		}
		if len(events) > 0 {
			out.Schedule.BlackoutEvents = events
		} else {
			out.Schedule.BlackoutEvents = nil
		}
	}

	if len(spec.Filters) > 0 {
		filters := make([]FilterSpec, len(spec.Filters))
		for i, f := range spec.Filters {
			f.Type = strings.ToLower(strings.TrimSpace(f.Type))
			f.Mode = strings.ToLower(strings.TrimSpace(f.Mode))
			f.Indicator = strings.ToLower(strings.TrimSpace(f.Indicator))
			f.Relation = strings.ToLower(strings.TrimSpace(f.Relation))
			f.Metric = strings.ToLower(strings.TrimSpace(f.Metric))
			if f.Type == "orb" && f.WindowMin <= 0 {
				f.WindowMin = 30
			}
			if f.Type == "intraday_momentum" && f.Metric == "rolling_return_pct" && f.WindowMin <= 0 {
				f.WindowMin = 30
			}
			if f.Min != 0 {
				f.HasMin = true
			}
			if f.Max != 0 {
				f.HasMax = true
			}
			if f.MinDistance != 0 {
				f.HasMinDistance = true
			}
			if f.MaxDistance != 0 {
				f.HasMaxDistance = true
			}
			filters[i] = f
		}
		out.Filters = filters
	}

	if len(spec.Legs) > 0 {
		legs := make([]LegSpec, len(spec.Legs))
		for i, l := range spec.Legs {
			l.ID = strings.TrimSpace(l.ID)
			if l.ID == "" {
				l.ID = fmt.Sprintf("leg_%d", i+1)
			}
			l.Side = strings.ToLower(strings.TrimSpace(l.Side))
			l.Right = strings.ToLower(strings.TrimSpace(l.Right))
			if l.QtyRatio <= 0 {
				l.QtyRatio = 1
			}
			l.Selector.Mode = strings.ToLower(strings.TrimSpace(l.Selector.Mode))
			l.Selector.AnchorLegID = strings.TrimSpace(l.Selector.AnchorLegID)
			legs[i] = l
		}
		out.Legs = legs
	}

	if out.Constraints.RankBy == "" {
		out.Constraints.RankBy = RankRiskAdjusted
	} else {
		out.Constraints.RankBy = RankBy(strings.ToLower(strings.TrimSpace(string(out.Constraints.RankBy))))
	}

	out.Sizing.Mode = strings.ToLower(strings.TrimSpace(out.Sizing.Mode))
	if out.Sizing.Mode == "" {
		out.Sizing.Mode = "fixed"
	}
	if out.Sizing.Mode == "fixed" && out.Sizing.Quantity <= 0 {
		out.Sizing.Quantity = 1
	}

	out.Entry.OrderType = strings.ToLower(strings.TrimSpace(out.Entry.OrderType))
	if out.Entry.OrderType == "" {
		out.Entry.OrderType = "limit"
	}
	out.Entry.ValuationMode = ValuationMode(strings.ToLower(strings.TrimSpace(string(out.Entry.ValuationMode))))
	if out.Entry.ValuationMode == "" {
		out.Entry.ValuationMode = ValuationMid
	}

	if len(spec.Exits) > 0 {
		exits := make([]ExitRuleSpec, len(spec.Exits))
		for i, ex := range spec.Exits {
			ex.Name = strings.TrimSpace(ex.Name)
			ex.Trigger.Type = strings.ToLower(strings.TrimSpace(ex.Trigger.Type))
			ex.OrderType = strings.ToLower(strings.TrimSpace(ex.OrderType))
			exits[i] = ex
		}
		out.Exits = exits
	}

	return out
}

// ValidateSpec validates a StrategySpec against all strategy invariants.
func ValidateSpec(spec StrategySpec) error {
	spec = NormalizeSpec(spec)

	if len(spec.Legs) == 0 {
		return fmt.Errorf("at least one leg is required")
	}

	// Validate Schedule
	switch spec.Schedule.Mode {
	case "fixed_times", "interval":
	default:
		return fmt.Errorf("invalid schedule.mode %q (expected fixed_times or interval)", spec.Schedule.Mode)
	}
	if spec.Schedule.Mode == "fixed_times" && len(spec.Schedule.FixedTimes) == 0 {
		return fmt.Errorf("schedule.fixed_times is required when schedule.mode is fixed_times")
	}
	for _, ft := range spec.Schedule.FixedTimes {
		if _, err := parseHHMMMinutes(ft); err != nil {
			return fmt.Errorf("invalid schedule.fixed_times entry %q: %w", ft, err)
		}
	}
	if spec.Schedule.Mode == "interval" && spec.Schedule.IntervalMin <= 0 {
		return fmt.Errorf("schedule.interval_min must be > 0")
	}
	var ewStart, ewEnd int
	if spec.Schedule.EntryWindow != nil {
		var err error
		ewStart, err = parseHHMMMinutes(spec.Schedule.EntryWindow.Start)
		if err != nil {
			return fmt.Errorf("invalid schedule.entry_window.start: %w", err)
		}
		ewEnd, err = parseHHMMMinutes(spec.Schedule.EntryWindow.End)
		if err != nil {
			return fmt.Errorf("invalid schedule.entry_window.end: %w", err)
		}
		if ewEnd <= ewStart {
			return fmt.Errorf("schedule.entry_window.end (%s) must be after start (%s)", spec.Schedule.EntryWindow.End, spec.Schedule.EntryWindow.Start)
		}
	}
	for _, wd := range spec.Schedule.Weekdays {
		if wd < 1 || wd > 5 {
			return fmt.Errorf("invalid schedule.weekdays value %d (expected 1=Mon..5=Fri)", wd)
		}
	}
	for _, ev := range spec.Schedule.BlackoutEvents {
		if !marketclock.IsSupportedEventType(ev) {
			return fmt.Errorf("unsupported schedule.blackout_events entry %q (supported: %s)", ev, strings.Join(marketclock.SupportedEventTypes(), ", "))
		}
	}

	// Validate Filters
	for i, f := range spec.Filters {
		if f.Type != "trend" && (f.HasMinDistance || f.HasMaxDistance || f.MinDistance != 0 || f.MaxDistance != 0) {
			return fmt.Errorf("filters[%d]: min_distance/max_distance are only supported for trend filters", i)
		}
		switch f.Type {
		case "orb":
			if f.WindowMin <= 0 || f.WindowMin > 390 {
				return fmt.Errorf("filters[%d]: orb window_min must be 1..390", i)
			}
			switch f.Mode {
			case "breakout_up", "breakout_down", "inside_range":
			default:
				return fmt.Errorf("filters[%d]: invalid orb mode %q", i, f.Mode)
			}
		case "trend":
			switch f.Indicator {
			case "vwap":
				for _, sym := range spec.Symbols {
					if domain.IsIndexSymbol(sym) {
						return fmt.Errorf("filters[%d]: trend indicator vwap is not supported for index symbol %s (indices have no trading volume)", i, sym)
					}
				}
			default:
				return fmt.Errorf("filters[%d]: invalid trend indicator %q (expected vwap)", i, f.Indicator)
			}
			switch f.Relation {
			case "above", "below":
			default:
				return fmt.Errorf("filters[%d]: invalid trend relation %q (expected above or below)", i, f.Relation)
			}
			if f.MinDistance < 0 || f.MaxDistance < 0 {
				return fmt.Errorf("filters[%d]: trend min_distance/max_distance must be >= 0", i)
			}
			if f.HasMinDistance && f.HasMaxDistance && f.MinDistance > f.MaxDistance {
				return fmt.Errorf("filters[%d]: trend min_distance > max_distance", i)
			}
		case "gap":
			if !f.HasMin && !f.HasMax {
				return fmt.Errorf("filters[%d]: gap filter requires min or max", i)
			}
			if f.HasMin && f.HasMax && f.Min > f.Max {
				return fmt.Errorf("filters[%d]: gap min > max", i)
			}
		case "vol_regime":
			switch f.Metric {
			case "atm_iv", "expected_move_pct":
			default:
				return fmt.Errorf("filters[%d]: invalid vol_regime metric %q (expected atm_iv or expected_move_pct)", i, f.Metric)
			}
			if !f.HasMin && !f.HasMax {
				return fmt.Errorf("filters[%d]: vol_regime filter requires min or max", i)
			}
			if f.HasMin && f.HasMax && f.Min > f.Max {
				return fmt.Errorf("filters[%d]: vol_regime min > max", i)
			}
		case "intraday_momentum":
			switch f.Metric {
			case "session_move_pct", "rolling_return_pct", "range_to_em":
			default:
				return fmt.Errorf("filters[%d]: invalid intraday_momentum metric %q (expected session_move_pct, rolling_return_pct, or range_to_em)", i, f.Metric)
			}
			if f.Metric == "rolling_return_pct" {
				if f.WindowMin < 1 || f.WindowMin > 390 {
					return fmt.Errorf("filters[%d]: intraday_momentum window_min must be 1..390 for rolling_return_pct", i)
				}
			} else if f.WindowMin < 0 || f.WindowMin > 390 {
				return fmt.Errorf("filters[%d]: intraday_momentum window_min must be 0..390", i)
			}
			if !f.HasMin && !f.HasMax {
				return fmt.Errorf("filters[%d]: intraday_momentum filter requires min or max", i)
			}
			if f.HasMin && f.HasMax && f.Min > f.Max {
				return fmt.Errorf("filters[%d]: intraday_momentum min > max", i)
			}
		default:
			return fmt.Errorf("filters[%d]: unsupported filter type %q", i, f.Type)
		}
	}

	// Validate Legs
	legByID := make(map[string]LegSpec, len(spec.Legs))
	for i, l := range spec.Legs {
		if _, dup := legByID[l.ID]; dup {
			return fmt.Errorf("legs[%d]: duplicate leg id %q", i, l.ID)
		}
		if l.Side != "sell" && l.Side != "buy" {
			return fmt.Errorf("legs[%d] (%s): invalid side %q (expected sell or buy)", i, l.ID, l.Side)
		}
		if l.Right != "put" && l.Right != "call" {
			return fmt.Errorf("legs[%d] (%s): invalid right %q (expected put or call)", i, l.ID, l.Right)
		}
		if l.QtyRatio <= 0 {
			return fmt.Errorf("legs[%d] (%s): qty_ratio must be > 0", i, l.ID)
		}
		if l.DTE.Min < 0 || l.DTE.Max < l.DTE.Min {
			return fmt.Errorf("legs[%d] (%s): invalid dte range [%d, %d]", i, l.ID, l.DTE.Min, l.DTE.Max)
		}
		switch l.Selector.Mode {
		case "delta":
			if l.Selector.MinDelta < 0 || l.Selector.MaxDelta > 1 || l.Selector.MinDelta > l.Selector.MaxDelta || l.Selector.MaxDelta <= 0 {
				return fmt.Errorf("legs[%d] (%s): invalid delta range [%.3f, %.3f]", i, l.ID, l.Selector.MinDelta, l.Selector.MaxDelta)
			}
		case "atm":
		case "offset_from":
			if l.Selector.AnchorLegID == "" {
				return fmt.Errorf("legs[%d] (%s): offset_from requires anchor_leg_id", i, l.ID)
			}
			if l.Selector.MaxTolerance < 0 {
				return fmt.Errorf("legs[%d] (%s): max_tolerance must be >= 0", i, l.ID)
			}
		case "delta_from":
			if l.Selector.AnchorLegID == "" {
				return fmt.Errorf("legs[%d] (%s): delta_from requires anchor_leg_id", i, l.ID)
			}
			if l.Selector.MinDelta < 0 || l.Selector.MaxDelta > 1 || l.Selector.MinDelta > l.Selector.MaxDelta || l.Selector.MaxDelta <= 0 {
				return fmt.Errorf("legs[%d] (%s): invalid delta_from range [%.3f, %.3f]", i, l.ID, l.Selector.MinDelta, l.Selector.MaxDelta)
			}
		default:
			return fmt.Errorf("legs[%d] (%s): invalid selector mode %q", i, l.ID, l.Selector.Mode)
		}
		if l.Liquidity.MaxSpreadPct < 0 || l.Liquidity.MaxSpreadAbs < 0 || l.Liquidity.MinVolume < 0 {
			return fmt.Errorf("legs[%d] (%s): liquidity limits must be >= 0", i, l.ID)
		}
		legByID[l.ID] = l
	}
	// Check anchor references and acyclic dependency graph
	for _, l := range spec.Legs {
		if l.Selector.AnchorLegID == "" {
			continue
		}
		visited := map[string]bool{l.ID: true}
		cur := l.Selector.AnchorLegID
		for cur != "" {
			if visited[cur] {
				return fmt.Errorf("leg %q has circular anchor_leg_id dependency", l.ID)
			}
			anchor, ok := legByID[cur]
			if !ok {
				return fmt.Errorf("leg %q references unknown anchor_leg_id %q", l.ID, cur)
			}
			visited[cur] = true
			cur = anchor.Selector.AnchorLegID
		}
	}

	// Validate Constraints
	switch spec.Constraints.RankBy {
	case RankRiskAdjusted, RankTargetFit, RankPOP, RankAnnualReturn:
	default:
		return fmt.Errorf("invalid constraints.rank_by %q", spec.Constraints.RankBy)
	}
	if spec.Constraints.MinNetCredit < 0 || spec.Constraints.MaxNetDebit < 0 || spec.Constraints.MinCreditToWidth < 0 || spec.Constraints.MinPOP < 0 || spec.Constraints.MinPOP > 1 {
		return fmt.Errorf("invalid constraints thresholds")
	}

	// Validate Sizing
	switch spec.Sizing.Mode {
	case "fixed":
		if spec.Sizing.Quantity <= 0 {
			return fmt.Errorf("sizing.quantity must be > 0 for fixed mode")
		}
	case "risk_pct":
		if spec.Sizing.RiskPct <= 0 || spec.Sizing.RiskPct > 1 {
			return fmt.Errorf("sizing.risk_pct must be in (0, 1]")
		}
		if spec.Sizing.MinQty < 0 || (spec.Sizing.MaxQty > 0 && spec.Sizing.MinQty > spec.Sizing.MaxQty) {
			return fmt.Errorf("invalid sizing min_qty/max_qty")
		}
	default:
		return fmt.Errorf("invalid sizing.mode %q (expected fixed or risk_pct)", spec.Sizing.Mode)
	}

	// Validate Entry
	if spec.Entry.OrderType != "limit" && spec.Entry.OrderType != "market" {
		return fmt.Errorf("invalid entry.order_type %q (expected limit or market)", spec.Entry.OrderType)
	}
	if spec.Entry.ValuationMode != ValuationMid && spec.Entry.ValuationMode != ValuationNatural {
		return fmt.Errorf("invalid entry.valuation_mode %q (expected mid or natural)", spec.Entry.ValuationMode)
	}
	if spec.Entry.CancelAfterMin < 0 {
		return fmt.Errorf("entry.cancel_after_min must be >= 0")
	}
	if spec.Entry.PriceConcession < 0 || spec.Entry.PriceConcession > 1 {
		return fmt.Errorf("entry.price_concession must be in [0, 1]")
	}
	if spec.Entry.PriceConcession > 0 && spec.Entry.OrderType != "limit" {
		return fmt.Errorf("entry.price_concession requires entry.order_type=limit")
	}
	if spec.Entry.FallbackToMarket {
		if spec.Entry.OrderType != "limit" {
			return fmt.Errorf("entry.fallback_to_market requires entry.order_type=limit")
		}
		if spec.Entry.CancelAfterMin <= 0 {
			return fmt.Errorf("entry.fallback_to_market requires entry.cancel_after_min > 0")
		}
	}

	// Validate Exits (each rule MUST declare its own explicit order_type)
	maxProfitPct := 100.0
	if spec.IsCreditCapped() {
		maxProfitPct = 1.0
	}
	earliestExitBeforeCloseMin := 0
	for i, ex := range spec.Exits {
		if ex.OrderType != "limit" && ex.OrderType != "market" {
			return fmt.Errorf("exits[%d]: order_type is required and must be limit or market (got %q)", i, ex.OrderType)
		}
		switch ex.Trigger.Type {
		case "profit_pct":
			if ex.Trigger.Value <= 0 || ex.Trigger.Value > maxProfitPct {
				return fmt.Errorf("exits[%d]: profit_pct value must be in (0, %g]", i, maxProfitPct)
			}
		case "loss_pct":
			if ex.Trigger.Value <= 0 {
				return fmt.Errorf("exits[%d]: loss_pct value must be > 0", i)
			}
		case "trailing_stop":
			if ex.Trigger.Value <= 0 || ex.Trigger.Value >= 1 {
				return fmt.Errorf("exits[%d]: trailing_stop drawdown value must be in (0, 1)", i)
			}
			if ex.Trigger.ArmAt < 0 || ex.Trigger.ArmAt > maxProfitPct {
				return fmt.Errorf("exits[%d]: trailing_stop arm_at must be in [0, %g]", i, maxProfitPct)
			}
		case "breakeven":
			if ex.Trigger.ArmAt <= 0 || ex.Trigger.ArmAt > maxProfitPct {
				return fmt.Errorf("exits[%d]: breakeven arm_at must be in (0, %g]", i, maxProfitPct)
			}
		case "underlying_breach":
			// Buffer can be positive (trigger early) or 0 (exact short strike) or negative (allow small breach).
		case "short_delta_gte":
			if ex.Trigger.Value <= 0 || ex.Trigger.Value > 1 {
				return fmt.Errorf("exits[%d]: short_delta_gte value must be in (0, 1]", i)
			}
		case "time_before_close":
			mins := int(math.Round(ex.Trigger.Value))
			if mins <= 0 || mins >= 390 {
				return fmt.Errorf("exits[%d]: time_before_close value must be in 1..389 minutes", i)
			}
			if mins > earliestExitBeforeCloseMin {
				earliestExitBeforeCloseMin = mins
			}
		case "dte_lte":
			if ex.Trigger.Value < 0 {
				return fmt.Errorf("exits[%d]: dte_lte value must be >= 0", i)
			}
		default:
			return fmt.Errorf("exits[%d]: unsupported trigger type %q", i, ex.Trigger.Type)
		}
		if ex.Trigger.OnlyWithinMinOfClose < 0 || ex.Trigger.OnlyWithinMinOfClose > 389 {
			return fmt.Errorf("exits[%d]: only_within_min_of_close must be in 0..389 minutes", i)
		}
		if ex.Trigger.OnlyWithinMinOfClose > 0 && ex.Trigger.Type == "time_before_close" {
			return fmt.Errorf("exits[%d]: only_within_min_of_close cannot be set on time_before_close trigger", i)
		}
	}

	// Decision #6: reject schedule entry times at or after regular close - time_before_close.
	if earliestExitBeforeCloseMin > 0 {
		cutoffMin := 16*60 - earliestExitBeforeCloseMin
		for _, ft := range spec.Schedule.FixedTimes {
			mins, _ := parseHHMMMinutes(ft)
			if mins >= cutoffMin {
				return fmt.Errorf("schedule.fixed_times %q must be strictly earlier than close - time_before_close (%02d:%02d ET)",
					ft, cutoffMin/60, cutoffMin%60)
			}
		}
		if spec.Schedule.EntryWindow != nil && ewEnd >= cutoffMin {
			return fmt.Errorf("schedule.entry_window.end (%s) must be strictly earlier than close - time_before_close (%02d:%02d ET)",
				spec.Schedule.EntryWindow.End, cutoffMin/60, cutoffMin%60)
		}
	}

	if spec.MaxOpenPositions < 0 {
		return fmt.Errorf("max_open_positions must be >= 0")
	}

	return nil
}

// ValidatePortfolioRisk validates a PortfolioRiskSpec.
func ValidatePortfolioRisk(r PortfolioRiskSpec) error {
	if r.MaxOpenPositions < 0 {
		return fmt.Errorf("portfolio risk max_open_positions must be >= 0")
	}
	if r.MaxTradesPerDay < 0 {
		return fmt.Errorf("portfolio risk max_trades_per_day must be >= 0")
	}
	return nil
}

// DTEBounds returns the union [minDTE, maxDTE] across all legs in the spec.
func (s StrategySpec) DTEBounds() (int, int) {
	if len(s.Legs) == 0 {
		return 0, 0
	}
	minDTE := s.Legs[0].DTE.Min
	maxDTE := s.Legs[0].DTE.Max
	for _, l := range s.Legs[1:] {
		if l.DTE.Min < minDTE {
			minDTE = l.DTE.Min
		}
		if l.DTE.Max > maxDTE {
			maxDTE = l.DTE.Max
		}
	}
	return minDTE, maxDTE
}

// HasIntradayPriceExits returns true if any exit rule requires minute-by-minute
// option chain or underlying price evaluation (profit_pct, loss_pct, trailing_stop,
// breakeven, underlying_breach, short_delta_gte). When false, replay can fast-skip
// non-scan, non-time-exit bars.
func (s StrategySpec) HasIntradayPriceExits() bool {
	for _, ex := range s.Exits {
		switch strings.ToLower(strings.TrimSpace(ex.Trigger.Type)) {
		case "profit_pct", "loss_pct", "trailing_stop", "breakeven", "underlying_breach", "short_delta_gte":
			return true
		}
	}
	return false
}

// normalizeClockHHMM trims whitespace and zero-pads valid H:MM clock strings (e.g. "9:45" -> "09:45")
// so lexicographical HH:MM comparisons work reliably, leaving invalid strings untouched for ValidateSpec.
func normalizeClockHHMM(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	parts := strings.Split(s, ":")
	if len(parts) != 2 || len(parts[0]) < 1 || len(parts[0]) > 2 || len(parts[1]) != 2 {
		return s
	}
	for _, ch := range parts[0] + parts[1] {
		if ch < '0' || ch > '9' {
			return s
		}
	}
	h := 0
	for _, ch := range parts[0] {
		h = h*10 + int(ch-'0')
	}
	m := int(parts[1][0]-'0')*10 + int(parts[1][1]-'0')
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return s
	}
	return fmt.Sprintf("%02d:%02d", h, m)
}

// HasUnconditionalIntradayPriceExits returns true if any intraday price exit rule
// requires checking every regular-session bar (either because OnlyWithinMinOfClose <= 0,
// or because trailing_stop / breakeven must track PeakProfitFrac highs across the session).
func (s StrategySpec) HasUnconditionalIntradayPriceExits() bool {
	for _, ex := range s.Exits {
		typ := strings.ToLower(strings.TrimSpace(ex.Trigger.Type))
		if typ == "trailing_stop" || typ == "breakeven" {
			return true
		}
		if ex.Trigger.OnlyWithinMinOfClose > 0 {
			continue
		}
		switch typ {
		case "profit_pct", "loss_pct", "underlying_breach", "short_delta_gte":
			return true
		}
	}
	return false
}

// ConditionalExitWindows returns all unique positive OnlyWithinMinOfClose offsets (in minutes, rounded up).
func (s StrategySpec) ConditionalExitWindows() []int {
	seen := make(map[int]bool)
	var out []int
	for _, ex := range s.Exits {
		if ex.Trigger.OnlyWithinMinOfClose > 0 {
			m := int(math.Ceil(ex.Trigger.OnlyWithinMinOfClose))
			if m > 0 && !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	sort.Ints(out)
	return out
}

// ExitMinutesBeforeClose returns all unique positive time_before_close offsets (in minutes).
func (s StrategySpec) ExitMinutesBeforeClose() []int {
	seen := make(map[int]bool)
	var out []int
	for _, ex := range s.Exits {
		if strings.EqualFold(strings.TrimSpace(ex.Trigger.Type), "time_before_close") {
			m := int(math.Round(ex.Trigger.Value))
			if m > 0 && !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	sort.Ints(out)
	return out
}

// InferStructure derives a concise structure label from the leg blueprint for UI/analytics.
func (s StrategySpec) InferStructure() string {
	n := len(s.Legs)
	if n == 0 {
		return "custom"
	}
	if n == 1 {
		l := s.Legs[0]
		if l.Side == "sell" && l.Right == "put" {
			return "csp"
		}
		if l.Side == "sell" && l.Right == "call" {
			return "cc"
		}
		if l.Side == "buy" && l.Right == "call" {
			return "long_call"
		}
		if l.Side == "buy" && l.Right == "put" {
			return "long_put"
		}
		return "custom"
	}
	if n == 2 {
		a, b := s.Legs[0], s.Legs[1]
		// Cross-DTE calendar/diagonal
		if a.DTE.Min != b.DTE.Min || a.DTE.Max != b.DTE.Max {
			if a.Right == b.Right && a.Side != b.Side {
				return "calendar_spread"
			}
		}
		// Same right, opposite side -> ratio spread/backspread or vertical spread
		if a.Right == b.Right && a.Side != b.Side {
			sellLeg, buyLeg := a, b
			if a.Side == "buy" {
				sellLeg, buyLeg = b, a
			}
			sellQty := sellLeg.QtyRatio
			if sellQty <= 0 {
				sellQty = 1
			}
			buyQty := buyLeg.QtyRatio
			if buyQty <= 0 {
				buyQty = 1
			}
			if buyQty > sellQty {
				return "ratio_backspread"
			}
			if sellQty > buyQty {
				return "ratio_spread"
			}
			if a.Right == "put" {
				// Bull put spread sells higher strike, buys lower strike (offset < 0 or buy delta < sell delta)
				if buyLeg.Selector.Mode == "offset_from" && buyLeg.Selector.StrikeOffset < 0 {
					return "bull_put_spread"
				}
				if buyLeg.Selector.Mode == "offset_from" && buyLeg.Selector.StrikeOffset > 0 {
					return "bear_put_spread"
				}
				if sellLeg.Selector.Mode == "offset_from" && sellLeg.Selector.StrikeOffset < 0 {
					return "bear_put_spread"
				}
				if buyLeg.Selector.MaxDelta > 0 && sellLeg.Selector.MaxDelta > 0 && buyLeg.Selector.MaxDelta > sellLeg.Selector.MaxDelta {
					return "bear_put_spread"
				}
				return "bull_put_spread"
			}
			// Call vertical
			if buyLeg.Selector.Mode == "offset_from" && buyLeg.Selector.StrikeOffset > 0 {
				return "bear_call_spread"
			}
			if buyLeg.Selector.Mode == "offset_from" && buyLeg.Selector.StrikeOffset < 0 {
				return "bull_call_spread"
			}
			if sellLeg.Selector.Mode == "offset_from" && sellLeg.Selector.StrikeOffset > 0 {
				return "bull_call_spread"
			}
			if buyLeg.Selector.MaxDelta > 0 && sellLeg.Selector.MaxDelta > 0 && buyLeg.Selector.MaxDelta > sellLeg.Selector.MaxDelta {
				return "bull_call_spread"
			}
			return "bear_call_spread"
		}
		// Short put + short call
		if a.Side == "sell" && b.Side == "sell" && a.Right != b.Right {
			if a.Selector.Mode == "atm" && b.Selector.Mode == "atm" {
				return "straddle"
			}
			return "strangle"
		}
		// Long put + long call
		if a.Side == "buy" && b.Side == "buy" && a.Right != b.Right {
			if a.Selector.Mode == "atm" && b.Selector.Mode == "atm" {
				return "long_straddle"
			}
			return "long_strangle"
		}
	}
	if n == 4 {
		var sp, lp, sc, lc int
		atmShorts := 0
		for _, l := range s.Legs {
			switch {
			case l.Side == "sell" && l.Right == "put":
				sp++
				if l.Selector.Mode == "atm" {
					atmShorts++
				}
			case l.Side == "buy" && l.Right == "put":
				lp++
			case l.Side == "sell" && l.Right == "call":
				sc++
				if l.Selector.Mode == "atm" {
					atmShorts++
				}
			case l.Side == "buy" && l.Right == "call":
				lc++
			}
		}
		if sp == 1 && lp == 1 && sc == 1 && lc == 1 {
			if atmShorts == 2 {
				return "iron_butterfly"
			}
			return "iron_condor"
		}
	}
	return "custom"
}

// SupportedStructures returns all canonical option structure identifiers inferred by StrategySpec.InferStructure.
func SupportedStructures() []string {
	return []string{
		"csp", "cc", "bull_put_spread", "bear_call_spread",
		"iron_condor", "iron_butterfly", "strangle", "straddle",
		"long_strangle", "long_straddle", "ratio_spread", "ratio_backspread",
		"bull_call_spread", "bear_put_spread", "calendar_spread",
		"long_call", "long_put", "custom",
	}
}

// IsCreditCapped reports whether the inferred structure has a theoretical maximum profit
// capped at 100% of initial credit (i.e. short-premium structures where profit_pct > 1 is impossible).
func (s StrategySpec) IsCreditCapped() bool {
	switch s.InferStructure() {
	case "csp", "cc", "strangle", "straddle", "bull_put_spread", "bear_call_spread", "iron_condor", "iron_butterfly", "ratio_spread":
		return true
	default:
		return false
	}
}

func parseHHMMMinutes(s string) (int, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, fmt.Errorf("expected HH:MM")
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 23 {
		return 0, fmt.Errorf("invalid hour in %q", s)
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil || m < 0 || m > 59 {
		return 0, fmt.Errorf("invalid minute in %q", s)
	}
	return h*60 + m, nil
}
