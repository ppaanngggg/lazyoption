package mcpserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"lazyoption/internal/app"
	"lazyoption/internal/executor"
)

const serverInstructions = `LazyOption is an options scanning, Alpaca sandbox/live trading, trade-group reconciliation, and Databento historical replay server.
All IV and Greeks are computed locally via Black-Scholes. Both sandbox (paper) and production (live) Alpaca accounts support order execution — always verify broker_account_portfolio env before enabling auto account-strategy bindings or closing positions.

DOMAIN MODEL & TOOL BOUNDARIES:
- Core flow: Strategy (pure static rule definition) -> Account <-> Strategy binding (account_strategy_upsert: signal_only | auto on BrokerAccount) -> scheduled ScanRun -> Signal -> Order -> TradeGroup.
- Multi-strategy Experiments can be promoted directly onto a BrokerAccount via experiment_deploy (auto-saving any backtest-only snapshot strategies and optionally applying the Experiment's risk_policy to the account).
- One Strategy can be bound to multiple BrokerAccounts simultaneously; each scheduled tick scans market data ONCE, records delivery in account_scan_runs for all enabled accounts, and fans out execution only to enabled auto accounts.
- trade_group_close submits a REAL closing order at the broker.
- trade_group_mark updates local bookkeeping ONLY (no broker order is sent).
- trade_group_delete permanently removes the local record (no broker order is sent).

UNITS & CONVENTIONS (CRITICAL — DO NOT CONFUSE PER-SHARE VS PER-CONTRACT):
- Option prices (limit_price, entry_credit, close_price) are ALWAYS per-share USD (1 standard contract = 100 shares; e.g. 1.25 = $125 per contract).
- Dollar totals (collateral, max_profit, max_loss, realized_pl, initial_cash) and commission (per contract, e.g. 0.65) are total USD.
- Rates/percentages (min_annual_return, max_spread_pct, take_profit_pct, stop_loss_pct, risk_free_rate) are decimals (e.g. 0.12 = 12%, 0.50 = 50%, 2.0 = 200%).
- Deltas (min_delta, max_delta, long_min_delta, long_max_delta) are absolute values in 0..1.
- Dates use YYYY-MM-DD (US Eastern); schedule_fixed_times uses 24h US Eastern HH:MM; exit_minutes_before_close (and optional exit trigger.only_within_min_of_close for conditional EOD guards) are minutes before NYSE session close (16:00 ET regular, 13:00 ET early close) on expiration day (dte=0), or on the exit_dte day when exit_dte > 0.
- All persisted timestamps (created_at, opened_at, closed_at, ledger.timestamp) are RFC3339 UTC.
- performance[].estimated_roc is static entry credit_collected / collateral_deployed, NOT realized return (use realized_pl / total_return_pct / trade_summary for actual performance).

RECOMMENDED WORKFLOW & SAFETY DISCIPLINE:
1. Before calling account_strategy_upsert or experiment_deploy with mode="auto": inspect broker_account_portfolio (verify env=sandbox vs production and available option buying power) and strategy_list. Present exact strategy, target account, environment, and account risk limits, and wait for explicit user confirmation.
2. Before calling trade_group_close or order_cancel: call order_sync and broker_account_reconcile first to verify live broker state, then confirm exact parameters with the user.
3. Prefer limit orders over market orders unless the user explicitly asks for a market order.`

// Options controls MCP server permissions.
type Options struct {
	// ReadOnly restricts the server to read-only tools and resources only.
	ReadOnly bool
	// DisableTrading hides broker order execution/close/cancel tools while still allowing configuration and backtesting.
	DisableTrading bool
}

type emptyInput struct{}

type statusOutput struct {
	Status   string `json:"status"`
	Resource string `json:"resource,omitempty"`
	ID       int64  `json:"id,omitempty"`
	Message  string `json:"message,omitempty"`
}

var supportedStructureEnums = []any{
	"csp", "cc", "bull_put_spread", "bear_call_spread",
	"iron_condor", "iron_butterfly", "strangle", "straddle",
	"long_strangle", "long_straddle", "ratio_spread", "ratio_backspread",
	"bull_call_spread", "bear_put_spread", "calendar_spread",
	"long_call", "long_put", "custom",
}

func boolPtr(v bool) *bool { return &v }

func schemaWithEnums[T any](enums map[string][]any) *jsonschema.Schema {
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		panic(fmt.Sprintf("mcpserver: build schema for %T: %v", *new(T), err))
	}
	for field, vals := range enums {
		prop, ok := schema.Properties[field]
		if !ok {
			panic(fmt.Sprintf("mcpserver: enum field %q not found in schema for %T", field, *new(T)))
		}
		if prop.Type == "string" || len(prop.Types) > 0 {
			prop.Enum = vals
			continue
		}
		// Handle nullable/anyOf wrappers if present.
		prop.Enum = vals
	}
	return schema
}

