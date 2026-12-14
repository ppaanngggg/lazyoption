# LazyOption TODO

## Market Data & OPRA Architecture

- [x] **Decouple `MarketDataProvider` from `TradingBroker` Interfaces**: Separate market data methods (`GetQuotes`, `GetExpirations`, `GetOptionChain`) from brokerage account/order operations (`GetBalances`, `GetPositions`, `PlaceOrder`, etc.) in `internal/broker/broker.go` and `internal/scanner/scanner.go`.
- [ ] **Independent Market Data & Broker Selection**: Allow configuring and mixing a market data provider independently of the trading broker in Settings and Scanner, instead of resolving both from the same `selectBroker` credentials.
- [ ] **Optional OPRA Real-Time Feed**: Support switching the market data source to a dedicated OPRA real-time feed (e.g., Polygon/Massive, MarketData.app, Databento, or IBKR/Futu/Longbridge) while keeping LazyOption's local deterministic Black-Scholes Greeks computation as the default.
- [x] **Quote & Chain Caching / Rate Limiting**: Short-TTL in-memory cache (`Expirations`, `OptionChain`, `UnderlyingSnapshots`, `OptionContracts`, daily `ORB`), `singleflight` concurrency deduplication, shared Alpaca client pool, and token-bucket + `GET`-only 429/5xx retry in `internal/broker/alpaca`.
- [x] **Persist Option `BidSize`, `AskSize`, `TsEventNs` & Definition Metadata from Databento**: Parse `bid_sz`/`ask_sz`/`ts_event`/`side`/`flags` in `cbbo-1m` and `instrument_id`/`contract_multiplier`/`min_price_increment` in `definition`, store them on `marketdata.OptionQuote` and `marketdata.OptionDefinition` Parquet partitions, and surface `BidSize`/`AskSize` on `broker.OptionContract`.
- [ ] **Sim Top-of-Book Liquidity & Partial-Fill Constraints**: Optionally enforce `BidSize`/`AskSize` top-of-book depth and partial-fill constraints in `internal/broker/sim`.

## 0DTE & Intraday Execution

- [x] **Intraday Forced-Close Before Session Close (`exit_minutes_before_close`)**: Support NYSE-calendar-aware forced-close offsets before session close (e.g., `15` min → `15:45 ET` regular / `12:45 ET` early close) in `OrderSupervisor` (`auto_time` / `time_exit`) and `replay.Runner`, plus strategy drawer UI controls.
- [x] **1-Minute ORB Directional Filter (`orb_filter`, `orb_window_min`)**: Gate strategy entries by Opening Range Breakout (`breakout_up`, `breakout_down`, `inside_range`) using 1-minute underlying bars (`IntradayBarProvider`), implemented in the Databento offline provider for backtesting.
- [x] **Historical Market Data Abstraction (`internal/marketdata`)**: Decoupled canonical models, `CacheStore` (with `parquet` Zstd implementation + `RunCacheStoreContractSuite`), `HistoricalSource` (with `sources/databento` implementation), and generic `ReplayProvider` from `internal/app`.
- [x] **Market Data Manager & Dedicated Tab**: Monthly-archived & date-partitioned `<YYYY-MM>/<YYYY-MM-DD>/exp=<YYYY-MM-DD>.parquet` Zstd partitions, Databento DTE-filtered concurrent downloader with per-partition singleflight and delete guard, `market_data_jobs` table, SSE live progress, REST + MCP parity, and dedicated `Market Data` tab.
- [x] **Live Alpaca Snapshot (`gap`/`vwap`), Cached `orb`, & `OptionContractLookup`**: Implemented `UnderlyingSnapshotProvider` (`dailyBar.o`/`dailyBar.vw`/`prevDailyBar.c`), daily-cached `ORBProvider`, `OptionContractLookup` (`/v1beta1/options/snapshots?symbols=...`), and ET trading-date expirations in `internal/broker/alpaca`; removed 1m `ema` filter, Tradier adapter, and `quote_delay_min`.
- [x] **Option Tick-Size Alignment (`$0.01` / `$0.05` / `$0.10`)**: Implemented `engine.OptionTickSize`, `engine.AlignOptionPrice`, and `engine.EffectiveChaseStep` backed by Alpaca `ppind` (`PennyProgramProvider`) and Databento `MinPriceIncrement`, wired into `internal/executor`.
- [x] **Live-vs-Backtest Audit Persistence & Production Execution**: Persisted `trade_groups.peak_profit_frac`/`strategy_spec_json`/`exit_snapshot_json`, `scan_runs.diagnostics_json`, `trade_orders.filled_at`/`chase_count`, and `account_equity_snapshots` (REST + MCP parity), and unlocked `production` order execution.

## Persistence & Database

- [ ] **SQLite Schema Migrations**: Once the v1 schema stabilizes or existing databases need lossless upgrades, add a `schema_migrations(version, name, applied_at)` tracking table, freeze the current schema as `001_initial_schema` (with baseline detection for existing DBs), run numbered embedded SQL migrations in order on startup, and update `AGENTS.md` to replace the clean-v1-schema rule.
