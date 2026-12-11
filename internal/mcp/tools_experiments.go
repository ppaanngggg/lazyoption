package mcpserver

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/broker/sim"
	"lazyoption/internal/store"
)

type experimentSummary struct {
	ID                    int64                       `json:"id"`
	Name                  string                      `json:"name"`
	Status                string                      `json:"status"`
	ErrorMsg              string                      `json:"error_msg,omitempty"`
	FromDate              string                      `json:"from_date"`
	ToDate                string                      `json:"to_date"`
	CronSpec              string                      `json:"cron_spec"`
	InitialCash           float64                     `json:"initial_cash"`
	Commission            float64                     `json:"commission"`
	Slippage              float64                     `json:"slippage"`
	FillModel             string                      `json:"fill_model"`
	RiskFreeRate          float64                     `json:"risk_free_rate"`
	StepMode              string                      `json:"step_mode"`
	StrategyIDs           []int64                     `json:"strategy_ids"`
	ElapsedMs             int64                       `json:"elapsed_ms"`
	ScanRuns              int                         `json:"scan_runs"`
	TotalSignals          int                         `json:"total_signals"`
	OrdersPlaced          int                         `json:"orders_placed"`
	OrdersFilled          int                         `json:"orders_filled"`
	OrdersExpired         int                         `json:"orders_expired"`
	Assignments           int                         `json:"assignments"`
	Expirations           int                         `json:"expirations"`
	InitialEquity         float64                     `json:"initial_equity"`
	FinalEquity           float64                     `json:"final_equity"`
	TotalReturnPct        float64                     `json:"total_return_pct"`
	AnnualizedReturnPct   float64                     `json:"annualized_return_pct"`
	MaxDrawdownPct        float64                     `json:"max_drawdown_pct"`
	RealizedPL            float64                     `json:"realized_pl"`
	UnrealizedPL          float64                     `json:"unrealized_pl"`
	TotalCommissions      float64                     `json:"total_commissions"`
	EquityCurvePoints     int                         `json:"equity_curve_points"`
	FinalPositions        []broker.Position           `json:"final_positions"`
	Performance           []store.StrategyPerformance `json:"performance"`
	EquityCurve           []sim.EquityPoint           `json:"equity_curve,omitempty"`
	StrategiesSnapshot    []store.StrategyRecord      `json:"strategies_snapshot,omitempty"`
	CreatedAt             string                      `json:"created_at"`
	FinishedAt            *string                     `json:"finished_at,omitempty"`
}

func summarizeExperiment(exp app.ExperimentDetail, includeCurve, includeSnapshot bool) experimentSummary {
	out := experimentSummary{
		ID:                  exp.ID,
		Name:                exp.Name,
		Status:              exp.Status,
		ErrorMsg:            exp.ErrorMsg,
		FromDate:            exp.FromDate,
		ToDate:              exp.ToDate,
		CronSpec:            exp.CronSpec,
		InitialCash:         exp.InitialCash,
		Commission:          exp.Commission,
		Slippage:            exp.Slippage,
		FillModel:           exp.FillModel,
		RiskFreeRate:        exp.RiskFreeRate,
		StepMode:            exp.StepMode,
		StrategyIDs:         exp.StrategyIDs,
		ElapsedMs:           exp.ElapsedMs,
		ScanRuns:            exp.ScanRuns,
		TotalSignals:        exp.TotalSignals,
		OrdersPlaced:        exp.OrdersPlaced,
		OrdersFilled:        exp.OrdersFilled,
		OrdersExpired:       exp.OrdersExpired,
		Assignments:         exp.Assignments,
		Expirations:         exp.Expirations,
		InitialEquity:       exp.InitialEquity,
		FinalEquity:         exp.FinalEquity,
		TotalReturnPct:      exp.TotalReturnPct,
		AnnualizedReturnPct: exp.AnnualizedReturnPct,
		MaxDrawdownPct:      exp.MaxDrawdownPct,
		RealizedPL:          exp.RealizedPL,
		UnrealizedPL:        exp.UnrealizedPL,
		TotalCommissions:    exp.TotalCommissions,
		EquityCurvePoints:   len(exp.EquityCurve),
		FinalPositions:      exp.FinalPositions,
		Performance:         exp.Performance,
		CreatedAt:           exp.CreatedAt,
		FinishedAt:          exp.FinishedAt,
	}
	if includeCurve {
		out.EquityCurve = exp.EquityCurve
	}
	if includeSnapshot {
		out.StrategiesSnapshot = exp.StrategiesSnapshot
	}
	return out
}

