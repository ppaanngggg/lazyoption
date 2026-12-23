package marketdata

import (
	"context"
	"testing"
	"time"

	"lazyoption/internal/domain"
)

type memCacheStore struct {
	bars        map[string][]UnderlyingBar
	quotes      map[string][]OptionQuote
	defs        map[string][]OptionDefinition
	indexCloses map[string][]IndexDailyClose
}

func (m *memCacheStore) Name() string { return "mem" }
func (m *memCacheStore) HasUnderlying(symbol, date string) bool {
	_, ok := m.bars[symbol+"|"+date]
	return ok
}
func (m *memCacheStore) HasOptionDefinitions(string, string) bool        { return false }
func (m *memCacheStore) HasOptionExpiration(string, string, string) bool { return false }
func (m *memCacheStore) WriteUnderlyingBars(symbol, date string, bars []UnderlyingBar) (int64, error) {
	m.bars[symbol+"|"+date] = append([]UnderlyingBar(nil), bars...)
	return int64(len(bars)), nil
}
func (m *memCacheStore) ReadUnderlyingBars(symbol, date string) ([]UnderlyingBar, error) {
	return append([]UnderlyingBar(nil), m.bars[symbol+"|"+date]...), nil
}
func (m *memCacheStore) WriteOptionDefinitions(string, string, []OptionDefinition) (int64, error) {
	return 0, nil
}
func (m *memCacheStore) ReadOptionDefinitions(symbol, date string) ([]OptionDefinition, error) {
	if m.defs == nil {
		return nil, nil
	}
	return append([]OptionDefinition(nil), m.defs[symbol+"|"+date]...), nil
}
func (m *memCacheStore) WriteOptionExpirationQuotes(string, string, string, []OptionQuote) (int64, error) {
	return 0, nil
}
func (m *memCacheStore) ReadOptionExpirationQuotes(symbol, date, exp string) ([]OptionQuote, error) {
	if m.quotes == nil {
		return nil, nil
	}
	return append([]OptionQuote(nil), m.quotes[symbol+"|"+date+"|"+exp]...), nil
}
func (m *memCacheStore) ListOptionExpirations(sym, tradeDate string) ([]string, error) {
	seen := make(map[string]struct{})
	var out []string
	for _, d := range m.defs[sym+"|"+tradeDate] {
		if d.Expiration == "" {
			continue
		}
		if _, ok := seen[d.Expiration]; !ok {
			seen[d.Expiration] = struct{}{}
			out = append(out, d.Expiration)
		}
	}
	return out, nil
}
func (m *memCacheStore) WriteIndexDailyCloses(series string, rows []IndexDailyClose) (int64, error) {
	if m.indexCloses == nil {
		m.indexCloses = make(map[string][]IndexDailyClose)
	}
	cp := make([]IndexDailyClose, len(rows))
	copy(cp, rows)
	m.indexCloses[NormalizeSymbol(series)] = cp
	return int64(len(cp)), nil
}
func (m *memCacheStore) ReadIndexDailyCloses(series string) ([]IndexDailyClose, error) {
	if m.indexCloses == nil {
		return nil, nil
	}
	rows, ok := m.indexCloses[NormalizeSymbol(series)]
	if !ok {
		return nil, nil
	}
	cp := make([]IndexDailyClose, len(rows))
	copy(cp, rows)
	return cp, nil
}
func (m *memCacheStore) ListTimestamps(time.Time, time.Time) ([]time.Time, error) {
	return nil, nil
}
func (m *memCacheStore) Stats() (Stats, error)         { return Stats{}, nil }
func (m *memCacheStore) Inventory() (Inventory, error) { return Inventory{}, nil }
func (m *memCacheStore) DeletePartitions(string, string, string) (DeleteResult, error) {
	return DeleteResult{}, nil
}
func (m *memCacheStore) ListSymbols() ([]string, error)    { return nil, nil }
func (m *memCacheStore) Clear() error                      { return nil }
func (m *memCacheStore) CleanStaleTempFiles() (int, error) { return 0, nil }

