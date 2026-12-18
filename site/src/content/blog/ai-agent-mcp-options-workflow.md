---
title: "Designing & Stress-Testing an Options Strategy with an AI Agent over MCP"
description: "A practical walkthrough of connecting Claude Desktop, Cursor, or Antigravity to LazyOption's built-in MCP server to download OPRA data, backtest, diagnose losing trades, compare portfolios, and deploy to Alpaca Paper."
pubDate: 2026-12-16
category: "Guides"
tags: ["mcp", "ai-agent", "workflow", "alpaca"]
readingTime: "8 min read"
---

Most options research workflows break down at the handoff between ideation and verification. You sketch a strategy in a notebook, manually wire up a backtest script, eyeball a summary table, and then re-enter the parameters by hand into a brokerage platform. Every translation step introduces subtle drift—a delta convention flipped, a commission omitted, or a stop-loss rule interpreted differently in live execution.

LazyOption eliminates that translation layer by compiling the Web UI, REST API, and a full **Model Context Protocol (MCP)** server into a single Go binary. Every capability available in the browser is exposed over `http://127.0.0.1:8080/mcp`, backed by the exact same `internal/app` business logic and SQLite store. An AI agent can download historical OPRA data, run minute-by-minute replays, inspect individual losing trades, assemble multi-strategy portfolios, and promote a validated experiment to an Alpaca Paper account—while you watch every state change appear live in the browser.

## Connecting Your AI Client to LazyOption

When you start the `lazyoption` binary, it serves the embedded React UI, `/api/*`, and `/mcp` on the same port (default `:8080`). No separate daemon or stdio wrapper is required.

For local development on `127.0.0.1`, point your MCP client (Claude Desktop, Cursor, or Antigravity) at the streamable HTTP endpoint:

```json
{
  "mcpServers": {
    "lazyoption": {
      "url": "http://127.0.0.1:8080/mcp"
    }
  }
}
```

### Securing Remote or NAS Deployments

If you run LazyOption on a home server or NAS, pass `--auth-token` (or set the `LAZYOPTION_AUTH_TOKEN` environment variable). In `internal/server/auth.go`, the server enforces constant-time SHA-256 token comparison on every protected route—including `/mcp`—accepting either an `Authorization: Bearer <token>` header or an `X-Auth-Token` header:

```json
{
  "mcpServers": {
    "lazyoption": {
      "url": "https://lazyoption.internal/mcp",
      "headers": {
        "Authorization": "Bearer YOUR_LAZYOPTION_AUTH_TOKEN"
      }
    }
  }
}
```

Browser sessions use an HMAC-derived `lazyoption_session` cookie with IP-based login rate limiting (10 failed attempts per 5-minute window), while MCP clients authenticate statelessly with the Bearer header.

## Step-by-Step Human + AI Strategy Workflow

Below is the complete loop from raw market data to an active Alpaca Paper deployment, using the exact tools registered in `internal/mcp`.

### 1. Hydrate Local OPRA Market Data

Before running an offline replay, the agent checks local coverage with `market_data_inventory` and downloads any missing partitions. For quick ranges, `market_data_download` fetches data directly; for multi-month ranges or DTE-filtered pulls, `market_data_job_create` enqueues a concurrent, Zstd-compressed Databento download job with per-partition singleflight deduplication:

- **Tool:** `market_data_download` (or `market_data_job_create` with `min_dte` / `max_dte`)
- **Parameters:** `symbols: ["SPY"]`, `from_date: "2026-01-02"`, `to_date: "2026-06-30"`

Index symbols such as `XSP`, `SPX`, and `SPXW` download OPRA options from `OPRA.PILLAR` and synthesize 1-minute index bars locally via Put-Call Parity.

### 2. Start from Built-In Strategy Presets

Rather than asking the LLM to invent a `StrategySpec` JSON schema from scratch, have it call `strategy_presets`. The tool returns ready-to-use declarative templates for `bull_put_spread`, `bear_call_spread`, `iron_condor`, `iron_butterfly`, `csp`, `cc`, `bull_call_spread`, `bear_put_spread`, `strangle`, `straddle`, and `calendar_spread`.

The agent can take the `iron_condor` preset, tighten the short-leg delta window (e.g., `0.12` to `0.18`), set `take_profit_pct: 0.50` and `stop_loss_pct: 2.0`, and pass it directly into an experiment without polluting your global strategy library.

### 3. Run an Asynchronous Replay Experiment

Next, the agent calls `experiment_create` with `strategies_snapshot` (self-contained frozen strategy definitions that live in isolated `experiment_*` tables):

- **Tool:** `experiment_create`
- **Key parameters:** `name`, `from_date`, `to_date`, `initial_cash` (total USD, default `100000`), `commission` (USD per contract, default `0.65`), `slippage` (`0` = mid, `0.5` = half-spread, `1.0` = natural bid/ask), `strategies_snapshot`, and `wait: true` (polls up to `wait_timeout_sec`, max 300s).

Up to 4 experiments run concurrently; additional requests queue automatically. Once complete, `experiment_get` with `include_summary: true` returns institutional risk metrics—`win_rate`, `profit_factor`, `expectancy`, `sharpe_ratio`, `sortino_ratio`, `calmar_ratio`, `longest_drawdown_days`, `worst_day_pl`, `cvar_95`, `pin_risk_trades`, `exit_breakdown`, and `monthly_breakdown`—in a single round trip without dumping the full equity curve into context.

