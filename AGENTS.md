# LazyOption — Project & Design System Guide

## 1. Architecture Overview
LazyOption is an open-source, AI-native options trading copilot built as a single Go binary with an embedded React + TypeScript + Tailwind CSS + Apache ECharts web UI.

- **Backend (`cmd/lazyoption`, `internal/`)**:
  - `internal/engine`: Deterministic options signal scanner, local Black-Scholes IV/Greeks calculator, and payoff calculator (`csp`, `cc`, `bull_put_spread`, `bear_call_spread`, `iron_condor`).
  - `internal/broker`: Pluggable broker adapter (`tradier` sandbox/live, extensible to future brokers and dedicated OPRA market data providers).
  - `internal/ai`: OpenAI-compatible AI Decision Critic & Position Audit client.
  - `internal/scheduler`: US Eastern (`America/New_York`) cron runner.
  - `internal/server` & `internal/store`: HTTP API + SQLite persistence.
- **Frontend (`web/`)**:
  - React 19, Vite 6, Tailwind CSS v4 (`@tailwindcss/vite`), TanStack Query v5, Apache ECharts 5, Lucide icons.
  - Embedded into the Go binary via `web/embed.go`.

### Architectural Principles
- **Market Data & Greeks Independence**: Broker adapters (such as `tradier`) ONLY supply raw market data (underlying quotes, option expirations, raw option chain `bid`/`ask`/`last`/`volume`/`open_interest`) and account state (`balances`/`positions`); they must **not** depend on broker/ORATS-supplied Greeks. All Implied Volatility and Greeks (`Delta`, `Gamma`, `Theta`, `Vega`) are computed deterministically inside `internal/engine` via our local Black-Scholes module.

---

## 2. Design System: Minimalist Editorial Pair

LazyOption uses a **Minimalist Editorial Pair** design language — pairing **Obsidian Ink (Dark, default)** with **Warm Paper (Light)**. Both themes share the exact same architectural grid, typography, and restraint so switching modes feels like day and night editions of the same publication.

### Theme Modes
- **Default (`dark`) — Obsidian Ink**: Warm archival charcoal (`#11100E`), NOT cold `slate-950/900`.
- **Alternate (`light`) — Warm Paper**: Warm newsprint (`#F7F5F0`) with crisp off-white surfaces (`#FDFCFA`).
- Theme preference is persisted in `localStorage` under `lazyoption-theme` (`'dark' | 'light'`) and applied via `data-theme="dark" | "light"` on `<html>`.

### Semantic Design Tokens (`web/src/index.css`)

| Token | Obsidian Ink (`dark`, default) | Warm Paper (`light`) | Purpose |
| :--- | :--- | :--- | :--- |
| `--e-canvas` | `#11100E` | `#F7F5F0` | Page background canvas |
| `--e-surface` | `#171613` | `#FDFCFA` | Elevated panels, table containers, drawers |
| `--e-subtle` | `#211F1B` | `#EFECE4` | Subtle pills, hover/track backgrounds |
| `--e-hairline` | `rgba(245, 240, 230, 0.10)` | `rgba(28, 25, 23, 0.10)` | Standard `1px` dividers & borders |
| `--e-hairline-strong` | `rgba(245, 240, 230, 0.20)` | `rgba(28, 25, 23, 0.20)` | Focus borders & strong structural rules |
| `--e-ink` | `#F2EFE9` | `#191715` | Primary headings, body text, active indicators |
| `--e-secondary` | `#A8A298` | `#5C564E` | Secondary labels & prose |
| `--e-muted` | `#736D65` | `#8C8478` | Muted metadata, captions, inactive tabs |
| `--e-btn-bg` | `#F2EFE9` | `#191715` | Monochrome ink primary CTA background |
| `--e-btn-text` | `#11100E` | `#FDFCFA` | Monochrome ink primary CTA text |
| `--e-profit` | `#34D399` | `#166534` | Profit, positive theta, `PASS` verdict |
| `--e-profit-fill` | `rgba(52, 211, 153, 0.13)` | `rgba(22, 101, 52, 0.09)` | Payoff positive area fill / subtle badge tint |
| `--e-loss` | `#F87171` | `#B91C1C` | Loss, low BP warning, `VETO` verdict |
| `--e-loss-fill` | `rgba(248, 113, 113, 0.13)` | `rgba(185, 28, 28, 0.09)` | Payoff negative area fill / subtle badge tint |
| `--e-caution` | `#FBBF24` | `#A16207` | Breakevens, `ADJUST` verdict, schedule notice |
| `--e-caution-fill` | `rgba(251, 191, 36, 0.12)` | `rgba(161, 98, 7, 0.09)` | Caution badge / alert tint |
| `--e-spot` | `#E7E2D8` | `#191715` | Underlying spot price chart marker |
| `--e-row-active` | `rgba(245, 240, 230, 0.04)` | `rgba(28, 25, 23, 0.035)` | Selected table row background |
| `--r-md` | `4px` | `4px` | Cards, panels, drawers, tables |
| `--r-sm` | `3px` | `3px` | Buttons, inputs, badges |