func TestReplayProvider_GetQuotes_NoLookahead(t *testing.T) {
	loc := NYLocation()
	dateStr := "2026-05-01"
	t0959 := time.Date(2026, 5, 1, 9, 59, 0, 0, loc)
	t1000 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	t1001 := time.Date(2026, 5, 1, 10, 1, 0, 0, loc)

	cache := &memCacheStore{
		bars: map[string][]UnderlyingBar{
			"SPY|" + dateStr: {
				{TsNs: t0959.UnixNano(), Open: 580.0, High: 580.6, Low: 579.9, Close: 580.4, Volume: 100},
				{TsNs: t1000.UnixNano(), Open: 580.5, High: 585.5, Low: 580.2, Close: 585.0, Volume: 200},
			},
			// Missing Open on in-progress bar must fall back to prior completed bar Close.
			"QQQ|" + dateStr: {
				{TsNs: t0959.UnixNano(), Open: 490.0, High: 490.5, Low: 489.8, Close: 490.2, Volume: 100},
				{TsNs: t1000.UnixNano(), Open: 0, High: 495.0, Low: 490.0, Close: 494.8, Volume: 200},
			},
		},
	}

	clock := domain.NewClock(t1000)
	prov := NewReplayProvider(cache, clock)
	ctx := context.Background()

	// At 10:00:00, the 10:00 bar is in progress (Close occurs at 10:01:00).
	q, err := prov.GetQuotes(ctx, []string{"SPY", "QQQ"})
	if err != nil {
		t.Fatalf("GetQuotes at 10:00: %v", err)
	}
	if q["SPY"] != 580.5 {
		t.Fatalf("SPY quote at 10:00 = %v, want 580.5 (bar Open, no lookahead to 10:01 Close 585.0)", q["SPY"])
	}
	if q["QQQ"] != 490.2 {
		t.Fatalf("QQQ quote at 10:00 = %v, want 490.2 (prior completed bar Close)", q["QQQ"])
	}

	// At 10:00:30, the 10:00 bar is still in progress.
	clock.Set(t1000.Add(30 * time.Second))
	q, err = prov.GetQuotes(ctx, []string{"SPY", "QQQ"})
	if err != nil {
		t.Fatalf("GetQuotes at 10:00:30: %v", err)
	}
	if q["SPY"] != 580.5 {
		t.Fatalf("SPY quote at 10:00:30 = %v, want 580.5", q["SPY"])
	}
	if q["QQQ"] != 490.2 {
		t.Fatalf("QQQ quote at 10:00:30 = %v, want 490.2", q["QQQ"])
	}

	// At 10:01:00, the 10:00 bar has completed; its Close is now causal.
	clock.Set(t1001)
	q, err = prov.GetQuotes(ctx, []string{"SPY", "QQQ"})
	if err != nil {
		t.Fatalf("GetQuotes at 10:01: %v", err)
	}
	if q["SPY"] != 585.0 {
		t.Fatalf("SPY quote at 10:01 = %v, want 585.0", q["SPY"])
	}
	if q["QQQ"] != 494.8 {
		t.Fatalf("QQQ quote at 10:01 = %v, want 494.8", q["QQQ"])
	}
}

