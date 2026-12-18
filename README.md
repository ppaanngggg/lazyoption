<div align="center">
  <img src="web/public/icon-512.png" alt="LazyOption" width="64" height="64" />
  <h1>LazyOption</h1>
  <p>
    <strong>The calm, AI-native options copilot.</strong><br />
    Self-hosted single Go binary for scanning 18 option structures, backtesting on historical Databento OPRA quotes, comparing portfolios, and supervising Alpaca paper/live execution — built from the ground up for human–AI collaboration with 100% Web UI ↔ MCP parity and live SSE browser sync.
  </p>
  <p>
    <img src="https://img.shields.io/badge/Status-Early%20Development-D97706?style=flat-square" alt="Early Development" />
    <img src="https://img.shields.io/badge/AI--Native-64%20MCP%20Tools%20%2B%2010%20Resources-10B981?style=flat-square" alt="AI-Native MCP" />
    <img src="https://img.shields.io/badge/Self--Hosted-100%25%20Local-191715?style=flat-square" alt="Self-Hosted" />
    <img src="https://img.shields.io/badge/Deploy-Single%20Binary-00ADD8?style=flat-square" alt="Single Binary" />
    <img src="https://img.shields.io/badge/Docker-Ready-2496ED?style=flat-square&logo=docker&logoColor=white" alt="Docker Ready" />
    <a href="https://ko-fi.com/ppaanngggg"><img src="https://img.shields.io/badge/Ko--fi-Support-FF5E5B?style=flat-square&logo=ko-fi&logoColor=white" alt="Support on Ko-fi" /></a>
    <a href="https://buymeacoffee.com/ppaanngggg"><img src="https://img.shields.io/badge/Buy%20Me%20a%20Coffee-Support-FFDD00?style=flat-square&logo=buy-me-a-coffee&logoColor=black" alt="Buy Me a Coffee" /></a>
  </p>
</div>

> [!WARNING]
> **Very Early Development & Not Tested in Live Trading**
>
> LazyOption is currently in a **very early stage of development** and has **not been tested in live trading** with real funds. Features, pricing/risk calculations, data schemas, and broker integrations are actively evolving and may contain bugs or breaking changes.
>
> **Options trading involves substantial risk of loss** and is not suitable for every investor. Do **not** use this software with real capital — use **paper/sandbox accounts** and historical simulations only, and always independently verify market data, Greeks, margin requirements, and order details with your broker.

---

## Why LazyOption?

- **AI-Native with 100% Web UI ↔ MCP Parity** — Every capability in the Web UI is exposed through **64 typed MCP tools and 10 resources** at `/mcp` over one shared Go core (`internal/app`), with real-time SSE (`GET /api/events`) so open browser views update automatically as your AI agent works.
- **Single CGO-Free Go Binary** — One static executable serves the embedded React UI, REST API, SQLite database, NYSE market-hours scheduler, order supervisor, and Streamable HTTP `/mcp` server together — zero separate daemons or cloud dependencies.
- **Independent Local Black-Scholes & OPRA Math** — Providers only supply raw quotes, expirations, and option chains. IV and Greeks (`Delta`, `Gamma`, `Theta`, `Vega`) are computed locally with Black-Scholes against live U.S. Treasury yield curves, with OPRA put-call parity for cash-settled index options (`XSP` / `SPXW`).
- **100% Local, Private & Multi-Account Isolated** — Broker credentials (Alpaca Paper/Sandbox and Live), strategies, and Zstd-compressed Parquet archives stay on your own device with zero telemetry. Optional `--auth-token` / `LAZYOPTION_AUTH_TOKEN` protects `/api/*`, `/api/events`, and `/mcp` for NAS/server deployments.

---

## AI-Native Workflow (MCP + Live SSE Sync)

LazyOption ships with a built-in **Streamable HTTP MCP server** at `/mcp` (enabled by default; disable with `--mcp=false`). Connect Claude Desktop, Cursor, Antigravity, or any MCP-compatible agent to design strategies, download OPRA data, run backtest experiments, compare portfolios, and audit account risk alongside you:

```json
{
  "mcpServers": {
    "lazyoption": {
      "url": "http://127.0.0.1:8080/mcp",
      "headers": {
        "Authorization": "Bearer <token>"
      }
    }
  }
}
```