func wrapToolError(toolName string, err error) error {
	if err == nil {
		return nil
	}
	var hint string
	switch {
	case errors.Is(err, app.ErrNotFound):
		switch {
		case strings.HasPrefix(toolName, "broker_account_"):
			hint = "call broker_account_list to inspect valid broker account IDs"
		case strings.HasPrefix(toolName, "strategy_"):
			hint = "call strategy_list to inspect valid strategy IDs"
		case strings.HasPrefix(toolName, "account_strategy_"):
			hint = "call account_strategy_list, broker_account_list, and strategy_list to inspect valid IDs"
		case strings.HasPrefix(toolName, "signal_"):
			hint = "call signal_list or scan_run_list to inspect valid signal IDs"
		case strings.HasPrefix(toolName, "order_"):
			hint = "call order_list to inspect valid local order IDs"
		case strings.HasPrefix(toolName, "trade_group_"):
			hint = "call trade_group_list to inspect valid trade group IDs"
		case strings.HasPrefix(toolName, "experiment_"):
			hint = "call experiment_list to inspect valid experiment IDs"
		case strings.HasPrefix(toolName, "portfolio_"):
			hint = "call portfolio_list to inspect valid portfolio IDs"
		default:
			hint = "verify the referenced ID exists before retrying"
		}
	case errors.Is(err, app.ErrConflict):
		hint = "call account_strategy_list to inspect existing strategy bindings for this account"
	case errors.Is(err, app.ErrInvalidInput):
		switch toolName {
		case "trade_group_close":
			hint = "check order_type (limit|market), duration (day|gtc), and limit_price (per-share USD, e.g. 1.25 = $125/contract; required for limit orders)"
		case "trade_group_mark":
			hint = "check status (closed|expired|assigned), quantity (>0), and close_price (per-share USD, e.g. 0.50 = $50/contract)"
		case "broker_position_claim":
			hint = "check structure (csp|cc|bull_put_spread|bear_call_spread|iron_condor|iron_butterfly|strangle|straddle|long_strangle|long_straddle|ratio_spread|ratio_backspread|bull_call_spread|bear_put_spread|calendar_spread|long_call|long_put|custom), legs (non-empty), quantity (>0), and entry_credit (per-share USD)"
		case "strategy_create", "strategy_update":
			hint = "check structure, pricing_mode, wing_mode, rank_by, order_type, orb_filter, schedule_mode, and decimal/delta ranges (0..1)"
		case "account_strategy_upsert":
			hint = "check broker_account_id (from broker_account_list), strategy_id (from strategy_list), and mode (signal_only|auto)"
		case "experiment_deploy":
			hint = "check experiment_id (from experiment_list), broker_account_id (required; from broker_account_list), mode (signal_only|auto), and optional apply_risk_policy"
		case "experiment_create":
			hint = "check from_date/to_date (YYYY-MM-DD) and strategy_ids (from strategy_list)"
		default:
			hint = "check the tool input schema for required fields, allowed enum values, and unit conventions"
		}
	case errors.Is(err, executor.ErrNoBrokerAccount):
		hint = "bind a strategy to a broker account via account_strategy_upsert with mode=auto (call broker_account_list first)"
	case errors.Is(err, app.ErrUpstream):
		hint = "check system_health, settings_get, or broker_account_list to verify broker/Databento credentials and connectivity"
	}
	if hint == "" {
		return err
	}
	return fmt.Errorf("%w (hint: %s)", err, hint)
}

func readOnlyAnn(title string, openWorld bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:         title,
		ReadOnlyHint:  true,
		OpenWorldHint: boolPtr(openWorld),
	}
}

func writeAnn(title string, idempotent, openWorld bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    false,
		DestructiveHint: boolPtr(false),
		IdempotentHint:  idempotent,
		OpenWorldHint:   boolPtr(openWorld),
	}
}

func destructiveAnn(title string, openWorld bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    false,
		DestructiveHint: boolPtr(true),
		IdempotentHint:  false,
		OpenWorldHint:   boolPtr(openWorld),
	}
}

// NewServer constructs a configured MCP server exposing full LazyOption capabilities.
func NewServer(svc *app.Service, opts Options) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{
		Name:    "lazyoption",
		Version: app.Version,
	}, &mcp.ServerOptions{
		Instructions: serverInstructions,
	})

	registerSystemTools(s, svc, opts)
	registerBrokerAccountTools(s, svc, opts)
	registerTradeGroupTools(s, svc, opts)
	registerStrategyTools(s, svc, opts)
	registerAccountStrategyTools(s, svc, opts)
	registerSignalTools(s, svc, opts)
	registerOrderTools(s, svc, opts)
	registerMarketDataTools(s, svc, opts)
	registerExperimentTools(s, svc, opts)
	registerPortfolioTools(s, svc, opts)

	registerResources(s, svc)

	return s
}

func paginateSlice[T any](items []T, limit, offset, defaultLimit, maxLimit int) (page []T, total int, effLimit int, effOffset int, hasMore bool) {
	total = len(items)
	if limit <= 0 {
		effLimit = defaultLimit
	} else if limit > maxLimit {
		effLimit = maxLimit
	} else {
		effLimit = limit
	}
	if offset < 0 {
		effOffset = 0
	} else {
		effOffset = offset
	}
	if effOffset >= total {
		return []T{}, total, effLimit, effOffset, false
	}
	end := effOffset + effLimit
	if end > total {
		end = total
	}
	page = items[effOffset:end]
	if page == nil {
		page = []T{}
	}
	hasMore = end < total
	return page, total, effLimit, effOffset, hasMore
}

func jsonResource(uri string, v any) (*mcp.ReadResourceResult, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal resource %s: %w", uri, err)
	}
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{
			{
				URI:      uri,
				MIMEType: "application/json",
				Text:     string(data),
			},
		},
	}, nil
}
