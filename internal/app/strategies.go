package app

import (
	"fmt"
	"strings"

	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

// StrategyPatch holds optional fields for partially updating an existing strategy.
type StrategyPatch struct {
	Name                  *string   `json:"name,omitempty" jsonschema:"Strategy display name"`
	BrokerAccountID       *int64    `json:"broker_account_id,omitempty" jsonschema:"Broker account ID to bind this strategy to (call broker_account_list for IDs)"`
	ClearBrokerAccount    bool      `json:"clear_broker_account,omitempty" jsonschema:"Set true to unbind broker_account_id and fall back to the default broker account"`
	Structure             *string   `json:"structure,omitempty" jsonschema:"Option structure: csp, cc, bull_put_spread, bear_call_spread, or iron_condor"`
	Symbols               *[]string `json:"symbols,omitempty" jsonschema:"Underlying ticker symbols (e.g. [\"AAPL\", \"NVDA\"])"`
	MinDTE                *int      `json:"min_dte,omitempty" jsonschema:"Minimum days to expiration"`
	MaxDTE                *int      `json:"max_dte,omitempty" jsonschema:"Maximum days to expiration"`
	MinDelta              *float64  `json:"min_delta,omitempty" jsonschema:"Minimum short leg absolute delta (0..1)"`
	MaxDelta              *float64  `json:"max_delta,omitempty" jsonschema:"Maximum short leg absolute delta (0..1)"`
	MinAnnualReturn       *float64  `json:"min_annual_return,omitempty" jsonschema:"Minimum annualized return as decimal (e.g. 0.12 for 12%)"`
	PricingMode           *string   `json:"pricing_mode,omitempty" jsonschema:"Pricing mode: mid or natural"`
	MinOpenInterest       *int      `json:"min_open_interest,omitempty" jsonschema:"Minimum option open interest"`
	MaxSpreadPct          *float64  `json:"max_spread_pct,omitempty" jsonschema:"Maximum bid-ask spread percentage as decimal (e.g. 0.10 for 10%)"`
	WingMode              *string   `json:"wing_mode,omitempty" jsonschema:"Wing selection mode for spreads/condors: width (uses wing_width) or delta (uses long_min_delta/long_max_delta)"`
	WingWidth             *float64  `json:"wing_width,omitempty" jsonschema:"Strike width in USD between short and long legs when wing_mode=width (e.g. 5.0)"`
	LongMinDelta          *float64  `json:"long_min_delta,omitempty" jsonschema:"Minimum long leg absolute delta (0..1) when wing_mode=delta"`
	LongMaxDelta          *float64  `json:"long_max_delta,omitempty" jsonschema:"Maximum long leg absolute delta (0..1) when wing_mode=delta"`
	AutoCCPositions       *bool     `json:"auto_cc_positions,omitempty" jsonschema:"Automatically include held stock positions for covered calls (cc structure only)"`
	FilterByBP            *bool     `json:"filter_by_bp,omitempty" jsonschema:"Filter out signals exceeding available option buying power"`
	RankBy                *string   `json:"rank_by,omitempty" jsonschema:"Ranking criterion: risk_adjusted, target_fit, pop, or annual_return"`
	Enabled               *bool     `json:"enabled,omitempty" jsonschema:"Whether strategy is enabled for scheduled and all-strategy scans"`
	AutoExecute           *bool     `json:"auto_execute,omitempty" jsonschema:"WARNING: if true, scan_run and scheduled scans will automatically submit orders (sandbox-only by default)"`
	OrderQuantity         *int      `json:"order_quantity,omitempty" jsonschema:"Number of option contracts per order"`
	MaxOpenPositions      *int      `json:"max_open_positions,omitempty" jsonschema:"Maximum concurrent open positions for this strategy"`
	MaxOrdersPerRun       *int      `json:"max_orders_per_run,omitempty" jsonschema:"Maximum orders placed per scan run"`
	MaxPositionsPerSymbol *int      `json:"max_positions_per_symbol,omitempty" jsonschema:"Maximum concurrent open positions per underlying symbol"`
	OrderType             *string   `json:"order_type,omitempty" jsonschema:"Entry order type: limit or market"`
	OrderDuration         *string   `json:"order_duration,omitempty" jsonschema:"Order duration: day or gtc"`
	RepriceEnabled        *bool     `json:"reprice_enabled,omitempty" jsonschema:"Enable automatic limit order repricing for unfilled entry orders"`
	RepriceIntervalSec    *int      `json:"reprice_interval_sec,omitempty" jsonschema:"Seconds between reprice attempts (when reprice_enabled=true)"`
	RepriceStep           *float64  `json:"reprice_step,omitempty" jsonschema:"Price concession per reprice attempt in per-share USD (e.g. 0.05 = $5 per 100-share contract)"`
	RepriceMaxAttempts    *int      `json:"reprice_max_attempts,omitempty" jsonschema:"Maximum reprice attempts (when reprice_enabled=true)"`
	RepriceMaxConcession  *float64  `json:"reprice_max_concession,omitempty" jsonschema:"Maximum total price concession in per-share USD (e.g. 0.20 = $20 per 100-share contract)"`
	CancelAfterMin        *int      `json:"cancel_after_min,omitempty" jsonschema:"Auto-cancel unfilled entry orders after N minutes (0 disables)"`
	ExitEnabled           *bool     `json:"exit_enabled,omitempty" jsonschema:"Enable automated exit monitoring (take profit / stop loss / exit DTE / exit time)"`
	TakeProfitPct         *float64  `json:"take_profit_pct,omitempty" jsonschema:"Take profit threshold as decimal of entry credit (e.g. 0.50 = close at 50% max profit)"`
	StopLossPct           *float64  `json:"stop_loss_pct,omitempty" jsonschema:"Stop loss threshold as decimal multiple of entry credit (e.g. 2.0 = stop out at 200% of credit loss)"`
	ExitDTE               *int      `json:"exit_dte,omitempty" jsonschema:"Force close when remaining DTE <= this value (0 disables)"`
	ExitTimeET            *string   `json:"exit_time_et,omitempty" jsonschema:"Intraday forced-close time in 24h US Eastern HH:MM (e.g. 15:45; empty disables)"`
	ExitOrderType         *string   `json:"exit_order_type,omitempty" jsonschema:"Exit order type: limit or market"`
	ORBFilter             *string   `json:"orb_filter,omitempty" jsonschema:"Opening Range Breakout filter: none, breakout_up, breakout_down, or inside_range"`
	ORBWindowMin          *int      `json:"orb_window_min,omitempty" jsonschema:"Opening Range Breakout window in minutes (default 15)"`
	ScheduleMode          *string   `json:"schedule_mode,omitempty" jsonschema:"Schedule mode: manual, interval (uses schedule_interval_min), or fixed_times (uses schedule_fixed_times)"`
	ScheduleIntervalMin   *int      `json:"schedule_interval_min,omitempty" jsonschema:"Scan interval in minutes when schedule_mode=interval"`
	ScheduleFixedTimes    *[]string `json:"schedule_fixed_times,omitempty" jsonschema:"Fixed scan times in 24h US Eastern HH:MM when schedule_mode=fixed_times (e.g. [\"09:45\", \"14:30\"])"`
	MarketOpenOffsetMin   *int      `json:"market_open_offset_min,omitempty" jsonschema:"Minutes after 09:30 ET before interval scans begin"`
	MarketCloseOffsetMin  *int      `json:"market_close_offset_min,omitempty" jsonschema:"Minutes before 16:00 ET to stop interval scans"`
}

func isValidStructure(s string) bool {
	switch engine.StrategyType(s) {
	case engine.StrategyCSP,
		engine.StrategyCC,
		engine.StrategyBullPutSpread,
		engine.StrategyBearCallSpread,
		engine.StrategyIronCondor:
		return true
	default:
		return false
	}
}

func isValidORBFilter(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "none", "breakout_up", "breakout_down", "inside_range":
		return true
	default:
		return false
	}
}

