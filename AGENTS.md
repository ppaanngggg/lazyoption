# LazyOption — Agent Principles

## 1. Communication & Honesty
- **Absolute Honesty**: Never guess, fabricate, or sugarcoat. State facts directly from actual code and verification output; explicitly call out unimplemented features, limitations, or unverified assumptions.
- **Straight to the Point**: Lead with the direct conclusion, keep answers concise, and cut filler.

## 2. Architecture Invariants
- **Single Binary, Single Entrypoint & Backend-Owned Execution**: LazyOption compiles to a single CGO-free Go binary with an embedded React SPA and **always has only one startup entrypoint** (`cmd/lazyoption`, serving Web UI, `/api/*`, and `/mcp` together in one process)—do not add extra subcommands, separate daemons, or split startup modes. All scanning, risk checks, scheduling, and order execution run in Go; the frontend is a pure REST API client.
- **Market Data & Greeks Independence**: Market data adapters only supply raw quotes, expirations, and option chains (`bid`/`ask`/`last`/`volume`/`open_interest`). Never depend on broker/ORATS-supplied Greeks—all IV and Greeks are computed locally via Black-Scholes.
- **Clean Boundaries**: Isolate external providers and persistence behind interfaces (`MarketDataProvider` vs. `TradingBroker`, `Store`), centralize runtime configuration in a single thread-safe manager, and keep the HTTP layer (`internal/server`) and MCP layer (`internal/mcp`) thin adapters over the shared application service (`internal/app`).
- **Web UI ↔ MCP Feature Parity**: Everything achievable via the Web UI / REST API MUST also be achievable via MCP. Whenever a new feature, endpoint, or capability is added to the Web UI or REST API, implement the core business logic in `internal/app` and expose the corresponding MCP tool/resource in `internal/mcp` in the same change.
- **Real-Time State Sync (Human–AI Co-Pilot)**: Every state mutation in `internal/app` (whether triggered via Web UI, MCP, scheduler, supervisor, or async replay) MUST publish a domain event on the in-process `EventBus` streamed over SSE (`GET /api/events`) so open Web UI views automatically refresh without manual reload.
- **MCP Documentation & Call Accuracy**: Do not add code-level execution interception in `internal/mcp` (access control is managed via MCP permissions) or preset MCP workflow prompts; instead, maximize LLM calling accuracy for financial safety through concise global `ServerOptions.Instructions`, unambiguous tool descriptions with explicit units (e.g. per-share USD vs. total USD) and JSON Schema `enum` constraints, contextual outputs, and actionable error hints.
- **Execution Safety**: Automated order execution (including via MCP) is restricted to sandbox/paper mode by default.
- **Clean v1 Schema (No Migrations)**: The SQLite database is currently a full v1 schema—define all tables and columns directly in `CREATE TABLE IF NOT EXISTS` statements. Do **not** design or add `ALTER TABLE` schema migrations or legacy data-migration logic unless the user explicitly requests migrations.
- **API Documentation First**: Before implementing or modifying any external API integration, always consult the official API documentation (endpoints, auth headers, request/response schemas, pagination, sign conventions, and error codes)—never guess or fabricate API fields.

## 3. Query, API & MCP Design Principles
- **List ≠ Detail (No N+1 / No Bulk Time-Series on Lists)**: List endpoints MUST return scalar summaries and counts only (e.g., `equity_curve_points` via a single `GROUP BY` query)—never load child time-series or run per-row subqueries inside a loop. Load heavy payloads (equity curves, strategy snapshots, trade summaries) only on single-resource detail calls or explicit `include_*` flags.
- **SQL Pushdown & Point Lookups**: Push filtering (`WHERE`), sorting (`ORDER BY`), pagination (`LIMIT`/`OFFSET`), and `COUNT(*)` down to SQLite rather than fetching full tables into Go memory to slice. Single-entity lookups (e.g., `GetTradeGroup`, `GetTradeOrder`) MUST query by primary/foreign key directly—never scan a capped `List(Limit: N)` where exceeding `N` silently drops records.
- **Single Source of Truth in Payloads (No Duplicate Nesting)**: Within composite/hierarchical responses (e.g., `ExperimentTimeline`), serialize each full `Signal`, `Order`, or `Legs` payload once and reference it by ID elsewhere—never duplicate large nested structs multiple times in the same response.
- **Explicit Bounds & Extremum-Preserving Downsampling**: Every unbounded list or time-series (orders, signals, ledger, minute-level tracks) MUST enforce pagination or downsampling and report original `total` / `total_points`. Time-series downsampling MUST preserve financial extremes (first, last, min PnL, max PnL).
- **AI-First Contracts (Strict Enums, Unambiguous Semantics, Single-Hop Summaries)**: Constrain every string enum input in MCP via JSON Schema `enum` (`schemaWithEnums`); keep filter names strictly aligned with summary metric definitions (e.g., `assignment_risk` vs. strict `pin_risk`); document non-obvious/static formulas (e.g., `estimated_roc`) explicitly; provide compact aggregated summaries (`include_summary`, `monthly_breakdown`) so LLMs can evaluate entities in one tool call.
- **Uniform Timestamps & Units Across All Layers**: Standardize persisted and returned timestamps to RFC3339 UTC across all tables/endpoints, US Eastern `YYYY-MM-DD` for trading dates, and always distinguish per-share USD vs. total USD unambiguously.