> `Authorization: Bearer <token>` is optional and only required when `--auth-token` (or `LAZYOPTION_AUTH_TOKEN`) is enabled.

- **Real-Time SSE Co-Pilot View** — Every state mutation publishes a domain event on `GET /api/events`. When your AI agent creates a strategy, runs a backtest, or deploys an experiment, open browser tabs refresh immediately without manual reload.
- **Financial Unit & Schema Discipline** — Strict JSON Schema `enum` constraints, explicit per-share vs. total-USD unit conventions, and actionable error hints reduce LLM mistakes when inspecting strikes, credits, and order parameters.

| Workflow Area | Representative MCP Tools (1:1 Web UI Parity) |
| :--- | :--- |
| **Strategies & Presets** | `strategy_presets`, `strategy_create`, `strategy_update`, `strategy_performance` |
| **Historical Market Data** | `market_data_download`, `market_data_inventory`, `market_data_index_closes_sync` |
| **Backtest Experiments** | `experiment_create`, `experiment_timeline`, `experiment_trade_group_track`, `experiment_compare`, `experiment_deploy` |
| **Saved Portfolios** | `portfolio_create`, `portfolio_get`, `portfolio_compare` |
| **Accounts, Signals & Execution** | `broker_account_portfolio`, `broker_account_reconcile`, `account_strategy_upsert`, `signal_list`, `signal_payoff`, `order_sync`, `trade_group_close` |

---

## Supported Option Structures & Engine

LazyOption supports **18 option structures** (**11 built-in presets** plus arbitrary `custom` multi-leg definitions):

| Category | Structures |
| :--- | :--- |
| **Credit & Income (8)** | Cash-Secured Put (CSP), Covered Call (CC), Bull Put Spread, Bear Call Spread, Iron Condor, Iron Butterfly, Short Strangle, Short Straddle |
| **Directional Debit (6)** | Bull Call Spread, Bear Put Spread, Long Call, Long Put, Long Strangle, Long Straddle |
| **Ratio & Backspreads (2)** | Ratio Spread, Ratio Backspread |
| **Cross-Expiration (1)** | Calendar Spread |
| **Custom Multi-Leg (1)** | Arbitrary multi-leg templates with custom delta/strike rules and leg ratios |

- **0DTE to Multi-Week Windows** — Target exact DTE ranges from 0DTE intraday sessions to multi-week cycles on an NYSE-calendar-aware (`America/New_York`) scheduler with holiday and early-close awareness.
- **Market Regime Filters** — Gate entries by Opening Range Breakout (ORB), VWAP trend, Opening Gap, and Volatility Regime (ATM IV / Expected Move %).
- **Ordered Priority Exit Engine** — Configure Take-Profit, Stop-Loss, Trailing Stop, Breakeven, Underlying Breach, Short Delta, DTE, and NYSE-calendar Forced Close / EOD guards, alongside entry price concession, TTL market fallback, and option tick-size alignment (`$0.01` / `$0.05` / `$0.10`).

---

## Historical OPRA Replay, Portfolios & Execution

- **Databento OPRA Replay** — Download DTE-filtered historical OPRA quotes into local Zstd-compressed Parquet partitions (`<YYYY-MM>/<YYYY-MM-DD>/exp=<YYYY-MM-DD>.parquet`) and replay with a columnar Parquet reader, pointer-free cursor, realistic quote-book fills, and free keyless official S&P 500 daily settlement closes (FRED `SP500` with Yahoo Finance fallback) for `XSP`/`SPXW`.
- **Margin-Normalized Metrics & Saved Portfolios** — Track intraday Peak Margin, RoMC, RoMaD, Profit Factor, Expectancy, and Sharpe, and compare Saved Portfolios against an offline `SPY` benchmark (Beta, Downside Beta, Alpha, correlation, and stress-day performance).
- **Alpaca Paper & Live Accounts** — Bind strategies (`signal_only` or `auto`) per broker account or promote backtested experiments via one-click `experiment_deploy`, with per-account risk guardrails, automated order supervision, and background broker reconciliation. *(Paper/Sandbox strongly recommended during early development.)*
- **Distraction-Free Editorial UI** — Switch between **Obsidian Ink (Dark)** and **Warm Paper (Light)** themes with interactive expiration payoff curves, order lifecycle timelines, and live SSE updates.

