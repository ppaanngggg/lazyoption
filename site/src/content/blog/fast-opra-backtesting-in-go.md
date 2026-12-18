---
title: "Making Minute-by-Minute OPRA Options Backtesting Fast in Pure Go"
description: "How LazyOption achieves fast, low-allocation minute-by-minute OPRA options replay in pure Go using partitioned Zstd Parquet, a zero-reflection columnar reader, pointer-free cursors, lazy Black-Scholes Greeks, and ATM-outward delta scanning."
pubDate: 2026-12-15
category: "Engineering"
tags: ["go", "performance", "parquet", "black-scholes"]
readingTime: "9 min read"
---

Backtesting equities on daily bars is trivial: a year of SPY is 252 rows. Backtesting options minute-by-minute on OPRA NBBO data is a completely different workload. A single liquid underlying like SPY or SPX can list hundreds of strikes across dozens of expirations on any given trading day. Replaying a full year at 1-minute resolution means scanning millions of quote updates, reconstructing point-in-time option chains at every scheduled tick, and inverting Black-Scholes implied volatility and Greeks to filter candidate legs.

If you implement that naively—reading full-day files into row-oriented structs, allocating strings per quote, and computing Greeks across the entire chain on every tick—Go's garbage collector and CPU spend almost all their time on data plumbing and wasted math.

Here is how LazyOption's replay engine avoids those bottlenecks in pure, CGO-free Go.

## 1. Zstd-Compressed Date and Expiration Parquet Partitioning

The first optimization happens on disk before a single byte is decoded. Instead of storing all expirations for a trading day in one monolithic file, LazyOption partitions OPRA option quotes by underlying, month, trading date, and expiration:

```text
symbol=<SYM>/<YYYY-MM>/<YYYY-MM-DD>/exp=<YYYY-MM-DD>.parquet
```

Each partition is compressed with Zstd. When a strategy only trades 0DTE or 30–45 DTE contracts, `ReplayProvider` only opens the exact `exp=<YYYY-MM-DD>.parquet` files that fall within the strategy's DTE bounds. Unused expirations are never touched, decompressed, or allocated.

## 2. Zero-Reflection Columnar Parquet Decoding (`ReadOptionExpirationCompact`)

Generic Parquet row readers in Go typically use reflection (`parquet.Read`) to populate a struct per row, allocating a fresh `string` for `raw_symbol` and `option_type` on every quote. Over hundreds of thousands of rows per expiration, that creates massive heap churn and GC pointer-scanning overhead.

In `internal/marketdata/parquet/compact.go`, `Store.ReadOptionExpirationCompact` bypasses row-boxing and reflection entirely by reading `parquet-go`'s columnar page APIs directly into a flat, pointer-free `[]marketdata.CompactOptionQuote` slice paired with a deduplicated contract metadata table:

- **Column projection**: It resolves column indices from `file.Schema().Columns()` and reads only the columns needed for replay (`ts_recv_ns`, `raw_symbol`, `option_type`, `strike`, `bid`, `ask`, `bid_size`, `ask_size`, `last`, `last_size`), completely skipping unused columns such as `ts_event_ns`, `side`, and `flags`.
- **Skipped metadata overhead**: Files are opened with `pq.SkipPageIndex(true)` and `pq.SkipBloomFilters(true)` because the replay streams the partition sequentially.
- **Pooled file and quote buffers**: Files up to 16 MiB (`maxPooledParquetFileBytes`) are read into a `sync.Pool`-backed byte buffer (`parquetFileBufPool`) and wrapped in `bytes.NewReader`, avoiding repeated `pread` syscalls and large temporary allocations. The decoded `[]CompactOptionQuote` slices themselves are recycled across trading days via `compactQuoteSlicePool` (capped at 1M quotes per pooled slice).
- **Contract deduplication & early column exit**: As `raw_symbol` is decoded (taking dictionary fast paths when Parquet dictionary encoding is present), each distinct contract is mapped once to a dense `uint32` `ContractID`. The `option_type` and `strike` columns track remaining unresolved contracts (`remType`, `remStrike`) and stop reading as soon as every contract in the partition has its metadata populated—avoiding redundant decoding across the rest of the file.

Because `CompactOptionQuote` contains only primitive numeric fields (`int64`, `uint32`, `float64`) and zero Go pointers or strings, the Go garbage collector does not need to scan the quote slice at all.

## 3. Flat `ContractID`-Indexed Replay Cursors

Inside `internal/marketdata/provider.go`, `ReplayProvider` maintains an `expirationCursor` per `(symbol, expiration)` for the active trading day:

```go
type expirationCursor struct {
    underlying  string
    expiration  string
    contracts   []expirationContractMeta
    symToID     map[string]uint32
    sortedOrder []uint32
    quotes      []CompactOptionQuote
    cursor      int
    lastNs      int64
    latest      []compactLatestQuote
    activeCount int
    cached      []broker.OptionContract
    dirty       bool
}
```