## 4. UI Design Principles (Minimalist Editorial Pair)
- **Theme & Single Source of Truth**: Support Dark (default) and Light modes using `var(--e-*)` semantic tokens and `--r-*` radii defined in `web/src/index.css`—do not duplicate token tables or hardcode colors (`slate-*`, `gray-*`, `bg-white`, `text-white`, `bg-emerald-600`, `rounded-xl`).
- **Editorial Restraint**: Use `1px` hairlines, small sharp corners, zero drop shadows, and zero decorative gradients.
- **Typography & Readable Scale**: Editorial serif (`.font-serif-editorial`) for brand wordmark and major headings; system sans for UI copy; tabular monospace (`.font-mono-num`) for all prices, strikes, DTE, Greeks, yields, and order statuses. Never use sub-12px text (`text-[10px]`, `text-[11px]`, or chart `fontSize < 12`). Use `text-sm` (14px) as the default for body copy, navigation, buttons, form labels/inputs, and table cells; reserve `text-xs` (12px) strictly for compact badges, table column headers, helper hints, and secondary metadata; use `text-base`/`text-lg` for card/section headings and secondary KPIs, `text-xl`/`text-2xl` for modal/panel headings and primary KPIs, and `text-2xl`/`text-3xl` for page titles. Maintain accessible contrast on muted text (`--e-muted`) and comfortable line height (`1.5` base).
- **Monochrome Actions & Semantic Color**: Primary CTAs use monochrome ink (`--e-btn-bg` / `--e-btn-text`). Reserve color strictly for financial semantics (`profit`, `loss`, `caution`) and order/strategy states.
- **Tailwind CSS v4 Syntax**: Use `utility-(--token)` shorthand (e.g. `bg-(--e-canvas)`, `text-(--e-ink)`, `border-(--e-hairline)`, `rounded-(--r-sm)`, `border-(--e-profit)/35`) instead of v3 `utility-[var(--token)]` arbitrary brackets, and avoid deprecated v3 utility names.
- **Self-Explanatory Terminology & Controls**: Every financial abbreviation, technical metric, and non-obvious configuration option MUST use human-readable labels (never raw snake_case enums) and attach a concise English `<InfoTip />` backed by `web/src/lib/glossary.ts`.

### Frontend Architecture & UX
- **Colocated State & Lazy Queries**: Keep tab/modal state and `useQuery` hooks inside their owning sub-components with `enabled` guards for inactive tabs; key entity detail views by `key={id}` to auto-reset local state on route changes.
- **Single Source of Truth (No Cross-Module Duplication)**: Centralize formatters, status/enum labels, strategy metadata, chart theming, `queryKeys`, and shared modals/charts in `web/src/lib/` or `web/src/components/{ui,charts}/`—promote shared pieces upward instead of cross-importing between feature folders.
- **Resilient Form Editing**: Never use mutable field values as React `key`s; keep string drafts for numeric inputs so users can clear/edit before blur/submit validation; never let background SSE/query refetches overwrite dirty form state.
- **Unified Overlay Stack & Destructive Guards**: Never use native `window.confirm` or `window.alert`; route all modals, drawers, dropdowns, and tooltips through `overlayStack` (LIFO `Escape` closes only the topmost layer), guard destructive/high-risk actions with `ConfirmModal`, and set `preventClose` while submitting.
- **Honest Errors & Row-Scoped Feedback**: Never mask `isError` as an empty state; scope batch actions strictly to currently visible rows; track row-level `isPending` IDs so one row's mutation never freezes the entire table.
- **Unambiguous Formatting & Safe Hit Targets**: Format signed currency/axis ticks cleanly (`-$150`, never `$-150`), stop click propagation on entire checkbox/action `<td>` cells in clickable rows, and never let embedded charts hijack page wheel scrolling.

## 5. Verification, Testing & Build Rule
After **every** frontend change, run Biome lint + format (`cd web && npm run lint:fix`) before building. After **every** backend or frontend code change, verify and rebuild the single binary:

```bash
cd web && npm run lint && npm run build && cd ..
go test ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/lazyoption ./cmd/lazyoption
```

- **Unit Testing Principles**: Write deterministic, offline-reproducible tests (virtual clocks, `httptest.Server`, `t.TempDir()`, zero live network or wall-clock dependencies). Concentrate test depth on financial, pricing, risk, execution, and backtesting invariants (`engine`, `executor`, `broker/sim`, `replay`) plus shared `internal/app` domain logic; lock interfaces with contract suites and keep `internal/server` and `internal/mcp` tests thin on routing, binding, and error mapping—focus on failure/boundary paths rather than chasing meaningless 100% coverage.
- **Sync Tests with Feature Changes**: Whenever adding or modifying a feature—or fixing a bug—add or update the corresponding unit tests in the same change (write a minimal failing regression test first when fixing bugs).
- **Store Contract Test Coverage**: Every `store.Store` implementation must pass the full `Store` interface contract suite (`runStoreContractSuite` in `internal/store/store_contract_test.go`), ensuring 100% of `Store` methods have direct unit test coverage; any new `Store` method must be added to `runStoreContractSuite`.

## 6. TODO & Git Hygiene
- **TODO Maintenance**: After **every** feature or implementation change, check `TODO.md` and update its checkboxes (`- [x]` / `- [ ]`) or items whenever an existing task is completed, partially completed, or a new follow-up is deferred.
- **Feature-Grouped Commits**: Commit changes atomically by logical feature or cohesive concern using Conventional Commits (`<type>(<scope>): <summary>`), rather than bundling unrelated edits into a single catch-all commit.
