---
title: "Why Most Options Backtests Lie — And How We Replay Real OPRA Quote Books"
description: "Why mid-price and daily-bar options backtests fabricate phantom fills, and how LazyOption models natural bid/ask matching, option tick sizes, NYSE early closes, Put-Call Parity spot synthesis, and margin-normalized metrics."
pubDate: 2026-12-17
category: "Quant & Research"
tags: ["backtesting", "opra", "black-scholes", "xsp"]
readingTime: "8 min read"
---

It is remarkably easy to make an options income strategy look like a straight line up and to the right in a backtest. Take end-of-day bars, assume you can sell a four-leg iron condor at the exact midpoint of the bid-ask spread, ignore exchange tick increments, and divide your dollar profit by an arbitrary `$100,000` starting balance.

Then try to trade it. The fills vanish, wide spreads eat your take-profit orders, and an early-close Friday leaves you pinned into expiration.

When we built LazyOption's replay engine and simulated broker (`internal/broker/sim`), our goal was not to make strategies look good—it was to eliminate the quiet assumptions that make options backtests lie.

## The Phantom Fill Problem: Mid-Price & Daily Bars

Options are not equities. A single multi-leg credit spread or iron condor crosses two to four separate order books, each with its own bid-ask width, liquidity profile, and quote staleness.

Two shortcuts ruin most retail options backtests:

1. **Daily-bar blindness:** Evaluating entries and exits only once per day misses intraday stop-losses, trailing stops, and delta breaches that would have fired hours before the closing bell.
2. **Unconditional mid-price fills:** Assuming a limit order placed at the mid-price always fills—even when the natural bid/ask never touches it—turns wide, illiquid chains into free money.

In LazyOption, historical replays step through real intraday OPRA quote books (cached locally in Parquet) and match orders against realistic bid/ask quotes in `internal/broker/sim`:

- **Configurable half-spread slippage (`Slippage` in `[0, 1]`):** `0.0` models exact mid, `0.5` models halfway between mid and natural bid/ask, and `1.0` models full natural bid/ask execution.
- **Limit-order `price_concession`:** For `order_type=limit`, strategies can specify `price_concession` in `[0, 1]` to shift a limit entry from exact mid (`0`) toward the natural quote (`1`), capped by the same-bar natural quote so a limit order never claims a better fill than the market offered. Signal valuation is configured separately via `entry.valuation_mode` (default `mid`).
- **Sign-inversion protection:** On credit-opening structures, wide or one-sided quotes combined with aggressive concession can push net credit to zero or negative. LazyOption explicitly rejects non-positive net credits on credit opens (`internal/engine/assembler.go`) instead of silently opening a debit trade.
- **Natural-quote take-profit gating:** In `internal/engine/exits.go`, market take-profit rules (`profit_pct` with `order_type=market`) evaluate against `CloseNaturalCost` when available, preventing wide spreads or zero-bid quotes from triggering a losing market fill.

## Exchange Tick-Size Alignment

Real options exchanges reject orders that violate minimum price increments. A backtest that places a `$1.23` limit order on an index option quoted in nickel increments—or chases a resting order by `$0.01` when the minimum tick is `$0.05`—simulates fills that could never exist.

`internal/engine/ticksize.go` enforces US option tick rules via `OptionTickSize`, `AlignOptionPrice`, and `EffectiveChaseStep`:

- **`SPY`, `QQQ`, `IWM`:** `$0.01` across all price tiers (broad-based ETF Penny Program exceptions).
- **`XSP` (Mini-SPX):** `$0.01` below `$3.00`, `$0.05` at or above `$3.00`, and `$0.01` for multi-leg complex orders.
- **`SPX` / `SPXW`:** `$0.05` below `$3.00`, `$0.10` at or above `$3.00`.
- **Standard Penny vs. Non-Penny equities/ETFs:** `$0.01 / $0.05` for Penny Program single-leg contracts, `$0.05 / $0.10` for non-Penny contracts, and `$0.01` for multi-leg complex orders (COB), respecting exchange-provided `minIncrement` when stricter.

Boundary crossings (such as `$2.99` rounding up to `$3.00` into a wider tick tier) are re-checked so aligned prices are always exchange-valid, and order chasing always steps by at least one valid tick.

## NYSE Calendar-Aware Exits and Early Closes

Options risk is acutely sensitive to the closing bell. A `time_before_close` exit rule that assumes every trading day ends at `16:00 ET` will fail on NYSE half-days (such as the day after Thanksgiving or Christmas Eve), when the market closes at `13:00 ET`.