Instead of storing live quotes in a `map[string]Quote` keyed by OCC symbol string, `expirationCursor` indexes `contracts` and `latest` directly by the dense `uint32` `ContractID`. Advancing the virtual clock to timestamp `t` is a linear forward scan over `cur.quotes[cur.cursor:]`, updating `cur.latest[q.ContractID]` in place with zero hashing and zero map lookups.

When the trading day rolls over in `ensureDate`, `ReplayProvider` releases every cursor's `quotes` slice back to `compactQuoteSlicePool` so memory stays bounded regardless of how many months the backtest spans.

## 4. Lazy On-Demand Black-Scholes Greeks (`lazyChain`)

LazyOption computes all implied volatility and Greeks locally via Black-Scholes rather than relying on vendor-supplied Greeks. Historically, a naive implementation would call `EnrichChainGreeks` across every contract in every matching expiration before screening legs—meaning hundreds of Newton-Raphson IV inversions per minute, even for deep ITM or far OTM strikes that a strategy would never consider.

In `internal/engine/lazy_chain.go`, `EvaluateStrategySpec` wraps each expiration's raw chain in a `lazyChain`:

- **Per-contract memoization**: `greeksAt(idx)` checks `lc.computed[idx]` before doing any math. Contracts that are filtered out by right (`call` vs `put`), liquidity (`passLegLiquidity`), or strike bounds incur **zero** Black-Scholes evaluations.
- **Precomputed chain invariants**: `disc = math.Exp(-r * tYears)` and `sqrtT = math.Sqrt(tYears)` are computed once per expiration per tick instead of inside every contract's pricing loop.
- **Warm-start IV propagation**: `lazyChain` carries `lastIV` (initialized to `0.30`) from each solved contract to the next. Because adjacent strikes along a volatility smile have similar implied volatilities, the hybrid Newton-Raphson + bisection solver (`impliedVolatilityFast` in `internal/engine/bs.go`) starts close to the root and converges in fewer iterations.
- **Fast ATM volatility regime**: When a strategy checks the volatility regime (`VolRegime()`), it does not need the full chain's IV surface—it locates the ATM strike(s) by pure `Strike` comparison and evaluates at most 2 contracts (ATM call and/or put).

When an ITM option near expiration trades at or below intrinsic value and IV inversion fails, `computeContractGreeksFast` falls back cleanly to intrinsic delta (`±1.0`) so ITM risk rules (such as `short_delta_gte`) never see a phantom `0` delta.

## 5. ATM-Outward Delta Scanning Replacing Binary Search

Finding all strikes within a target delta band `[minD, maxD]` is the hottest inner loop in `internal/engine/assembler.go`. A textbook binary search over `|delta|` has two practical flaws on real OPRA data:

1. **Noisy quotes break strict monotonicity**: Wide bid-ask spreads or stale wing quotes can cause non-monotonic `|delta|` jumps, making binary search miss valid strikes or oscillate.
2. **Cold starts on far wings**: Binary search probes midpoints far from ATM, where quotes are often illiquid or zero-bid, wasting IV inversions before converging on the active region.

`lazyChain.selectDeltaIndices` replaces binary search with an **ATM-outward scan**:

1. **Filter first**: It filters by option right and the caller's liquidity predicate (`passLegLiquidity`) *before* any Black-Scholes call.
2. **Locate ATM in O(log N) with zero BS calls**: It uses `sort.Search` on pure `Strike >= spot` to find the strike closest to spot.
3. **Scan outward with a streak guard**: Starting from `atmPos`, it walks outward toward OTM (decreasing `|delta|`) and toward ITM (increasing `|delta|`), computing `greeksAt(idx)` lazily as it goes. Because adjacent strikes are evaluated in order, `lastIV` warm-starting is maximally effective.
4. **Early termination**: Once `stopStreak = 4` consecutive strikes lie strictly beyond the target boundary (`eff < loBound - 0.02` on the OTM side, or `eff > hiBound + 0.02` on the ITM side), the scan stops immediately.

For a typical credit spread or iron condor targeting 10–30 delta, the engine evaluates only the narrow band of strikes between ATM and a few strikes past the target wing—leaving the rest of the chain completely untouched.

## Summary of Structural Wins

None of these optimizations rely on unsafe tricks, CGO, or lossy approximations:

- **Disk I/O**: Date + expiration Zstd Parquet partitions skip irrelevant expirations entirely.
- **Allocations & GC**: Columnar decoding, `sync.Pool` buffer reuse, and pointer-free `CompactOptionQuote` slices eliminate per-row heap churn.
- **CPU**: `lazyChain` memoization, warm-started `impliedVolatilityFast`, and ATM-outward delta scanning with a 4-strike stop guard restrict Black-Scholes math to the small subset of liquid contracts that actually matter for each tick.

Together, they keep minute-by-minute OPRA backtesting responsive inside a single Go binary—fast enough for both interactive browser exploration and iterative AI-agent research over MCP.
