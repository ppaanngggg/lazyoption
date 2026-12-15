package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

type strategyListOutput struct {
	Strategies []store.StrategyRecord `json:"strategies"`
	Count      int                    `json:"count"`
}

type strategyPresetsOutput struct {
	Presets []engine.PresetInfo `json:"presets"`
	Count   int                 `json:"count"`
}

type strategyPerformanceOutput struct {
	Performance []store.StrategyPerformance `json:"performance"`
	Count       int                         `json:"count"`
}

type strategyIDInput struct {
	ID int64 `json:"id" jsonschema:"Strategy ID"`
}

type createStrategyInput struct {
	Name            string              `json:"name" jsonschema:"Strategy display name"`
	BrokerAccountID *int64              `json:"broker_account_id,omitempty" jsonschema:"Optional broker account ID to bind this strategy to (call broker_account_list for IDs). Omit for signal-only scanning; required when auto_execute is true or before executing signals."`
	Enabled         bool                `json:"enabled,omitempty" jsonschema:"Whether strategy is enabled for scheduled and all-strategy scans"`
	AutoExecute     bool                `json:"auto_execute,omitempty" jsonschema:"WARNING: if true, scan_run and scheduled scans will automatically submit orders (sandbox-only by default). Requires an explicit broker_account_id."`
	AutoCCPositions bool                `json:"auto_cc_positions,omitempty" jsonschema:"Automatically include held stock positions for covered calls"`
	Spec            engine.StrategySpec `json:"spec" jsonschema:"Declarative StrategySpec (symbols, schedule, filters, legs with per-leg DTE, constraints, sizing, entry, exits, max_open_positions). Call strategy_presets for ready-to-use templates."`
}

type updateStrategyInput struct {
	ID int64 `json:"id" jsonschema:"Strategy ID to update"`
	app.StrategyPatch
}

func registerStrategyTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "strategy_presets",
		Description: "List built-in StrategySpec preset templates (bull_put_spread, bear_call_spread, iron_condor, iron_butterfly, csp, cc, bull_call_spread, bear_put_spread, strangle, straddle, calendar_spread).",
		Annotations: readOnlyAnn("List Strategy Presets", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, strategyPresetsOutput, error) {
		presets := svc.ListStrategyPresets()
		return nil, strategyPresetsOutput{Presets: presets, Count: len(presets)}, nil
	})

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
		Description: "Create a new option strategy using declarative StrategySpec (legs with per-leg DTE, schedule, filters, constraints, sizing, entry, exits with explicit per-rule order_type). Call strategy_presets first for templates.",
		Annotations: writeAnn("Create Strategy", false, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in createStrategyInput) (*mcp.CallToolResult, store.StrategyRecord, error) {
		created, err := svc.CreateStrategy(store.StrategyRecord{
			Name:            in.Name,
			BrokerAccountID: in.BrokerAccountID,
			Enabled:         in.Enabled,
			AutoExecute:     in.AutoExecute,
			AutoCCPositions: in.AutoCCPositions,
			Spec:            in.Spec,
		})
		if err != nil {
			return nil, store.StrategyRecord{}, wrapToolError("strategy_create", err)
		}
		return nil, created, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "strategy_update",
		Description: "Partially update an existing strategy. Only provided fields are changed; omitted fields keep their existing values.",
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