func validateStrategyInputs(body store.StrategyRecord) string {
	if strings.TrimSpace(body.Name) == "" {
		return "strategy name is required"
	}
	if !isValidStructure(body.Structure) {
		return "unsupported strategy structure"
	}
	if strings.TrimSpace(body.ExitTimeET) != "" {
		if _, _, ok := store.ParseClockHHMM(body.ExitTimeET); !ok {
			return "invalid exit_time_et (expected HH:MM in 24h ET, e.g. 15:45)"
		}
	}
	if !isValidORBFilter(body.ORBFilter) {
		return "invalid orb_filter (expected none, breakout_up, breakout_down, or inside_range)"
	}
	switch strings.ToLower(strings.TrimSpace(body.ScheduleMode)) {
	case "", "manual", "interval", "fixed_times":
	default:
		return "invalid schedule_mode (expected manual, interval, or fixed_times)"
	}
	for _, raw := range body.ScheduleFixedTimes {
		if _, _, ok := store.ParseClockHHMM(raw); !ok {
			return "invalid schedule_fixed_times entry (expected HH:MM in 24h ET, e.g. 10:00)"
		}
	}
	return ""
}

// ListStrategies returns all persisted strategies.
func (s *Service) ListStrategies() ([]store.StrategyRecord, error) {
	return s.store.ListStrategies()
}

