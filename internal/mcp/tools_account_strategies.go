package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/store"
)

type accountStrategyListInput struct {
	BrokerAccountID *int64 `json:"broker_account_id,omitempty" jsonschema:"Filter by broker account ID"`
	StrategyID      *int64 `json:"strategy_id,omitempty" jsonschema:"Filter by attached strategy ID"`
	Mode            string `json:"mode,omitempty" jsonschema:"Filter by binding mode: signal_only or auto"`
	Enabled         *bool  `json:"enabled,omitempty" jsonschema:"Filter by enabled state (true = active, false = paused)"`
}

type accountStrategyListOutput struct {
	AccountStrategies []store.AccountStrategyRecord `json:"account_strategies"`
	Count             int                           `json:"count"`
}

type accountStrategyUpsertInput struct {
	BrokerAccountID int64  `json:"broker_account_id" jsonschema:"Target broker account ID (from broker_account_list)"`
	StrategyID      int64  `json:"strategy_id" jsonschema:"Strategy ID to bind (from strategy_list)"`
	Mode            string `json:"mode,omitempty" jsonschema:"Execution mode: signal_only (default when creating; scheduled scan & signal generation only, no orders) or auto (WARNING: automatically submits real orders on broker_account_id when scheduled scan triggers)"`
	Enabled         *bool  `json:"enabled,omitempty" jsonschema:"Set true to activate or false to pause scheduled execution for this account-strategy binding (defaults to true when creating)"`
	Position        *int   `json:"position,omitempty" jsonschema:"Optional display ordering position (>= 0)"`
}

type accountStrategyDeleteInput struct {
	BrokerAccountID int64 `json:"broker_account_id" jsonschema:"Broker account ID"`
	StrategyID      int64 `json:"strategy_id" jsonschema:"Strategy ID to detach"`
}

type experimentDeployInput struct {
	ExperimentID    int64  `json:"experiment_id" jsonschema:"Experiment ID whose frozen strategies will be attached to broker_account_id (from experiment_list)"`
	BrokerAccountID int64  `json:"broker_account_id" jsonschema:"Target broker account ID (from broker_account_list)"`
	Mode            string `json:"mode,omitempty" jsonschema:"Execution mode for attached strategies: signal_only (default, no orders) or auto (WARNING: automatically submits real orders on broker_account_id)"`
	Enabled         *bool  `json:"enabled,omitempty" jsonschema:"Whether attached bindings start active (defaults to true)"`
	ApplyRiskPolicy bool   `json:"apply_risk_policy,omitempty" jsonschema:"When true, copies the Experiment's portfolio risk_policy onto the target BrokerAccount"`
}

func registerAccountStrategyTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "account_strategy_list",
		Description: "List account-strategy bindings (each binding attaches a static Strategy to a BrokerAccount in signal_only or auto-execution mode).",
		InputSchema: schemaWithEnums[accountStrategyListInput](map[string][]any{
			"mode": {"signal_only", "auto"},
		}),
		Annotations: readOnlyAnn("List Account Strategies", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in accountStrategyListInput) (*mcp.CallToolResult, accountStrategyListOutput, error) {
		items, err := svc.ListAccountStrategies(store.AccountStrategyFilter{
			BrokerAccountID: in.BrokerAccountID,
			StrategyID:      in.StrategyID,
			Mode:            in.Mode,
			Enabled:         in.Enabled,
		})
		if err != nil {
			return nil, accountStrategyListOutput{}, wrapToolError("account_strategy_list", err)
		}
		if items == nil {
			items = []store.AccountStrategyRecord{}
		}
		return nil, accountStrategyListOutput{
			AccountStrategies: items,
			Count:             len(items),
		}, nil
	})

	if opts.ReadOnly {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "account_strategy_upsert",
		Description: "Attach a static Strategy directly to a BrokerAccount, or update its execution mode (signal_only vs auto), enabled state, or position. Defaults to mode='signal_only' when omitted on creation. WARNING: mode='auto' enables automated real order execution on broker_account_id (both sandbox and production) — always inspect broker_account_portfolio first and confirm with the user.",
		InputSchema: schemaWithEnums[accountStrategyUpsertInput](map[string][]any{
			"mode": {"signal_only", "auto"},
		}),
		Annotations: writeAnn("Upsert Account Strategy", false, true),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in accountStrategyUpsertInput) (*mcp.CallToolResult, store.AccountStrategyRecord, error) {
		saved, err := svc.UpsertAccountStrategy(in.BrokerAccountID, in.StrategyID, app.UpsertAccountStrategyInput{
			Mode:     in.Mode,
			Enabled:  in.Enabled,
			Position: in.Position,
		})
		if err != nil {
			return nil, store.AccountStrategyRecord{}, wrapToolError("account_strategy_upsert", err)
		}
		return nil, saved, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "account_strategy_delete",
		Description: "Detach a strategy from a broker account. Stops scheduled execution for that account-strategy pair without deleting the strategy template or closing existing open positions.",
		Annotations: destructiveAnn("Delete Account Strategy", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in accountStrategyDeleteInput) (*mcp.CallToolResult, statusOutput, error) {
		if err := svc.DeleteAccountStrategy(in.BrokerAccountID, in.StrategyID); err != nil {
			return nil, statusOutput{}, wrapToolError("account_strategy_delete", err)
		}
		return nil, statusOutput{Status: "deleted"}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_deploy",
		Description: "One-click promote an Experiment's frozen strategies directly onto a BrokerAccount. Automatically saves any backtest-only or modified snapshot strategies as new Strategies, reuses identical saved Strategies, attaches all of them to broker_account_id, and optionally applies the Experiment's risk_policy to the account. WARNING: mode='auto' enables automated real order execution — verify broker_account_portfolio first.",
		InputSchema: schemaWithEnums[experimentDeployInput](map[string][]any{
			"mode": {"signal_only", "auto"},
		}),
		Annotations: writeAnn("Deploy Experiment", false, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in experimentDeployInput) (*mcp.CallToolResult, app.DeployExperimentResult, error) {
		res, err := svc.DeployExperimentToAccount(in.ExperimentID, app.DeployExperimentInput{
			BrokerAccountID: in.BrokerAccountID,
			Mode:            in.Mode,
			Enabled:         in.Enabled,
			ApplyRiskPolicy: in.ApplyRiskPolicy,
		})
		if err != nil {
			return nil, app.DeployExperimentResult{}, wrapToolError("experiment_deploy", err)
		}
		return nil, res, nil
	})
}
