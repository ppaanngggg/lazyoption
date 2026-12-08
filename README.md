<div align="center">
  <img src="web/public/icon-512.png" alt="LazyOption" width="64" height="64" />
  <h1>LazyOption</h1>
  <p>
    <strong>Open-source, self-hosted options income scanner &amp; trading copilot</strong><br />
    Packaged as a single Go binary with an embedded React + Apache ECharts web UI.
  </p>
  <p>
    <img src="https://img.shields.io/badge/Go-1.24-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.24" />
    <img src="https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react&logoColor=black" alt="React 19" />
    <img src="https://img.shields.io/badge/SQLite-Pure%20Go-003B57?style=flat-square&logo=sqlite&logoColor=white" alt="Pure-Go SQLite" />
    <img src="https://img.shields.io/badge/Docker-Ready-2496ED?style=flat-square&logo=docker&logoColor=white" alt="Docker Ready" />
  </p>
</div>

---

## Highlights

- **Deterministic Multi-Strategy Scanner (`internal/engine`)** — Screens option chains across five income strategies with zero LLM guesswork:
  - Cash-Secured Put (`csp`)
  - Covered Call (`cc`)
  - Bull Put Spread (`bull_put_spread`)
  - Bear Call Spread (`bear_call_spread`)
  - Iron Condor (`iron_condor`)
  - Configurable DTE window, short delta range, spread wing selection (`width` or `delta`), pricing mode (`mid` or `natural`), minimum annualized return, minimum open interest, maximum bid-ask spread %, and optional buying power filtering.
- **Broker-Independent Black-Scholes IV & Greeks (`internal/engine/bs.go`)** — Computes Implied Volatility, Delta, Gamma, Theta, and Vega deterministically in Go using raw market quotes, without relying on broker/ORATS-supplied Greeks.
- **Auto-Synced US Treasury Risk-Free Rate (`internal/rates`)** — Fetches and caches the official U.S. Department of the Treasury Daily Par Yield Curve (`1M`–`2Y`) and linearly interpolates the risk-free rate by each option's exact DTE, with manual override fallback.
- **Pluggable Broker Adapter (`internal/broker`)** — Ships with **Tradier** (`sandbox` paper trading and `production` live) for underlying quotes, expirations, option chains, account balances, and positions.
- **US Market Cron Scheduler (`internal/scheduler`)** — Built-in cron runner anchored to `America/New_York` (default `0 10 * * 1-5`, 10:00 AM ET Monday–Friday).
- **Local-First BYOK & Single Binary** — Credentials, rules, and scan history are stored locally in pure-Go SQLite (`modernc.org/sqlite`, `CGO_ENABLED=0`). The React 19 + Tailwind CSS v4 + TanStack Query v5 + Apache ECharts 5 frontend is embedded directly into the Go binary (`web/embed.go`) with **Obsidian Ink (Dark)** and **Warm Paper (Light)** editorial themes and dual-zone payoff curves.

---

## Quick Start

### Prerequisites

- **Go** `1.24+`
- **Node.js** `22+`

### Single-Binary Build & Run

```bash
cd web && npm install && npm run build && cd ..
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/lazyoption ./cmd/lazyoption
./bin/lazyoption
```

By default, LazyOption listens on `http://127.0.0.1:8080`, stores data in `./data/lazyoption.db`, and opens your default browser automatically.

### CLI Flags

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--host` | `127.0.0.1` | HTTP bind host |
| `--port` | `8080` | HTTP bind port |
| `--data` | `./data` | Directory for the SQLite database |
| `--headless` | `false` | Do not automatically open the browser |

Example headless server invocation:

```bash
./bin/lazyoption --headless --host 0.0.0.0 --port 8080 --data ./data
```

### Docker

```bash
docker build -t lazyoption .
docker run -d -p 8080:8080 -v lazyoption_data:/app/data lazyoption
```

### First-Time Setup

1. Open `http://127.0.0.1:8080` and go to **Settings**.
2. Select your Tradier environment (`Sandbox` or `Production`), enter your **Account ID** and **Access Token**, and save.
3. Optionally click **Sync Now** to cache the latest US Treasury Par Yield Curve and enable the **Scheduled Scan** (`America/New_York`).
4. Switch to **Signals**, create scanning rules for your target tickers and strategies, and run a scan to inspect ranked candidates and interactive expiration payoff curves.

---

## Local Development

> **Note:** `web/embed.go` uses `//go:embed all:dist`, so you must run `cd web && npm run build` at least once before running `go run` or `go test`.

Run the backend and frontend dev servers in separate terminals:

```bash
# Terminal 1: Go API server on http://127.0.0.1:8080
go run ./cmd/lazyoption --headless --port 8080
```

```bash
# Terminal 2: Vite dev server on http://127.0.0.1:5173 (proxies /api to :8080)
cd web && npm run dev
```

Run backend tests:

```bash
go test -v ./...
```

---

## Architecture & API Overview

### Project Layout

```text
cmd/lazyoption/       # CLI entrypoint, graceful shutdown, browser launcher
internal/
  broker/             # Broker interface & Tradier REST client (sandbox/production)
  engine/             # Black-Scholes IV/Greeks, strategy evaluators, payoff curves
  rates/              # US Treasury Daily Par Yield Curve fetcher & DTE interpolation
  scheduler/          # America/New_York cron runner
  server/             # Chi REST API router, scanner orchestration, embedded SPA handler
  store/              # Pure-Go SQLite persistence (settings, rules, scan runs, signals)
web/                  # React 19 + TypeScript + Tailwind CSS v4 + Apache ECharts 5 SPA
```

### REST API

| Method & Path | Description |
| :--- | :--- |
| `GET /api/health` | Server version and broker configuration status |
| `GET /api/settings` | Read settings (Tradier mode, schedule, risk-free rate, cached curve) |
| `PUT /api/settings` | Update Tradier credentials, schedule, and risk-free rate settings |
| `POST /api/settings/rates/sync` | Fetch and cache the latest US Treasury Par Yield Curve |
| `GET /api/dashboard/summary` | Account equity, buying power, and position summary from Tradier |
| `GET /api/rules` | List configured strategy scanning rules |
| `POST /api/rules` | Create a new scanning rule |
| `PUT /api/rules/{id}` | Update an existing scanning rule |
| `DELETE /api/rules/{id}` | Delete a scanning rule |
| `POST /api/scans/run` | Trigger an on-demand option chain scan |
| `GET /api/scans/runs` | List recent scan run history |
| `GET /api/signals` | List qualified strategy candidates from scans |
| `GET /api/signals/{id}/payoff` | Compute expiration payoff curve for a signal candidate |

---

## Roadmap

- Decouple `MarketDataProvider` from `Broker` and add optional OPRA real-time feeds (e.g., Polygon/Massive, MarketData.app, Databento, IBKR) while keeping local Black-Scholes Greeks as the default.
- Add short-TTL quote & option chain caching with per-provider rate limiting.
- AI Decision Critic & Position Audit via OpenAI-compatible endpoints.
- Additional broker adapters (IBKR, tastytrade, etc.).

---

## Disclaimer

LazyOption is an analytical and educational tool for screening options strategies. It does **not** constitute financial or investment advice, and it does **not** execute live orders automatically. Always verify market data, margin requirements, and risk before placing any trade.
