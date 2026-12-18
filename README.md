<div align="center">
  <img src="web/public/icon-512.png" alt="LazyOption" width="64" height="64" />
  <h1>LazyOption</h1>
  <p>
    <strong>The calm, self-hosted options income scanner.</strong><br />
    Stop digging through noisy option chains every morning. Define your income strategies once, scan the market on schedule, and review ranked setups with exact yields and payoff curves — running privately on your own machine.
  </p>
  <p>
    <img src="https://img.shields.io/badge/Status-Early%20Development-D97706?style=flat-square" alt="Early Development" />
    <img src="https://img.shields.io/badge/Self--Hosted-100%25%20Local-191715?style=flat-square" alt="Self-Hosted" />
    <img src="https://img.shields.io/badge/Deploy-Single%20Binary-00ADD8?style=flat-square" alt="Single Binary" />
    <img src="https://img.shields.io/badge/Docker-Ready-2496ED?style=flat-square&logo=docker&logoColor=white" alt="Docker Ready" />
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

- **Automate the Daily Option Hunt** — Screen your watchlist across expirations and strikes in seconds instead of manually clicking through option chains and spreadsheets.
- **Strategy-Based, Zero Guesswork** — Filter strictly by days to expiration (DTE), Delta, minimum annualized yield, open interest, bid-ask spread, and your actual option buying power.
- **Independent, Transparent Math** — Implied Volatility and Greeks (`Delta`, `Gamma`, `Theta`, `Vega`) are calculated locally with Black-Scholes using live U.S. Treasury yield curves interpolated to each contract's exact DTE.
- **100% Local & Private (BYOK)** — No cloud account, no subscription, no telemetry. Your broker API keys, strategies, and scan history stay on your own device — and LazyOption **never** places orders on your behalf.

---

## Supported Income Strategies

| Strategy | Best For |
| :--- | :--- |
| **Cash-Secured Put (CSP)** | Collecting premium while waiting to buy shares at a lower strike. |
| **Covered Call (CC)** | Generating recurring yield on stock you already hold. |
| **Bull Put Spread** | Defined-risk credit spread with a bullish-to-neutral outlook. |
| **Bear Call Spread** | Defined-risk credit spread with a bearish-to-neutral outlook. |
| **Iron Condor** | Defined-risk, range-bound income on both sides of the underlying. |

Every qualifying candidate gives you a complete decision brief: **Net Credit** (Mid or Natural pricing), **Collateral & Buying Power check**, **Max Profit / Max Loss**, **Breakeven(s)**, **Annualized Return**, **Greeks**, and an interactive **Expiration Payoff Curve**.

---

## Designed for Focus

- **Distraction-Free Editorial UI** — Switch between **Obsidian Ink (Dark)** and **Warm Paper (Light)** themes with clean typography and dual-zone profit/loss payoff charts.
- **Market-Hours Automation** — Built-in US Eastern (`America/New_York`) cron scheduler (e.g., `10:00 AM ET`, Monday–Friday) so fresh candidates are ready when you sit down.
- **Paper or Live Account Context** — Connects to **Tradier** (`Sandbox` for paper trading or `Production` for live balances, positions, and buying power checks).

---

## Get Started in 3 Minutes

### Option A: Docker (Quickest)

```bash
docker build -t lazyoption .
docker run -d -p 8080:8080 -v lazyoption_data:/app/data lazyoption
```

Then open [http://localhost:8080](http://localhost:8080) in your browser.

### Option B: Run Locally as a Single Binary

Requires **Go 1.24+**, **Node.js 22+**, and **pnpm 12+**:

```bash
cd web && pnpm install --frozen-lockfile && pnpm run build && cd ..
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/lazyoption ./cmd/lazyoption
./bin/lazyoption
```

LazyOption stores its local database in `./data` and serves the Web UI at [http://127.0.0.1:8080](http://127.0.0.1:8080).  
For server or NAS deployments, run: `./bin/lazyoption --host 0.0.0.0 --port 8080 --data ./data`.

### Your First Scan (3 Steps)

1. **Connect Tradier** — Open **Settings**, choose `Sandbox` (free paper account) or `Production`, and save your **Account ID** and **Access Token**.
2. **Create a Strategy** — Go to **Strategies** and add a strategy (ticker, structure, DTE range, Delta range, minimum annualized return, and liquidity filters).
3. **Scan & Review** — Click **Run Scan** (or enable the weekday schedule in Settings) and select any candidate to inspect its legs, Greeks, and payoff curve.

---

## Roadmap

- **AI Decision Critic & Position Audit** — Optional BYOK LLM review for trade risk flags and portfolio concentration.
- **More Brokers & Real-Time OPRA Feeds** — Pluggable market data (Polygon/Massive, MarketData.app, Databento) and additional brokers (IBKR, tastytrade).
- **Faster Multi-Strategy Scans** — Built-in quote/chain caching and rate limiting across shared symbols.

---

## Risk Warning & Disclaimer

- **Very Early Development:** LazyOption is in a very early stage of development and is provided **"as is"** without warranty of any kind. Expect bugs, incomplete features, and breaking changes.
- **Not Live-Tested:** This software has **not** been tested in live trading or real-money environments. Do **not** rely on it with live brokerage funds; use paper/sandbox accounts and simulations only.
- **Not Financial Advice:** LazyOption is an analytical and educational tool only. Nothing in this project constitutes financial, investment, tax, or legal advice.
- **Options Trading Risk:** Options strategies involve substantial risk of financial loss—including assignment/early assignment risk, overnight gap risk, liquidity constraints, and slippage—and are not suitable for every investor. You are solely responsible for independently verifying all market data, Greeks, margin requirements, and trades, and you bear full responsibility for any trading decisions and outcomes.
