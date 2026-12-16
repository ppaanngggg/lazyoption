package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/engine"
	"lazyoption/internal/executor"
	"lazyoption/internal/store"
)

type brokerAccountListOutput struct {
	Accounts []store.BrokerAccountRecord `json:"accounts"`
	Count    int                         `json:"count"`
}

type brokerAccountIDInput struct {
	ID int64 `json:"id" jsonschema:"Broker account ID"`
}

type brokerAccountEquitySnapshotsInput struct {
	ID       int64  `json:"id" jsonschema:"Broker account ID"`
	FromDate string `json:"from_date,omitempty" jsonschema:"Optional inclusive start date (YYYY-MM-DD US Eastern)"`
	ToDate   string `json:"to_date,omitempty" jsonschema:"Optional inclusive end date (YYYY-MM-DD US Eastern)"`
	Limit    int    `json:"limit,omitempty" jsonschema:"Maximum number of daily snapshots to return (default 365)"`
}

type brokerAccountEquitySnapshotsOutput struct {
	Snapshots []store.AccountEquitySnapshotRecord `json:"snapshots"`
	Count     int                                 `json:"count"`
}

type brokerAccountOrdersOutput struct {
	Orders []app.BrokerAccountOrder `json:"orders"`
	Count  int                      `json:"count"`
}

type brokerAccountOrderCancelInput struct {
	ID            int64  `json:"id" jsonschema:"Broker account ID (from broker_account_list)"`
	BrokerOrderID string `json:"broker_order_id" jsonschema:"Broker order ID to cancel (from broker_account_orders)"`
}

type createBrokerAccountInput struct {
	Name       string                   `json:"name" jsonschema:"Display name for this broker account"`
	Provider   string                   `json:"provider,omitempty" jsonschema:"Broker provider: alpaca (default)"`
	Env        string                   `json:"env,omitempty" jsonschema:"Environment: sandbox (default) or production"`
	AccountID  string                   `json:"account_id" jsonschema:"Alpaca API Key ID"`
	Token      string                   `json:"token" jsonschema:"Alpaca API Secret Key (write-only)"`
	RiskPolicy engine.PortfolioRiskSpec `json:"risk_policy,omitempty" jsonschema:"Account-level portfolio risk limits (max_open_positions, max_trades_per_day)"`
}

type updateBrokerAccountInput struct {
	ID         int64                     `json:"id" jsonschema:"Broker account ID to update"`
	Name       *string                   `json:"name,omitempty" jsonschema:"New display name"`
	Provider   *string                   `json:"provider,omitempty" jsonschema:"Broker provider: alpaca"`
	Env        *string                   `json:"env,omitempty" jsonschema:"Environment: sandbox or production"`
	AccountID  *string                   `json:"account_id,omitempty" jsonschema:"Alpaca API Key ID"`
	Token      *string                   `json:"token,omitempty" jsonschema:"New API Secret Key (omit to keep existing)"`
	RiskPolicy *engine.PortfolioRiskSpec `json:"risk_policy,omitempty" jsonschema:"Updated account-level portfolio risk limits"`
}

func registerBrokerAccountTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "broker_account_list",
		Description: "List all configured broker accounts (credentials masked).",
		Annotations: readOnlyAnn("List Broker Accounts", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, brokerAccountListOutput, error) {
		accounts, err := svc.ListBrokerAccounts()
		if err != nil {
			return nil, brokerAccountListOutput{}, err
		}
		if accounts == nil {
			accounts = []store.BrokerAccountRecord{}
		}
		return nil, brokerAccountListOutput{Accounts: accounts, Count: len(accounts)}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "broker_account_portfolio",
		Description: "Fetch live account balances (equity, cash, option buying power), environment (sandbox vs production), and current broker positions for a broker account. Always call before enabling an auto account-strategy binding to verify buying power and environment.",
		Annotations: readOnlyAnn("Get Broker Portfolio", true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in brokerAccountIDInput) (*mcp.CallToolResult, executor.AccountPortfolio, error) {
		portfolio, err := svc.GetBrokerAccountPortfolio(ctx, in.ID)
		if err != nil {
			return nil, executor.AccountPortfolio{}, wrapToolError("broker_account_portfolio", err)
		}
		return nil, portfolio, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "broker_account_equity_snapshots",
		Description: "List persisted daily equity snapshots (equity, cash, option BP, unrealized/realized P&L) for a live or sandbox broker account to compare against backtest equity curves.",
		Annotations: readOnlyAnn("List Broker Account Equity Snapshots", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in brokerAccountEquitySnapshotsInput) (*mcp.CallToolResult, brokerAccountEquitySnapshotsOutput, error) {
		snaps, err := svc.ListBrokerAccountEquitySnapshots(in.ID, in.FromDate, in.ToDate, in.Limit)
		if err != nil {
			return nil, brokerAccountEquitySnapshotsOutput{}, wrapToolError("broker_account_equity_snapshots", err)
		}
		if snaps == nil {
			snaps = []store.AccountEquitySnapshotRecord{}
		}
		return nil, brokerAccountEquitySnapshotsOutput{Snapshots: snaps, Count: len(snaps)}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "broker_account_orders",
		Description: "Fetch live raw orders directly from the brokerage for a broker account (including manually placed external orders and multi-leg leg details), annotated with local LazyOption order/strategy linkage when present.",
		Annotations: readOnlyAnn("List Live Broker Orders", true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in brokerAccountIDInput) (*mcp.CallToolResult, brokerAccountOrdersOutput, error) {
		orders, err := svc.ListBrokerAccountOrders(ctx, in.ID)
		if err != nil {
			return nil, brokerAccountOrdersOutput{}, wrapToolError("broker_account_orders", err)
		}
		if orders == nil {
			orders = []app.BrokerAccountOrder{}
		}
		return nil, brokerAccountOrdersOutput{
			Orders: orders,
			Count:  len(orders),
		}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "reconciliation_summary",
		Description: "Return the cached position-drift reconciliation summary across all checked broker accounts (zero live broker calls).",
		Annotations: readOnlyAnn("Get Reconciliation Summary", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, app.ReconciliationSummary, error) {
		return nil, svc.GetReconciliationSummary(), nil
	})

	if opts.ReadOnly {
		return
	}

	if !opts.DisableTrading {
		mcp.AddTool(s, &mcp.Tool{
			Name:        "broker_account_order_cancel",
			Description: "Cancel a live open order directly at the brokerage by broker_order_id (works for both LazyOption-managed and external/manual broker orders) and sync local orders.",
			Annotations: destructiveAnn("Cancel Live Broker Order", true),
		}, func(ctx context.Context, _ *mcp.CallToolRequest, in brokerAccountOrderCancelInput) (*mcp.CallToolResult, statusOutput, error) {
			if err := svc.CancelBrokerAccountOrder(ctx, in.ID, in.BrokerOrderID); err != nil {
				return nil, statusOutput{}, wrapToolError("broker_account_order_cancel", err)
			}
			return nil, statusOutput{Status: "canceled", Resource: "broker_order"}, nil
		})
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "broker_account_create",
		Description: "Create a new Alpaca broker account profile (sandbox or production).",
		InputSchema: schemaWithEnums[createBrokerAccountInput](map[string][]any{
			"provider": {"alpaca"},
			"env":      {"sandbox", "production"},
		}),
		Annotations: writeAnn("Create Broker Account", false, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in createBrokerAccountInput) (*mcp.CallToolResult, store.BrokerAccountRecord, error) {
		created, err := svc.CreateBrokerAccount(app.BrokerAccountInput{
			Name:       in.Name,
			Provider:   in.Provider,
			Env:        in.Env,
			AccountID:  in.AccountID,
			Token:      in.Token,
			RiskPolicy: in.RiskPolicy,
		})
		if err != nil {
			return nil, store.BrokerAccountRecord{}, wrapToolError("broker_account_create", err)
		}
		return nil, created, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "broker_account_update",
		Description: "Partially update an existing broker account. Only supplied fields are modified; omitted fields retain their current values.",
		InputSchema: schemaWithEnums[updateBrokerAccountInput](map[string][]any{
			"provider": {"alpaca"},
			"env":      {"sandbox", "production"},
		}),
		Annotations: writeAnn("Update Broker Account", true, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in updateBrokerAccountInput) (*mcp.CallToolResult, store.BrokerAccountRecord, error) {
		updated, err := svc.PatchBrokerAccount(in.ID, app.BrokerAccountPatch{
			Name:       in.Name,
			Provider:   in.Provider,
			Env:        in.Env,
			AccountID:  in.AccountID,
			Token:      in.Token,
			RiskPolicy: in.RiskPolicy,
		})
		if err != nil {
			return nil, store.BrokerAccountRecord{}, wrapToolError("broker_account_update", err)
		}
		return nil, updated, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "broker_account_delete",
		Description: "Delete a broker account profile by ID (cleans up its account_strategies and account_scan_runs and clears settings.market_data_account_id if matched). Does not close or affect positions at the broker.",
		Annotations: destructiveAnn("Delete Broker Account", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in brokerAccountIDInput) (*mcp.CallToolResult, statusOutput, error) {
		if err := svc.DeleteBrokerAccount(in.ID); err != nil {
			return nil, statusOutput{}, wrapToolError("broker_account_delete", err)
		}
		return nil, statusOutput{Status: "deleted", Resource: "broker_account", ID: in.ID}, nil
	})
}