type listExperimentsInput struct {
	Limit  int `json:"limit,omitempty" jsonschema:"Maximum experiments to return (default 20, max 100)"`
	Offset int `json:"offset,omitempty" jsonschema:"Pagination offset"`
}

type listExperimentsOutput struct {
	Experiments []experimentSummary `json:"experiments"`
	Total       int                 `json:"total"`
	Limit       int                 `json:"limit"`
	Offset      int                 `json:"offset"`
	HasMore     bool                `json:"has_more"`
}

type strategySnapshotInput struct {
	ID                    int64    `json:"id,omitempty" jsonschema:"Optional source strategy ID (omit or <=0 for a backtest-only strategy)"`
	Name                  string   `json:"name" jsonschema:"Strategy display name"`
	Structure             string   `json:"structure" jsonschema:"Option structure: csp, cc, bull_put_spread, bear_call_spread, or iron_condor"`
	Symbols               []string `json:"symbols,omitempty" jsonschema:"Underlying ticker symbols (e.g. [\"SPY\", \"QQQ\"])"`
	MinDTE                int      `json:"min_dte,omitempty" jsonschema:"Minimum days to expiration"`
	MaxDTE                int      `json:"max_dte,omitempty" jsonschema:"Maximum days to expiration"`
	MinDelta              float64  `json:"min_delta,omitempty" jsonschema:"Minimum short leg absolute delta (0..1)"`
	MaxDelta              float64  `json:"max_delta,omitempty" jsonschema:"Maximum short leg absolute delta (0..1)"`
	MinAnnualReturn       float64  `json:"min_annual_return,omitempty" jsonschema:"Minimum annualized return as decimal (e.g. 0.12 for 12%)"`
	PricingMode           string   `json:"pricing_mode,omitempty" jsonschema:"Pricing mode: mid or natural"`
	MinOpenInterest       int      `json:"min_open_interest,omitempty" jsonschema:"Minimum option open interest"`
	MaxSpreadPct          float64  `json:"max_spread_pct,omitempty" jsonschema:"Maximum bid-ask spread percentage as decimal (e.g. 0.10 for 10%)"`
	WingMode              string   `json:"wing_mode,omitempty" jsonschema:"Wing selection mode for spreads/condors: width or delta"`
	WingWidth             float64  `json:"wing_width,omitempty" jsonschema:"Strike width in USD between short and long legs when wing_mode=width"`
	LongMinDelta          float64  `json:"long_min_delta,omitempty" jsonschema:"Minimum long leg absolute delta (0..1) when wing_mode=delta"`
	LongMaxDelta          float64  `json:"long_max_delta,omitempty" jsonschema:"Maximum long leg absolute delta (0..1) when wing_mode=delta"`
	AutoCCPositions       bool     `json:"auto_cc_positions,omitempty" jsonschema:"Automatically include held stock positions for covered calls (cc only)"`
	FilterByBP            bool     `json:"filter_by_bp,omitempty" jsonschema:"Filter out signals exceeding available option buying power"`
	RankBy                string   `json:"rank_by,omitempty" jsonschema:"Ranking criterion: risk_adjusted, target_fit, pop, or annual_return"`
	AutoExecute           *bool    `json:"auto_execute,omitempty" jsonschema:"Whether to auto-execute simulated orders in this backtest (defaults to true when omitted)"`
	OrderQuantity         int      `json:"order_quantity,omitempty" jsonschema:"Number of option contracts per order"`
	MaxOpenPositions      int      `json:"max_open_positions,omitempty" jsonschema:"Maximum concurrent open positions for this strategy"`
	MaxOrdersPerRun       int      `json:"max_orders_per_run,omitempty" jsonschema:"Maximum orders placed per scan run"`
	MaxPositionsPerSymbol int      `json:"max_positions_per_symbol,omitempty" jsonschema:"Maximum concurrent open positions per underlying symbol"`
	OrderType             string   `json:"order_type,omitempty" jsonschema:"Entry order type: limit or market"`
	OrderDuration         string   `json:"order_duration,omitempty" jsonschema:"Order duration: day or gtc"`
	RepriceEnabled        bool     `json:"reprice_enabled,omitempty" jsonschema:"Enable automatic limit order repricing for unfilled entry orders"`
	RepriceIntervalSec    int      `json:"reprice_interval_sec,omitempty" jsonschema:"Seconds between reprice attempts"`
	RepriceStep           float64  `json:"reprice_step,omitempty" jsonschema:"Price concession per reprice attempt in per-share USD"`
	RepriceMaxAttempts    int      `json:"reprice_max_attempts,omitempty" jsonschema:"Maximum reprice attempts"`
	RepriceMaxConcession  float64  `json:"reprice_max_concession,omitempty" jsonschema:"Maximum total price concession in per-share USD"`
	CancelAfterMin        int      `json:"cancel_after_min,omitempty" jsonschema:"Auto-cancel unfilled entry orders after N minutes (0 disables)"`
	ExitEnabled           bool     `json:"exit_enabled,omitempty" jsonschema:"Enable automated exit rules (take profit / stop loss / exit DTE / exit time)"`
	TakeProfitPct         float64  `json:"take_profit_pct,omitempty" jsonschema:"Take profit threshold as decimal of entry credit (e.g. 0.50 = 50%)"`
	StopLossPct           float64  `json:"stop_loss_pct,omitempty" jsonschema:"Stop loss threshold as decimal multiple of entry credit (e.g. 2.0 = 200%)"`
	ExitDTE               int      `json:"exit_dte,omitempty" jsonschema:"Force close when remaining DTE <= this value (0 disables)"`
	ExitTimeET            string   `json:"exit_time_et,omitempty" jsonschema:"Intraday forced-close time in 24h US Eastern HH:MM (e.g. 15:45)"`
	ExitOrderType         string   `json:"exit_order_type,omitempty" jsonschema:"Exit order type: limit or market"`
	ORBFilter             string   `json:"orb_filter,omitempty" jsonschema:"Opening Range Breakout filter: none, breakout_up, breakout_down, or inside_range"`
	ORBWindowMin          int      `json:"orb_window_min,omitempty" jsonschema:"ORB window in minutes"`
	ScheduleMode          string   `json:"schedule_mode,omitempty" jsonschema:"Replay scan schedule mode: fixed_times, interval, or manual (manual falls back to 10:00 ET daily or cron_spec)"`
	ScheduleIntervalMin   int      `json:"schedule_interval_min,omitempty" jsonschema:"Scan interval in minutes when schedule_mode=interval"`
	ScheduleFixedTimes    []string `json:"schedule_fixed_times,omitempty" jsonschema:"Fixed scan times in 24h US Eastern HH:MM when schedule_mode=fixed_times (e.g. [\"10:00\"])"`
	MarketOpenOffsetMin   int      `json:"market_open_offset_min,omitempty" jsonschema:"Minutes after 09:30 ET before scheduled scans begin"`
	MarketCloseOffsetMin  int      `json:"market_close_offset_min,omitempty" jsonschema:"Minutes before 16:00 ET to stop scheduled scans"`
}

