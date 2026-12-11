package app

import (
	"strings"

	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

// StrategyPatch holds optional fields for partially updating an existing strategy.
type StrategyPatch struct {
	Name                  *string   `json:"name,omitempty"`
	BrokerAccountID       *int64    `json:"broker_account_id,omitempty"`
	ClearBrokerAccount    bool      `json:"clear_broker_account,omitempty"`
	Structure             *string   `json:"structure,omitempty"`
	Symbols               *[]string `json:"symbols,omitempty"`
	MinDTE                *int      `json:"min_dte,omitempty"`
	MaxDTE                *int      `json:"max_dte,omitempty"`
	MinDelta              *float64  `json:"min_delta,omitempty"`
	MaxDelta              *float64  `json:"max_delta,omitempty"`
	MinAnnualReturn       *float64  `json:"min_annual_return,omitempty"`
	PricingMode           *string   `json:"pricing_mode,omitempty"`
	MinOpenInterest       *int      `json:"min_open_interest,omitempty"`
	MaxSpreadPct          *float64  `json:"max_spread_pct,omitempty"`
	WingMode              *string   `json:"wing_mode,omitempty"`
	WingWidth             *float64  `json:"wing_width,omitempty"`
	LongMinDelta          *float64  `json:"long_min_delta,omitempty"`
	LongMaxDelta          *float64  `json:"long_max_delta,omitempty"`
	AutoCCPositions       *bool     `json:"auto_cc_positions,omitempty"`
	FilterByBP            *bool     `json:"filter_by_bp,omitempty"`
	RankBy                *string   `json:"rank_by,omitempty"`
	Enabled               *bool     `json:"enabled,omitempty"`
	AutoExecute           *bool     `json:"auto_execute,omitempty"`
	OrderQuantity         *int      `json:"order_quantity,omitempty"`
	MaxOpenPositions      *int      `json:"max_open_positions,omitempty"`
	MaxOrdersPerRun       *int      `json:"max_orders_per_run,omitempty"`
	MaxPositionsPerSymbol *int      `json:"max_positions_per_symbol,omitempty"`
	OrderType             *string   `json:"order_type,omitempty"`
	OrderDuration         *string   `json:"order_duration,omitempty"`
	RepriceEnabled        *bool     `json:"reprice_enabled,omitempty"`
	RepriceIntervalSec    *int      `json:"reprice_interval_sec,omitempty"`
	RepriceStep           *float64  `json:"reprice_step,omitempty"`
	RepriceMaxAttempts    *int      `json:"reprice_max_attempts,omitempty"`
	RepriceMaxConcession  *float64  `json:"reprice_max_concession,omitempty"`
	CancelAfterMin        *int      `json:"cancel_after_min,omitempty"`
	ExitEnabled           *bool     `json:"exit_enabled,omitempty"`
	TakeProfitPct         *float64  `json:"take_profit_pct,omitempty"`
	StopLossPct           *float64  `json:"stop_loss_pct,omitempty"`
	ExitDTE               *int      `json:"exit_dte,omitempty"`
	ExitTimeET            *string   `json:"exit_time_et,omitempty"`
	ExitOrderType         *string   `json:"exit_order_type,omitempty"`
	ORBFilter             *string   `json:"orb_filter,omitempty"`
	ORBWindowMin          *int      `json:"orb_window_min,omitempty"`
	ScheduleMode          *string   `json:"schedule_mode,omitempty"`
	ScheduleIntervalMin   *int      `json:"schedule_interval_min,omitempty"`
	ScheduleFixedTimes    *[]string `json:"schedule_fixed_times,omitempty"`
	MarketOpenOffsetMin   *int      `json:"market_open_offset_min,omitempty"`
	MarketCloseOffsetMin  *int      `json:"market_close_offset_min,omitempty"`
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
	return nil
}

// GetStrategyPerformance returns aggregated order/credit/collateral performance per strategy.
func (s *Service) GetStrategyPerformance() ([]store.StrategyPerformance, error) {
	return s.store.GetStrategyPerformance()
}