func TestReplayProvider_GetIntradayBars_OnlyCompletedBars(t *testing.T) {
	loc := NYLocation()
	dateStr := "2026-05-01"
	t0930 := time.Date(2026, 5, 1, 9, 30, 0, 0, loc)
	t0959 := time.Date(2026, 5, 1, 9, 59, 0, 0, loc)
	t1000 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	t1005 := time.Date(2026, 5, 1, 10, 5, 0, 0, loc)

	cache := &memCacheStore{
		bars: map[string][]UnderlyingBar{
			"SPY|" + dateStr: {
				{TsNs: t0930.UnixNano(), Open: 500, High: 502, Low: 499, Close: 501, Volume: 100},
				{TsNs: t0959.UnixNano(), Open: 501, High: 503, Low: 500, Close: 502, Volume: 100},
				{TsNs: t1000.UnixNano(), Open: 502, High: 515, Low: 490, Close: 515, Volume: 200},
			},
		},
	}

	ctx := context.Background()
	clock := domain.NewClock(t0930.Add(30 * time.Second))
	prov := NewReplayProvider(cache, clock)

	// At 09:30:30, the 09:30 bar is still in progress and must not be returned.
	bars, err := prov.GetIntradayBars(ctx, "SPY", t0930, t1000)
	if err != nil {
		t.Fatalf("GetIntradayBars at 09:30:30: %v", err)
	}
	if len(bars) != 0 {
		t.Fatalf("expected 0 completed bars at 09:30:30, got %d", len(bars))
	}

	// At 10:00:30, even when requesting up to 10:05, the in-progress 10:00 bar must be excluded.
	clock.Set(t1000.Add(30 * time.Second))
	bars, err = prov.GetIntradayBars(ctx, "SPY", t0930, t1005)
	if err != nil {
		t.Fatalf("GetIntradayBars at 10:00:30: %v", err)
	}
	if len(bars) != 2 {
		t.Fatalf("expected 2 completed bars (09:30, 09:59) at 10:00:30, got %d", len(bars))
	}
	for _, b := range bars {
		if !b.Timestamp.Before(t1000) {
			t.Fatalf("leaked incomplete bar %v at 10:00:30", b.Timestamp)
		}
	}

	// At 10:01:00, the 10:00 bar has completed and is now included.
	clock.Set(t1000.Add(time.Minute))
	bars, err = prov.GetIntradayBars(ctx, "SPY", t0930, t1005)
	if err != nil {
		t.Fatalf("GetIntradayBars at 10:01:00: %v", err)
	}
	if len(bars) != 3 {
		t.Fatalf("expected 3 completed bars at 10:01:00, got %d", len(bars))
	}
}

func TestReplayProvider_GetOptionContracts_FastLookup(t *testing.T) {
	loc := NYLocation()
	dateStr := "2026-05-01"
	t1000 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	t1001 := time.Date(2026, 5, 1, 10, 1, 0, 0, loc)

	put500 := "SPY   260501P00500000"
	put495 := "SPY   260501P00495000"
	call520 := "SPY   260501C00520000"

	cache := &memCacheStore{
		quotes: map[string][]OptionQuote{
			"SPY|" + dateStr + "|" + dateStr: {
				{TsRecvNs: t1000.UnixNano(), RawSymbol: put500, OptionType: "put", Strike: 500, Bid: 1.00, Ask: 1.10, BidSize: 12, AskSize: 15},
				{TsRecvNs: t1000.UnixNano(), RawSymbol: put495, OptionType: "put", Strike: 495, Bid: 0.40, Ask: 0.46, BidSize: 20, AskSize: 25},
				{TsRecvNs: t1000.UnixNano(), RawSymbol: call520, OptionType: "call", Strike: 520, Bid: 0.80, Ask: 0.88, BidSize: 10, AskSize: 14},
				{TsRecvNs: t1001.UnixNano(), RawSymbol: put500, OptionType: "put", Strike: 500, Bid: 1.20, Ask: 1.30, BidSize: 30, AskSize: 35},
			},
		},
	}

	ctx := context.Background()
	clock := domain.NewClock(t1000)
	prov := NewReplayProvider(cache, clock)

	got, err := prov.GetOptionContracts(ctx, "SPY", dateStr, []string{put500, put495})
	if err != nil {
		t.Fatalf("GetOptionContracts t1000: %v", err)
	}
	if len(got) != 2 || got[0].Symbol != put500 || got[0].Bid != 1.00 || got[1].Symbol != put495 || got[1].Ask != 0.46 {
		t.Fatalf("unexpected t1000 contracts: %+v", got)
	}
	// Verify full-chain cached slice was NOT materialized by direct lookup.
	cur := prov.optionQuotesByExp["SPY"][dateStr]
	if cur == nil || !cur.dirty || len(cur.cached) != 0 {
		t.Fatalf("expected GetOptionContracts to skip full-chain sort/cache materialization, got dirty=%v cached=%d", cur.dirty, len(cur.cached))
	}

	// Advance clock to t1001: direct lookup returns updated quote and matches GetOptionChain.
	clock.Set(t1001)
	got2, err := prov.GetOptionContracts(ctx, "SPY", dateStr, []string{put500})
	if err != nil || len(got2) != 1 || got2[0].Bid != 1.20 || got2[0].Ask != 1.30 {
		t.Fatalf("unexpected t1001 contracts: %+v (err=%v)", got2, err)
	}
	chain, err := prov.GetOptionChain(ctx, "SPY", dateStr)
	if err != nil || len(chain) != 3 {
		t.Fatalf("GetOptionChain t1001: len=%d err=%v", len(chain), err)
	}
}

