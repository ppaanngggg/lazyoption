---
title: "From One Prompt to a Stress-Tested 0DTE XSP Strategy (3-Year OPRA Replay)"
description: "How to research, ablate, and slippage-stress-test a 14:30 ET 0DTE XSP bull put spread using natural-language prompts over LazyOption's MCP server—with real 2024–2026 OPRA numbers and copy-pasteable prompts."
pubDate: 2026-12-18
category: "Quant & Research"
tags: ["prompting", "mcp", "xsp", "0dte", "strategy"]
readingTime: "8 min read"
---

Most systematic options research dies in translation. You have a crisp hypothesis—say, selling late-afternoon `0DTE` put spreads on `XSP`—but wiring up a script, running a clean ablation, stress-testing natural bid/ask slippage, and inspecting the worst losing afternoons takes hours of boilerplate. So most traders skip the ablation, eyeball a single mid-price equity curve, and hope for the best.

LazyOption flips that workflow: **natural-language prompts are the research interface**. Because the single Go binary exposes 64 typed MCP tools over `/mcp` backed by the exact same `internal/app` engine and local 1-minute OPRA quote cache as the Web UI, you can drive an entire institutional-grade ablation and execution stress test in plain English—and watch every experiment stream live into your dashboard.

Below is the exact prompt-driven session we ran across **nearly three years of real OPRA `XSP` quote books** (`2024-01-02` through `2026-11-30`, 724 scan days), with every number verified directly from the replay engine.

---

## Prompt 1: Establish an Honest Baseline (`V0`)

Before adding any clever filters, we want a blunt baseline. Why `XSP`? It is European-style and cash-settled (`0` early-assignment or pin-stock delivery risk), and at 1/10th `SPX` notional, a 10-point spread caps gross risk at `~$1,000` per 1-lot (`$994`–`$998` peak collateral after credit).

Here is the first prompt we send to our MCP-connected AI client (Claude Desktop, Cursor, or Antigravity):

> **Prompt:**
> "Run a baseline backtest on `XSP` from `2024-01-02` to `2026-11-30` (`initial_cash: 100000`, `commission: 0.60`, `slippage: 0.50`, `risk_free_rate: 0.045`). Sell a 1-lot 0DTE bull put spread at `14:30 ET` with a `15–25Δ` short put and a `-10` strike long put (`max_open_positions: 1`). Enter with a limit order (`price_concession: 0.75`, 5-minute cancel with market fallback; `valuation_mode: mid`) and hold to cash-settled expiration. Return `closed_trades`, `win_rate`, `realized_pl`, `expectancy`, `profit_factor`, `sharpe_ratio`, `romc_pct`, `max_drawdown_usd`, `romad`, `worst_day_pl`, and `cvar_95`."

The agent calls `experiment_create` with the frozen `strategies_snapshot` and polls `experiment_get` (`include_summary: true`). The verdict is immediate—and ugly:

- **Trades:** `520` (`452` wins / `67` losses, `86.92%` win rate)
- **Net P&L:** `+$1,030.20` (`$1.98` expectancy, `1.14` profit factor)
- **Risk:** `0.40` Sharpe, **`$1,579.00` Max Drawdown** (`0.65` RoMaD), `-$970.20` worst single day, `-$172.45` 95% CVaR

Risking `$1,579` in drawdown to make `$1,030` over three years is not a strategy—it is picking up pennies in front of afternoon selloffs.

---

## Prompt 2: Run a Controlled Ablation (`V0` → `V1` → `V2` → `V3`)

Instead of throwing five filters at the wall at once, we instruct the agent to isolate one change per experiment so we can see what each rule actually removes:

> **Prompt:**
> "Keep the exact same `V0` settings (`2024-01-02` to `2026-11-30`, `slippage: 0.50`, `commission: 0.60`), and run three controlled variants one change at a time:
> 1. `V1`: add a 30-minute Opening Range Breakout upward filter (`orb`, `window_min: 30`, `mode: breakout_up`).
> 2. `V2`: keep `V1` and add `ATM IV <= 22%` (`vol_regime`, `metric: atm_iv`, `max: 0.22`).
> 3. `V3`: keep `V2` and shift the short put delta window from `15–25Δ` to `12–20Δ`.
>
> Compare `V0` through `V3` side-by-side by capital-independent metrics (`Sharpe`, `RoMC`, `RoMaD`, `Max DD`) and check `V3`'s margin-normalized `SPY` benchmark stats."

Here is what the engine returned across the four experiments:

| Variant | Trades | Win Rate | Net P&L | Expectancy | Profit Factor | Sharpe | RoMC (Ann.) | Max DD | RoMaD |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `V0` Baseline (`15–25Δ`) | 520 | 86.92% | +$1,030.20 | $1.98 | 1.14 | 0.40 | 98.96% (34.12%) | $1,579.00 | 0.65 |
| `V1` + ORB 30m Up | 214 | 87.38% | +$870.90 | $4.07 | 1.37 | 0.74 | 87.62% (30.20%) | $538.20 | 1.62 |
| `V2` + ATM IV ≤ 22% | 142 | 90.85% | +$595.40 | $4.19 | 1.66 | 0.97 | 59.90% (20.65%) | $240.20 | 2.48 |
| `V3` + `12–20Δ` | 144 | 95.83% | +$852.60 | $5.92 | 3.35 | 2.26 | 85.69% (29.54%) | $142.00 | 6.00 |

### What the Ablation Reveals

- **`V1` (`ORB 30m Up`) cuts drawdown by 66%.** Requiring `XSP` to trade above its first 30-minute high drops trade count from `520` to `214`, more than doubles expectancy (`$1.98` → `$4.07`), and slashes max drawdown from `$1,579.00` to `$538.20`.
- **`V2` (`ATM IV ≤ 22%`) filters out volatility clusters.** Standing aside on elevated-IV sessions trims trades to `142`, lifts win rate to `90.85%`, cuts max drawdown in half again (`$240.20`), and pulls 95% CVaR down to `-$24.53`.
- **`V3` (`12–20Δ`) transforms the payoff ratio.** Stepping slightly further out-of-the-money cuts losses from `13` to `6` (`95.83%` win rate), lifts Profit Factor to `3.35`, Sharpe to `2.26` (Sortino `2.56`, Calmar `2.05`), and `RoMaD` to `6.00`.

Against `SPY` over the 731-day overlap (`+55.36%` total, `+16.40%` annualized), `V3` on a margin-normalized basis posted a **`0.095` beta**, **`0.018` downside beta**, **`0.118` correlation**, and **`0.00%` average return across all 73 `SPY` stress days** (where `SPY` averaged `-1.75%`), because the `ORB` and `IV ≤ 22%` gates kept it out of the market on selloffs.

---

## Prompt 3: Try to Break It with Harsh Slippage (`0.50` vs `0.75` vs `1.00`)

0DTE `XSP` spreads typically collect `$0.08` to `$0.15` (`$8` to `$15` per 1-lot). When credits are that thin, a single `$0.01` tick of slippage eats `7%` to `12%` of gross premium. Before trusting `V3`, we tell the agent to try to break it:

> **Prompt:**
> "Stress-test `V3` under harsher execution assumptions by re-running the exact same spec at `slippage: 0.75` and `slippage: 1.00` (full natural bid/ask). Compare Net P&L, Expectancy, Profit Factor, Sharpe, RoMC, Max DD, and RoMaD."

| Slippage Assumption | Net P&L | Expectancy | Profit Factor | Sharpe | RoMC (Ann.) | Max DD | RoMaD |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `0.50` (Half-Spread) | +$852.60 | $5.92 | 3.35 | 2.26 | 85.69% (29.54%) | $142.00 | 6.00 |
| `0.75` (75% Spread) | +$719.60 | $5.00 | 2.98 | 1.94 | 72.10% (24.86%) | $145.00 | 4.96 |
| `1.00` (Full Natural) | +$716.60 | $4.98 | 2.97 | 1.93 | 71.80% (24.75%) | $145.00 | 4.94 |

Two honest takeaways from the stress test:

1. **The edge survives full natural fills—with a ~16% haircut.** Crossing the full bid/ask (`1.00`) shaves `$136.00` off net P&L and brings Sharpe from `2.26` down to `1.93`.
2. **Why `0.75` and `1.00` nearly converge:** Our entry rule already concedes `75%` of the half-spread (`price_concession: 0.75`) on the initial limit order, so raising simulator `slippage` from `0.75` to `1.00` only affects the few orders that fall back to market after 5 minutes.

---

## Prompt 4: Audit Annual Consistency & Autopsy the Worst Losses

Aggregate Sharpe ratios hide regime concentration and tail behavior. Next, we ask the agent to slice `V3` by year and pull the worst losing trades via `experiment_timeline`:

> **Prompt:**
> "For `V3` (`slippage: 0.50`), break down `monthly_breakdown` by calendar year (`2024`, `2025`, `2026`), and query `experiment_timeline` (`filter: losers`, `sort_by: realized_pl`, `sort_dir: asc`, `limit: 5`) to inspect the strikes, entry credit, and spot path of the 5 worst losing trades."

