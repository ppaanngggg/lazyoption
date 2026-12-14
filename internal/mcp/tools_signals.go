package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/store"
)

type runScanInput struct {
	StrategyID *int64 `json:"strategy_id,omitempty" jsonschema:"Optional strategy ID to scan; omit to scan all enabled strategies"`
}

type listScanRunsInput struct {
	Limit int `json:"limit,omitempty" jsonschema:"Maximum number of recent scan runs to return (default 30, max 100)"`
}

type listScanRunsOutput struct {
	Runs  []store.ScanRunRecord `json:"runs"`
	Count int                   `json:"count"`
}

type listSignalsInput struct {
	RunID          *int64 `json:"run_id,omitempty" jsonschema:"Scan run ID; omit to use the latest completed scan run (ignored when all_runs is true)"`
	StrategyID     *int64 `json:"strategy_id,omitempty" jsonschema:"Filter by strategy ID"`
	AllRuns        bool   `json:"all_runs,omitempty" jsonschema:"When true, return recent signals across all scan runs (newest runs first) instead of a single run"`
	Structure      string `json:"structure,omitempty" jsonschema:"Filter by structure: csp, cc, bull_put_spread, bear_call_spread, or iron_condor"`
	Symbol         string `json:"symbol,omitempty" jsonschema:"Filter by underlying ticker symbol"`
	OnlyAffordable bool   `json:"only_affordable,omitempty" jsonschema:"Only return signals that fit available option buying power"`
	Limit          int    `json:"limit,omitempty" jsonschema:"Maximum signals to return (default 50, max 200)"`
	Offset         int    `json:"offset,omitempty" jsonschema:"Pagination offset"`
}

type listSignalsOutput struct {
	Run     *store.ScanRunRecord `json:"run"`
	Signals []store.SignalRecord `json:"signals"`
	Total   int                  `json:"total"`
	Limit   int                  `json:"limit"`
	Offset  int                  `json:"offset"`
	HasMore bool                 `json:"has_more"`
}

type signalIDInput struct {
	ID int64 `json:"id" jsonschema:"Signal ID"`
}

func registerSignalTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "scan_run_list",
		Description: "List recent option scan runs and their status, signal counts, and order counts.",
		Annotations: readOnlyAnn("List Scan Runs", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in listScanRunsInput) (*mcp.CallToolResult, listScanRunsOutput, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = 30
		} else if limit > 100 {
			limit = 100
		}
		runs, err := svc.ListScanRuns(limit)
		if err != nil {
			return nil, listScanRunsOutput{}, err
		}
		if runs == nil {
			runs = []store.ScanRunRecord{}
		}
		return nil, listScanRunsOutput{Runs: runs, Count: len(runs)}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "signal_list",
		Description: "List option trade signals from a scan run (defaults to the latest completed run, or across all runs when all_runs=true), with optional strategy_id/structure/symbol filters and pagination. Prices on signals are per-share USD; collateral/max_profit/max_loss are total USD per contract.",
		InputSchema: schemaWithEnums[listSignalsInput](map[string][]any{
			"structure": {"csp", "cc", "bull_put_spread", "bear_call_spread", "iron_condor"},
		}),
		Annotations: readOnlyAnn("List Signals", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in listSignalsInput) (*mcp.CallToolResult, listSignalsOutput, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = 50
		} else if limit > 200 {
			limit = 200
		}
		offset := in.Offset
		if offset < 0 {
			offset = 0
		}
		res, err := svc.ListSignals(app.ListSignalsInput{
			RunID:          in.RunID,
			StrategyID:     in.StrategyID,
			AllRuns:        in.AllRuns,
			Structure:      in.Structure,
			Symbol:         in.Symbol,
			OnlyAffordable: in.OnlyAffordable,
			Limit:          limit,
			Offset:         offset,
		})
		if err != nil {
			return nil, listSignalsOutput{}, wrapToolError("signal_list", err)
		}
		return nil, listSignalsOutput{
			Run:     res.Run,
			Signals: res.Signals,
			Total:   res.Total,
			Limit:   limit,
			Offset:  offset,
			HasMore: offset+len(res.Signals) < res.Total,
		}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "signal_payoff",
		Description: "Compute the expiration payoff curve, breakevens, max profit, and max loss (in total USD per contract) for a persisted signal. Always call before signal_execute.",
		Annotations: readOnlyAnn("Signal Payoff", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in signalIDInput) (*mcp.CallToolResult, app.SignalPayoff, error) {
		payoff, err := svc.GetSignalPayoff(in.ID)
		if err != nil {
			return nil, app.SignalPayoff{}, wrapToolError("signal_payoff", err)
		}
		return nil, payoff, nil
	})

	if opts.ReadOnly {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "scan_run",
		Description: "Trigger an option chain scan (all enabled strategies or one specific strategy_id). WARNING: also automatically submits broker orders for any scanned strategy that has auto_execute=true (on both sandbox and production accounts). Call strategy_list first to check auto_execute flags if you only want a dry scan.",
		Annotations: writeAnn("Run Option Scan", false, true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in runScanInput) (*mcp.CallToolResult, store.ScanRunRecord, error) {
		run, err := svc.RunScan(ctx, in.StrategyID)
		if err != nil {
			return nil, store.ScanRunRecord{}, wrapToolError("scan_run", err)
		}
		return nil, run, nil
	})
}
