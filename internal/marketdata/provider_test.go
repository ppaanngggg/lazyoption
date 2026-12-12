package marketdata

import (
	"context"
	"testing"
	"time"

	"lazyoption/internal/broker/sim"
)

type memCacheStore struct {
	bars map[string][]UnderlyingBar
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
func (m *memCacheStore) WriteOptionDefinitions(string, string, map[string][]string) (int64, error) {
	return 0, nil
}
func (m *memCacheStore) ReadOptionDefinitions(string, string) (map[string][]string, error) {
	return nil, nil
}
func (m *memCacheStore) WriteOptionExpirationQuotes(string, string, string, []OptionQuote) (int64, error) {
	return 0, nil
}
func (m *memCacheStore) ReadOptionExpirationQuotes(string, string, string) ([]OptionQuote, error) {
	return nil, nil
}
func (m *memCacheStore) ListOptionExpirations(string, string) ([]string, error) { return nil, nil }
func (m *memCacheStore) ListTimestamps(time.Time, time.Time) ([]time.Time, error) {
	return nil, nil
}
func (m *memCacheStore) Stats() (Stats, error)                                       { return Stats{}, nil }
func (m *memCacheStore) Inventory() (Inventory, error)                               { return Inventory{}, nil }
func (m *memCacheStore) DeletePartitions(string, string, string) (DeleteResult, error) { return DeleteResult{}, nil }
func (m *memCacheStore) ListSymbols() ([]string, error)                              { return nil, nil }
func (m *memCacheStore) Clear() error                                                { return nil }
func (m *memCacheStore) CleanStaleTempFiles() (int, error)                           { return 0, nil }

func TestReplayProvider_GetQuotes_NoLookahead(t *testing.T) {
	loc := NYLocation()
	dateStr := "2026-05-01"
	t0959 := time.Date(2026, 5, 1, 9, 59, 0, 0, loc)
	t1000 := time.Date(2026, 5, 1, 10, 0, 0, 0, loc)
	t1001 := time.Date(2026, 5, 1, 10, 1, 0, 0, loc)

	cache := &memCacheStore{
		bars: map[string][]UnderlyingBar{
			"SPY|" + dateStr: {
				{Symbol: "SPY", TsNs: t0959.UnixNano(), Open: 580.0, High: 580.6, Low: 579.9, Close: 580.4, Volume: 100},
				{Symbol: "SPY", TsNs: t1000.UnixNano(), Open: 580.5, High: 585.5, Low: 580.2, Close: 585.0, Volume: 200},
			},
			// Missing Open on in-progress bar must fall back to prior completed bar Close.
			"QQQ|" + dateStr: {
				{Symbol: "QQQ", TsNs: t0959.UnixNano(), Open: 490.0, High: 490.5, Low: 489.8, Close: 490.2, Volume: 100},
				{Symbol: "QQQ", TsNs: t1000.UnixNano(), Open: 0, High: 495.0, Low: 490.0, Close: 494.8, Volume: 200},
			},
		},
	}

	clock := sim.NewClock(t1000)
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
				{Symbol: "SPY", TsNs: t0930.UnixNano(), Open: 500, High: 502, Low: 499, Close: 501, Volume: 100},
				{Symbol: "SPY", TsNs: t0959.UnixNano(), Open: 501, High: 503, Low: 500, Close: 502, Volume: 100},
				{Symbol: "SPY", TsNs: t1000.UnixNano(), Open: 502, High: 515, Low: 490, Close: 515, Volume: 200},
			},
		},
	}

	ctx := context.Background()
	clock := sim.NewClock(t0930.Add(30 * time.Second))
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
