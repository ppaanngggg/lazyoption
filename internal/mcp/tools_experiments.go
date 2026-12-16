package mcpserver

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/broker/sim"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

type experimentSummary struct {
	HasExtendedMetrics  bool                        `json:"has_extended_metrics"`
	SizingMode          string                      `json:"sizing_mode,omitempty"`
	PeakCollateral      float64                     `json:"peak_collateral,omitempty"`
	MaxDrawdownUSD      float64                     `json:"max_drawdown_usd,omitempty"`
	RequiredCapital     float64                     `json:"required_capital,omitempty"`
	RoMCPct             float64                     `json:"romc_pct,omitempty"`
	AnnRoMCPct          float64                     `json:"ann_romc_pct,omitempty"`
	RoRCPct             float64                     `json:"rorc_pct,omitempty"`
	MaxDDMarginPct      float64                     `json:"max_dd_margin_pct,omitempty"`
	RoMaD               float64                     `json:"romad,omitempty"`
	ClosedTrades        int                         `json:"closed_trades,omitempty"`
	Wins                int                         `json:"wins,omitempty"`
	Losses              int                         `json:"losses,omitempty"`
	WinRate             float64                     `json:"win_rate,omitempty"`
	ProfitFactor        float64                     `json:"profit_factor,omitempty"`
	Expectancy          float64                     `json:"expectancy,omitempty"`
	AvgRoRPct           float64                     `json:"avg_ror_pct,omitempty"`
	SharpeRatio         float64                     `json:"sharpe_ratio,omitempty"`
	SortinoRatio        float64                     `json:"sortino_ratio,omitempty"`
	CalmarRatio         float64                     `json:"calmar_ratio,omitempty"`
	LongestDrawdownDays int                         `json:"longest_drawdown_days,omitempty"`
	WorstDayPL          float64                     `json:"worst_day_pl,omitempty"`
	CVaR95              float64                     `json:"cvar_95,omitempty"`
	ID                  int64                       `json:"id"`
	Name                string                      `json:"name"`
	Tags                []string                    `json:"tags"`
	Status              string                      `json:"status"`
	ErrorMsg            string                      `json:"error_msg,omitempty"`
	FromDate            string                      `json:"from_date"`
	ToDate              string                      `json:"to_date"`
	InitialCash         float64                     `json:"initial_cash"`
	Commission          float64                     `json:"commission"`
	Slippage            float64                     `json:"slippage"`
	RiskFreeRate        float64                     `json:"risk_free_rate"`
	StrategyIDs         []int64                     `json:"strategy_ids"`
	ElapsedMs           int64                       `json:"elapsed_ms"`
	ScanRuns            int                         `json:"scan_runs"`
	TotalSignals        int                         `json:"total_signals"`
	OrdersPlaced        int                         `json:"orders_placed"`
	OrdersFilled        int                         `json:"orders_filled"`
	OrdersExpired       int                         `json:"orders_expired"`
	Assignments         int                         `json:"assignments"`
	Expirations         int                         `json:"expirations"`
	InitialEquity       float64                     `json:"initial_equity"`
	FinalEquity         float64                     `json:"final_equity"`
	TotalReturnPct      float64                     `json:"total_return_pct"`
	AnnualizedReturnPct float64                     `json:"annualized_return_pct"`
	MaxDrawdownPct      float64                     `json:"max_drawdown_pct"`
	RealizedPL          float64                     `json:"realized_pl"`
	UnrealizedPL        float64                     `json:"unrealized_pl"`
	TotalCommissions    float64                     `json:"total_commissions"`
	EquityCurvePoints   int                         `json:"equity_curve_points"`
	FinalPositions      []broker.Position           `json:"final_positions"`
	Performance         []store.StrategyPerformance `json:"performance"`
	TradeSummary        *app.ExperimentTradeSummary `json:"trade_summary,omitempty"`
	EquityCurve         []sim.EquityPoint           `json:"equity_curve,omitempty"`
	StrategiesSnapshot  []store.StrategyRecord      `json:"strategies_snapshot,omitempty"`
	ProgressPct         float64                     `json:"progress_pct,omitempty"`
	CompletedDays       int                         `json:"completed_days,omitempty"`
	TotalDays           int                         `json:"total_days,omitempty"`
	CurrentDate         string                      `json:"current_date,omitempty"`
	CreatedAt           string                      `json:"created_at"`
	FinishedAt          *string                     `json:"finished_at,omitempty"`
}