func (in strategySnapshotInput) toRecord() store.StrategyRecord {
	autoExec := true
	if in.AutoExecute != nil {
		autoExec = *in.AutoExecute
	}
	return store.StrategyRecord{
		ID:                    in.ID,
		Name:                  in.Name,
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
		Enabled:               true,
		AutoExecute:           autoExec,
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
	}
}

type createExperimentInput struct {
	Name               string                  `json:"name,omitempty" jsonschema:"Optional experiment name"`
	FromDate           string                  `json:"from_date" jsonschema:"Backtest start date YYYY-MM-DD (US Eastern)"`
	ToDate             string                  `json:"to_date" jsonschema:"Backtest end date YYYY-MM-DD (US Eastern)"`
	CronSpec           string                  `json:"cron_spec,omitempty" jsonschema:"Optional fallback cron schedule for strategies in manual schedule_mode (strategies with fixed_times or interval always use their own schedule)"`
	InitialCash        float64                 `json:"initial_cash,omitempty" jsonschema:"Starting cash balance in total USD (default 100000)"`
	Commission         float64                 `json:"commission,omitempty" jsonschema:"Commission in USD per contract (default 0.65)"`
	Slippage           float64                 `json:"slippage,omitempty" jsonschema:"Slippage in per-share USD (default 0.01 = $1 per 100-share contract)"`
	FillModel          string                  `json:"fill_model,omitempty" jsonschema:"Fill price model: mid (default) or natural"`
	RiskFreeRate       float64                 `json:"risk_free_rate,omitempty" jsonschema:"Risk-free rate as decimal (default 0.045 = 4.5%)"`
	StepMode           string                  `json:"step_mode,omitempty" jsonschema:"Simulation step mode: auto (default) or every_bar"`
	StrategyIDs        []int64                 `json:"strategy_ids,omitempty" jsonschema:"Persisted strategy IDs to snapshot and replay. Required unless strategies_snapshot is provided."`
	StrategiesSnapshot []strategySnapshotInput `json:"strategies_snapshot,omitempty" jsonschema:"Strategy definitions to replay directly (can be backtest-only without saving to the global strategies table). Required unless strategy_ids is provided."`
	APIKey             string                  `json:"api_key,omitempty" jsonschema:"Optional Databento API key for auto_download"`
	AutoDownload       bool                    `json:"auto_download,omitempty" jsonschema:"Automatically download missing Databento market data before replaying"`
	Wait               bool                    `json:"wait,omitempty" jsonschema:"If true, wait up to wait_timeout_sec for the replay to finish before returning"`
	WaitTimeout        int                     `json:"wait_timeout_sec,omitempty" jsonschema:"Max seconds to wait when wait=true (default 60, max 300)"`
}