// GetStrategy returns a single strategy by ID.
func (s *Service) GetStrategy(id int64) (store.StrategyRecord, error) {
	if id <= 0 {
		return store.StrategyRecord{}, invalidInput("invalid strategy id")
	}
	st, err := s.store.GetStrategy(id)
	if err != nil {
		return store.StrategyRecord{}, err
	}
	if st == nil {
		return store.StrategyRecord{}, ErrNotFound
	}
	return *st, nil
}

// CreateStrategy validates and persists a new strategy.
func (s *Service) CreateStrategy(body store.StrategyRecord) (store.StrategyRecord, error) {
	if msg := validateStrategyInputs(body); msg != "" {
		return store.StrategyRecord{}, invalidInput(msg)
	}
	if body.BrokerAccountID != nil {
		acc, err := s.store.GetBrokerAccount(*body.BrokerAccountID)
		if err != nil {
			return store.StrategyRecord{}, err
		}
		if acc == nil {
			return store.StrategyRecord{}, invalidInput("selected broker account not found")
		}
	}
	created, err := s.store.CreateStrategy(body)
	if err != nil {
		return store.StrategyRecord{}, err
	}
	s.ReconcileRuntime()
	s.publish(TopicStrategies, "created", created.ID, fmt.Sprintf("Created strategy: %s", created.Name))
	return created, nil
}

// UpdateStrategy validates and replaces an existing strategy.
func (s *Service) UpdateStrategy(id int64, body store.StrategyRecord) (store.StrategyRecord, error) {
	if id <= 0 {
		return store.StrategyRecord{}, invalidInput("invalid strategy id")
	}
	if msg := validateStrategyInputs(body); msg != "" {
		return store.StrategyRecord{}, invalidInput(msg)
	}
	if body.BrokerAccountID != nil {
		acc, err := s.store.GetBrokerAccount(*body.BrokerAccountID)
		if err != nil {
			return store.StrategyRecord{}, err
		}
		if acc == nil {
			return store.StrategyRecord{}, invalidInput("selected broker account not found")
		}
	}
	body.ID = id
	updated, err := s.store.UpdateStrategy(body)
	if err != nil {
		return store.StrategyRecord{}, err
	}
	s.ReconcileRuntime()
	s.publish(TopicStrategies, "updated", updated.ID, fmt.Sprintf("Updated strategy: %s", updated.Name))
	return updated, nil
}

