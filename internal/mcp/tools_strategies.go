package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/store"
)

type strategyListOutput struct {
	Strategies []store.StrategyRecord `json:"strategies"`
	Count      int                    `json:"count"`
}

type strategyPerformanceOutput struct {
	Performance []store.StrategyPerformance `json:"performance"`
	Count       int                         `json:"count"`
}

type strategyIDInput struct {
	ID int64 `json:"id" jsonschema:"Strategy ID"`
}

type createStrategyInput struct {
	Name                  string   `json:"name" jsonschema:"Strategy display name"`
	BrokerAccountID       *int64   `json:"broker_account_id,omitempty" jsonschema:"Optional broker account ID (defaults to default broker account)"`
	Structure             string   `json:"structure" jsonschema:"Option structure: csp, cc, bull_put_spread, bear_call_spread, or iron_condor"`
	Symbols               []string `json:"symbols,omitempty" jsonschema:"Underlying ticker symbols (e.g. [\"AAPL\", \"NVDA\"])"`
	MinDTE                int      `json:"min_dte,omitempty" jsonschema:"Minimum days to expiration"`
	MaxDTE                int      `json:"max_dte,omitempty" jsonschema:"Maximum days to expiration"`
	MinDelta              float64  `json:"min_delta,omitempty" jsonschema:"Minimum short leg absolute delta (0..1)"`
	MaxDelta              float64  `json:"max_delta,omitempty" jsonschema:"Maximum short leg absolute delta (0..1)"`
	MinAnnualReturn       float64  `json:"min_annual_return,omitempty" jsonschema:"Minimum annualized return as decimal (e.g. 0.12 for 12%)"`
	PricingMode           string   `json:"pricing_mode,omitempty" jsonschema:"Pricing mode: mid or natural"`
	MinOpenInterest       int      `json:"min_open_interest,omitempty" jsonschema:"Minimum option open interest"`
	MaxSpreadPct          float64  `json:"max_spread_pct,omitempty" jsonschema:"Maximum bid-ask spread percentage as decimal (e.g. 0.10 for 10%)"`
	WingMode              string   `json:"wing_mode,omitempty" jsonschema:"Wing selection mode for spreads/condors: width (uses wing_width) or delta (uses long_min_delta/long_max_delta)"`
	WingWidth             float64  `json:"wing_width,omitempty" jsonschema:"Strike width in USD between short and long legs when wing_mode=width (e.g. 5.0)"`
	LongMinDelta          float64  `json:"long_min_delta,omitempty" jsonschema:"Minimum long leg absolute delta (0..1) when wing_mode=delta"`
	LongMaxDelta          float64  `json:"long_max_delta,omitempty" jsonschema:"Maximum long leg absolute delta (0..1) when wing_mode=delta"`
	AutoCCPositions       bool     `json:"auto_cc_positions,omitempty" jsonschema:"Automatically include held stock positions for covered calls (cc structure only)"`
	FilterByBP            bool     `json:"filter_by_bp,omitempty" jsonschema:"Filter out signals exceeding available option buying power"`
	RankBy                string   `json:"rank_by,omitempty" jsonschema:"Ranking criterion: risk_adjusted, target_fit, pop, or annual_return"`
	Enabled               bool     `json:"enabled,omitempty" jsonschema:"Whether strategy is enabled for scheduled and all-strategy scans"`
	AutoExecute           bool     `json:"auto_execute,omitempty" jsonschema:"WARNING: if true, scan_run and scheduled scans will automatically submit orders (sandbox-only by default)"`
	OrderQuantity         int      `json:"order_quantity,omitempty" jsonschema:"Number of option contracts per order"`
	MaxOpenPositions      int      `json:"max_open_positions,omitempty" jsonschema:"Maximum concurrent open positions for this strategy"`
	MaxOrdersPerRun       int      `json:"max_orders_per_run,omitempty" jsonschema:"Maximum orders placed per scan run"`
	MaxPositionsPerSymbol int      `json:"max_positions_per_symbol,omitempty" jsonschema:"Maximum concurrent open positions per underlying symbol"`
	OrderType             string   `json:"order_type,omitempty" jsonschema:"Entry order type: limit or market"`
	OrderDuration         string   `json:"order_duration,omitempty" jsonschema:"Order duration: day or gtc"`
	RepriceEnabled        bool     `json:"reprice_enabled,omitempty" jsonschema:"Enable automatic limit order repricing for unfilled entry orders"`
	RepriceIntervalSec    int      `json:"reprice_interval_sec,omitempty" jsonschema:"Seconds between reprice attempts (when reprice_enabled=true)"`
	RepriceStep           float64  `json:"reprice_step,omitempty" jsonschema:"Price concession per reprice attempt in per-share USD (e.g. 0.05 = $5 per 100-share contract)"`
	RepriceMaxAttempts    int      `json:"reprice_max_attempts,omitempty" jsonschema:"Maximum reprice attempts (when reprice_enabled=true)"`
	RepriceMaxConcession  float64  `json:"reprice_max_concession,omitempty" jsonschema:"Maximum total price concession in per-share USD (e.g. 0.20 = $20 per 100-share contract)"`
	CancelAfterMin        int      `json:"cancel_after_min,omitempty" jsonschema:"Auto-cancel unfilled entry orders after N minutes (0 disables)"`
	ExitEnabled           bool     `json:"exit_enabled,omitempty" jsonschema:"Enable automated exit rules (take profit / stop loss / exit DTE / exit time)"`
	TakeProfitPct         float64  `json:"take_profit_pct,omitempty" jsonschema:"Take profit threshold as decimal of entry credit (e.g. 0.50 = close at 50% max profit)"`
	StopLossPct           float64  `json:"stop_loss_pct,omitempty" jsonschema:"Stop loss threshold as decimal multiple of entry credit (e.g. 2.0 = stop out at 200% of credit loss)"`
	ExitDTE               int      `json:"exit_dte,omitempty" jsonschema:"Force close when remaining DTE <= this value (0 disables)"`
	ExitTimeET            string   `json:"exit_time_et,omitempty" jsonschema:"Intraday forced-close time in 24h US Eastern HH:MM (e.g. 15:45; empty disables)"`
	ExitOrderType         string   `json:"exit_order_type,omitempty" jsonschema:"Exit order type: limit or market"`
	ORBFilter             string   `json:"orb_filter,omitempty" jsonschema:"Opening Range Breakout filter: none, breakout_up, breakout_down, or inside_range"`
	ORBWindowMin          int      `json:"orb_window_min,omitempty" jsonschema:"ORB window in minutes (default 15)"`
	ScheduleMode          string   `json:"schedule_mode,omitempty" jsonschema:"Schedule mode: manual, interval (uses schedule_interval_min), or fixed_times (uses schedule_fixed_times)"`
	ScheduleIntervalMin   int      `json:"schedule_interval_min,omitempty" jsonschema:"Scan interval in minutes when schedule_mode=interval"`
	ScheduleFixedTimes    []string `json:"schedule_fixed_times,omitempty" jsonschema:"Fixed scan times in 24h US Eastern HH:MM when schedule_mode=fixed_times (e.g. [\"09:45\", \"14:30\"])"`
	MarketOpenOffsetMin   int      `json:"market_open_offset_min,omitempty" jsonschema:"Minutes after 09:30 ET before interval scans begin"`
	MarketCloseOffsetMin  int      `json:"market_close_offset_min,omitempty" jsonschema:"Minutes before 16:00 ET to stop interval scans"`
}