### Annual Consistency (`V3`, `slippage: 0.50`)

| Year | Trades | Wins | Losses | Win Rate | Net P&L |
| --- | ---: | ---: | ---: | ---: | ---: |
| `2024` | 44 | 41 | 3 | 93.2% | +$163.20 |
| `2025` | 48 | 47 | 1 | 97.9% | +$256.30 |
| `2026` (through Nov 30) | 52 | 50 | 2 | 96.2% | +$433.10 |

### Top 5 Losing Trades (`avg_win = $8.80` vs `avg_loss = -$60.37`)

| Expiration | Strikes | Spot (`14:30` → Settle) | Entry Credit | Realized P&L |
| --- | --- | --- | ---: | ---: |
| `2024-02-16` | `502 / 492` | `503.63 → 500.56` | $0.08 | -$137.50 |
| `2025-11-05` | `681 / 671` | `682.36 → 679.63` | $0.10 | -$128.30 |
| `2024-11-08` | `600 / 590` | `600.90 → 599.55` | $0.10 | -$35.80 |
| `2026-02-02` | `698 / 688` | `699.01 → 697.64` | $0.09 | -$27.80 |
| `2026-10-21` | `776 / 766` | `776.87 → 775.72` | $0.09 | -$20.50 |

Every loss is a late-day reversal after a morning breakout. On `2024-02-16`, `XSP` was `503.63` at `14:30 ET` when the `502/492` spread (`-13.0Δ` short put) filled at `$0.08` (`$6.80` net after `$1.20` commission), then slid `3.07` points (`-0.61%`) into `500.56` settlement for `-$137.50`. None of the 6 losses (`max_consecutive_losses: 1`) breached the long strike 10 points lower, though a sudden `1.5%–2.0%` late-day air pocket would realize the full `~$990` max loss.

---

## Prompt 5: Reproduce Everything in One Shot (or Deploy to Paper)

Want to reproduce this entire 6-experiment study—or adapt it to `SPY`, a different entry time, or a 5-point spread—in your own LazyOption instance? Paste this single prompt into any MCP client connected to `http://127.0.0.1:8080/mcp`:

```text
Using LazyOption MCP:
1. Check `market_data_inventory` for `XSP` OPRA coverage (`2024-01-02` to `2026-11-30`).
2. Run a 4-step ablation of a 14:30 ET 0DTE `XSP` `bull_put_spread` (1-lot fixed, -10 strike long put, limit entry with `price_concession: 0.75` + 5m market fallback, hold to expiry, `commission: 0.60`, `slippage: 0.50`):
   - V0: no filters, 15-25Δ short put
   - V1: + `orb` (30m, `breakout_up`)
   - V2: + `vol_regime` (`atm_iv <= 0.22`)
   - V3: + tighten short put to 12-20Δ
3. Stress-test V3 at `slippage: 0.75` and `slippage: 1.00`.
4. Compare all 6 runs by Sharpe, RoMC, Max DD, RoMaD, Expectancy, and Profit Factor, then inspect V3's annual breakdown and top 5 losing trades via `experiment_timeline`.
```

Once you have inspected the results in the Web UI, you can promote `V3` to an Alpaca Paper account with one more prompt—after reviewing the account and confirming risk limits:

```text
Check my `broker_account_portfolio` for Alpaca Paper, show me the V3 strategy rules and peak collateral, and after I confirm, deploy V3 via `experiment_deploy` in `signal_only` mode with `max_open_positions: 1`.
```

---

## Honest Caveats & Tail Risks

Prompting makes iteration fast, which makes **discipline** even more important:

- **Small-sample & regime bias:** `144` trades across `2024–2026` is a modest sample in a predominantly low-volatility, upward-trending equity tape. Combining `ORB 30m Up`, `ATM IV ≤ 22%`, and `12–20Δ` carries real selection/overfitting risk if volatility regimes shift.
- **Convex tail-risk asymmetry:** Collecting `$8`–`$12` against `~$990` of collateral means a single full max-loss afternoon (`~$990`) erases roughly `100` winning trades or an entire year's P&L. Size strictly by `max_loss`, never by `total_return_pct`.
- **Fee & tick sensitivity:** At `$0.09` gross credit, `$1.20` in commissions (`$0.60`/contract) consumes `13%` of gross premium. Higher exchange/regulatory fees compress expectancy quickly.
- **Paper-trade first:** Always run `signal_only` or Alpaca Paper mode (`experiment_deploy`) to verify live quote widths and actual fill prices before risking live capital.
