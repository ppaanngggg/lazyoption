package databento

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/broker/sim"
)

// Provider serves point-in-time historical market data from a ParquetLake using a virtual Clock.
type Provider struct {
	lake  *ParquetLake
	clock *sim.Clock

	loadedDate     string
	underlyingBars map[string][]UnderlyingBarRow
	optionQuotes   map[string][]OptionQuoteRow
	optionOI       map[string]map[string]int64
	lastSpot       map[string]float64
}

var (
	_ broker.MarketDataProvider  = (*Provider)(nil)
	_ broker.IntradayBarProvider = (*Provider)(nil)
)

// NewProvider constructs a Databento offline MarketDataProvider backed by ParquetLake.
func NewProvider(lake *ParquetLake, clock *sim.Clock) *Provider {
	if clock == nil {
		clock = sim.NewClock(time.Now())
	}
	return &Provider{
		lake:           lake,
		clock:          clock,
		underlyingBars: make(map[string][]UnderlyingBarRow),
		optionQuotes:   make(map[string][]OptionQuoteRow),
		optionOI:       make(map[string]map[string]int64),
		lastSpot:       make(map[string]float64),
	}
}

// Name returns the market data provider identifier.
func (p *Provider) Name() string {
	return "databento-parquet"
}

func (p *Provider) ensureDateLoaded(dateStr string) error {
	if p.loadedDate == dateStr {
		return nil
	}
	if p.lake == nil {
		return fmt.Errorf("parquet lake is nil")
	}

	// Preserve last known spot from the previous day before swapping.
	for sym, bars := range p.underlyingBars {
		if len(bars) > 0 {
			p.lastSpot[sym] = bars[len(bars)-1].Close
		}
	}

	symbols, err := p.lake.ListSymbols()
	if err != nil {
		return err
	}

	newBars := make(map[string][]UnderlyingBarRow, len(symbols))
	newQuotes := make(map[string][]OptionQuoteRow, len(symbols))
	newOI := make(map[string]map[string]int64, len(symbols))

	for _, sym := range symbols {
		bars, err := p.lake.ReadUnderlyingBars(sym, dateStr)
		if err != nil {
			return err
		}
		if len(bars) > 0 {
			sort.Slice(bars, func(i, j int) bool { return bars[i].TsNs < bars[j].TsNs })
			newBars[sym] = bars
		}

		quotes, err := p.lake.ReadOptionQuotes(sym, dateStr)
		if err != nil {
			return err
		}
		if len(quotes) > 0 {
			sort.Slice(quotes, func(i, j int) bool { return quotes[i].TsNs < quotes[j].TsNs })
			newQuotes[sym] = quotes
		}

		oiRows, err := p.lake.ReadOptionOI(sym, dateStr)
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
	p.optionQuotes = newQuotes
	p.optionOI = newOI
	return nil
}

// GetQuotes returns the latest underlying price at or before clock.Now() for each requested symbol.
func (p *Provider) GetQuotes(_ context.Context, symbols []string) (map[string]float64, error) {
	loc := nyLocation()
	now := p.clock.Now().In(loc)
	dateStr := now.Format("2006-01-02")
	if err := p.ensureDateLoaded(dateStr); err != nil {
		return nil, err
	}

	nowNs := p.clock.Now().UnixNano()
	out := make(map[string]float64, len(symbols))

	for _, raw := range symbols {
		sym := normalizeSym(raw)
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
func (p *Provider) GetIntradayBars(_ context.Context, symbol string, from, to time.Time) ([]broker.UnderlyingBar, error) {
	sym := normalizeSym(symbol)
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

	loc := nyLocation()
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
func (p *Provider) GetExpirations(_ context.Context, symbol string) ([]string, error) {
	sym := normalizeSym(symbol)
	if sym == "" {
		return nil, nil
	}

	loc := nyLocation()
	nowNY := p.clock.Now().In(loc)
	todayNY := nowNY.Format("2006-01-02")
	if err := p.ensureDateLoaded(todayNY); err != nil {
		return nil, err
	}

	nowNs := p.clock.Now().UnixNano()
	quotes := p.optionQuotes[sym]
	if len(quotes) == 0 {
		return nil, nil
	}

	expSet := make(map[string]struct{})
	for _, q := range quotes {
		if q.TsNs > nowNs {
			break
		}
		if q.Expiration >= todayNY {
			expSet[q.Expiration] = struct{}{}
		}
	}

	exps := make([]string, 0, len(expSet))
	for exp := range expSet {
		exps = append(exps, exp)
	}
	sort.Strings(exps)
	return exps, nil
}

// GetOptionChain returns the latest option chain snapshot on the current NY trading day up to clock.Now(),
// enriched with Open Interest from opra/statistics.
func (p *Provider) GetOptionChain(_ context.Context, symbol, expiration string) ([]broker.OptionContract, error) {
	sym := normalizeSym(symbol)
	if sym == "" || strings.TrimSpace(expiration) == "" {
		return nil, nil
	}

	loc := nyLocation()
	nowNY := p.clock.Now().In(loc)
	todayNY := nowNY.Format("2006-01-02")
	if err := p.ensureDateLoaded(todayNY); err != nil {
		return nil, err
	}

	nowNs := p.clock.Now().UnixNano()
	quotes := p.optionQuotes[sym]
	if len(quotes) == 0 {
		return nil, nil
	}

	oiMap := p.optionOI[sym]
	seen := make(map[string]bool)
	var out []broker.OptionContract

	// quotes are sorted by TsNs ASC; iterate backwards to pick latest quote <= nowNs per contract.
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

// Timestamps returns sorted distinct timestamps in [from, to] across equities/ohlcv-1m and opra/cbbo-1m.
func (p *Provider) Timestamps(from, to time.Time) ([]time.Time, error) {
	if p.lake == nil {
		return nil, fmt.Errorf("parquet lake is nil")
	}

	loc := nyLocation()
	fromDate := from.In(loc).Format("2006-01-02")
	toDate := to.In(loc).Format("2006-01-02")
	fromNs := from.UnixNano()
	toNs := to.UnixNano()

	tsSet := make(map[int64]struct{})

	barFiles, err := p.lake.ListDateFilesInRange(subdirEquitiesOHLCV, fromDate, toDate)
	if err != nil {
		return nil, err
	}
	for _, df := range barFiles {
		rows, err := readParquetFile[UnderlyingBarRow](df.Path)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.TsNs >= fromNs && r.TsNs <= toNs {
				tsSet[r.TsNs] = struct{}{}
			}
		}
	}

	quoteFiles, err := p.lake.ListDateFilesInRange(subdirOpraCBBO, fromDate, toDate)
	if err != nil {
		return nil, err
	}
	for _, df := range quoteFiles {
		rows, err := readParquetFile[OptionQuoteRow](df.Path)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.TsNs >= fromNs && r.TsNs <= toNs {
				tsSet[r.TsNs] = struct{}{}
			}
		}
	}

	nsList := make([]int64, 0, len(tsSet))
	for ns := range tsSet {
		nsList = append(nsList, ns)
	}
	sort.Slice(nsList, func(i, j int) bool { return nsList[i] < nsList[j] })

	out := make([]time.Time, len(nsList))
	for i, ns := range nsList {
		out[i] = time.Unix(0, ns).In(loc)
	}
	return out, nil
}

// TradingDates returns the set of NY dates (YYYY-MM-DD) that have market data in [from, to].
func (p *Provider) TradingDates(from, to time.Time) (map[string]bool, error) {
	tsList, err := p.Timestamps(from, to)
	if err != nil {
		return nil, err
	}
	loc := nyLocation()
	dates := make(map[string]bool)
	for _, t := range tsList {
		dates[t.In(loc).Format("2006-01-02")] = true
	}
	return dates, nil
}