func TestReplayProvider_OptionQuoteTTL(t *testing.T) {
	loc := NYLocation()
	dateStr := "2026-05-01"
	t1000 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	t1002 := time.Date(2026, 5, 1, 10, 2, 0, 0, loc)
	t1003 := time.Date(2026, 5, 1, 10, 3, 0, 0, loc)
	t1005 := time.Date(2026, 5, 1, 10, 5, 0, 0, loc)

	stalePut := "SPY   260501P00490000"
	freshPut := "SPY   260501P00500000"

	cache := &memCacheStore{
		quotes: map[string][]OptionQuote{
			"SPY|" + dateStr + "|" + dateStr: {
				{TsRecvNs: t1000.UnixNano(), RawSymbol: stalePut, OptionType: "put", Strike: 490, Bid: 0.20, Ask: 0.25},
				{TsRecvNs: t1000.UnixNano(), RawSymbol: freshPut, OptionType: "put", Strike: 500, Bid: 1.00, Ask: 1.10},
				{TsRecvNs: t1002.UnixNano(), RawSymbol: freshPut, OptionType: "put", Strike: 500, Bid: 1.05, Ask: 1.15},
				{TsRecvNs: t1005.UnixNano(), RawSymbol: stalePut, OptionType: "put", Strike: 490, Bid: 0.05, Ask: 0.08},
			},
		},
	}

	ctx := context.Background()
	clock := domain.NewClock(t1002)
	prov := NewReplayProvider(cache, clock)

	// Default TTL (0) retains intra-session option NBBO quotes across the same trading day
	// so quiet wings without a fresh quote every 2 minutes do not vanish mid-session.
	clock.Set(t1003)
	chain, err := prov.GetOptionChain(ctx, "SPY", dateStr)
	if err != nil || len(chain) != 2 {
		t.Fatalf("with default intra-session retention expected 2 contracts at 10:03, got len=%d err=%v", len(chain), err)
	}
	// Advancing to the next trading day clears prior-day quotes cleanly.
	nextDay1000 := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	clock.Set(nextDay1000)
	chainNext, err := prov.GetOptionChain(ctx, "SPY", dateStr)
	if err != nil || len(chainNext) != 0 {
		t.Fatalf("expected prior-day quotes cleared across trading days, got len=%d err=%v", len(chainNext), err)
	}

	// Explicit SetOptionQuoteTTL(2m) enforces TTL eviction.
	prov.SetOptionQuoteTTL(2 * time.Minute)
	clock.Set(t1002)
	chain, err = prov.GetOptionChain(ctx, "SPY", dateStr)
	if err != nil || len(chain) != 2 {
		t.Fatalf("at 10:02 expected 2 contracts, got len=%d err=%v", len(chain), err)
	}

	// At 10:03 (age 3m > 2m), stalePut is evicted while freshPut (age 1m) remains.
	clock.Set(t1003)
	chain, err = prov.GetOptionChain(ctx, "SPY", dateStr)
	if err != nil || len(chain) != 1 || chain[0].Symbol != freshPut {
		t.Fatalf("at 10:03 expected only freshPut, got %+v err=%v", chain, err)
	}
	direct, err := prov.GetOptionContracts(ctx, "SPY", dateStr, []string{stalePut, freshPut})
	if err != nil || len(direct) != 1 || direct[0].Symbol != freshPut {
		t.Fatalf("at 10:03 GetOptionContracts expected only freshPut, got %+v err=%v", direct, err)
	}

	// At 10:05, stalePut receives a fresh quote (0.05/0.08) and reappears; freshPut (last seen 10:02, age 3m) is now evicted.
	clock.Set(t1005)
	chain, err = prov.GetOptionChain(ctx, "SPY", dateStr)
	if err != nil || len(chain) != 1 || chain[0].Symbol != stalePut || chain[0].Bid != 0.05 {
		t.Fatalf("at 10:05 expected refreshed stalePut only, got %+v err=%v", chain, err)
	}

	// Disabling TTL (<= 0) keeps older quotes when clock resets.
	prov.SetOptionQuoteTTL(0)
	clock.Set(t1000)
	_, _ = prov.GetOptionChain(ctx, "SPY", dateStr)
	clock.Set(t1003)
	chain, err = prov.GetOptionChain(ctx, "SPY", dateStr)
	if err != nil || len(chain) != 2 {
		t.Fatalf("with TTL=0 expected 2 contracts at 10:03, got len=%d err=%v", len(chain), err)
	}
}

