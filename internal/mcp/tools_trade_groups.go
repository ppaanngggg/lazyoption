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
	ID         int64   `json:"id" jsonschema:"Trade group ID to close (from trade_group_list)"`
	Quantity   int     `json:"quantity,omitempty" jsonschema:"Number of contracts to close (defaults to remaining_quantity)"`
	OrderType  string  `json:"order_type,omitempty" jsonschema:"Order type: limit or market (prefer limit unless user asks for market)"`
	LimitPrice float64 `json:"limit_price,omitempty" jsonschema:"Limit debit price in per-share USD (e.g. 1.25 = $125 per 100-share contract; required when order_type=limit)"`
	Duration   string  `json:"duration,omitempty" jsonschema:"Order duration: day or gtc"`
}

type markTradeGroupInput struct {
	ID         int64   `json:"id" jsonschema:"Trade group ID to mark (from trade_group_list)"`
	Status     string  `json:"status" jsonschema:"Target local status: closed, expired, or assigned"`
	Quantity   int     `json:"quantity,omitempty" jsonschema:"Number of contracts to settle (defaults to remaining_quantity)"`
	ClosePrice float64 `json:"close_price,omitempty" jsonschema:"Closing debit price in per-share USD (e.g. 0.50 = $50 per 100-share contract; used for realized PnL when status=closed, ignored for expired)"`
	Notes      string  `json:"notes,omitempty" jsonschema:"Optional note explaining manual status update"`
}

type claimPositionLegInput struct {
	LegIndex       int     `json:"leg_index,omitempty" jsonschema:"Optional 0-based leg index"`
	Action         string  `json:"action" jsonschema:"Opening leg action: sell, buy, sell_to_open, or buy_to_open"`
	OptionType     string  `json:"option_type" jsonschema:"Option right: put or call"`
	ContractSymbol string  `json:"contract_symbol" jsonschema:"OCC option contract symbol (e.g. AAPL260619P00190000)"`
	Strike         float64 `json:"strike" jsonschema:"Option strike price in USD"`
	Expiration     string  `json:"expiration,omitempty" jsonschema:"Optional leg expiration YYYY-MM-DD (defaults to group expiration)"`
	Quantity       int     `json:"quantity,omitempty" jsonschema:"Optional per-spread leg ratio (default 1)"`
}

type claimBrokerPositionInput struct {
	BrokerAccountID int64                   `json:"broker_account_id" jsonschema:"Broker account ID owning the untracked position (from broker_account_list)"`
	StrategyID      *int64                  `json:"strategy_id,omitempty" jsonschema:"Optional strategy ID to associate with this trade group"`
	Symbol          string                  `json:"symbol" jsonschema:"Underlying ticker symbol (e.g. AAPL)"`
	Structure       string                  `json:"structure" jsonschema:"Option structure (csp, cc, bull_put_spread, bear_call_spread, iron_condor, iron_butterfly, strangle, straddle, bull_call_spread, bear_put_spread, calendar_spread, long_call, long_put, or custom)"`
	Expiration      string                  `json:"expiration" jsonschema:"Expiration date YYYY-MM-DD (US Eastern)"`
	Legs            []claimPositionLegInput `json:"legs" jsonschema:"Option legs matching the broker positions"`
	Quantity        int                     `json:"quantity" jsonschema:"Number of contracts"`
	EntryCredit     float64                 `json:"entry_credit" jsonschema:"Signed entry net credit in per-share USD (>0 for credit received, <0 for debit paid; e.g. 2.00 = $200 credit, -2.50 = $250 debit per 100-share contract)"`
	Collateral      float64                 `json:"collateral,omitempty" jsonschema:"Optional total collateral in USD (e.g. 5000 for a $50 strike CSP x 1 contract)"`
	Notes           string                  `json:"notes,omitempty" jsonschema:"Optional notes"`
}

type reconciliationOutput struct {
	executor.AccountReconciliation
	BrokerAccountName string `json:"broker_account_name,omitempty"`
	Env               string `json:"env,omitempty"`
}

