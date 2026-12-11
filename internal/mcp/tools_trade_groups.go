package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/executor"
	"lazyoption/internal/store"
)

type listTradeGroupsInput struct {
	BrokerAccountID *int64 `json:"broker_account_id,omitempty" jsonschema:"Filter by broker account ID"`
	StrategyID      *int64 `json:"strategy_id,omitempty" jsonschema:"Filter by strategy ID"`
	Status          string `json:"status,omitempty" jsonschema:"Filter by status: open, closed, expired, or assigned"`
	Limit           int    `json:"limit,omitempty" jsonschema:"Maximum items to return (default 50, max 200)"`
	Offset          int    `json:"offset,omitempty" jsonschema:"Pagination offset"`
}

type listTradeGroupsOutput struct {
	TradeGroups []store.TradeGroupRecord `json:"trade_groups"`
	Total       int                      `json:"total"`
	Limit       int                      `json:"limit"`
	Offset      int                      `json:"offset"`
	HasMore     bool                     `json:"has_more"`
}

type tradeGroupIDInput struct {
	ID int64 `json:"id" jsonschema:"Trade group ID"`
}

type closeTradeGroupInput struct {
	ID         int64   `json:"id" jsonschema:"Trade group ID to close"`
	Quantity   int     `json:"quantity,omitempty" jsonschema:"Contracts to close (defaults to remaining quantity)"`
	OrderType  string  `json:"order_type,omitempty" jsonschema:"Order type: limit or market"`
	LimitPrice float64 `json:"limit_price,omitempty" jsonschema:"Limit debit price per contract (required for limit orders)"`
	Duration   string  `json:"duration,omitempty" jsonschema:"Order duration: day or gtc"`
}

type markTradeGroupInput struct {
	ID         int64   `json:"id" jsonschema:"Trade group ID to mark"`
	Status     string  `json:"status" jsonschema:"Target status: closed, expired, or assigned"`
	Quantity   int     `json:"quantity,omitempty" jsonschema:"Quantity to settle (defaults to remaining quantity)"`
	ClosePrice float64 `json:"close_price,omitempty" jsonschema:"Closing debit price per contract (for realized PnL calculation)"`
	Notes      string  `json:"notes,omitempty" jsonschema:"Optional note explaining manual status update"`
}

type claimBrokerPositionInput struct {
	BrokerAccountID int64                   `json:"broker_account_id" jsonschema:"Broker account ID owning the untracked position"`
	StrategyID      *int64                  `json:"strategy_id,omitempty" jsonschema:"Optional strategy ID to associate with this trade group"`
	Symbol          string                  `json:"symbol" jsonschema:"Underlying ticker symbol"`
	Structure       string                  `json:"structure" jsonschema:"Option structure: csp, cc, bull_put_spread, bear_call_spread, or iron_condor"`
	Expiration      string                  `json:"expiration" jsonschema:"Expiration date YYYY-MM-DD"`
	Legs            []store.SignalLegRecord `json:"legs" jsonschema:"Option legs matching the broker positions"`
	Quantity        int                     `json:"quantity" jsonschema:"Contract quantity"`
	EntryCredit     float64                 `json:"entry_credit" jsonschema:"Entry credit per contract"`
	Collateral      float64                 `json:"collateral,omitempty" jsonschema:"Optional collateral amount"`
	Notes           string                  `json:"notes,omitempty" jsonschema:"Optional notes"`
}

func registerTradeGroupTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "trade_group_list",
		Description: "List tracked trade groups (open/closed/expired/assigned option positions) with optional filtering and pagination.",
		Annotations: readOnlyAnn("List Trade Groups", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in listTradeGroupsInput) (*mcp.CallToolResult, listTradeGroupsOutput, error) {
		groups, err := svc.ListTradeGroups(store.TradeGroupFilter{
			BrokerAccountID: in.BrokerAccountID,
			StrategyID:      in.StrategyID,
			Status:          in.Status,
		})
		if err != nil {
			return nil, listTradeGroupsOutput{}, err
		}
		page, total, limit, offset, hasMore := paginateSlice(groups, in.Limit, in.Offset, 50, 200)
		return nil, listTradeGroupsOutput{
			TradeGroups: page,
			Total:       total,
			Limit:       limit,
			Offset:      offset,
			HasMore:     hasMore,
		}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "broker_account_reconcile",
		Description: "Compare local open trade groups against live broker positions for an account and report any quantity drift.",
		Annotations: readOnlyAnn("Reconcile Broker Account", true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in brokerAccountIDInput) (*mcp.CallToolResult, executor.AccountReconciliation, error) {
		rec, err := svc.ReconcileBrokerAccount(ctx, in.ID)
		if err != nil {
			return nil, executor.AccountReconciliation{}, err
		}
		return nil, rec, nil
	})

	if opts.ReadOnly {
		return
	}

	if !opts.DisableTrading {
		mcp.AddTool(s, &mcp.Tool{
			Name:        "trade_group_close",
			Description: "Submit a closing broker order for an open trade group (subject to sandbox-only execution safeguards).",
			Annotations: destructiveAnn("Close Trade Group", true),
		}, func(ctx context.Context, _ *mcp.CallToolRequest, in closeTradeGroupInput) (*mcp.CallToolResult, store.TradeOrderRecord, error) {
			ord, err := svc.CloseTradeGroup(ctx, in.ID, executor.CloseTradeGroupOptions{
				Quantity:   in.Quantity,
				OrderType:  in.OrderType,
				LimitPrice: in.LimitPrice,
				Duration:   in.Duration,
			})
			if err != nil {
				return nil, store.TradeOrderRecord{}, err
			}
			return nil, ord, nil
		})
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "trade_group_mark",
		Description: "Manually mark a trade group as closed, expired, or assigned without placing a broker order.",
		Annotations: writeAnn("Mark Trade Group", false, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in markTradeGroupInput) (*mcp.CallToolResult, store.TradeGroupRecord, error) {
		updated, err := svc.MarkTradeGroup(in.ID, executor.MarkTradeGroupInput{
			Status:     in.Status,
			Quantity:   in.Quantity,
			ClosePrice: in.ClosePrice,
			Notes:      in.Notes,
		})
		if err != nil {
			return nil, store.TradeGroupRecord{}, err
		}
		return nil, updated, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "trade_group_delete",
		Description: "Delete a local trade group record by ID.",
		Annotations: destructiveAnn("Delete Trade Group", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in tradeGroupIDInput) (*mcp.CallToolResult, statusOutput, error) {
		if err := svc.DeleteTradeGroup(in.ID); err != nil {
			return nil, statusOutput{}, err
		}
		return nil, statusOutput{Status: "deleted"}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "broker_position_claim",
		Description: "Claim untracked broker option position(s) into a local trade group so reconciliation and exit monitoring track them.",
		Annotations: writeAnn("Claim Broker Position", false, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in claimBrokerPositionInput) (*mcp.CallToolResult, store.TradeGroupRecord, error) {
		created, err := svc.ClaimBrokerPosition(in.BrokerAccountID, executor.ClaimPositionInput{
			StrategyID:  in.StrategyID,
			Symbol:      in.Symbol,
			Structure:   in.Structure,
			Expiration:  in.Expiration,
			Legs:        in.Legs,
			Quantity:    in.Quantity,
			EntryCredit: in.EntryCredit,
			Collateral:  in.Collateral,
			Notes:       in.Notes,
		})
		if err != nil {
			return nil, store.TradeGroupRecord{}, err
		}
		return nil, created, nil
	})
}