func TestReplayProvider_GetIntradayBars_PriorDayDoesNotEvictCurrentDay(t *testing.T) {
	loc := NYLocation()
	prevDate := "2026-05-01"
	currDate := "2026-05-04"
	prev1559 := time.Date(2026, 5, 1, 15, 59, 0, 0, loc)
	curr0930 := time.Date(2026, 5, 4, 9, 30, 0, 0, loc)
	curr1000 := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)

	cache := &memCacheStore{
		bars: map[string][]UnderlyingBar{
			"SPY|" + prevDate: {
				{TsNs: prev1559.UnixNano(), Open: 499.5, High: 500.2, Low: 499.4, Close: 500.0, Volume: 1000},
			},
			"SPY|" + currDate: {
				{TsNs: curr0930.UnixNano(), Open: 501.0, High: 501.5, Low: 500.8, Close: 501.2, Volume: 1200},
			},
		},
	}

	ctx := context.Background()
	clock := domain.NewClock(curr1000)
	prov := NewReplayProvider(cache, clock)

	// Load current day bars first.
	todayBars, err := prov.GetIntradayBars(ctx, "SPY", curr0930, curr1000)
	if err != nil || len(todayBars) != 1 {
		t.Fatalf("today GetIntradayBars: len=%d err=%v", len(todayBars), err)
	}
	if prov.loadedDate != currDate {
		t.Fatalf("loadedDate = %q, want %q", prov.loadedDate, currDate)
	}

	// Query prior trading day bars: must return prior close WITHOUT evicting current day state.
	prevOpen := time.Date(2026, 5, 1, 9, 30, 0, 0, loc)
	prevEnd := time.Date(2026, 5, 1, 16, 5, 0, 0, loc)
	prevBars, err := prov.GetIntradayBars(ctx, "SPY", prevOpen, prevEnd)
	if err != nil || len(prevBars) != 1 || prevBars[0].Close != 500.0 {
		t.Fatalf("prior day GetIntradayBars: bars=%+v err=%v", prevBars, err)
	}
	if prov.loadedDate != currDate {
		t.Fatalf("prior-day GetIntradayBars evicted current loadedDate: got %q, want %q", prov.loadedDate, currDate)
	}
}