---

## Get Started in 3 Minutes

### Option A: Docker (Quickest)

```bash
docker build -t lazyoption .
docker run -d -p 8080:8080 -v lazyoption_data:/app/data lazyoption
```

Then open [http://localhost:8080](http://localhost:8080) in your browser.

### Option B: Run Locally as a Single Binary

Requires **Go 1.26+**, **Node.js 22+**, and **pnpm**:

```bash
cd web && pnpm install --frozen-lockfile && pnpm run build && cd ..
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/lazyoption ./cmd/lazyoption
./bin/lazyoption
```

LazyOption stores its local SQLite database and Parquet archives in `./data`, serves the Web UI at [http://127.0.0.1:8080](http://127.0.0.1:8080), and exposes the MCP endpoint at `http://127.0.0.1:8080/mcp`.  
For server or NAS deployments, run with authentication enabled:

```bash
./bin/lazyoption --host 0.0.0.0 --port 8080 --data ./data --auth-token <secret>
# or set LAZYOPTION_AUTH_TOKEN=<secret>
```

### Quick Workflow (3 Steps)

1. **Connect Alpaca (Paper/Sandbox Recommended)** — Open **Accounts** to add your Alpaca Paper/Sandbox credentials (and optionally add a **Databento** API key in **Settings → Market Data** for historical OPRA downloads).
2. **Design & Backtest** — Create a strategy from 11 built-in presets or custom multi-leg rules and run historical replays in **Experiments** — or let your AI agent do it over `/mcp`.
3. **Bind or Deploy** — Bind strategies to your paper account (or promote a backtested experiment via **Deploy**) in `signal_only` or `auto` mode with per-account risk guardrails.

---

## Roadmap

- **Native Parameter Sweep & Walk-Forward Studies** — Batch study runner (`experiment_study_create`) for parameter grids, perturbation neighborhoods, IS/OOS splits, and friction matrices.
- **Independent Market Data & Broker Selection** — Decouple live market data provider selection from the trading broker and add optional real-time OPRA feeds and additional brokers.
- **Simulated Top-of-Book Liquidity** — Optional `BidSize`/`AskSize` depth and partial-fill constraints in the replay simulator.
- **Intraday Momentum & Macro Event Blackouts** — Composable intraday momentum/exhaustion gates and embedded `FOMC`/`CPI`/`NFP`/`PCE`/`PPI` release blackout windows.
- **Single-Side Defensive Close & Partial Take-Profit** — Leg-scoped (`tested_side`, `put_side`, `call_side`) exits and partial scale-out (`close_pct`).
- **Versioned SQLite Schema Migrations** — Lossless numbered migrations once the v1 schema stabilizes.

---

## Support

LazyOption is 100% free, local-first, and open-source software with zero telemetry or cloud subscriptions. If it helps your options research or OPRA backtesting workflow, you can support ongoing development and historical market data testing:

- **Ko-fi:** [ko-fi.com/ppaanngggg](https://ko-fi.com/ppaanngggg)
- **Buy Me a Coffee:** [buymeacoffee.com/ppaanngggg](https://buymeacoffee.com/ppaanngggg)

---

## Risk Warning & Disclaimer

- **Very Early Development:** LazyOption is in a very early stage of development and is provided **"as is"** without warranty of any kind. Expect bugs, incomplete features, and breaking changes.
- **Not Live-Tested:** This software has **not** been tested in live trading or real-money environments. Do **not** rely on it with live brokerage funds; use paper/sandbox accounts and simulations only.
- **Not Financial Advice:** LazyOption is an analytical and educational tool only. Nothing in this project constitutes financial, investment, tax, or legal advice.
- **Options Trading Risk:** Options strategies involve substantial risk of financial loss—including assignment/early assignment risk, overnight gap risk, liquidity constraints, and slippage—and are not suitable for every investor. You are solely responsible for independently verifying all market data, Greeks, margin requirements, and trades, and you bear full responsibility for any trading decisions and outcomes.
