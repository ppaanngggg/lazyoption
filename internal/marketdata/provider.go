package marketdata

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/broker/sim"
)

// ReplayProvider serves point-in-time historical market data from any CacheStore using a virtual Clock.
// It implements broker.MarketDataProvider, broker.IntradayBarProvider, and replay.MarketDataSource.
type ReplayProvider struct {
	cache CacheStore
	clock *sim.Clock

	loadedDate        string
	underlyingBars    map[string][]UnderlyingBar
	optionQuotesByExp map[string]map[string][]OptionQuote
	optionOI          map[string]map[string]int64
	lastSpot          map[string]float64
}

var (
	_ broker.MarketDataProvider  = (*ReplayProvider)(nil)
	_ broker.IntradayBarProvider = (*ReplayProvider)(nil)
)

// NewReplayProvider constructs a generic offline ReplayProvider backed by any CacheStore.
func NewReplayProvider(cache CacheStore, clock *sim.Clock) *ReplayProvider {
	if clock == nil {
		clock = sim.NewClock(time.Now())
	}
	return &ReplayProvider{
		cache:             cache,
		clock:             clock,
		underlyingBars:    make(map[string][]UnderlyingBar),
		optionQuotesByExp: make(map[string]map[string][]OptionQuote),
		optionOI:          make(map[string]map[string]int64),
		lastSpot:          make(map[string]float64),
	}
}

// Name returns the underlying cache store identifier.
func (p *ReplayProvider) Name() string {
	if p.cache != nil {
		return "cache:" + p.cache.Name()
	}
	return "cache"
}

func (p *ReplayProvider) ensureDateLoaded(dateStr string) error {
	if p.loadedDate == dateStr {
		return nil
	}
	if p.cache == nil {
		return fmt.Errorf("marketdata cache store is nil")
	}

	for sym, bars := range p.underlyingBars {
		if len(bars) > 0 {
			p.lastSpot[sym] = bars[len(bars)-1].Close
		}
	}

	symbols, err := p.cache.ListSymbols()
	if err != nil {
		return err
	}

	newBars := make(map[string][]UnderlyingBar, len(symbols))
	newOI := make(map[string]map[string]int64, len(symbols))

	for _, sym := range symbols {
		bars, err := p.cache.ReadUnderlyingBars(sym, dateStr)
		if err != nil {
			return err
		}
		if len(bars) > 0 {
			sort.Slice(bars, func(i, j int) bool { return bars[i].TsNs < bars[j].TsNs })
			newBars[sym] = bars
		}

		oiRows, err := p.cache.ReadOptionOI(sym, dateStr)
		if err != nil {
			return err
		}
		if len(oiRows) > 0 {
			m := make(map[string]int64, len(oiRows))
			for _, r := range oiRows {
				m[r.RawSymbol] = r.OpenInterest
			}
			newOI[sym] = m
		}
	}

	p.loadedDate = dateStr
	p.underlyingBars = newBars
	p.optionQuotesByExp = make(map[string]map[string][]OptionQuote)
	p.optionOI = newOI
	return nil
}

func (p *ReplayProvider) loadExpirationQuotes(sym, dateStr, exp string) ([]OptionQuote, error) {
	if symMap, ok := p.optionQuotesByExp[sym]; ok {
		if rows, exists := symMap[exp]; exists {
			return rows, nil
		}
	}
	rows, err := p.cache.ReadOptionExpirationQuotes(sym, dateStr, exp)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		sort.Slice(rows, func(i, j int) bool { return rows[i].TsNs < rows[j].TsNs })
	}
	if p.optionQuotesByExp[sym] == nil {
		p.optionQuotesByExp[sym] = make(map[string][]OptionQuote)
	}
	p.optionQuotesByExp[sym][exp] = rows
	return rows, nil
}

// GetQuotes returns the latest underlying price at or before clock.Now() for each requested symbol.
func (p *ReplayProvider) GetQuotes(_ context.Context, symbols []string) (map[string]float64, error) {
	loc := NYLocation()
	now := p.clock.Now().In(loc)
	dateStr := now.Format("2006-01-02")
	if err := p.ensureDateLoaded(dateStr); err != nil {
		return nil, err
	}

	nowNs := p.clock.Now().UnixNano()
	out := make(map[string]float64, len(symbols))

	for _, raw := range symbols {
		sym := NormalizeSymbol(raw)
		if sym == "" {
			continue
		}
		bars := p.underlyingBars[sym]
		price := 0.0
		for i := len(bars) - 1; i >= 0; i-- {
			if bars[i].TsNs <= nowNs {
				price = bars[i].Close
				break
			}
		}
		if price > 0 {
			out[sym] = price
			p.lastSpot[sym] = price
		} else if prev, ok := p.lastSpot[sym]; ok && prev > 0 {
			out[sym] = prev
		}
	}
	return out, nil
}