### 4. Diagnose Losing Trades and Pin Risk

Aggregate Sharpe ratios hide structural failure modes. To inspect why an experiment lost money, the agent queries the causal lifecycle timeline:

- **Tool:** `experiment_timeline`
- **Filters:** `filter: "losers"` or `filter: "assignment_risk"` (or strict `pin_risk`, `stop_loss`, `time_exit`, `assigned`), `sort_by: "realized_pl"`, `sort_dir: "asc"`.

Each entry links the scan run, candidate signal, entry order, trade group, close order, and ledger events. When a specific trade stands out, the agent drills into its minute-by-minute mark-to-market trajectory:

- **Tool:** `experiment_trade_group_track`
- **Parameters:** `experiment_id`, `trade_group_id`, `max_points: 120`

`experiment_trade_group_track` reconstructs the trade's PnL (in total USD) and underlying price path alongside `fill_quotes`, take-profit/stop-loss targets, and short strikes. Downsampling explicitly preserves the first point, last point, minimum PnL, and maximum PnL so intraday drawdown spikes are never smoothed away.

### 5. Combine and Compare Portfolios Against an Offline SPY Benchmark

Once you have 2 to 10 promising experiments (for example, a 0DTE SPY iron condor and a 30-45 DTE bull put spread), the agent persists a blended portfolio with `portfolio_create`:

- **Tool:** `portfolio_create`
- **Parameters:** `name`, `experiment_ids`, `weighting_mode` (`manual`, `equal`, or `inverse_vol`), `allocation_mode` (`margin_normalized`, `lot_multipliers`, or `account_equity`), `date_alignment` (`overlap` or `union`), and `benchmark_symbol: "SPY"`.

To evaluate competing blends side-by-side, the agent calls `portfolio_compare`. Over the common overlap window (rebased to `0%`), it computes per-portfolio risk metrics, an N×N daily return correlation matrix, and offline benchmark **Beta**, **Downside Beta**, **Alpha**, and **Stress-Day** statistics derived directly from the local Parquet cache.

### 6. Verify Account State and Deploy to Alpaca Paper

Before touching any broker account, LazyOption's server instructions enforce a strict safety discipline:

1. Call `broker_account_portfolio` to inspect `env` (`sandbox` vs `production`) and available option buying power.
2. Present the exact strategy, target account, environment, and risk limits to the user and wait for explicit confirmation.
3. Call `experiment_deploy` with `experiment_id`, `broker_account_id`, `mode: "signal_only"` (or `"auto"` after confirmation), and `apply_risk_policy: true`.

`experiment_deploy` copies every frozen snapshot strategy from the experiment into the global `strategies` table as new records, binds them to the target Alpaca Paper account, and optionally applies the experiment's `risk_policy` (`max_open_positions`, `max_trades_per_day`) to that account.

## Live SSE Co-Pilot Sync

You never have to refresh the browser to see what your AI agent just did. Every state mutation inside `internal/app`—whether triggered by the Web UI, an MCP tool call, the scheduler, or a background replay—publishes a domain event on the internal `EventBus`, streamed to connected browsers over **Server-Sent Events** at `GET /api/events`.

As the agent creates an experiment, tags it, builds a portfolio, or deploys to Alpaca Paper, your open dashboard updates in real time. You can inspect the interactive equity curve and trade-group charts visually while the agent continues iterating in chat.

## AI-First MCP Contract Design: Preventing 100x Pricing Mistakes

LLMs are notoriously prone to two classes of errors when trading options: confusing per-share option quotes (`$1.25`) with per-contract dollar totals (`$125`), and hallucinating enum values or invalid IDs. LazyOption addresses both at the protocol boundary in `internal/mcp/server.go` rather than relying on fragile prompt wrappers:

- **Explicit Units in `ServerOptions.Instructions`**: The MCP handshake injects concise, unambiguous rules directly into the server instructions—option prices (`limit_price`, `entry_credit`, `close_price`) are *always* per-share USD; dollar totals (`collateral`, `max_profit`, `realized_pl`, `initial_cash`) and `commission` are total USD; rates (`take_profit_pct`, `stop_loss_pct`, `max_spread_pct`) are decimals (`0.50` = 50%); and deltas are absolute values in `[0, 1]`.
- **Strict JSON Schema Enums (`schemaWithEnums`)**: Every constrained parameter (`status`, `sort_by`, `filter`, `mode`, `weighting_mode`, `allocation_mode`, `structure`) is compiled into the tool's JSON Schema with explicit `enum` arrays, catching typos before they reach business logic.
- **Single-Source-of-Truth Composite Responses**: List endpoints return lightweight scalar summaries without child time-series, and composite endpoints like `experiment_timeline` serialize each full payload once and reference it by ID elsewhere, keeping LLM context windows clean and consistent.
- **Actionable Error Hints (`wrapToolError`)**: When an agent passes a bad ID or invalid input, `wrapToolError` appends a concrete recovery hint—for example, reminding the model to call `broker_account_list` on a missing account ID, or restating `limit_price (per-share USD, e.g. 1.25 = $125/contract)` when `trade_group_close` fails validation.

The result is a workflow where the AI handles the mechanical breadth—parameter sweeps, trade-by-trade diagnostics, and portfolio correlation math—while you retain full visibility and final approval over every live or paper order.