func TestReplayProvider_OptionDefinitionsMinPriceIncrement_And_UnderlyingSnapshots0930(t *testing.T) {
	loc := NYLocation()
	// Prior day 2026-11-27 is the day after Thanksgiving (early 13:00 ET close).
	// Include a 12:59 regular-session bar ($500.00) AND a 13:04 after-hours bar ($515.00).
	prevDate := "2026-11-27"
	currDate := "2026-11-30"
	prev1259 := time.Date(2026, 11, 27, 12, 59, 0, 0, loc)
	prev1304 := time.Date(2026, 11, 27, 13, 4, 0, 0, loc)
	curr0930 := time.Date(2026, 11, 30, 9, 30, 0, 0, loc)
	curr0931 := time.Date(2026, 11, 30, 9, 31, 0, 0, loc)

	meliPut := "MELI  261218P01500000"
	cache := &memCacheStore{
		bars: map[string][]UnderlyingBar{
			"MELI|" + prevDate: {
				{TsNs: prev1259.UnixNano(), Open: 499.0, High: 500.5, Low: 498.5, Close: 500.0, Volume: 1000},
				{TsNs: prev1304.UnixNano(), Open: 510.0, High: 516.0, Low: 510.0, Close: 515.0, Volume: 200},
			},
			"MELI|" + currDate: {
				// 09:30 bar has Open=505.00 (+1.0% gap), Close=520.00 (future lookahead at 09:30:00!).
				{TsNs: curr0930.UnixNano(), Open: 505.0, High: 521.0, Low: 504.0, Close: 520.0, Volume: 1000},
			},
		},
		defs: map[string][]OptionDefinition{
			"MELI|" + currDate: {
				{RawSymbol: meliPut, Expiration: "2026-12-18", OptionType: "put", Strike: 1500, MinPriceIncrement: 0.05},
			},
		},
		quotes: map[string][]OptionQuote{
			"MELI|" + currDate + "|2026-12-18": {
				{TsRecvNs: curr0930.UnixNano(), RawSymbol: meliPut, OptionType: "put", Strike: 1500, Bid: 2.20, Ask: 2.40},
			},
		},
	}

	ctx := context.Background()
	clock := domain.NewClock(curr0930)
	prov := NewReplayProvider(cache, clock)

	// 1) At exact 09:30:00 ET: Price and SessionOpen must equal 505.0 (no lookahead to 520.0),
	//    PriorClose must equal 500.0 (strict 13:00 ET early-close bound, ignoring 13:04 after-hours 515.0),
	//    and VWAP falls back causally to SessionOpen (505.0) before the first 1m bar completes.
	snaps, err := prov.GetUnderlyingSnapshots(ctx, []string{"MELI"})
	if err != nil {
		t.Fatalf("GetUnderlyingSnapshots at 09:30:00: %v", err)
	}
	s := snaps["MELI"]
	if s.Price != 505.0 || s.SessionOpen != 505.0 || s.PriorClose != 500.0 || s.VWAP != 505.0 {
		t.Fatalf("unexpected 09:30:00 causal snapshot: %+v", s)
	}

	// 2) At 09:31:00 ET (bar completed): Price=520.0, SessionOpen=505.0, PriorClose=500.0, VWAP=(521+504+520)/3 = 515.0.
	clock.Set(curr0931)
	snaps2, err := prov.GetUnderlyingSnapshots(ctx, []string{"MELI"})
	if err != nil {
		t.Fatalf("GetUnderlyingSnapshots at 09:31:00: %v", err)
	}
	s2 := snaps2["MELI"]
	if s2.Price != 520.0 || s2.SessionOpen != 505.0 || s2.PriorClose != 500.0 || s2.VWAP != 515.0 {
		t.Fatalf("unexpected 09:31:00 snapshot: %+v", s2)
	}

	// 3) OptionDefinition.MinPriceIncrement=0.05 populates contract MinPriceIncrement and IsPennyProgram=(false,true).
	if isPenny, known := prov.IsPennyProgram("MELI"); !known || isPenny {
		t.Fatalf("IsPennyProgram(MELI) = (%v, %v), want (false, true)", isPenny, known)
	}
	chain, err := prov.GetOptionChain(ctx, "MELI", "2026-12-18")
	if err != nil || len(chain) != 1 || chain[0].MinPriceIncrement != 0.05 || chain[0].PennyProgram {
		t.Fatalf("expected MinPriceIncrement=0.05 and PennyProgram=false on chain, got %+v err=%v", chain, err)
	}
}

