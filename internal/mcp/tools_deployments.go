package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

type deploymentListInput struct {
	StrategyID         *int64 `json:"strategy_id,omitempty" jsonschema:"Filter by attached strategy ID"`
	BrokerAccountID    *int64 `json:"broker_account_id,omitempty" jsonschema:"Filter by broker account ID"`
	SourceExperimentID *int64 `json:"source_experiment_id,omitempty" jsonschema:"Filter by source experiment ID"`
	Mode               string `json:"mode,omitempty" jsonschema:"Filter by deployment mode: signal_only or auto"`
	Enabled            *bool  `json:"enabled,omitempty" jsonschema:"Filter by enabled state (true = active, false = paused)"`
}

type deploymentListOutput struct {
	Deployments []store.DeploymentRecord `json:"deployments"`
	Count       int                      `json:"count"`
}

type deploymentCreateInput struct {
	Name               string                    `json:"name,omitempty" jsonschema:"Optional human-readable deployment name (auto-derived from attached strategies if omitted)"`
	StrategyIDs        []int64                   `json:"strategy_ids" jsonschema:"One or more Strategy IDs to deploy together as a bundle (from strategy_list)"`
	Mode               string                    `json:"mode" jsonschema:"Deployment mode: signal_only (scheduled scan & signal generation only, no orders) or auto (WARNING: automatically submits real orders on broker_account_id when scheduled scan triggers)"`
	BrokerAccountID    *int64                    `json:"broker_account_id,omitempty" jsonschema:"Broker account ID (from broker_account_list). REQUIRED when mode=auto; MUST be omitted when mode=signal_only."`
	RiskPolicy         *engine.PortfolioRiskSpec `json:"risk_policy,omitempty" jsonschema:"Optional deployment-level bundle risk caps (max_open_positions, max_trades_per_day) enforced across all strategies in this deployment (0 = unlimited)"`
	SourceExperimentID *int64                    `json:"source_experiment_id,omitempty" jsonschema:"Optional Experiment ID this deployment was created from"`
	Enabled            *bool                     `json:"enabled,omitempty" jsonschema:"Whether the deployment starts active (defaults to true)"`
}

type deploymentUpdateInput struct {
	ID              int64                     `json:"id" jsonschema:"Deployment ID to update (from deployment_list)"`
	Name            *string                   `json:"name,omitempty" jsonschema:"Updated deployment name"`
	StrategyIDs     *[]int64                  `json:"strategy_ids,omitempty" jsonschema:"Replace the attached strategy IDs (must contain at least one valid strategy ID)"`
	Enabled         *bool                     `json:"enabled,omitempty" jsonschema:"Set true to resume or false to pause scheduled execution for all attached strategies"`
	Mode            *string                   `json:"mode,omitempty" jsonschema:"Switch mode: signal_only or auto (switching to auto requires broker_account_id)"`
	BrokerAccountID *int64                    `json:"broker_account_id,omitempty" jsonschema:"Broker account ID for auto mode"`
	RiskPolicy      *engine.PortfolioRiskSpec `json:"risk_policy,omitempty" jsonschema:"Updated deployment-level bundle risk caps (max_open_positions, max_trades_per_day)"`
}

type deploymentIDInput struct {
	ID int64 `json:"id" jsonschema:"Deployment ID"`
}

type experimentDeployInput struct {
	ExperimentID    int64                     `json:"experiment_id" jsonschema:"Experiment ID to promote into a live/paper Deployment (from experiment_list)"`
	Name            string                    `json:"name,omitempty" jsonschema:"Optional deployment name (defaults to the Experiment name)"`
	Mode            string                    `json:"mode" jsonschema:"Deployment mode: signal_only (no orders) or auto (WARNING: automatically submits real orders on broker_account_id)"`
	BrokerAccountID *int64                    `json:"broker_account_id,omitempty" jsonschema:"Broker account ID (from broker_account_list). REQUIRED when mode=auto; MUST be omitted when mode=signal_only."`
	RiskPolicy      *engine.PortfolioRiskSpec `json:"risk_policy,omitempty" jsonschema:"Optional override for deployment-level risk caps (defaults to inheriting the Experiment's risk_policy)"`
	Enabled         *bool                     `json:"enabled,omitempty" jsonschema:"Whether the created deployment starts active (defaults to true)"`
}

func registerDeploymentTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "deployment_list",
		Description: "List strategy deployments (single- or multi-strategy bundles bound to scheduled scanning in signal_only or auto-execution mode on a BrokerAccount).",
		InputSchema: schemaWithEnums[deploymentListInput](map[string][]any{
			"mode": {store.DeploymentModeSignalOnly, store.DeploymentModeAuto},
		}),
		Annotations: readOnlyAnn("List Deployments", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in deploymentListInput) (*mcp.CallToolResult, deploymentListOutput, error) {
		items, err := svc.ListDeployments(store.DeploymentFilter{
			StrategyID:         in.StrategyID,
			BrokerAccountID:    in.BrokerAccountID,
			SourceExperimentID: in.SourceExperimentID,
			Mode:               in.Mode,
			Enabled:            in.Enabled,
		})
		if err != nil {
			return nil, deploymentListOutput{}, wrapToolError("deployment_list", err)
		}
		if items == nil {
			items = []store.DeploymentRecord{}
		}
		return nil, deploymentListOutput{Deployments: items, Count: len(items)}, nil
	})

	if opts.ReadOnly {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "deployment_create",
		Description: "Deploy one or more static Strategies as a single scheduled Deployment bundle. Use mode='signal_only' (broker_account_id omitted; uses settings.market_data_account_id) for dry signal generation, or mode='auto' (broker_account_id required) to automatically submit broker orders on schedule with optional bundle-level risk_policy. WARNING: mode='auto' places real orders on both sandbox and production accounts — call broker_account_portfolio first to verify env and buying power, and confirm with the user.",
		InputSchema: schemaWithEnums[deploymentCreateInput](map[string][]any{
			"mode": {store.DeploymentModeSignalOnly, store.DeploymentModeAuto},
		}),
		Annotations: writeAnn("Create Deployment", false, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in deploymentCreateInput) (*mcp.CallToolResult, store.DeploymentRecord, error) {
		created, err := svc.CreateDeployment(app.CreateDeploymentInput{
			Name:               in.Name,
			StrategyIDs:        in.StrategyIDs,
			Mode:               in.Mode,
			BrokerAccountID:    in.BrokerAccountID,
			RiskPolicy:         in.RiskPolicy,
			SourceExperimentID: in.SourceExperimentID,
			Enabled:            in.Enabled,
		})
		if err != nil {
			return nil, store.DeploymentRecord{}, wrapToolError("deployment_create", err)
		}
		return nil, created, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "deployment_update",
		Description: "Pause/resume (enabled=false/true) or update name, strategy_ids, mode, broker_account_id, or risk_policy on an existing deployment. WARNING: enabling or switching to mode='auto' activates live scheduled order submission.",
		InputSchema: schemaWithEnums[deploymentUpdateInput](map[string][]any{
			"mode": {store.DeploymentModeSignalOnly, store.DeploymentModeAuto},
		}),
		Annotations: writeAnn("Update Deployment", true, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in deploymentUpdateInput) (*mcp.CallToolResult, store.DeploymentRecord, error) {
		updated, err := svc.UpdateDeployment(in.ID, app.UpdateDeploymentInput{
			Name:            in.Name,
			StrategyIDs:     in.StrategyIDs,
			Enabled:         in.Enabled,
			Mode:            in.Mode,
			BrokerAccountID: in.BrokerAccountID,
			RiskPolicy:      in.RiskPolicy,
		})
		if err != nil {
			return nil, store.DeploymentRecord{}, wrapToolError("deployment_update", err)
		}
		return nil, updated, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "deployment_delete",
		Description: "Delete a strategy deployment by ID, immediately stopping scheduled scanning/execution for that binding. Does not close existing open positions or trade groups.",
		Annotations: destructiveAnn("Delete Deployment", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in deploymentIDInput) (*mcp.CallToolResult, statusOutput, error) {
		if err := svc.DeleteDeployment(in.ID); err != nil {
			return nil, statusOutput{}, wrapToolError("deployment_delete", err)
		}
		return nil, statusOutput{Status: "deleted", Resource: "deployment", ID: in.ID}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "experiment_deploy",
		Description: "One-click deploy an Experiment's frozen strategies into a live/paper Deployment bundle. Automatically saves any backtest-only (or diverged) snapshot strategies as formal Strategies, reuses identical existing Strategies, inherits the Experiment's risk_policy unless overridden, and records source_experiment_id. WARNING: mode='auto' places real orders — call broker_account_portfolio first and confirm with the user.",
		InputSchema: schemaWithEnums[experimentDeployInput](map[string][]any{
			"mode": {store.DeploymentModeSignalOnly, store.DeploymentModeAuto},
		}),
		Annotations: writeAnn("Deploy Experiment", false, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in experimentDeployInput) (*mcp.CallToolResult, app.DeployExperimentResult, error) {
		res, err := svc.DeployExperiment(in.ExperimentID, app.DeployExperimentInput{
			Name:            in.Name,
			Mode:            in.Mode,
			BrokerAccountID: in.BrokerAccountID,
			RiskPolicy:      in.RiskPolicy,
			Enabled:         in.Enabled,
		})
		if err != nil {
			return nil, app.DeployExperimentResult{}, wrapToolError("experiment_deploy", err)
		}
		return nil, res, nil
	})
}