func summarizeExperiment(exp app.ExperimentDetail, includeCurve, includeSnapshot bool) experimentSummary {
	eqPts := exp.EquityCurvePoints
	if eqPts == 0 {
		eqPts = len(exp.EquityCurve)
	}
	out := experimentSummary{
		ID:                  exp.ID,
		Name:                exp.Name,
		Tags:                exp.Tags,
		Status:              exp.Status,
		ErrorMsg:            exp.ErrorMsg,
		FromDate:            exp.FromDate,
		ToDate:              exp.ToDate,
		InitialCash:         exp.InitialCash,
		Commission:          exp.Commission,
		Slippage:            exp.Slippage,
		RiskFreeRate:        exp.RiskFreeRate,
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
		HasExtendedMetrics:  exp.HasExtendedMetrics,
		SizingMode:          exp.SizingMode,
		PeakCollateral:      exp.PeakCollateral,
		MaxDrawdownUSD:      exp.MaxDrawdownUSD,
		RequiredCapital:     exp.RequiredCapital,
		RoMCPct:             exp.RoMCPct,
		AnnRoMCPct:          exp.AnnRoMCPct,
		RoRCPct:             exp.RoRCPct,
		MaxDDMarginPct:      exp.MaxDDMarginPct,
		RoMaD:               exp.RoMaD,
		ClosedTrades:        exp.ClosedTrades,
		Wins:                exp.Wins,
		Losses:              exp.Losses,
		WinRate:             exp.WinRate,
		ProfitFactor:        exp.ProfitFactor,
		Expectancy:          exp.Expectancy,
		AvgRoRPct:           exp.AvgRoRPct,
		SharpeRatio:         exp.SharpeRatio,
		SortinoRatio:        exp.SortinoRatio,
		CalmarRatio:         exp.CalmarRatio,
		LongestDrawdownDays: exp.LongestDrawdownDays,
		WorstDayPL:          exp.WorstDayPL,
		CVaR95:              exp.CVaR95,
		EquityCurvePoints:   eqPts,
		FinalPositions:      exp.FinalPositions,
		Performance:         exp.Performance,
		ProgressPct:         exp.ProgressPct,
		CompletedDays:       exp.CompletedDays,
		TotalDays:           exp.TotalDays,
		CurrentDate:         exp.CurrentDate,
		CreatedAt:           exp.CreatedAt,
		FinishedAt:          exp.FinishedAt,
	}
	if out.Tags == nil {
		out.Tags = []string{}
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
	Limit     int      `json:"limit,omitempty" jsonschema:"Maximum experiments to return (default 20, max 100)"`
	Offset    int      `json:"offset,omitempty" jsonschema:"Pagination offset"`
	Search    string   `json:"search,omitempty" jsonschema:"Optional case-insensitive keyword search matching experiment name, date range, tag, or snapshotted strategy name/symbol"`
	Status    string   `json:"status,omitempty" jsonschema:"Optional status filter: all (default), completed, running, queued, or failed"`
	Tags      []string `json:"tags,omitempty" jsonschema:"Optional tag filter with AND semantics (only return experiments having ALL specified tags; normalized lowercase)"`
	MinTrades int      `json:"min_trades,omitempty" jsonschema:"Only return experiments with at least this many closed trades (count; excludes legacy runs without extended metrics). Use to avoid small-sample rankings."`
	SortBy    string   `json:"sort_by,omitempty" jsonschema:"Sort field: created_at (default, newest first), sharpe_ratio, romc_pct (return on peak margin, percent), romad (net P&L / max drawdown USD, ratio), profit_factor, expectancy (USD per closed trade), avg_ror_pct (avg return on trade risk, percent), realized_pl (total USD), max_drawdown_usd (USD), win_rate (0-1), closed_trades (count), or total_return_pct (account return, percent). Incomplete, legacy, and zero-trade experiments always sort last for performance metrics."`
	SortDir   string   `json:"sort_dir,omitempty" jsonschema:"Sort direction: desc (default) or asc"`
}

type listExperimentsOutput struct {
	Experiments []experimentSummary `json:"experiments"`
	Total       int                 `json:"total"`
	Limit       int                 `json:"limit"`
	Offset      int                 `json:"offset"`
	HasMore     bool                `json:"has_more"`
}

type strategySnapshotInput struct {
	ID   int64               `json:"id,omitempty" jsonschema:"Optional source strategy ID (omit or <=0 for a backtest-only strategy)"`
	Name string              `json:"name" jsonschema:"Strategy display name"`
	Spec engine.StrategySpec `json:"spec" jsonschema:"Declarative StrategySpec (symbols, schedule, filters, legs with per-leg DTE, constraints, sizing, entry, exits, max_open_positions)"`
}

func (in strategySnapshotInput) toRecord() store.StrategyRecord {
	return store.StrategyRecord{
		ID:   in.ID,
		Name: in.Name,
		Spec: in.Spec,
	}
}

type createExperimentInput struct {
	Name               string                   `json:"name,omitempty" jsonschema:"Optional experiment name (can be renamed later)"`
	Tags               []string                 `json:"tags,omitempty" jsonschema:"Optional organization tags (normalized lowercase, max 20 tags, max 32 chars each; mutable after creation)"`
	FromDate           string                   `json:"from_date" jsonschema:"Backtest start date YYYY-MM-DD (US Eastern)"`
	ToDate             string                   `json:"to_date" jsonschema:"Backtest end date YYYY-MM-DD (US Eastern)"`
	InitialCash        float64                  `json:"initial_cash,omitempty" jsonschema:"Starting cash balance in total USD (default 100000)"`
	Commission         *float64                 `json:"commission,omitempty" jsonschema:"Commission in USD per contract (default 0.65)"`
	Slippage           *float64                 `json:"slippage,omitempty" jsonschema:"Half-spread slippage factor for limit order fills in [0, 1]: 0 = exact mid, 0.5 = halfway between mid and natural bid/ask, 1 = natural bid/ask must cross limit price (default 0)"`
	RiskFreeRate       float64                  `json:"risk_free_rate,omitempty" jsonschema:"Risk-free rate as decimal (default 0.045 = 4.5%)"`
	StrategyIDs        []int64                  `json:"strategy_ids,omitempty" jsonschema:"Persisted strategy IDs to snapshot and replay. Required unless strategies_snapshot is provided."`
	StrategiesSnapshot []strategySnapshotInput  `json:"strategies_snapshot,omitempty" jsonschema:"Strategy definitions to replay directly (can be backtest-only without saving to the global strategies table). Required unless strategy_ids is provided."`
	RiskPolicy         engine.PortfolioRiskSpec `json:"risk_policy,omitempty" jsonschema:"Experiment-level portfolio risk limits (max_open_positions, max_trades_per_day)"`
	APIKey             string                   `json:"api_key,omitempty" jsonschema:"Optional Databento API key for auto_download"`
	AutoDownload       bool                     `json:"auto_download,omitempty" jsonschema:"Automatically download missing Databento market data before replaying"`
	Wait               bool                     `json:"wait,omitempty" jsonschema:"If true, wait up to wait_timeout_sec for the replay to finish before returning"`
	WaitTimeout        int                      `json:"wait_timeout_sec,omitempty" jsonschema:"Max seconds to wait when wait=true (default 60, max 300)"`
}

type getExperimentInput struct {
	ID                        int64 `json:"id" jsonschema:"Experiment ID"`
	IncludeSummary            bool  `json:"include_summary,omitempty" jsonschema:"Include trade-level and institutional risk summary (win_rate, profit_factor, expectancy in USD, sharpe_ratio, sortino_ratio, calmar_ratio, max_consecutive_losses, longest_drawdown_days in trading days, worst_day_pl in USD, cvar_95 in USD, pin_risk_trades, exit_breakdown, monthly_breakdown) in one call (default false)"`
	IncludeEquityCurve        bool  `json:"include_equity_curve,omitempty" jsonschema:"Include full equity curve time-series (default false to save context)"`
	IncludeStrategiesSnapshot bool  `json:"include_strategies_snapshot,omitempty" jsonschema:"Include full strategy snapshots (default false)"`
}

type experimentOrdersInput struct {
	ID         int64  `json:"id" jsonschema:"Experiment ID"`
	Status     string `json:"status,omitempty" jsonschema:"Optional order status filter: all, filled, canceled, expired, rejected, or open"`
	Symbol     string `json:"symbol,omitempty" jsonschema:"Optional underlying ticker symbol filter (e.g. SPY)"`
	StrategyID *int64 `json:"strategy_id,omitempty" jsonschema:"Optional strategy ID filter"`
	SortDir    string `json:"sort_dir,omitempty" jsonschema:"Sort direction by order ID/time: desc (default) or asc"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum items to return (default 50, max 200)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Pagination offset"`
}

type experimentSignalsInput struct {
	ID         int64  `json:"id" jsonschema:"Experiment ID"`
	Symbol     string `json:"symbol,omitempty" jsonschema:"Optional underlying ticker symbol filter (e.g. SPY)"`
	Structure  string `json:"structure,omitempty" jsonschema:"Optional option structure filter: csp, cc, bull_put_spread, bear_call_spread, or iron_condor"`
	StrategyID *int64 `json:"strategy_id,omitempty" jsonschema:"Optional strategy ID filter"`
	RunID      *int64 `json:"run_id,omitempty" jsonschema:"Optional scan run ID filter"`
	SortBy     string `json:"sort_by,omitempty" jsonschema:"Sort field: time (default), annual_return, or net_credit"`
	SortDir    string `json:"sort_dir,omitempty" jsonschema:"Sort direction: desc (default) or asc"`
	Limit      int    `json:"limit,omitempty" jsonschema:"Maximum items to return (default 50, max 200)"`
	Offset     int    `json:"offset,omitempty" jsonschema:"Pagination offset"`
}

type experimentLedgerInput struct {
	ID        int64  `json:"id" jsonschema:"Experiment ID"`
	EventType string `json:"event_type,omitempty" jsonschema:"Optional event type filter (e.g. fill, spread_settle, expire_otm, assign_put, assign_call)"`
	Symbol    string `json:"symbol,omitempty" jsonschema:"Optional underlying ticker symbol filter (e.g. SPY)"`
	SortDir   string `json:"sort_dir,omitempty" jsonschema:"Sort direction by event ID/time: asc (default) or desc"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Maximum items to return (default 50, max 200)"`
	Offset    int    `json:"offset,omitempty" jsonschema:"Pagination offset"`
}

type experimentTimelineInput struct {
	ID                 int64  `json:"id" jsonschema:"Experiment ID"`
	Filter             string `json:"filter,omitempty" jsonschema:"Optional lifecycle filter: all (default), filled, missed, winners, losers, assignment_risk (any pin/near_pin/full_itm/assigned), pin_risk (strictly pin_risk or assigned), near_pin, full_itm, take_profit, stop_loss, trailing_stop, breakeven, underlying_breach, delta_exit, time_exit, dte_exit, expired, or assigned"`
	FromDate           string `json:"from_date,omitempty" jsonschema:"Optional inclusive start date YYYY-MM-DD (US Eastern)"`
	ToDate             string `json:"to_date,omitempty" jsonschema:"Optional inclusive end date YYYY-MM-DD (US Eastern)"`
	StrategyID         *int64 `json:"strategy_id,omitempty" jsonschema:"Optional strategy ID filter"`
	SortBy             string `json:"sort_by,omitempty" jsonschema:"Sort field: time (default), realized_pl, pl_pct, or hold_minutes"`
	SortDir            string `json:"sort_dir,omitempty" jsonschema:"Sort direction: asc (default for time) or desc (default for realized_pl/pl_pct/hold_minutes)"`
	TradeGroupID       int64  `json:"trade_group_id,omitempty" jsonschema:"Optional trade group ID to locate its exact lifecycle entry"`
	Limit              int    `json:"limit,omitempty" jsonschema:"Maximum lifecycle entries per page (default 50, max 200)"`
	Offset             int    `json:"offset,omitempty" jsonschema:"Pagination offset"`
	IncludeSummary     *bool  `json:"include_summary,omitempty" jsonschema:"Include aggregate trade summary and benchmark metrics (default true; set false for fast SQL-pushed pagination)"`
	IncludeChartTrades bool   `json:"include_chart_trades,omitempty" jsonschema:"Include compact per-trade chart summaries for all trades (default false to save context)"`
}

type experimentIDInput struct {
	ID int64 `json:"id" jsonschema:"Experiment ID"`
}

type experimentTagsOutput struct {
	Tags []store.ExperimentTagCount `json:"tags"`
}

type updateExperimentInput struct {
	ID   int64     `json:"id" jsonschema:"Experiment ID"`
	Name *string   `json:"name,omitempty" jsonschema:"New display name (non-empty; immutable config and results are never modified)"`
	Tags *[]string `json:"tags,omitempty" jsonschema:"Complete replacement list of organization tags (normalized lowercase, max 20 tags, max 32 chars each; pass [] to clear all tags)"`
}

type batchDeleteExperimentsInput struct {
	IDs []int64 `json:"ids" jsonschema:"List of experiment IDs to delete (1 to 200). Any running or queued experiments in this list are canceled first."`
}

type batchUpdateExperimentTagsInput struct {
	IDs        []int64  `json:"ids" jsonschema:"List of experiment IDs to update (1 to 200)"`
	AddTags    []string `json:"add_tags,omitempty" jsonschema:"Tags to add to each selected experiment (normalized lowercase)"`
	RemoveTags []string `json:"remove_tags,omitempty" jsonschema:"Tags to remove from each selected experiment (normalized lowercase)"`
}

type compareExperimentsInput struct {
	AllocationMode  string    `json:"allocation_mode,omitempty" jsonschema:"Capital basis: margin_normalized (default when every experiment has peak_collateral and not all are risk_pct; daily return = daily USD P&L / peak_collateral, additive non-compounding, weights then split capital; outputs implied_lots), lot_multipliers (daily USD P&L x lot_multipliers added onto capital; outputs estimated_peak_margin and margin_utilization_pct), or account_equity (legacy compounded account returns, used automatically for legacy experiments)"`
	LotMultipliers  []float64 `json:"lot_multipliers,omitempty" jsonschema:"Per-experiment contract multipliers matching ids length (non-negative; used only when allocation_mode is lot_multipliers; default 1 each)"`
	IDs             []int64   `json:"ids" jsonschema:"2 to 10 completed experiment IDs to compare"`
	Weights         []float64 `json:"weights,omitempty" jsonschema:"Optional non-negative allocation weights matching ids length (auto-normalized to 1.0; omit for equal weight)"`
	WeightingMode   string    `json:"weighting_mode,omitempty" jsonschema:"Weighting mode: manual, equal, or inverse_vol"`
	DateAlignment   string    `json:"date_alignment,omitempty" jsonschema:"Date alignment: overlap (default, common trading dates rebased to 0%) or union (zero-fill missing dates)"`
	BenchmarkSymbol string    `json:"benchmark_symbol,omitempty" jsonschema:"Benchmark ticker for Beta/Alpha/Stress-Day metrics (default SPY)"`
	Capital         float64   `json:"capital,omitempty" jsonschema:"Optional virtual portfolio capital in total USD (defaults to first experiment initial equity or 100000)"`
	IncludeSeries   bool      `json:"include_series,omitempty" jsonschema:"Include aligned daily cumulative return and blended drawdown time-series (default false to save context)"`
}

func registerExperimentTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_list",
		Description: "List backtest/replay experiments (compact summaries without full equity curves) with SQL-backed filtering, sorting, and pagination (default 20/page, max 100). Fixed-size (1-lot) backtests should be ranked by capital-independent metrics (sharpe_ratio, romc_pct, romad, profit_factor, expectancy) rather than total_return_pct, which depends on the arbitrary initial_cash. Use min_trades to avoid small-sample rankings.",
		InputSchema: schemaWithEnums[listExperimentsInput](map[string][]any{
			"status":   {"all", "completed", "running", "queued", "failed"},
			"sort_by":  {"created_at", "sharpe_ratio", "romc_pct", "romad", "profit_factor", "expectancy", "avg_ror_pct", "realized_pl", "max_drawdown_usd", "win_rate", "closed_trades", "total_return_pct"},
			"sort_dir": {"desc", "asc"},
		}),
		Annotations: readOnlyAnn("List Experiments", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in listExperimentsInput) (*mcp.CallToolResult, listExperimentsOutput, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = 20
		} else if limit > 100 {
			limit = 100
		}
		offset := in.Offset
		if offset < 0 {
			offset = 0
		}
		list, total, err := svc.QueryExperimentsPage(store.ExperimentListQuery{
			Search:    in.Search,
			Status:    in.Status,
			Tags:      in.Tags,
			MinTrades: in.MinTrades,
			SortBy:    in.SortBy,
			SortDir:   in.SortDir,
			Limit:     limit,
			Offset:    offset,
		})
		if err != nil {
			return nil, listExperimentsOutput{}, err
		}
		summaries := make([]experimentSummary, 0, len(list))
		for _, exp := range list {
			summaries = append(summaries, summarizeExperiment(exp, false, false))
		}
		return nil, listExperimentsOutput{
			Experiments: summaries,
			Total:       total,
			Limit:       limit,
			Offset:      offset,
			HasMore:     offset+len(summaries) < total,
		}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_get",
		Description: "Get detailed metrics, final positions, and strategy performance for a backtest experiment. Set include_summary=true to also include win_rate, profit_factor, expectancy (USD/trade), sharpe_ratio, sortino_ratio, calmar_ratio, max_consecutive_losses, longest_drawdown_days (trading days), worst_day_pl (USD), cvar_95 (USD), pin_risk_trades, exit_breakdown, and monthly_breakdown in one call. Set include_equity_curve=true for the full equity time-series. Note: performance[].estimated_roc is static credit_collected/collateral_deployed, NOT realized return.",
		Annotations: readOnlyAnn("Get Experiment", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in getExperimentInput) (*mcp.CallToolResult, experimentSummary, error) {
		exp, err := svc.GetExperiment(in.ID)
		if err != nil {
			return nil, experimentSummary{}, wrapToolError("experiment_get", err)
		}
		out := summarizeExperiment(exp, in.IncludeEquityCurve, in.IncludeStrategiesSnapshot)
		if in.IncludeSummary {
			if tl, tErr := svc.GetExperimentTimeline(in.ID, app.ExperimentTimelineQuery{Limit: 1}); tErr == nil {
				sum := tl.Summary
				out.TradeSummary = &sum
			}
		}
		return nil, out, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_orders",
		Description: "List simulated orders placed during a backtest experiment with SQL-backed filtering, sorting, and pagination (default 50/page, max 200).",
		InputSchema: schemaWithEnums[experimentOrdersInput](map[string][]any{
			"status":   {"all", "filled", "canceled", "expired", "rejected", "open", "active"},
			"sort_dir": {"desc", "asc"},
		}),
		Annotations: readOnlyAnn("List Experiment Orders", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in experimentOrdersInput) (*mcp.CallToolResult, app.ExperimentOrdersPage, error) {
		page, err := svc.ListExperimentOrders(in.ID, app.ExperimentOrdersQuery{
			Status:     in.Status,
			Symbol:     in.Symbol,
			StrategyID: in.StrategyID,
			SortDir:    in.SortDir,
			Limit:      in.Limit,
			Offset:     in.Offset,
		})
		if err != nil {
			return nil, app.ExperimentOrdersPage{}, wrapToolError("experiment_orders", err)
		}
		return nil, page, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_signals",
		Description: "List signals generated during a backtest experiment with SQL-backed filtering, sorting, and pagination (default 50/page, max 200).",
		InputSchema: schemaWithEnums[experimentSignalsInput](map[string][]any{
			"structure": supportedStructureEnums,
			"sort_by":   {"time", "annual_return", "net_credit"},
			"sort_dir":  {"desc", "asc"},
		}),
		Annotations: readOnlyAnn("List Experiment Signals", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in experimentSignalsInput) (*mcp.CallToolResult, app.ExperimentSignalsPage, error) {
		page, err := svc.ListExperimentSignals(in.ID, app.ExperimentSignalsQuery{
			Symbol:     in.Symbol,
			Structure:  in.Structure,
			StrategyID: in.StrategyID,
			RunID:      in.RunID,
			SortBy:     in.SortBy,
			SortDir:    in.SortDir,
			Limit:      in.Limit,
			Offset:     in.Offset,
		})
		if err != nil {
			return nil, app.ExperimentSignalsPage{}, wrapToolError("experiment_signals", err)
		}
		return nil, page, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_ledger",
		Description: "List cash and realized PnL ledger events (fills, expirations, assignments, commissions) for a backtest experiment with SQL-backed filtering, sorting, and pagination (default 50/page, max 200). All timestamps are RFC3339 UTC.",
		InputSchema: schemaWithEnums[experimentLedgerInput](map[string][]any{
			"sort_dir": {"asc", "desc"},
		}),
		Annotations: readOnlyAnn("List Experiment Ledger", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in experimentLedgerInput) (*mcp.CallToolResult, app.ExperimentLedgerPage, error) {
		page, err := svc.ListExperimentLedger(in.ID, app.ExperimentLedgerQuery{
			EventType: in.EventType,
			Symbol:    in.Symbol,
			SortDir:   in.SortDir,
			Limit:     in.Limit,
			Offset:    in.Offset,
		})
		if err != nil {
			return nil, app.ExperimentLedgerPage{}, wrapToolError("experiment_ledger", err)
		}
		return nil, page, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_timeline",
		Description: "Get the unified causal lifecycle timeline (scan runs -> candidate signals -> entry orders -> trade groups -> close orders & ledger) plus trade-level summary stats (including monthly_breakdown and pin_risk counts) with backend filtering (filter/from_date/to_date/strategy_id/trade_group_id), sorting, and pagination (default 50/page, max 200).",
		InputSchema: schemaWithEnums[experimentTimelineInput](map[string][]any{
			"filter":   {"all", "filled", "missed", "winners", "losers", "assignment_risk", "pin_risk", "near_pin", "full_itm", "take_profit", "stop_loss", "trailing_stop", "breakeven", "underlying_breach", "delta_exit", "time_exit", "dte_exit", "expired", "assigned"},
			"sort_by":  {"time", "realized_pl", "pl_pct", "hold_minutes"},
			"sort_dir": {"asc", "desc"},
		}),
		Annotations: readOnlyAnn("Get Experiment Timeline", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in experimentTimelineInput) (*mcp.CallToolResult, app.ExperimentTimeline, error) {
		tl, err := svc.GetExperimentTimeline(in.ID, app.ExperimentTimelineQuery{
			Filter:             in.Filter,
			FromDate:           in.FromDate,
			ToDate:             in.ToDate,
			StrategyID:         in.StrategyID,
			SortBy:             in.SortBy,
			SortDir:            in.SortDir,
			TradeGroupID:       in.TradeGroupID,
			Limit:              in.Limit,
			Offset:             in.Offset,
			IncludeSummary:     in.IncludeSummary,
			IncludeChartTrades: in.IncludeChartTrades,
		})
		if err != nil {
			return nil, app.ExperimentTimeline{}, wrapToolError("experiment_timeline", err)
		}
		return nil, tl, nil
	})

	type experimentTradeTrackInput struct {
		ExperimentID  int64 `json:"experiment_id" jsonschema:"Experiment ID"`
		TradeGroupID  int64 `json:"trade_group_id" jsonschema:"Trade group ID within the experiment (from experiment_timeline)"`
		MaxPoints     int   `json:"max_points,omitempty" jsonschema:"Maximum trajectory points to return (default 120, max 450; downsampling preserves first/last/min/max PnL)"`
		IncludePoints *bool `json:"include_points,omitempty" jsonschema:"Set false to omit points and return only metadata + fill_quotes (default true)"`
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_trade_group_track",
		Description: "Reconstruct mark-to-market PnL (total USD) and underlying price trajectory over the lifetime of a trade group in a backtest experiment, along with fill_quotes, TP/SL targets, and short strikes. Downsamples to max_points (default 120) while preserving min/max PnL extremes.",
		Annotations: readOnlyAnn("Get Trade Group Lifecycle Track", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in experimentTradeTrackInput) (*mcp.CallToolResult, app.TradeGroupTrack, error) {
		maxPts := in.MaxPoints
		if maxPts <= 0 {
			maxPts = 120
		} else if maxPts > 450 {
			maxPts = 450
		}
		track, err := svc.GetExperimentTradeGroupTrack(in.ExperimentID, in.TradeGroupID, app.TradeGroupTrackQuery{
			MaxPoints:     maxPts,
			IncludePoints: in.IncludePoints,
		})
		if err != nil {
			return nil, app.TradeGroupTrack{}, wrapToolError("experiment_trade_group_track", err)
		}
		return nil, track, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_tag_list",
		Description: "List all distinct experiment tags with usage counts, ordered by popularity then name.",
		Annotations: readOnlyAnn("List Experiment Tags", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, experimentTagsOutput, error) {
		tags, err := svc.ListExperimentTags()
		if err != nil {
			return nil, experimentTagsOutput{}, wrapToolError("experiment_tag_list", err)
		}
		return nil, experimentTagsOutput{Tags: tags}, nil
	})

	if opts.ReadOnly {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_create",
		Description: "Create and run an asynchronous offline historical replay/backtest experiment (does NOT submit live/sandbox broker orders). At least one strategy must be provided via strategies_snapshot (including backtest-only strategies) or strategy_ids. Up to 4 experiments run concurrently; additional experiments start in 'queued' status and execute automatically as slots open. Replay timing follows each strategy's own schedule_mode (fixed_times or interval). Set wait=true to poll until completion (up to wait_timeout_sec).",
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
			Tags:               in.Tags,
			FromDate:           in.FromDate,
			ToDate:             in.ToDate,
			InitialCash:        in.InitialCash,
			Commission:         in.Commission,
			Slippage:           in.Slippage,
			RiskFreeRate:       in.RiskFreeRate,
			StrategyIDs:        in.StrategyIDs,
			StrategiesSnapshot: snapshots,
			RiskPolicy:         in.RiskPolicy,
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

			for created.Status == "queued" || created.Status == "running" {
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
		Name:        "experiment_compare",
		Description: "Compare 2 to 10 completed backtest experiments using their daily equity curves: computes side-by-side risk metrics (return, MaxDD, Sharpe, Sortino, Calmar, CVaR 95% in USD, Beta, Downside Beta, Alpha vs benchmark), return & risk contributions, an N×N daily simple-return Pearson correlation matrix, and a weighted virtual portfolio blend (overlap default or union; manual, equal, or inverse_vol weights). Set include_series=true to include aligned daily curves (default false to save context).",
		InputSchema: schemaWithEnums[compareExperimentsInput](map[string][]any{
		"date_alignment": dateAlignmentEnums,
			"weighting_mode": weightingModeEnums,
			"allocation_mode": allocationModeEnums,
		}),
		Annotations: readOnlyAnn("Compare Experiments", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in compareExperimentsInput) (*mcp.CallToolResult, app.ExperimentComparison, error) {
		inc := in.IncludeSeries
		res, err := svc.CompareExperiments(app.CompareExperimentsInput{
			IDs:             in.IDs,
			Weights:         in.Weights,
			WeightingMode:   in.WeightingMode,
			AllocationMode:  in.AllocationMode,
			LotMultipliers:  in.LotMultipliers,
			DateAlignment:   in.DateAlignment,
			BenchmarkSymbol: in.BenchmarkSymbol,
			Capital:         in.Capital,
			IncludeSeries:   &inc,
		})
		if err != nil {
			return nil, app.ExperimentComparison{}, wrapToolError("experiment_compare", err)
		}
		return nil, res, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_update",
		Description: "Update mutable organization metadata (name and/or tags) of an experiment at any status (queued, running, completed, failed). Backtest configuration and results remain strictly immutable.",
		Annotations: writeAnn("Update Experiment Metadata", true, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in updateExperimentInput) (*mcp.CallToolResult, experimentSummary, error) {
		updated, err := svc.UpdateExperiment(in.ID, app.UpdateExperimentInput{
			Name: in.Name,
			Tags: in.Tags,
		})
		if err != nil {
			return nil, experimentSummary{}, wrapToolError("experiment_update", err)
		}
		return nil, summarizeExperiment(updated, false, false), nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_batch_tags",
		Description: "Add and/or remove organization tags across multiple experiments (1 to 200 IDs) in a single atomic transaction.",
		Annotations: writeAnn("Batch Update Experiment Tags", true, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in batchUpdateExperimentTagsInput) (*mcp.CallToolResult, app.BatchUpdateExperimentTagsResult, error) {
		res, err := svc.BatchUpdateExperimentTags(app.BatchUpdateExperimentTagsInput{
			IDs:        in.IDs,
			AddTags:    in.AddTags,
			RemoveTags: in.RemoveTags,
		})
		if err != nil {
			return nil, app.BatchUpdateExperimentTagsResult{}, wrapToolError("experiment_batch_tags", err)
		}
		return nil, res, nil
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

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_batch_delete",
		Description: "Delete multiple backtest experiments (1 to 200 IDs) and all of their associated artifacts in one atomic transaction. Running or queued experiments in the list are canceled first. Saved portfolios are snapshotted and unaffected.",
		Annotations: destructiveAnn("Batch Delete Experiments", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in batchDeleteExperimentsInput) (*mcp.CallToolResult, app.BatchDeleteExperimentsResult, error) {
		res, err := svc.BatchDeleteExperiments(in.IDs)
		if err != nil {
			return nil, app.BatchDeleteExperimentsResult{}, wrapToolError("experiment_batch_delete", err)
		}
		return nil, res, nil
	})
}