func TestReplayProvider_OfficialIndexCloseCalibration_ZeroLookahead(t *testing.T) {
	loc := NYLocation()
	// Regular session: 2026-11-02 (Monday), 15:59 bar covers [15:59, 16:00).
	t1558 := time.Date(2026, 11, 2, 15, 58, 0, 0, loc)
	t1559 := time.Date(2026, 11, 2, 15, 59, 0, 0, loc)
	t1600 := time.Date(2026, 11, 2, 16, 0, 0, 0, loc)

	// Half-day early close: 2026-11-27 (Friday after Thanksgiving), closes 13:00 ET -> 12:59 bar.
	tHalf1259 := time.Date(2026, 11, 27, 12, 59, 0, 0, loc)
	tHalf1300 := time.Date(2026, 11, 27, 13, 0, 0, 0, loc)

	cache := &memCacheStore{
		bars: map[string][]UnderlyingBar{
			"XSP|2026-11-02": {
				{TsNs: t1558.UnixNano(), Open: 600.10, High: 600.10, Low: 600.10, Close: 600.10},
				{TsNs: t1559.UnixNano(), Open: 600.15, High: 600.15, Low: 600.15, Close: 600.15},
			},
			// SPXW missing 15:59 bar -> must synthesize 15:59 bar with Open=prevClose, Close=official.
			"SPXW|2026-11-02": {
				{TsNs: t1558.UnixNano(), Open: 6001.00, High: 6001.00, Low: 6001.00, Close: 6001.00},
			},
			// AM-settled SPX must NOT be calibrated with PM close.
			"SPX|2026-11-02": {
				{TsNs: t1559.UnixNano(), Open: 6001.50, High: 6001.50, Low: 6001.50, Close: 6001.50},
			},
			"XSP|2026-11-27": {
				{TsNs: tHalf1259.UnixNano(), Open: 605.20, High: 605.20, Low: 605.20, Close: 605.20},
			},
		},
		indexCloses: map[string][]IndexDailyClose{
			"SP500": {
				{Date: "2026-10-30", Close: 5980.25, Source: "fred"},
				{Date: "2026-11-02", Close: 5996.50, Source: "fred"},
				{Date: "2026-11-27", Close: 6048.80, Source: "fred"},
			},
		},
	}

	ctx := context.Background()
	clock := domain.NewClock(t1559)
	prov := NewReplayProvider(cache, clock)

	// At 15:59:00 ET (before close): zero lookahead -> must return causal parity Open (600.15), NOT 599.65!
	q1559, err := prov.GetQuotes(ctx, []string{"XSP", "SPXW", "SPX"})
	if err != nil {
		t.Fatalf("GetQuotes at 15:59: %v", err)
	}
	if q1559["XSP"] != 600.15 {
		t.Fatalf("XSP at 15:59 = %v, want causal parity 600.15 (no lookahead)", q1559["XSP"])
	}
	if q1559["SPXW"] != 6001.00 {
		t.Fatalf("SPXW at 15:59 = %v, want causal prior bar 6001.00 (no lookahead)", q1559["SPXW"])
	}
	if q1559["SPX"] != 6001.50 {
		t.Fatalf("SPX at 15:59 = %v, want 6001.50", q1559["SPX"])
	}

	// PriorClose for 2026-11-02 must resolve from SP500 (2026-10-30 = 5980.25) even though 2026-10-30 has no 1m bars.
	snaps, err := prov.GetUnderlyingSnapshots(ctx, []string{"XSP", "SPXW"})
	if err != nil {
		t.Fatalf("GetUnderlyingSnapshots at 15:59: %v", err)
	}
	if snaps["XSP"].PriorClose != 598.025 {
		t.Fatalf("XSP PriorClose = %v, want 598.025", snaps["XSP"].PriorClose)
	}
	if snaps["SPXW"].PriorClose != 5980.25 {
		t.Fatalf("SPXW PriorClose = %v, want 5980.25", snaps["SPXW"].PriorClose)
	}

	// At 16:00:00 ET (settlement): XSP = 599.65, SPXW = 5996.50, SPX untouched = 6001.50.
	clock.Set(t1600)
	q1600, err := prov.GetQuotes(ctx, []string{"XSP", "SPXW", "SPX"})
	if err != nil {
		t.Fatalf("GetQuotes at 16:00: %v", err)
	}
	if q1600["XSP"] != 599.65 {
		t.Fatalf("XSP at 16:00 = %v, want official 599.65", q1600["XSP"])
	}
	if q1600["SPXW"] != 5996.50 {
		t.Fatalf("SPXW at 16:00 = %v, want official 5996.50", q1600["SPXW"])
	}
	if q1600["SPX"] != 6001.50 {
		t.Fatalf("SPX (AM-settled) at 16:00 = %v, want untouched 6001.50", q1600["SPX"])
	}

	// Early close day (2026-11-27, 13:00 ET): 12:59 stays causal 605.20, 13:00 settles at 604.88.
	clock.Set(tHalf1259)
	qHalfBefore, err := prov.GetQuotes(ctx, []string{"XSP"})
	if err != nil || qHalfBefore["XSP"] != 605.20 {
		t.Fatalf("XSP half-day 12:59 = (%v, %v), want 605.20", qHalfBefore["XSP"], err)
	}
	clock.Set(tHalf1300)
	qHalfClose, err := prov.GetQuotes(ctx, []string{"XSP"})
	if err != nil || qHalfClose["XSP"] != 604.88 {
		t.Fatalf("XSP half-day 13:00 = (%v, %v), want 604.88", qHalfClose["XSP"], err)
	}
}

