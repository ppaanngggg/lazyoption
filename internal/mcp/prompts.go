package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerPrompts(s *mcp.Server) {
	s.AddPrompt(&mcp.Prompt{
		Name:        "daily_scan_review",
		Title:       "Daily Option Scan Review",
		Description: "Run a scan, inspect top affordable signals with payoff curves, and summarize actionable trades.",
		Arguments: []*mcp.PromptArgument{
			{
				Name:        "strategy_id",
				Description: "Optional strategy ID to scan (leave empty to scan all enabled strategies)",
				Required:    false,
			},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		scope := "all enabled strategies"
		if id := strings.TrimSpace(req.Params.Arguments["strategy_id"]); id != "" {
			scope = fmt.Sprintf("strategy_id=%s", id)
		}
		return &mcp.GetPromptResult{
			Description: "Run an option scan and review top signals",
			Messages: []*mcp.PromptMessage{
				{
					Role: "user",
					Content: &mcp.TextContent{
						Text: fmt.Sprintf(
							"Run a LazyOption scan for %s using scan_run, then inspect the resulting signals with signal_list (only_affordable=true). For the top 3 signals by annualized return and POP, call signal_payoff to inspect breakevens and max loss, and present a concise trade review table. Do NOT submit any orders until I explicitly confirm.",
							scope,
						),
					},
				},
			},
		}, nil
	})

	s.AddPrompt(&mcp.Prompt{
		Name:        "portfolio_reconciliation",
		Title:       "Portfolio & Trade Group Reconciliation",
		Description: "Audit broker accounts, sync orders, reconcile local trade groups against live broker positions, and report drift.",
	}, func(_ context.Context, _ *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		return &mcp.GetPromptResult{
			Description: "Reconcile local trade groups with live broker positions",
			Messages: []*mcp.PromptMessage{
				{
					Role: "user",
					Content: &mcp.TextContent{
						Text: "List all configured broker accounts with broker_account_list. For each account, call order_sync, broker_account_portfolio, and broker_account_reconcile. Summarize account equity/buying power, open trade groups (via trade_group_list with status='open'), and any quantity drift between local trade groups and broker positions. Suggest claim or mark actions if drift is found, but ask before modifying state.",
					},
				},
			},
		}, nil
	})

	s.AddPrompt(&mcp.Prompt{
		Name:        "backtest_workflow",
		Title:       "Offline Replay Backtest Workflow",
		Description: "Check offline market data coverage, launch a backtest experiment, and analyze return, drawdown, and ledger events.",
		Arguments: []*mcp.PromptArgument{
			{
				Name:        "from_date",
				Description: "Backtest start date (YYYY-MM-DD)",
				Required:    true,
			},
			{
				Name:        "to_date",
				Description: "Backtest end date (YYYY-MM-DD)",
				Required:    true,
			},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		fromDate := strings.TrimSpace(req.Params.Arguments["from_date"])
		toDate := strings.TrimSpace(req.Params.Arguments["to_date"])
		return &mcp.GetPromptResult{
			Description: "Run and analyze an offline replay experiment",
			Messages: []*mcp.PromptMessage{
				{
					Role: "user",
					Content: &mcp.TextContent{
						Text: fmt.Sprintf(
							"Check local offline market data coverage with market_data_status and list strategies with strategy_list. Then run a replay experiment from %s to %s using experiment_create (wait=true). Once completed, inspect experiment_get, experiment_orders, and experiment_ledger, and summarize total return, annualized return, max drawdown, realized/unrealized PnL, commissions, and any assignments/expirations.",
							fromDate, toDate,
						),
					},
				},
			},
		}, nil
	})
}
