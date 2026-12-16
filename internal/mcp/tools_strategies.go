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

type strategyPerformanceInput struct {
	BrokerAccountID *int64 `json:"broker_account_id,omitempty" jsonschema:"Optional broker account ID to scope strategy performance metrics to a single account. Omit to aggregate across all accounts."`
}

type strategyIDInput struct {
	ID int64 `json:"id" jsonschema:"Strategy ID"`
}

type createStrategyInput struct {
	Name string              `json:"name" jsonschema:"Strategy display name"`
	Spec engine.StrategySpec `json:"spec" jsonschema:"Declarative StrategySpec (symbols, schedule, filters, legs with per-leg DTE, constraints, sizing, entry, exits, max_open_positions). Call strategy_presets for ready-to-use templates."`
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
		Description: "List all configured static option strategy definitions. Use account_strategy_list to see which strategies are bound to broker accounts.",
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
		Description: "Get aggregated order counts, credit collected, collateral deployed, and estimated ROC per strategy. Pass broker_account_id to scope performance metrics to a single broker account.",
		Annotations: readOnlyAnn("Strategy Performance", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in strategyPerformanceInput) (*mcp.CallToolResult, strategyPerformanceOutput, error) {
		perf, err := svc.GetStrategyPerformance(in.BrokerAccountID)
		if err != nil {
			return nil, strategyPerformanceOutput{}, wrapToolError("strategy_performance", err)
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
		Description: "Create a pure static option Strategy definition using declarative StrategySpec (legs with per-leg DTE, schedule, filters, constraints, sizing, entry, exits with explicit per-rule order_type). Creating a strategy does NOT start live scanning or trading — call account_strategy_upsert afterwards to bind it to an account, or pass its ID to experiment_create to backtest it.",
		Annotations: writeAnn("Create Strategy", false, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in createStrategyInput) (*mcp.CallToolResult, store.StrategyRecord, error) {
		created, err := svc.CreateStrategy(store.StrategyRecord{
			Name: in.Name,
			Spec: in.Spec,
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
		Description: "Delete a strategy by ID (unlinks it from account_strategies while preserving broker accounts, scan runs, signals, orders, and trade groups). Does not close existing open positions.",
		Annotations: destructiveAnn("Delete Strategy", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in strategyIDInput) (*mcp.CallToolResult, statusOutput, error) {
		if err := svc.DeleteStrategy(in.ID); err != nil {
			return nil, statusOutput{}, wrapToolError("strategy_delete", err)
		}
		return nil, statusOutput{Status: "deleted", Resource: "strategy", ID: in.ID}, nil
	})
}