func registerTradeGroupTools(s *mcp.Server, svc *app.Service, opts Options) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "trade_group_list",
		Description: "List tracked trade groups (open/closed/expired/assigned option positions) with SQL-backed filtering and pagination (default 50/page, max 200). Note: entry_credit is per-share USD; collateral and realized_pl are total USD.",
		InputSchema: schemaWithEnums[listTradeGroupsInput](map[string][]any{
			"status": {"all", "open", "closed", "expired", "assigned"},
		}),
		Annotations: readOnlyAnn("List Trade Groups", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in listTradeGroupsInput) (*mcp.CallToolResult, listTradeGroupsOutput, error) {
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
		groups, total, err := svc.ListTradeGroupsPage(store.TradeGroupFilter{
			BrokerAccountID: in.BrokerAccountID,
			StrategyID:      in.StrategyID,
			Status:          in.Status,
			Limit:           limit,
			Offset:          offset,
		})
		if err != nil {
			return nil, listTradeGroupsOutput{}, wrapToolError("trade_group_list", err)
		}
		return nil, listTradeGroupsOutput{
			TradeGroups: groups,
			Total:       total,
			Limit:       limit,
			Offset:      offset,
			HasMore:     offset+len(groups) < total,
		}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "broker_account_reconcile",
		Description: "Compare local open trade groups against live broker positions for an account and report any quantity drift. Call before trade_group_close, trade_group_mark, or broker_position_claim.",
		Annotations: readOnlyAnn("Reconcile Broker Account", true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in brokerAccountIDInput) (*mcp.CallToolResult, reconciliationOutput, error) {
		rec, err := svc.ReconcileBrokerAccount(ctx, in.ID)
		if err != nil {
			return nil, reconciliationOutput{}, wrapToolError("broker_account_reconcile", err)
		}
		out := reconciliationOutput{AccountReconciliation: rec}
		if acc, gErr := svc.GetBrokerAccount(in.ID); gErr == nil {
			out.BrokerAccountName = acc.Name
			out.Env = acc.Env
		}
		return nil, out, nil
	})

	if opts.ReadOnly {
		return
	}

	if !opts.DisableTrading {
		mcp.AddTool(s, &mcp.Tool{
			Name:        "trade_group_close",
			Description: "Submit a REAL closing broker order for an open trade group (supports both sandbox and production Alpaca accounts). Use this ONLY when you want to place a closing order at the broker; do NOT use for local bookkeeping (use trade_group_mark instead). Always call order_sync and broker_account_reconcile first, and obtain explicit user confirmation.",
			InputSchema: schemaWithEnums[closeTradeGroupInput](map[string][]any{
				"order_type": {"limit", "market"},
				"duration":   {"day", "gtc"},
			}),
			Annotations: destructiveAnn("Close Trade Group", true),
		}, func(ctx context.Context, _ *mcp.CallToolRequest, in closeTradeGroupInput) (*mcp.CallToolResult, store.TradeOrderRecord, error) {
			ord, err := svc.CloseTradeGroup(ctx, in.ID, executor.CloseTradeGroupOptions{
				Quantity:   in.Quantity,
				OrderType:  in.OrderType,
				LimitPrice: in.LimitPrice,
				Duration:   in.Duration,
			})
			if err != nil {
				return nil, store.TradeOrderRecord{}, wrapToolError("trade_group_close", err)
			}
			return nil, ord, nil
		})
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "trade_group_mark",
		Description: "Manually mark a trade group as closed, expired, or assigned in local bookkeeping WITHOUT placing a broker order. Use this when a position was already closed/expired/assigned outside LazyOption; to actually close a live position at the broker, use trade_group_close.",
		InputSchema: schemaWithEnums[markTradeGroupInput](map[string][]any{
			"status": {"closed", "expired", "assigned"},
		}),
		Annotations: writeAnn("Mark Trade Group", false, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in markTradeGroupInput) (*mcp.CallToolResult, store.TradeGroupRecord, error) {
		updated, err := svc.MarkTradeGroup(in.ID, executor.MarkTradeGroupInput{
			Status:     in.Status,
			Quantity:   in.Quantity,
			ClosePrice: in.ClosePrice,
			Notes:      in.Notes,
		})
		if err != nil {
			return nil, store.TradeGroupRecord{}, wrapToolError("trade_group_mark", err)
		}
		return nil, updated, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "trade_group_delete",
		Description: "Permanently delete a local trade group record by ID without placing a broker order. Do NOT use to close a live position (use trade_group_close) or record settlement PnL (use trade_group_mark).",
		Annotations: destructiveAnn("Delete Trade Group", false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in tradeGroupIDInput) (*mcp.CallToolResult, statusOutput, error) {
		if err := svc.DeleteTradeGroup(in.ID); err != nil {
			return nil, statusOutput{}, wrapToolError("trade_group_delete", err)
		}
		return nil, statusOutput{Status: "deleted", Resource: "trade_group", ID: in.ID}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "broker_position_claim",
		Description: "Claim untracked broker option position(s) into a local trade group so reconciliation and exit monitoring track them. Call broker_account_reconcile first to inspect untracked legs.",
		InputSchema: schemaWithEnums[claimBrokerPositionInput](map[string][]any{
			"structure": supportedStructureEnums,
		}),
		Annotations: writeAnn("Claim Broker Position", false, false),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in claimBrokerPositionInput) (*mcp.CallToolResult, store.TradeGroupRecord, error) {
		legs := make([]store.SignalLegRecord, 0, len(in.Legs))
		for i, l := range in.Legs {
			idx := l.LegIndex
			if idx == 0 && i > 0 {
				idx = i
			}
			exp := l.Expiration
			if exp == "" {
				exp = in.Expiration
			}
			qty := l.Quantity
			if qty <= 0 {
				qty = 1
			}
			legs = append(legs, store.SignalLegRecord{
				LegIndex:       idx,
				Action:         l.Action,
				OptionType:     l.OptionType,
				ContractSymbol: l.ContractSymbol,
				Strike:         l.Strike,
				Expiration:     exp,
				Quantity:       qty,
			})
		}
		created, err := svc.ClaimBrokerPosition(in.BrokerAccountID, executor.ClaimPositionInput{
			StrategyID:  in.StrategyID,
			Symbol:      in.Symbol,
			Structure:   in.Structure,
			Expiration:  in.Expiration,
			Legs:        legs,
			Quantity:    in.Quantity,
			EntryCredit: in.EntryCredit,
			Collateral:  in.Collateral,
			Notes:       in.Notes,
		})
		if err != nil {
			return nil, store.TradeGroupRecord{}, wrapToolError("broker_position_claim", err)
		}
		return nil, created, nil
	})
}