LazyOption's zero-dependency `internal/marketclock` package tracks the NYSE trading calendar, including holidays and `13:00 ET` early-close sessions. `ExitState.MinutesToClose` is computed against the actual session close for that date, and `EvaluateExitRules` enforces strict urgency precedence when multiple rules fire on the same tick:

1. `time_before_close` / `dte_lte` (highest priority)
2. `loss_pct` / `underlying_breach` / `short_delta_gte`
3. `trailing_stop` / `breakeven`
4. `profit_pct`

Within the same priority tier, market orders take precedence over limit orders, and tighter deadlines beat looser ones.

## Local Deterministic Black-Scholes

Rather than trusting vendor-supplied Greeks—which vary in dividend assumptions, interest rates, and timestamp alignment—LazyOption computes all implied volatility and Greeks locally in `internal/engine/bs.go`:

- **Hybrid Newton-Raphson + bisection** (`ImpliedVolatility`) bounded to `[0.005, 5.0]` with `1e-6` price convergence.
- **DTE-interpolated U.S. Treasury yield curves** (`internal/rates`) for the risk-free rate `r`, falling back to `DefaultRiskFreeRate` (`0.045`) only when no curve rate is available.
- **Zero-bid and deep-ITM guards:** A live `$0.00 / $0.02` quote uses `0.5 * Ask` instead of falling back to a stale `Last` print that could fabricate a phantom delta. When a deep-ITM option trades at or below intrinsic near expiry and IV inversion fails, LazyOption falls back to intrinsic delta (`±1.0`) so `short_delta_gte` risk rules never see `delta = 0`.

## OPRA Put-Call Parity Spot Synthesis & Zero-Lookahead Calibration

Index options like `XSP` and `SPXW` present a subtle data problem in historical OPRA feeds: OPRA distributes option quotes, not the cash index spot tick. If you pair an option chain with a lagged or mismatched underlying bar, your Black-Scholes deltas and strike selection drift.

LazyOption solves this directly from the option book in `internal/engine/parity.go` using Put-Call Parity:

<div class="math-display" role="math" aria-label="S equals K plus e to the rT times C mid minus P mid">
  <var>S</var> = <var>K</var> + <var>e</var><sup><var>rT</var></sup>(<var>C</var><sub>mid</sub> &minus; <var>P</var><sub>mid</sub>)
</div>

`EstimateParitySpot` pairs valid two-sided Call and Put quotes by strike, ranks pairs by ascending <span class="math-inline">|<var>C</var><sub>mid</sub> &minus; <var>P</var><sub>mid</sub>|</span> (closest at-the-money first), and averages the top pairs to synthesize the contemporaneous underlying spot price directly from the OPRA quotes.

For official end-of-day settlement and zero-lookahead calibration on S&P 500 index series (`SP500`), `internal/marketdata/sources/indexclose/fetcher.go` fetches official daily closes from the keyless St. Louis Fed **FRED** CSV endpoint (`SP500`) as the primary authoritative source, with **Yahoo Finance (`^GSPC`)** as a fallback/supplement. Crucially, `fetchYahoo` guards against storing an unclosed intraday candle before the NYSE session close (`marketclock.SessionBounds`), preventing lookahead leakage into historical runs.

## Margin-Normalized Evaluation (`RoMC`, `RoMaD`, Peak Margin)

Finally, even a realistic fill model can be misread if you rank strategies by `total_return_pct`. On a fixed-size (1-lot) backtest, `total_return_pct` is mostly a function of whatever `initial_cash` you typed into the form—doubling your starting cash cuts your return percentage in half without changing a single trade.

LazyOption tracks `peak_collateral` (Peak Margin) in `internal/broker/sim` and exposes capital-independent metrics across the Web UI, SQLite queries, and MCP tools (`internal/mcp/tools_experiments.go`):

- **`RoMC` (`romc_pct` / `ann_romc_pct`):** Return on Peak Margin—realized P&L divided by peak collateral required, measuring true capital efficiency regardless of idle cash.
- **`RoMaD` (`romad`):** Return over Maximum Drawdown—net P&L divided by max drawdown in USD, capturing risk-adjusted durability.
- **Margin-normalized portfolio allocation:** When combining multiple experiments, LazyOption defaults to `margin_normalized` mode (`daily USD P&L / peak_collateral`), preventing arbitrary starting balances from distorting portfolio weights.

Backtesting will never guarantee future results—especially in options, where tail events and liquidity droughts always find new ways to surprise you. But by replaying real quote books, respecting exchange ticks and market calendars, computing Greeks deterministically, and measuring return on actual margin, a backtest stops being a sales pitch and starts becoming an honest engineering tool.