// PatchStrategy merges non-nil fields from patch onto an existing strategy and updates it.
func (s *Service) PatchStrategy(id int64, patch StrategyPatch) (store.StrategyRecord, error) {
	existing, err := s.GetStrategy(id)
	if err != nil {
		return store.StrategyRecord{}, err
	}

	if patch.Name != nil {
		existing.Name = *patch.Name
	}
	if patch.ClearBrokerAccount {
		existing.BrokerAccountID = nil
	} else if patch.BrokerAccountID != nil {
		v := *patch.BrokerAccountID
		existing.BrokerAccountID = &v
	}
	if patch.Structure != nil {
		existing.Structure = *patch.Structure
	}
	if patch.Symbols != nil {
		existing.Symbols = *patch.Symbols
	}
	if patch.MinDTE != nil {
		existing.MinDTE = *patch.MinDTE
	}
	if patch.MaxDTE != nil {
		existing.MaxDTE = *patch.MaxDTE
	}
	if patch.MinDelta != nil {
		existing.MinDelta = *patch.MinDelta
	}
	if patch.MaxDelta != nil {
		existing.MaxDelta = *patch.MaxDelta
	}
	if patch.MinAnnualReturn != nil {
		existing.MinAnnualReturn = *patch.MinAnnualReturn
	}
	if patch.PricingMode != nil {
		existing.PricingMode = *patch.PricingMode
	}
	if patch.MinOpenInterest != nil {
		existing.MinOpenInterest = *patch.MinOpenInterest
	}
	if patch.MaxSpreadPct != nil {
		existing.MaxSpreadPct = *patch.MaxSpreadPct
	}
	if patch.WingMode != nil {
		existing.WingMode = *patch.WingMode
	}
	if patch.WingWidth != nil {
		existing.WingWidth = *patch.WingWidth
	}
	if patch.LongMinDelta != nil {
		existing.LongMinDelta = *patch.LongMinDelta
	}
	if patch.LongMaxDelta != nil {
		existing.LongMaxDelta = *patch.LongMaxDelta
	}
	if patch.AutoCCPositions != nil {
		existing.AutoCCPositions = *patch.AutoCCPositions
	}
	if patch.FilterByBP != nil {
		existing.FilterByBP = *patch.FilterByBP
	}
	if patch.RankBy != nil {
		existing.RankBy = *patch.RankBy
	}
	if patch.Enabled != nil {
		existing.Enabled = *patch.Enabled
	}
	if patch.AutoExecute != nil {
		existing.AutoExecute = *patch.AutoExecute
	}
	if patch.OrderQuantity != nil {
		existing.OrderQuantity = *patch.OrderQuantity
	}
	if patch.MaxOpenPositions != nil {
		existing.MaxOpenPositions = *patch.MaxOpenPositions
	}
	if patch.MaxOrdersPerRun != nil {
		existing.MaxOrdersPerRun = *patch.MaxOrdersPerRun
	}
	if patch.MaxPositionsPerSymbol != nil {
		existing.MaxPositionsPerSymbol = *patch.MaxPositionsPerSymbol
	}
	if patch.OrderType != nil {
		existing.OrderType = *patch.OrderType
	}
	if patch.OrderDuration != nil {
		existing.OrderDuration = *patch.OrderDuration
	}
	if patch.RepriceEnabled != nil {
		existing.RepriceEnabled = *patch.RepriceEnabled
	}
	if patch.RepriceIntervalSec != nil {
		existing.RepriceIntervalSec = *patch.RepriceIntervalSec
	}
	if patch.RepriceStep != nil {
		existing.RepriceStep = *patch.RepriceStep
	}
	if patch.RepriceMaxAttempts != nil {
		existing.RepriceMaxAttempts = *patch.RepriceMaxAttempts
	}
	if patch.RepriceMaxConcession != nil {
		existing.RepriceMaxConcession = *patch.RepriceMaxConcession
	}
	if patch.CancelAfterMin != nil {
		existing.CancelAfterMin = *patch.CancelAfterMin
	}
	if patch.ExitEnabled != nil {
		existing.ExitEnabled = *patch.ExitEnabled
	}
	if patch.TakeProfitPct != nil {
		existing.TakeProfitPct = *patch.TakeProfitPct
	}
	if patch.StopLossPct != nil {
		existing.StopLossPct = *patch.StopLossPct
	}
	if patch.ExitDTE != nil {
		existing.ExitDTE = *patch.ExitDTE
	}
	if patch.ExitTimeET != nil {
		existing.ExitTimeET = *patch.ExitTimeET
	}
	if patch.ExitOrderType != nil {
		existing.ExitOrderType = *patch.ExitOrderType
	}
	if patch.ORBFilter != nil {
		existing.ORBFilter = *patch.ORBFilter
	}
	if patch.ORBWindowMin != nil {
		existing.ORBWindowMin = *patch.ORBWindowMin
	}
	if patch.ScheduleMode != nil {
		existing.ScheduleMode = *patch.ScheduleMode
	}
	if patch.ScheduleIntervalMin != nil {
		existing.ScheduleIntervalMin = *patch.ScheduleIntervalMin
	}
	if patch.ScheduleFixedTimes != nil {
		existing.ScheduleFixedTimes = *patch.ScheduleFixedTimes
	}
	if patch.MarketOpenOffsetMin != nil {
		existing.MarketOpenOffsetMin = *patch.MarketOpenOffsetMin
	}
	if patch.MarketCloseOffsetMin != nil {
		existing.MarketCloseOffsetMin = *patch.MarketCloseOffsetMin
	}

	return s.UpdateStrategy(id, existing)
}

// DeleteStrategy removes a strategy by ID.
func (s *Service) DeleteStrategy(id int64) error {
	if id <= 0 {
		return invalidInput("invalid strategy id")
	}
	if err := s.store.DeleteStrategy(id); err != nil {
		return err
	}
	s.ReconcileRuntime()
	s.publish(TopicStrategies, "deleted", id, fmt.Sprintf("Deleted strategy #%d", id))
	return nil
}

// GetStrategyPerformance returns aggregated order/credit/collateral performance per strategy.
func (s *Service) GetStrategyPerformance() ([]store.StrategyPerformance, error) {
	return s.store.GetStrategyPerformance()
}
