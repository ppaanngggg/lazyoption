package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/executor"
	"lazyoption/internal/store"
)

type executeSignalInput struct {
	SignalID  int64  `json:"signal_id" jsonschema:"Signal ID to execute"`
	Quantity  int    `json:"quantity,omitempty" jsonschema:"Number of contracts (defaults to strategy order_quantity or 1)"`
	OrderType string `json:"order_type,omitempty" jsonschema:"Order type: limit or market"`
	Duration  string `json:"duration,omitempty" jsonschema:"Order duration: day or gtc"`
}

type listOrdersInput struct {
	BrokerAccountID *int64 `json:"broker_account_id,omitempty" jsonschema:"Filter by broker account ID"`
	StrategyID      *int64 `json:"strategy_id,omitempty" jsonschema:"Filter by strategy ID"`
	Status          string `json:"status,omitempty" jsonschema:"Filter by order status (e.g. open, filled, canceled, rejected)"`
	Limit           int    `json:"limit,omitempty" jsonschema:"Maximum orders to return (default 50, max 200)"`
	Offset          int    `json:"offset,omitempty" jsonschema:"Pagination offset"`
}

type listOrdersOutput struct {
	Orders  []store.TradeOrderRecord `json:"orders"`
	Total   int                      `json:"total"`
	Limit   int                      `json:"limit"`
	Offset  int                      `json:"offset"`
	HasMore bool                     `json:"has_more"`
}

type syncOrdersInput struct {
	BrokerAccountID *int64 `json:"broker_account_id,omitempty" jsonschema:"Optional broker account ID; omit to sync all configured accounts"`
}

type orderIDInput struct {
	ID int64 `json:"id" jsonschema:"Trade order ID"`
}

func registerOrderTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "order_list",
		Description: "List persisted broker trade orders with SQL-backed filtering by account, strategy, or status, and pagination (default 50/page, max 200).",
		InputSchema: schemaWithEnums[listOrdersInput](map[string][]any{
			"status": {"all", "active", "submitting", "pending", "open", "partially_filled", "filled", "pending_cancel", "canceled", "expired", "rejected"},
		}),
		Annotations: readOnlyAnn("List Orders", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in listOrdersInput) (*mcp.CallToolResult, listOrdersOutput, error) {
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
		orders, total, err := svc.ListOrdersPage(store.TradeOrderFilter{
			BrokerAccountID: in.BrokerAccountID,
			StrategyID:      in.StrategyID,
			Status:          in.Status,
			Limit:           limit,
			Offset:          offset,
		})
		if err != nil {
			return nil, listOrdersOutput{}, err
		}
		return nil, listOrdersOutput{
			Orders:  orders,
			Total:   total,
			Limit:   limit,
			Offset:  offset,
			HasMore: offset+len(orders) < total,
		}, nil
	})

	if opts.ReadOnly {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "order_sync",
		Description: "Sync live order statuses from the broker into LazyOption and reconcile open trade groups. Call before trade_group_close or order_cancel to ensure state is fresh.",
		Annotations: writeAnn("Sync Broker Orders", true, true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in syncOrdersInput) (*mcp.CallToolResult, listOrdersOutput, error) {
		orders, err := svc.SyncOrders(ctx, in.BrokerAccountID)
		if err != nil {
			return nil, listOrdersOutput{}, wrapToolError("order_sync", err)
		}
		page, total, limit, offset, hasMore := paginateSlice(orders, 100, 0, 100, 200)
		return nil, listOrdersOutput{
			Orders:  page,
			Total:   total,
			Limit:   limit,
			Offset:  offset,
			HasMore: hasMore,
		}, nil
	})

	if opts.DisableTrading {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "signal_execute",
		Description: "Submit a REAL broker opening order for a persisted trade signal (supports both sandbox and production Alpaca accounts). The signal's strategy must have an explicit broker_account_id assigned (signal-only strategies cannot execute). Always inspect signal_payoff and broker_account_portfolio first, and obtain explicit user confirmation before calling.",
		InputSchema: schemaWithEnums[executeSignalInput](map[string][]any{
			"order_type": {"limit", "market"},
			"duration":   {"day", "gtc"},
		}),
		Annotations: destructiveAnn("Execute Signal", true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in executeSignalInput) (*mcp.CallToolResult, store.TradeOrderRecord, error) {
		created, err := svc.ExecuteSignal(ctx, in.SignalID, executor.ExecuteOptions{
			Quantity:  in.Quantity,
			OrderType: in.OrderType,
			Duration:  in.Duration,
		})
		if err != nil {
			return nil, store.TradeOrderRecord{}, wrapToolError("signal_execute", err)
		}
		return nil, created, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "order_cancel",
		Description: "Cancel an open order at the broker by local order ID (from order_list). Call order_sync first to verify the order is still open, and confirm with the user before canceling.",
		Annotations: destructiveAnn("Cancel Order", true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in orderIDInput) (*mcp.CallToolResult, *store.TradeOrderRecord, error) {
		updated, err := svc.CancelOrder(ctx, in.ID)
		if err != nil {
			return nil, nil, wrapToolError("order_cancel", err)
		}
		return nil, updated, nil
	})
}
