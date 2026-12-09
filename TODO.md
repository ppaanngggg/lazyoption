# LazyOption TODO

## Market Data & OPRA Architecture

- **Decouple `MarketDataProvider` from `Broker`**: Separate market data fetching (quotes, expirations, option chains) from brokerage account/order operations (`GetBalances`, `GetPositions`), so users can mix and match market data providers independently of their broker.
- **Optional OPRA Real-Time Feed**: Support switching the market data source to a dedicated OPRA real-time feed (e.g., Polygon/Massive, MarketData.app, Databento, or IBKR/Futu/Longbridge) while keeping LazyOption's local deterministic Black-Scholes Greeks computation as the default.
- **Quote & Chain Caching / Rate Limiting**: Add a short-TTL in-memory cache (e.g., 30–60s) and per-provider rate limiting in front of market data calls so multi-strategy scans over shared symbols do not trigger redundant API requests.