type getExperimentInput struct {
	ID                        int64 `json:"id" jsonschema:"Experiment ID"`
	IncludeEquityCurve        bool  `json:"include_equity_curve,omitempty" jsonschema:"Include full equity curve time-series (default false to save context)"`
	IncludeStrategiesSnapshot bool  `json:"include_strategies_snapshot,omitempty" jsonschema:"Include full strategy snapshots (default false)"`
}

type experimentSubListInput struct {
	ID     int64 `json:"id" jsonschema:"Experiment ID"`
	Limit  int   `json:"limit,omitempty" jsonschema:"Maximum items to return (default 50, max 200)"`
	Offset int   `json:"offset,omitempty" jsonschema:"Pagination offset"`
}

type experimentIDInput struct {
	ID int64 `json:"id" jsonschema:"Experiment ID"`
}

type experimentSignalsOutput struct {
	Runs    []store.ScanRunRecord `json:"runs"`
	Signals []store.SignalRecord  `json:"signals"`
	Total   int                   `json:"total"`
	Limit   int                   `json:"limit"`
	Offset  int                   `json:"offset"`
	HasMore bool                  `json:"has_more"`
}

type experimentLedgerOutput struct {
	Events  []store.LedgerEventRecord `json:"events"`
	Total   int                       `json:"total"`
	Limit   int                       `json:"limit"`
	Offset  int                       `json:"offset"`
	HasMore bool                      `json:"has_more"`
}

func registerExperimentTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_list",
		Description: "List backtest/replay experiments (compact summaries without full equity curves) with pagination.",
		Annotations: readOnlyAnn("List Experiments", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in listExperimentsInput) (*mcp.CallToolResult, listExperimentsOutput, error) {
		list, err := svc.ListExperiments(100)
		if err != nil {
			return nil, listExperimentsOutput{}, err
		}
		summaries := make([]experimentSummary, 0, len(list))
		for _, exp := range list {
			summaries = append(summaries, summarizeExperiment(exp, false, false))
		}
		page, total, limit, offset, hasMore := paginateSlice(summaries, in.Limit, in.Offset, 20, 100)
		return nil, listExperimentsOutput{
			Experiments: page,
			Total:       total,
			Limit:       limit,
			Offset:      offset,
			HasMore:     hasMore,
		}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_get",
		Description: "Get detailed metrics, final positions, and strategy performance for a backtest experiment. Set include_equity_curve=true to include the full equity time-series.",
		Annotations: readOnlyAnn("Get Experiment", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in getExperimentInput) (*mcp.CallToolResult, experimentSummary, error) {
		exp, err := svc.GetExperiment(in.ID)
		if err != nil {
			return nil, experimentSummary{}, wrapToolError("experiment_get", err)
		}
		return nil, summarizeExperiment(exp, in.IncludeEquityCurve, in.IncludeStrategiesSnapshot), nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_orders",
		Description: "List simulated orders placed during a backtest experiment with pagination.",
		Annotations: readOnlyAnn("List Experiment Orders", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in experimentSubListInput) (*mcp.CallToolResult, listOrdersOutput, error) {
		orders, err := svc.ListExperimentOrders(in.ID, 1000)
		if err != nil {
			return nil, listOrdersOutput{}, wrapToolError("experiment_orders", err)
		}
		page, total, limit, offset, hasMore := paginateSlice(orders, in.Limit, in.Offset, 50, 200)
		return nil, listOrdersOutput{
			Orders:  page,
			Total:   total,
			Limit:   limit,
			Offset:  offset,
			HasMore: hasMore,
		}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_signals",
		Description: "List scan runs and signals generated during a backtest experiment (signals are paginated).",
		Annotations: readOnlyAnn("List Experiment Signals", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in experimentSubListInput) (*mcp.CallToolResult, experimentSignalsOutput, error) {
		res, err := svc.ListExperimentSignals(in.ID)
		if err != nil {
			return nil, experimentSignalsOutput{}, wrapToolError("experiment_signals", err)
		}
		page, total, limit, offset, hasMore := paginateSlice(res.Signals, in.Limit, in.Offset, 50, 200)
		runs := res.Runs
		if runs == nil {
			runs = []store.ScanRunRecord{}
		}
		return nil, experimentSignalsOutput{
			Runs:    runs,
			Signals: page,
			Total:   total,
			Limit:   limit,
			Offset:  offset,
			HasMore: hasMore,
		}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_ledger",
		Description: "List cash and realized PnL ledger events (fills, expirations, assignments, commissions) for a backtest experiment with pagination.",
		Annotations: readOnlyAnn("List Experiment Ledger", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in experimentSubListInput) (*mcp.CallToolResult, experimentLedgerOutput, error) {
		events, err := svc.ListExperimentLedger(in.ID)
		if err != nil {
			return nil, experimentLedgerOutput{}, wrapToolError("experiment_ledger", err)
		}
		page, total, limit, offset, hasMore := paginateSlice(events, in.Limit, in.Offset, 50, 200)
		return nil, experimentLedgerOutput{
			Events:  page,
			Total:   total,
			Limit:   limit,
			Offset:  offset,
			HasMore: hasMore,
		}, nil
	})

	if opts.ReadOnly {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_create",
		Description: "Create and run an asynchronous offline historical replay/backtest experiment (does NOT submit live/sandbox broker orders). At least one strategy must be provided via strategies_snapshot (including backtest-only strategies) or strategy_ids. Replay timing follows each strategy's own schedule_mode (fixed_times / interval; manual falls back to 10:00 ET daily). Set wait=true to poll until completion (up to wait_timeout_sec).",
		InputSchema: schemaWithEnums[createExperimentInput](map[string][]any{
			"fill_model": {"mid", "natural"},
			"step_mode":  {"auto", "every_bar"},
		}),
		Annotations: writeAnn("Create Experiment", false, true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createExperimentInput) (*mcp.CallToolResult, experimentSummary, error) {
		var snapshots []store.StrategyRecord
		if len(in.StrategiesSnapshot) > 0 {
			snapshots = make([]store.StrategyRecord, 0, len(in.StrategiesSnapshot))
			for _, st := range in.StrategiesSnapshot {
				snapshots = append(snapshots, st.toRecord())
			}
		}
		created, err := svc.CreateExperiment(app.CreateExperimentInput{
			Name:               in.Name,
			FromDate:           in.FromDate,
			ToDate:             in.ToDate,
			CronSpec:           in.CronSpec,
			InitialCash:        in.InitialCash,
			Commission:         in.Commission,
			Slippage:           in.Slippage,
			FillModel:          in.FillModel,
			RiskFreeRate:       in.RiskFreeRate,
			StepMode:           in.StepMode,
			StrategyIDs:        in.StrategyIDs,
			StrategiesSnapshot: snapshots,
			APIKey:             in.APIKey,
			AutoDownload:       in.AutoDownload,
		})
		if err != nil {
			return nil, experimentSummary{}, wrapToolError("experiment_create", err)
		}

		if in.Wait {
			timeoutSec := in.WaitTimeout
			if timeoutSec <= 0 {
				timeoutSec = 60
			} else if timeoutSec > 300 {
				timeoutSec = 300
			}
			deadline := time.NewTimer(time.Duration(timeoutSec) * time.Second)
			defer deadline.Stop()
			ticker := time.NewTicker(250 * time.Millisecond)
			defer ticker.Stop()

			for created.Status == "running" {
				select {
				case <-ctx.Done():
					return nil, summarizeExperiment(created, false, false), nil
				case <-deadline.C:
					return nil, summarizeExperiment(created, false, false), nil
				case <-ticker.C:
					latest, gErr := svc.GetExperiment(created.ID)
					if gErr == nil {
						created = latest
					}
				}
			}
		}

		return nil, summarizeExperiment(created, false, false), nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_delete",
		Description: "Delete a backtest experiment and its associated ledger, signals, and simulated orders.",
		Annotations: destructiveAnn("Delete Experiment", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in experimentIDInput) (*mcp.CallToolResult, statusOutput, error) {
		if err := svc.DeleteExperiment(in.ID); err != nil {
			return nil, statusOutput{}, wrapToolError("experiment_delete", err)
		}
		return nil, statusOutput{Status: "deleted", Resource: "experiment", ID: in.ID}, nil
	})
}