// GetIntradayBars returns 1-minute OHLCV bars for symbol in [from, min(to, clock.Now())).
func (p *ReplayProvider) GetIntradayBars(_ context.Context, symbol string, from, to time.Time) ([]broker.UnderlyingBar, error) {
	sym := NormalizeSymbol(symbol)
	if sym == "" {
		return nil, nil
	}

	effectiveTo := to
	if now := p.clock.Now(); now.Before(effectiveTo) {
		effectiveTo = now
	}
	if !effectiveTo.After(from) {
		return nil, nil
	}

	loc := NYLocation()
	dateStr := from.In(loc).Format("2006-01-02")
	if err := p.ensureDateLoaded(dateStr); err != nil {
		return nil, err
	}

	fromNs := from.UnixNano()
	toNs := effectiveTo.UnixNano()
	bars := p.underlyingBars[sym]
	if len(bars) == 0 {
		return nil, nil
	}

	out := make([]broker.UnderlyingBar, 0, 32)
	for _, b := range bars {
		if b.TsNs < fromNs {
			continue
		}
		if b.TsNs >= toNs {
			break
		}
		out = append(out, broker.UnderlyingBar{
			Timestamp: time.Unix(0, b.TsNs).In(loc),
			Open:      b.Open,
			High:      b.High,
			Low:       b.Low,
			Close:     b.Close,
			Volume:    b.Volume,
		})
	}
	return out, nil
}

// GetExpirations returns sorted expiration dates (>= todayNY) available for symbol on the current trading day.
func (p *ReplayProvider) GetExpirations(_ context.Context, symbol string) ([]string, error) {
	sym := NormalizeSymbol(symbol)
	if sym == "" {
		return nil, nil
	}

	loc := NYLocation()
	nowNY := p.clock.Now().In(loc)
	todayNY := nowNY.Format("2006-01-02")
	if err := p.ensureDateLoaded(todayNY); err != nil {
		return nil, err
	}

	cachedExps, err := p.cache.ListOptionExpirations(sym, todayNY)
	if err != nil {
		return nil, err
	}
	if len(cachedExps) == 0 {
		return nil, nil
	}

	nowNs := p.clock.Now().UnixNano()
	var exps []string
	for _, exp := range cachedExps {
		if exp < todayNY {
			continue
		}
		quotes, qErr := p.loadExpirationQuotes(sym, todayNY, exp)
		if qErr != nil || len(quotes) == 0 {
			continue
		}
		if quotes[0].TsNs <= nowNs {
			exps = append(exps, exp)
		}
	}
	sort.Strings(exps)
	return exps, nil
}

// GetOptionChain returns the latest option chain snapshot on the current NY trading day up to clock.Now().
func (p *ReplayProvider) GetOptionChain(_ context.Context, symbol, expiration string) ([]broker.OptionContract, error) {
	sym := NormalizeSymbol(symbol)
	if sym == "" || strings.TrimSpace(expiration) == "" {
		return nil, nil
	}

	loc := NYLocation()
	nowNY := p.clock.Now().In(loc)
	todayNY := nowNY.Format("2006-01-02")
	if err := p.ensureDateLoaded(todayNY); err != nil {
		return nil, err
	}

	nowNs := p.clock.Now().UnixNano()
	quotes, err := p.loadExpirationQuotes(sym, todayNY, expiration)
	if err != nil {
		return nil, err
	}
	if len(quotes) == 0 {
		return nil, nil
	}

	oiMap := p.optionOI[sym]
	seen := make(map[string]bool)
	var out []broker.OptionContract

	for i := len(quotes) - 1; i >= 0; i-- {
		q := quotes[i]
		if q.TsNs > nowNs {
			continue
		}
		if q.Expiration != expiration {
			continue
		}
		if seen[q.RawSymbol] {
			continue
		}
		seen[q.RawSymbol] = true
		out = append(out, broker.OptionContract{
			Symbol:         q.RawSymbol,
			Underlying:     sym,
			OptionType:     q.OptionType,
			Strike:         q.Strike,
			ExpirationDate: expiration,
			Bid:            q.Bid,
			Ask:            q.Ask,
			Last:           q.Last,
			Volume:         q.Volume,
			OpenInterest:   oiMap[q.RawSymbol],
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].OptionType != out[j].OptionType {
			return out[i].OptionType < out[j].OptionType
		}
		return out[i].Strike < out[j].Strike
	})
	return out, nil
}

// Timestamps returns sorted distinct timestamps in [from, to] across cached partitions.
func (p *ReplayProvider) Timestamps(from, to time.Time) ([]time.Time, error) {
	if p.cache == nil {
		return nil, fmt.Errorf("marketdata cache store is nil")
	}
	return p.cache.ListTimestamps(from, to)
}

// TradingDates returns the set of NY dates (YYYY-MM-DD) that have cached market data in [from, to].
func (p *ReplayProvider) TradingDates(from, to time.Time) (map[string]bool, error) {
	tsList, err := p.Timestamps(from, to)
	if err != nil {
		return nil, err
	}
	loc := NYLocation()
	dates := make(map[string]bool)
	for _, t := range tsList {
		dates[t.In(loc).Format("2006-01-02")] = true
	}
	return dates, nil
}