func TestReplayProvider_GetExpirations_DateRange(t *testing.T) {
	loc := NYLocation()
	tradeDate := "2026-11-02"
	now := time.Date(2026, 11, 2, 10, 0, 0, 0, loc)
	cache := &memCacheStore{
		defs: map[string][]OptionDefinition{
			"SPY|" + tradeDate: {
				{RawSymbol: "SPY   261102P00500000", Expiration: "2026-11-02", OptionType: "put", Strike: 500, MinPriceIncrement: 0.01},
				{RawSymbol: "SPY   261105P00500000", Expiration: "2026-11-05", OptionType: "put", Strike: 500, MinPriceIncrement: 0.01},
				{RawSymbol: "SPY   261109P00500000", Expiration: "2026-11-09", OptionType: "put", Strike: 500, MinPriceIncrement: 0.01},
			},
		},
	}
	prov := NewReplayProvider(cache, domain.NewClock(now))
	ctx := context.Background()

	all, err := prov.GetExpirations(ctx, "SPY", "", "")
	if err != nil || len(all) != 3 {
		t.Fatalf("all expirations = %v err=%v, want 3", all, err)
	}
	exact, err := prov.GetExpirations(ctx, "SPY", "2026-11-02", "2026-11-02")
	if err != nil || len(exact) != 1 || exact[0] != "2026-11-02" {
		t.Fatalf("exact expirations = %v err=%v, want [2026-11-02]", exact, err)
	}
	bounded, err := prov.GetExpirations(ctx, "SPY", "2026-11-03", "2026-11-06")
	if err != nil || len(bounded) != 1 || bounded[0] != "2026-11-05" {
		t.Fatalf("bounded expirations = %v err=%v, want [2026-11-05]", bounded, err)
	}
	inv, err := prov.GetExpirations(ctx, "SPY", "2026-11-09", "2026-11-02")
	if err != nil || len(inv) != 0 {
		t.Fatalf("inverted expirations = %v err=%v, want empty", inv, err)
	}
}