var strategyEnumConstraints = map[string][]any{
	"structure":       {"csp", "cc", "bull_put_spread", "bear_call_spread", "iron_condor"},
	"pricing_mode":    {"mid", "natural"},
	"wing_mode":       {"width", "delta"},
	"rank_by":         {"risk_adjusted", "target_fit", "pop", "annual_return"},
	"order_type":      {"limit", "market"},
	"order_duration":  {"day", "gtc"},
	"exit_order_type": {"limit", "market"},
	"orb_filter":      {"none", "breakout_up", "breakout_down", "inside_range"},
	"schedule_mode":   {"manual", "interval", "fixed_times"},
}

type updateStrategyInput struct {
	ID int64 `json:"id" jsonschema:"Strategy ID to update"`
	app.StrategyPatch
}

func registerStrategyTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "strategy_list",
		Description: "List all configured option scanning and execution strategies.",
		Annotations: readOnlyAnn("List Strategies", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, strategyListOutput, error) {
		strategies, err := svc.ListStrategies()
		if err != nil {
			return nil, strategyListOutput{}, err
		}
		if strategies == nil {
			strategies = []store.StrategyRecord{}
		}
		return nil, strategyListOutput{Strategies: strategies, Count: len(strategies)}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "strategy_performance",
		Description: "Get aggregated order counts, credit collected, collateral deployed, and estimated ROC per strategy.",
		Annotations: readOnlyAnn("Strategy Performance", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, strategyPerformanceOutput, error) {
		perf, err := svc.GetStrategyPerformance()
		if err != nil {
			return nil, strategyPerformanceOutput{}, err
		}
		if perf == nil {
			perf = []store.StrategyPerformance{}
		}
		return nil, strategyPerformanceOutput{Performance: perf, Count: len(perf)}, nil
	})

	if opts.ReadOnly {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "strategy_create",
		Description: "Create a new option scanning and execution strategy (csp, cc, bull_put_spread, bear_call_spread, or iron_condor). Percentages are decimals (0.12 = 12%), deltas are absolute (0..1), and reprice prices are per-share USD.",
		InputSchema: schemaWithEnums[createStrategyInput](strategyEnumConstraints),
		Annotations: writeAnn("Create Strategy", false, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in createStrategyInput) (*mcp.CallToolResult, store.StrategyRecord, error) {
		created, err := svc.CreateStrategy(store.StrategyRecord{
			Name:                  in.Name,
			BrokerAccountID:       in.BrokerAccountID,
			Structure:             in.Structure,
			Symbols:               in.Symbols,
			MinDTE:                in.MinDTE,
			MaxDTE:                in.MaxDTE,
			MinDelta:              in.MinDelta,
			MaxDelta:              in.MaxDelta,
			MinAnnualReturn:       in.MinAnnualReturn,
			PricingMode:           in.PricingMode,
			MinOpenInterest:       in.MinOpenInterest,
			MaxSpreadPct:          in.MaxSpreadPct,
			WingMode:              in.WingMode,
			WingWidth:             in.WingWidth,
			LongMinDelta:          in.LongMinDelta,
			LongMaxDelta:          in.LongMaxDelta,
			AutoCCPositions:       in.AutoCCPositions,
			FilterByBP:            in.FilterByBP,
			RankBy:                in.RankBy,
			Enabled:               in.Enabled,
			AutoExecute:           in.AutoExecute,
			OrderQuantity:         in.OrderQuantity,
			MaxOpenPositions:      in.MaxOpenPositions,
			MaxOrdersPerRun:       in.MaxOrdersPerRun,
			MaxPositionsPerSymbol: in.MaxPositionsPerSymbol,
			OrderType:             in.OrderType,
			OrderDuration:         in.OrderDuration,
			RepriceEnabled:        in.RepriceEnabled,
			RepriceIntervalSec:    in.RepriceIntervalSec,
			RepriceStep:           in.RepriceStep,
			RepriceMaxAttempts:    in.RepriceMaxAttempts,
			RepriceMaxConcession:  in.RepriceMaxConcession,
			CancelAfterMin:        in.CancelAfterMin,
			ExitEnabled:           in.ExitEnabled,
			TakeProfitPct:         in.TakeProfitPct,
			StopLossPct:           in.StopLossPct,
			ExitDTE:               in.ExitDTE,
			ExitTimeET:            in.ExitTimeET,
			ExitOrderType:         in.ExitOrderType,
			ORBFilter:             in.ORBFilter,
			ORBWindowMin:          in.ORBWindowMin,
			ScheduleMode:          in.ScheduleMode,
			ScheduleIntervalMin:   in.ScheduleIntervalMin,
			ScheduleFixedTimes:    in.ScheduleFixedTimes,
			MarketOpenOffsetMin:   in.MarketOpenOffsetMin,
			MarketCloseOffsetMin:  in.MarketCloseOffsetMin,
		})
		if err != nil {
			return nil, store.StrategyRecord{}, wrapToolError("strategy_create", err)
		}
		return nil, created, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "strategy_update",
		Description: "Partially update an existing strategy. Only provided fields are changed; omitted fields keep their existing values. Percentages are decimals (0.12 = 12%), deltas are absolute (0..1), and reprice prices are per-share USD.",
		InputSchema: schemaWithEnums[updateStrategyInput](strategyEnumConstraints),
		Annotations: writeAnn("Update Strategy", true, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in updateStrategyInput) (*mcp.CallToolResult, store.StrategyRecord, error) {
		updated, err := svc.PatchStrategy(in.ID, in.StrategyPatch)
		if err != nil {
			return nil, store.StrategyRecord{}, wrapToolError("strategy_update", err)
		}
		return nil, updated, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "strategy_delete",
		Description: "Delete a strategy by ID. Does not close existing open positions or trade groups.",
		Annotations: destructiveAnn("Delete Strategy", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in strategyIDInput) (*mcp.CallToolResult, statusOutput, error) {
		if err := svc.DeleteStrategy(in.ID); err != nil {
			return nil, statusOutput{}, wrapToolError("strategy_delete", err)
		}
		return nil, statusOutput{Status: "deleted", Resource: "strategy", ID: in.ID}, nil
	})
}