### Typography Rules
1. **Editorial Serif (`.font-serif-editorial`)**: `ui-serif, Georgia, "New York", serif`
   - Use **strictly** for the `LazyOption` wordmark, page titles (`Portfolio Overview`, `Signals & AI Decision Critic`, `Position Audit`, `Settings`), section titles, and selected ticker headings.
2. **System Sans**: `ui-sans-serif, -apple-system, BlinkMacSystemFont, "SF Pro Text", "Segoe UI", sans-serif`
   - Used for navigation, form labels, descriptions, and AI prose.
3. **Tabular Monospace (`.font-mono-num`)**: `ui-monospace, "SF Mono", Menlo, Consolas, monospace` with `font-variant-numeric: tabular-nums`
   - Required for **all** prices, strikes, DTE, Greeks, credits, collateral, percentages, and verdicts.

### Layout & Component Grammar
- **Hairlines & Geometry**: Use `1px` hairlines (`var(--e-hairline)`), `4px`/`3px` corners, zero drop shadows, and zero decorative gradients.
- **Monochrome Actions**: Primary buttons use `bg-[var(--e-btn-bg)] text-[var(--e-btn-text)]`. Never use green/blue for generic buttons; reserve color strictly for financial semantics (`profit`, `loss`, `caution`, `PASS`/`ADJUST`/`VETO`).
- **KPI Ledger**: Render top-level metrics as a continuous 4-column hairline-divided ledger rather than 4 isolated rounded cards.
- **Top Navigation**: Editorial top bar with serif wordmark, bottom-underlined active tabs, compact connection status, and Light/Dark toggle.
- **AI Decision Critic**: Render as an editorial margin note with a `2px` left semantic border (`border-l-2`), serif header, and em-dash (`—`) risk flag list.
- **Payoff Curves**: Dual-zone coloring (`>= 0` profit color, `< 0` loss color) synchronized with `useTheme()` and `getChartPalette(theme)`.

### Forbidden Patterns
- Do **not** introduce hardcoded `slate-*`, `gray-*`, `bg-white`, `text-white`, `bg-emerald-600`, or `rounded-xl` cards in `web/src/` or `web/index.html`.
- Always consume `var(--e-*)` semantic tokens so both Obsidian Ink and Warm Paper stay consistent.

---

## 3. Development & Verification

- **Mandatory Post-Edit Build Rule**: After **every** code change (backend or frontend), always rebuild the full single binary (`bin/lazyoption`) so it stays up to date with the latest code:

```bash
# Build frontend
cd web && npm run build

# Run backend tests
go test ./...

# Build single binary (required after every code change)
cd web && npm run build && cd ..
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/lazyoption ./cmd/lazyoption
```
