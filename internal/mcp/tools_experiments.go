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

type createExperimentInput struct {
	Name         string  `json:"name,omitempty" jsonschema:"Optional experiment name"`
	FromDate     string  `json:"from_date" jsonschema:"Backtest start date YYYY-MM-DD (US Eastern)"`
	ToDate       string  `json:"to_date" jsonschema:"Backtest end date YYYY-MM-DD (US Eastern)"`
	CronSpec     string  `json:"cron_spec,omitempty" jsonschema:"Legacy cron schedule override (default '0 10 * * 1-5')"`
	InitialCash  float64 `json:"initial_cash,omitempty" jsonschema:"Starting cash balance in total USD (default 100000)"`
	Commission   float64 `json:"commission,omitempty" jsonschema:"Commission in USD per contract (default 0.65)"`
	Slippage     float64 `json:"slippage,omitempty" jsonschema:"Slippage in per-share USD (default 0.01 = $1 per 100-share contract)"`
	FillModel    string  `json:"fill_model,omitempty" jsonschema:"Fill price model: mid (default) or natural"`
	RiskFreeRate float64 `json:"risk_free_rate,omitempty" jsonschema:"Risk-free rate as decimal (default 0.045 = 4.5%)"`
	StepMode     string  `json:"step_mode,omitempty" jsonschema:"Simulation step mode: auto (default) or every_bar"`
	StrategyIDs  []int64 `json:"strategy_ids,omitempty" jsonschema:"Strategy IDs to replay; omit to replay all currently enabled strategies"`
	APIKey       string  `json:"api_key,omitempty" jsonschema:"Optional Databento API key for auto_download"`
	AutoDownload bool    `json:"auto_download,omitempty" jsonschema:"Automatically download missing Databento market data before replaying"`
	Wait         bool    `json:"wait,omitempty" jsonschema:"If true, wait up to wait_timeout_sec for the replay to finish before returning"`
	WaitTimeout  int     `json:"wait_timeout_sec,omitempty" jsonschema:"Max seconds to wait when wait=true (default 60, max 300)"`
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
		Description: "Create and run an asynchronous offline historical replay/backtest experiment (does NOT submit live/sandbox broker orders). Set wait=true to poll until completion (up to wait_timeout_sec).",
		InputSchema: schemaWithEnums[createExperimentInput](map[string][]any{
			"fill_model": {"mid", "natural"},
			"step_mode":  {"auto", "every_bar"},
		}),
		Annotations: writeAnn("Create Experiment", false, true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createExperimentInput) (*mcp.CallToolResult, experimentSummary, error) {
		created, err := svc.CreateExperiment(app.CreateExperimentInput{
			Name:         in.Name,
			FromDate:     in.FromDate,
			ToDate:       in.ToDate,
			CronSpec:     in.CronSpec,
			InitialCash:  in.InitialCash,
			Commission:   in.Commission,
			Slippage:     in.Slippage,
			FillModel:    in.FillModel,
			RiskFreeRate: in.RiskFreeRate,
			StepMode:     in.StepMode,
			StrategyIDs:  in.StrategyIDs,
			APIKey:       in.APIKey,
			AutoDownload: in.AutoDownload,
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
