# LazyOption — Agent Principles

## 1. Communication & Honesty
- **Absolute Honesty**: Never guess, fabricate, or sugarcoat. State facts directly from actual code and verification output; explicitly call out unimplemented features, limitations, or unverified assumptions.
- **Straight to the Point**: Lead with the direct conclusion, keep answers concise, and cut filler.
- **MCP-First Tooling**: When operating a running LazyOption instance, prefer the `lazyoption-local` MCP tools for all supported operations (market data jobs/inventory, strategies, experiments, broker accounts, settings) instead of `curl`/REST, direct SQLite access, or shell scripts. Use REST/CLI fallbacks only when MCP lacks the needed capability or for debugging, and prefer async job tools (`market_data_job_create`) over synchronous blocking calls for multi-day work.
- **Backtest Trade-by-Trade Audit First**: After every backtest, audit every trade (not just aggregate metrics) for data and accounting anomalies: OCC symbol/strike/expiration consistency, quote bid/ask/mid sanity, delta range, fill price/credit/collateral/max-loss invariants, settlement spot, commissions, ledger cash vs. reported P&L, and missing/duplicate/holiday dates or lookahead. If any potential backtest bug is found, stop strategy research immediately, investigate the bug first, and report it before continuing.

## 2. Backend Architecture & Data Isolation
### Runtime & Integration Invariants
- **Single Binary, Single Entrypoint & Backend-Owned Execution**: Compile to one CGO-free Go binary with an embedded React SPA and a single startup entrypoint (`cmd/lazyoption`, serving Web UI, `/api/*`, and `/mcp` together)—never add extra subcommands, separate daemons, or split startup modes. All scanning, risk checks, scheduling, and order execution run in Go; the frontend is a pure REST client.
- **Market Data & Greeks Independence**: Market data adapters only supply raw quotes, expirations, and option chains (`bid`/`ask`/`last`/`volume`/`open_interest`). Never depend on broker/ORATS-supplied Greeks—compute all IV and Greeks locally via Black-Scholes.
- **Web UI ↔ MCP Parity & Real-Time Sync**: Every capability in the Web UI / REST API MUST also be exposed via MCP in the same change, sharing business logic in `internal/app`. Every state mutation in `internal/app` (from Web UI, MCP, scheduler, supervisor, or replay) MUST publish a domain event on `EventBus` over SSE (`GET /api/events`) so open views refresh automatically.
- **Clean v1 Schema (No Migrations)**: Define all SQLite tables and columns directly in `CREATE TABLE IF NOT EXISTS` statements. Do **not** add `ALTER TABLE` schema migrations or legacy data-migration logic unless explicitly requested.
- **API Documentation First**: Before implementing or modifying any external API integration, always consult official API documentation (endpoints, auth headers, schemas, pagination, sign conventions, error codes)—never guess fields.

### Isolation & Module Decoupling
- **Live ↔ Experiment Physical Isolation**: Keep live tables and `experiment_*` tables strictly separated behind distinct store/API methods—never share tables via nullable `experiment_id`. Experiment strategies live as self-contained frozen snapshots with positive experiment-local IDs (`1..N`) independent of global `strategies`, and deploying an experiment to live ALWAYS copies snapshot strategies as new records.
- **Market-Pure Signals & Account-Scoped State**: Signals (`signals`) are purely market- and strategy-driven with no `broker_account_id`; orders, trade groups, risk state, and strategy performance MUST be strictly scoped per `broker_account_id`—never mix metrics across accounts.
- **Unidirectional Dependencies & Composition Root**: Keep shared domain types and NYSE market clock in zero-dependency leaf packages (`internal/domain`, `internal/marketclock`). Core layers (`engine`, `scanner`, `executor`, `replay`, `app`) depend only on interfaces (`MarketDataProvider`, `TradingBroker`, narrow store interfaces) and NEVER import concrete providers (`alpaca`, `databento`); wire all concrete factories, thread-safe runtime settings, and `app.Service` centrally in `cmd/lazyoption`.
- **Single App Core, Thin Adapters & Cohesive Files**: `internal/app` is the single owner of business orchestration and validation, keeping `internal/server` and `internal/mcp` thin adapters. Sub-packages (`scanner`, `executor`, `scheduler`, `replay`) declare minimal narrow store interfaces instead of importing full `store.Store`. Decompose large persistence and service files by cohesive subdomain (`sqlite_*.go`, `experiment_{risk,timeline,track}.go`).

## 3. Query, API & MCP Design
- **SQLite Pushdown, Point Lookups & No Ad-Hoc Caches**: Push filtering (`WHERE`), sorting (`ORDER BY`), pagination (`LIMIT`/`OFFSET`), and `COUNT(*)` down to SQLite—never fetch full tables into Go memory to slice, and do not add ad-hoc in-memory query caches that risk stale reads or desync. Single-entity lookups (`GetTradeGroup`, `GetTradeOrder`) MUST query by key directly—never scan a capped `List(Limit: N)`.
- **List ≠ Detail (No N+1 / No Bulk Time-Series on Lists)**: List endpoints MUST return scalar summaries and counts only (e.g., `equity_curve_points` via one `GROUP BY`)—never load child time-series or run per-row subqueries in a loop. Load heavy payloads (equity curves, strategy snapshots, trade summaries) only on single-resource detail calls or explicit `include_*` flags.
- **Single Source of Truth & Explicit Bounds**: In composite responses (e.g., `ExperimentTimeline`), serialize each full `Signal`, `Order`, or `Legs` payload once and reference it by ID elsewhere. Enforce pagination or extremum-preserving downsampling (first, last, min PnL, max PnL) on every unbounded list/time-series and report original `total` / `total_points`.
- **AI-First MCP Contracts**: Do not add code-level execution interception or preset MCP workflow prompts; maximize LLM call accuracy through concise `ServerOptions.Instructions`, unambiguous tool descriptions with explicit units and JSON Schema `enum` constraints (`schemaWithEnums`), filter names aligned with summary metrics (`assignment_risk` vs. strict `pin_risk`), documented static formulas (`estimated_roc`), single-hop summaries (`include_summary`, `monthly_breakdown`), and actionable error hints.
- **Uniform Timestamps & Units**: Standardize persisted and returned timestamps to RFC3339 UTC, trading dates to US Eastern `YYYY-MM-DD`, and always distinguish per-share USD vs. total USD unambiguously.

