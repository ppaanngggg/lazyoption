package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/store"
)

type listScanRunsInput struct {
	BrokerAccountID *int64 `json:"broker_account_id,omitempty" jsonschema:"Optional broker account ID to return only scan runs delivered to that account (preserved even if strategies are later unlinked or deleted)"`
	StrategyID      *int64 `json:"strategy_id,omitempty" jsonschema:"Optional strategy ID to return only scan runs evaluated for that strategy"`
	Limit           int    `json:"limit,omitempty" jsonschema:"Maximum number of recent scan runs to return (default 30, max 100)"`
}

type listScanRunsOutput struct {
	Runs  []store.ScanRunRecord `json:"runs"`
	Count int                   `json:"count"`
}

type listSignalsInput struct {
	RunID           *int64 `json:"run_id,omitempty" jsonschema:"Scan run ID; omit to use the latest completed scan run (ignored when all_runs is true)"`
	BrokerAccountID *int64 `json:"broker_account_id,omitempty" jsonschema:"Filter by broker account ID to return only signals delivered to that account (preserved even if strategies are later unlinked or deleted)"`
	StrategyID      *int64 `json:"strategy_id,omitempty" jsonschema:"Filter by strategy ID"`
	AllRuns         bool   `json:"all_runs,omitempty" jsonschema:"When true, return recent signals across all scan runs (newest runs first) instead of a single run"`
	Structure       string `json:"structure,omitempty" jsonschema:"Filter by option structure (e.g. csp, cc, bull_put_spread, bear_call_spread, iron_condor, iron_butterfly, strangle, straddle, bull_call_spread, bear_put_spread, calendar_spread, long_call, long_put, custom)"`
	Symbol          string `json:"symbol,omitempty" jsonschema:"Filter by underlying ticker symbol"`
	OnlyAffordable  bool   `json:"only_affordable,omitempty" jsonschema:"Only return signals that fit available option buying power"`
	Limit           int    `json:"limit,omitempty" jsonschema:"Maximum signals to return (default 50, max 200)"`
	Offset          int    `json:"offset,omitempty" jsonschema:"Pagination offset"`
}

type listSignalsOutput struct {
	Run     *store.ScanRunRecord `json:"run"`
	Signals []store.SignalRecord `json:"signals"`
	Total   int                  `json:"total"`
	Limit   int                  `json:"limit"`
	Offset  int                  `json:"offset"`
	HasMore bool                 `json:"has_more"`
}

type signalPayoffInput struct {
	ID           int64  `json:"id" jsonschema:"Signal ID"`
	ExperimentID *int64 `json:"experiment_id,omitempty" jsonschema:"Optional experiment ID when querying a signal persisted inside an experiment (omit for live/paper signals)"`
}

func registerSignalTools(s *mcp.Server, svc *app.Service) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "scan_run_list",
		Description: "List recent option scan runs and their status, signal counts, order counts, and diagnostics_json. Pass broker_account_id to scope to runs delivered to a specific account, and/or strategy_id to scope to a specific strategy.",
		Annotations: readOnlyAnn("List Scan Runs", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in listScanRunsInput) (*mcp.CallToolResult, listScanRunsOutput, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = 30
		} else if limit > 100 {
			limit = 100
		}
		runs, err := svc.ListScanRunsFiltered(app.ListScanRunsInput{
			BrokerAccountID: in.BrokerAccountID,
			StrategyID:      in.StrategyID,
			Limit:           limit,
		})
		if err != nil {
			return nil, listScanRunsOutput{}, wrapToolError("scan_run_list", err)
		}
		if runs == nil {
			runs = []store.ScanRunRecord{}
		}
		return nil, listScanRunsOutput{Runs: runs, Count: len(runs)}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "signal_list",
		Description: "List option trade signals from a scan run (defaults to the latest completed run, or across all runs when all_runs=true), with optional broker_account_id/strategy_id/structure/symbol filters and pagination. Prices on signals are per-share USD; collateral/max_profit/max_loss are total USD per contract.",
		InputSchema: schemaWithEnums[listSignalsInput](map[string][]any{
			"structure": supportedStructureEnums,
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
			RunID:           in.RunID,
			BrokerAccountID: in.BrokerAccountID,
			StrategyID:      in.StrategyID,
			AllRuns:         in.AllRuns,
			Structure:       in.Structure,
			Symbol:          in.Symbol,
			OnlyAffordable:  in.OnlyAffordable,
			Limit:           limit,
			Offset:          offset,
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
		Description: "Compute the expiration payoff curve, breakevens, max profit, and max loss (in total USD per contract) for a persisted live signal, or an experiment signal when experiment_id is provided.",
		Annotations: readOnlyAnn("Signal Payoff", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in signalPayoffInput) (*mcp.CallToolResult, app.SignalPayoff, error) {
		var (
			payoff app.SignalPayoff
			err    error
		)
		if in.ExperimentID != nil && *in.ExperimentID > 0 {
			payoff, err = svc.GetExperimentSignalPayoff(*in.ExperimentID, in.ID)
		} else {
			payoff, err = svc.GetSignalPayoff(in.ID)
		}
		if err != nil {
			return nil, app.SignalPayoff{}, wrapToolError("signal_payoff", err)
		}
		return nil, payoff, nil
	})
}
