---
title: "Why We Built LazyOption: A Single-Binary, AI-Native Options Copilot"
description: "Why options traders deserve a local, CGO-free Go binary where the Web UI and 64 typed MCP tools share one real-time core, strict live-vs-experiment isolation, and zero cloud lock-in."
pubDate: 2026-12-18
category: "Engineering"
tags: ["architecture", "mcp", "ai-native", "go"]
readingTime: "7 min read"
---

Most options tooling forces an uncomfortable trade-off. On one side are cloud SaaS screeners and backtesters that ask you to hand over broker credentials, rent your own strategy history, and accept black-box Greeks. On the other side are brittle Python notebooks stitched together with cron jobs, CSV exports, and ad-hoc API scripts that break the moment you want a clean UI or an AI assistant to inspect a position.

We built **LazyOption** to take a third path: a single, self-hosted, CGO-free Go binary that bundles an embedded React SPA, a local SQLite database, an NYSE-aware scheduler, and a Streamable HTTP Model Context Protocol (`/mcp`) server into one process.

> **Early Development Disclosure:** LazyOption is in very early development and has **not** been tested in live trading with real capital. Pricing, risk calculations, schemas, and broker integrations are actively evolving. Use paper/sandbox accounts and historical simulations only, and always independently verify market data, Greeks, margin requirements, and order details with your broker.

## One Binary, Zero Cloud Dependencies

Running `cmd/lazyoption` starts everything in a single process:

- **Embedded React SPA & REST API (`/api/*`)** served directly from the Go binary—no separate frontend server, no Node.js runtime in production, and no reverse-proxy gymnastics required for local use.
- **CGO-free SQLite** stored in `./data`, keeping your strategies, broker account configurations, scan signals, and historical experiment results on your own machine.
- **Streamable HTTP MCP endpoint (`/mcp`)** enabled on the same HTTP server (`--mcp=true` by default), with optional bearer-token / session-cookie protection (`--auth-token` or `LAZYOPTION_AUTH_TOKEN`) when binding beyond localhost.
- **Backend-owned execution**—all scanning, Black-Scholes pricing, risk checks, scheduling, and order lifecycle supervision run in Go. The browser is a pure REST and SSE client.

For an options trader, this architecture removes an entire class of operational risk. There is no cloud subscription, no third-party telemetry, and no split-brain between a background worker daemon and a web dashboard. You can run it on a laptop, a home server, or a small VPS with one command.

## Human and AI in the Same Live Cockpit

Adding an LLM to a trading tool is easy to do poorly. Bolting a chat sidebar onto a web app or wrapping a few REST endpoints in thin scripts usually leaves the AI blind to what the trader sees—or worse, lets the AI mutate state while the browser shows stale numbers.

LazyOption treats the Web UI and MCP as equal citizens over a single business-logic core in `internal/app`:

1. **Web UI ↔ MCP Parity:** Every capability exposed in the Web UI and REST API is also exposed through **64 typed MCP tools and 10 MCP resources** backed by the exact same `internal/app` service methods. Both `internal/server` and `internal/mcp` stay thin transport adapters.
2. **Real-Time Browser Sync via SSE:** Every state mutation in `internal/app`—whether triggered by a human clicking in the browser, an AI agent calling an MCP tool, the NYSE weekday scheduler, the order supervisor, or a historical replay—publishes a domain event on `EventBus` over Server-Sent Events (`GET /api/events`). Open browser views refresh automatically.
3. **AI-First Contracts:** Instead of brittle prompt wrappers or hidden interception logic, MCP tools rely on explicit JSON Schema `enum` constraints, unambiguous units (always distinguishing per-share USD from total USD), RFC3339 UTC timestamps, US Eastern (`YYYY-MM-DD`) trading dates, and actionable error hints.

The result is a shared live cockpit. When an AI copilot inspects an option chain, creates a strategy draft, or runs a historical replay experiment over `/mcp`, the human sees the exact same records appear in real time in the browser—and can audit every leg, Greek, and payoff curve before deciding what to do next.

## Physical Isolation: Live vs. Experiment

One of the easiest ways for a trading system to corrupt its own risk state is to mix backtest data with live or paper-trading tables via a nullable `experiment_id` column. A single missed `WHERE experiment_id IS NULL` filter can leak simulated fills into live PnL or buying-power checks.

LazyOption enforces **physical table isolation** in SQLite:

- Live state and `experiment_*` tables are strictly separated behind distinct store and API methods.
- Experiment strategies are stored as self-contained, frozen snapshots with positive experiment-local IDs (`1..N`) independent of global `strategies`.
- Deploying a validated experiment strategy to live always copies the snapshot as a brand-new record rather than mutating or linking back to the experiment.

We apply the same discipline to market signals and account risk:

- **Market-Pure Signals:** Scan signals (`signals`) are purely market- and strategy-driven with no `broker_account_id`. A qualifying iron condor or cash-secured put is a property of the market and the strategy rules, not of which brokerage account happened to run the scan.
- **Account-Scoped State:** Orders, trade groups, risk guardrails, and realized strategy performance are strictly scoped per `broker_account_id`. Metrics are never mixed across paper and live accounts, or across separate brokerage accounts.

## Independent Math, Pluggable Data

Market data providers disagree on Greeks, implied volatility surfaces, and stale last-trade prices. LazyOption's core layers (`engine`, `scanner`, `executor`, `replay`, `app`) depend only on narrow interfaces (`MarketDataProvider`, `TradingBroker`, and narrow store interfaces) and never import concrete provider packages.

Every market data adapter supplies only raw quotes, expirations, and option chains (`bid`, `ask`, `last`, `volume`, `open_interest`). Implied volatility and Greeks (`Delta`, `Gamma`, `Theta`, `Vega`) are always computed locally in Go via deterministic Black-Scholes (`internal/engine/bs.go`) using U.S. Treasury yield curves interpolated to each contract's time to expiration.

That independence means a strategy evaluated on a live Alpaca paper/sandbox chain and the same strategy replayed against historical OPRA quote books use the exact same pricing math, exit-rule evaluator, and risk invariants.

## What Comes Next

LazyOption is still early, and we are deliberately building from the ground up: simulation and paper trading first, strict invariants over feature bloat, and transparent math over opaque scores. If you want to follow how we apply the same rigor to historical testing, read our companion post on [why most options backtests lie and how we replay real OPRA quote books](/blog/why-options-backtests-lie).