## 4. Frontend & UI Design
### Visual System (Minimalist Editorial Pair)
- **Theme Tokens & Editorial Restraint**: Support Dark (default) and Light modes via `var(--e-*)` semantic tokens and `--r-*` radii in `web/src/index.css`—never hardcode colors/radii (`slate-*`, `gray-*`, `bg-white`, `text-white`, `bg-emerald-600`, `rounded-xl`). Use `1px` hairlines, small sharp corners, zero drop shadows, and zero decorative gradients.
- **Typography & Readable Scale**: Use editorial serif (`.font-serif-editorial`) for brand wordmark/major headings, system sans for UI copy, and tabular monospace (`.font-mono-num`) for numbers, strikes, DTE, Greeks, yields, and statuses. Never use sub-12px text (`text-[10px]`, `text-[11px]`, or chart `fontSize < 12`). Default to `text-sm` (14px) for body, nav, buttons, forms, and table cells; reserve `text-xs` (12px) for compact badges, column headers, hints, and secondary metadata; scale headings from `text-base`/`text-lg` to `text-2xl`/`text-3xl` with accessible `--e-muted` contrast and `1.5` line height.
- **Monochrome Actions & Semantic Color**: Primary CTAs use monochrome ink (`--e-btn-bg` / `--e-btn-text`); reserve color strictly for financial semantics (`profit`, `loss`, `caution`) and order/strategy states.
- **Tailwind CSS v4 Syntax & Self-Explanatory Controls**: Use `utility-(--token)` shorthand (e.g. `bg-(--e-canvas)`, `border-(--e-profit)/35`) instead of v3 `utility-[var(--token)]` brackets. Always display human-readable labels (never raw `snake_case` enums) with a concise English `<InfoTip />` backed by `web/src/lib/glossary.ts`.

### Frontend Architecture & UX
- **Colocated State & Lazy Queries**: Keep tab/modal state and `useQuery` hooks inside their owning sub-components with `enabled` guards for inactive tabs; key entity detail views by `key={id}` to auto-reset local state on route changes.
- **Single Source of Truth**: Centralize formatters, enum labels, strategy metadata, chart theming, `queryKeys`, and shared modals/charts in `web/src/lib/` or `web/src/components/{ui,charts}/`—never cross-import between feature folders.
- **Resilient Form Editing**: Never use mutable field values as React `key`s; keep string drafts for numeric inputs so users can clear/edit before blur/submit validation; never let background SSE/query refetches overwrite dirty form state.
- **Unified Overlay Stack & Destructive Guards**: Never use native `window.confirm` or `window.alert`; route all modals, drawers, dropdowns, and tooltips through `overlayStack` (LIFO `Escape` closes only the topmost layer), guard destructive/high-risk actions with `ConfirmModal`, and set `preventClose` while submitting.
- **Honest Errors, Safe Hit Targets & Clean Formatting**: Never mask `isError` as empty state; scope batch actions to visible rows; track row-level `isPending` IDs; format signed currency cleanly (`-$150`, never `$-150`); stop click propagation on checkbox/action `<td>` cells in clickable rows; never let embedded charts hijack page wheel scrolling.

## 5. Formatting, Testing & Build
After **every** backend change, run `gofmt -w .`. After **every** frontend change, run Biome lint + format (`cd web && pnpm run lint:fix`). After **every** code change, verify and rebuild the single binary:

```bash
gofmt -w .
cd web && pnpm run lint && pnpm run build && cd ..
go test ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/lazyoption ./cmd/lazyoption
```

- **Deterministic Unit Tests**: Write offline-reproducible tests (virtual clocks, `httptest.Server`, `t.TempDir()`, zero live network or wall-clock dependencies). Focus depth on financial, pricing, risk, execution, backtesting (`engine`, `executor`, `broker/sim`, `replay`), and `internal/app` invariants; keep `internal/server` and `internal/mcp` tests thin on routing, binding, and error mapping—prioritize failure/boundary paths over chasing 100% coverage.
- **Sync Tests & Store Contract Coverage**: Add or update unit tests in the same change (write a minimal failing regression test first for bugs). Every `store.Store` implementation MUST pass `runStoreContractSuite` (`internal/store/store_contract_test.go`), and every new `Store` method MUST be added to that suite.

## 6. TODO & Git Hygiene
- **TODO Maintenance**: After **every** feature or implementation change, check `TODO.md` and update checkboxes (`- [x]` / `- [ ]`) or follow-ups as needed.
- **Feature-Grouped Commits**: Commit atomically by logical feature or cohesive concern using Conventional Commits (`<type>(<scope>): <summary>`), never bundling unrelated edits into a single catch-all commit.
