package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/store"
)

type deploymentListInput struct {
	StrategyID      *int64 `json:"strategy_id,omitempty" jsonschema:"Filter by strategy ID"`
	BrokerAccountID *int64 `json:"broker_account_id,omitempty" jsonschema:"Filter by broker account ID"`
	Mode            string `json:"mode,omitempty" jsonschema:"Filter by deployment mode: signal_only or auto"`
	Enabled         *bool  `json:"enabled,omitempty" jsonschema:"Filter by enabled state (true = active, false = paused)"`
}

type deploymentListOutput struct {
	Deployments []store.DeploymentRecord `json:"deployments"`
	Count       int                      `json:"count"`
}

type deploymentCreateInput struct {
	StrategyID      int64  `json:"strategy_id" jsonschema:"Strategy ID to deploy (from strategy_list)"`
	Mode            string `json:"mode" jsonschema:"Deployment mode: signal_only (scheduled scan & signal generation only, no orders) or auto (WARNING: automatically submits real orders on broker_account_id when scheduled scan triggers)"`
	BrokerAccountID *int64 `json:"broker_account_id,omitempty" jsonschema:"Broker account ID (from broker_account_list). REQUIRED when mode=auto; MUST be omitted when mode=signal_only."`
	Enabled         *bool  `json:"enabled,omitempty" jsonschema:"Whether the deployment starts active (defaults to true)"`
}

type deploymentUpdateInput struct {
	ID              int64   `json:"id" jsonschema:"Deployment ID to update (from deployment_list)"`
	Enabled         *bool   `json:"enabled,omitempty" jsonschema:"Set true to resume or false to pause scheduled execution"`
	Mode            *string `json:"mode,omitempty" jsonschema:"Switch mode: signal_only or auto (switching to auto requires broker_account_id)"`
	BrokerAccountID *int64  `json:"broker_account_id,omitempty" jsonschema:"Broker account ID for auto mode"`
}

type deploymentIDInput struct {
	ID int64 `json:"id" jsonschema:"Deployment ID"`
}

func registerDeploymentTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "deployment_list",
		Description: "List strategy deployments (bindings of a static Strategy to live scheduled scanning in signal_only or auto-execution mode on a specific BrokerAccount).",
		InputSchema: schemaWithEnums[deploymentListInput](map[string][]any{
			"mode": {store.DeploymentModeSignalOnly, store.DeploymentModeAuto},
		}),
		Annotations: readOnlyAnn("List Deployments", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in deploymentListInput) (*mcp.CallToolResult, deploymentListOutput, error) {
		items, err := svc.ListDeployments(store.DeploymentFilter{
			StrategyID:      in.StrategyID,
			BrokerAccountID: in.BrokerAccountID,
			Mode:            in.Mode,
			Enabled:         in.Enabled,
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
		Description: "Deploy a static Strategy for scheduled live operation. Use mode='signal_only' (broker_account_id omitted; uses settings.market_data_account_id) for dry signal generation, or mode='auto' (broker_account_id required) to automatically submit broker orders on schedule. WARNING: mode='auto' places real orders on both sandbox and production accounts — call broker_account_portfolio first to verify env and buying power, and confirm with the user.",
		InputSchema: schemaWithEnums[deploymentCreateInput](map[string][]any{
			"mode": {store.DeploymentModeSignalOnly, store.DeploymentModeAuto},
		}),
		Annotations: writeAnn("Create Deployment", false, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in deploymentCreateInput) (*mcp.CallToolResult, store.DeploymentRecord, error) {
		created, err := svc.CreateDeployment(app.CreateDeploymentInput{
			StrategyID:      in.StrategyID,
			Mode:            in.Mode,
			BrokerAccountID: in.BrokerAccountID,
			Enabled:         in.Enabled,
		})
		if err != nil {
			return nil, store.DeploymentRecord{}, wrapToolError("deployment_create", err)
		}
		return nil, created, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "deployment_update",
		Description: "Pause/resume (enabled=false/true) or update mode/broker_account_id on an existing strategy deployment. WARNING: enabling or switching to mode='auto' activates live scheduled order submission.",
		InputSchema: schemaWithEnums[deploymentUpdateInput](map[string][]any{
			"mode": {store.DeploymentModeSignalOnly, store.DeploymentModeAuto},
		}),
		Annotations: writeAnn("Update Deployment", true, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in deploymentUpdateInput) (*mcp.CallToolResult, store.DeploymentRecord, error) {
		updated, err := svc.UpdateDeployment(in.ID, app.UpdateDeploymentInput{
			Enabled:         in.Enabled,
			Mode:            in.Mode,
			BrokerAccountID: in.BrokerAccountID,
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
}
