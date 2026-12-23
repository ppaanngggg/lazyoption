package marketdata

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/domain"
	"lazyoption/internal/marketclock"
)

// DefaultOptionQuoteTTL is the maximum age of a cached option quote snapshot in ReplayProvider.
// By default (0), intra-session option NBBO quotes are retained across the current trading day
// (and cleared across trading days in ensureDate) so quiet wings do not vanish mid-session.
const DefaultOptionQuoteTTL = time.Duration(0)

const maxPooledQuoteCap = 1 << 20 // 1M CompactOptionQuote (~48 MiB)

// isValidOptionQuoteSnapshot reports whether a raw option NBBO snapshot is usable.
// Crossed books (Bid > Ask) and negative/non-finite prices occur in OPRA data during
// volatile opens and must be skipped instead of being treated as tradeable quotes.
func isValidOptionQuoteSnapshot(bid, ask float64) bool {
	if math.IsNaN(bid) || math.IsNaN(ask) || math.IsInf(bid, 0) || math.IsInf(ask, 0) {
		return false
	}
	if bid < 0 || ask < 0 {
		return false
	}
	return bid <= ask
}

var compactQuoteSlicePool = sync.Pool{
	New: func() any {
		s := make([]CompactOptionQuote, 0, 16384)
		return &s
	},
}

func borrowCompactQuoteSlice() *[]CompactOptionQuote {
	return compactQuoteSlicePool.Get().(*[]CompactOptionQuote)
}

func releaseCompactQuoteSlice(s []CompactOptionQuote) {
	if cap(s) == 0 || cap(s) > maxPooledQuoteCap {
		return
	}
	s = s[:0]
	compactQuoteSlicePool.Put(&s)
}

type expirationContractMeta struct {
	symbol            string
	optionType        string
	strike            float64
	minPriceIncrement float64
	pennyProgram      bool
}

type compactLatestQuote struct {
	bid      float64
	ask      float64
	last     float64
	bidSize  uint32
	askSize  uint32
	lastSize uint32
	tsNs     int64
	valid    bool
}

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

func (cur *expirationCursor) contractAt(cid uint32) broker.OptionContract {
	meta := cur.contracts[cid]
	slot := cur.latest[cid]
	return broker.OptionContract{
		Symbol:            meta.symbol,
		Underlying:        cur.underlying,
		OptionType:        meta.optionType,
		Strike:            meta.strike,
		ExpirationDate:    cur.expiration,
		Bid:               slot.bid,
		Ask:               slot.ask,
		BidSize:           slot.bidSize,
		AskSize:           slot.askSize,
		Last:              slot.last,
		Volume:            int64(slot.lastSize),
		PennyProgram:      meta.pennyProgram,
		MinPriceIncrement: meta.minPriceIncrement,
	}
}

// ReplayProvider serves point-in-time historical market data from any CacheStore using a virtual Clock.
// It implements broker.MarketDataProvider, broker.IntradayBarProvider, and replay.MarketDataSource.
type ReplayProvider struct {
	cache    CacheStore
	clock    *domain.Clock
	quoteTTL time.Duration

	loadedDate        string
	underlyingBars    map[string][]UnderlyingBar
	loadedUnderlying  map[string]bool
	expirationsBySym  map[string][]string
	optionQuotesByExp map[string]map[string]*expirationCursor
	optionDefsBySym   map[string]map[string]float64
	loadedOptionDefs  map[string]bool
	pennyBySym        map[string]bool
	priorCloseByDay   map[string]float64
	lastSpot          map[string]float64
	indexClosesLoaded map[string]bool
	indexClosesBySer  map[string]map[string]float64
}

var (
	_ broker.MarketDataProvider         = (*ReplayProvider)(nil)
	_ broker.IntradayBarProvider        = (*ReplayProvider)(nil)
	_ broker.OptionContractLookup       = (*ReplayProvider)(nil)
	_ broker.PennyProgramProvider       = (*ReplayProvider)(nil)
	_ broker.UnderlyingSnapshotProvider = (*ReplayProvider)(nil)
)

// NewReplayProvider constructs a generic offline ReplayProvider backed by any CacheStore.
func NewReplayProvider(cache CacheStore, clock *domain.Clock) *ReplayProvider {
	if clock == nil {
		clock = domain.NewClock(time.Now())
	}
	return &ReplayProvider{
		cache:             cache,
		clock:             clock,
		quoteTTL:          DefaultOptionQuoteTTL,
		underlyingBars:    make(map[string][]UnderlyingBar),
		loadedUnderlying:  make(map[string]bool),
		expirationsBySym:  make(map[string][]string),
		optionQuotesByExp: make(map[string]map[string]*expirationCursor),
		optionDefsBySym:   make(map[string]map[string]float64),
		loadedOptionDefs:  make(map[string]bool),
		pennyBySym:        make(map[string]bool),
		priorCloseByDay:   make(map[string]float64),
		lastSpot:          make(map[string]float64),
		indexClosesLoaded: make(map[string]bool),
		indexClosesBySer:  make(map[string]map[string]float64),
	}
}

// SetOptionQuoteTTL overrides the maximum age of cached option quotes (<= 0 disables eviction).
func (p *ReplayProvider) SetOptionQuoteTTL(ttl time.Duration) {
	p.quoteTTL = ttl
}

// Name returns the underlying cache store identifier.
func (p *ReplayProvider) Name() string {
	if p.cache != nil {
		return "cache:" + p.cache.Name()
	}
	return "cache"
}

func (p *ReplayProvider) ensureDate(dateStr string) error {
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
	for _, expMap := range p.optionQuotesByExp {
		for _, cur := range expMap {
			if cur != nil && len(cur.quotes) > 0 {
				releaseCompactQuoteSlice(cur.quotes)
				cur.quotes = nil
			}
		}
	}

	p.loadedDate = dateStr
	p.underlyingBars = make(map[string][]UnderlyingBar)
	p.loadedUnderlying = make(map[string]bool)
	p.expirationsBySym = make(map[string][]string)
	p.optionQuotesByExp = make(map[string]map[string]*expirationCursor)
	p.optionDefsBySym = make(map[string]map[string]float64)
	p.loadedOptionDefs = make(map[string]bool)
	p.pennyBySym = make(map[string]bool)
	return nil
}

func (p *ReplayProvider) loadOptionDefinitions(sym, dateStr string) {
	if p.loadedOptionDefs[sym] || p.cache == nil {
		return
	}
	p.loadedOptionDefs[sym] = true
	defs, err := p.cache.ReadOptionDefinitions(sym, dateStr)
	if err != nil || len(defs) == 0 {
		return
	}
	defMap := make(map[string]float64, len(defs)*2)
	anyPenny := false
	anyWithInc := false
	for _, d := range defs {
		if d.MinPriceIncrement <= 0 {
			continue
		}
		anyWithInc = true
		if d.MinPriceIncrement <= 0.01+1e-6 {
			anyPenny = true
		}
		if d.RawSymbol != "" {
			defMap[d.RawSymbol] = d.MinPriceIncrement
			if norm := strings.ReplaceAll(strings.TrimSpace(d.RawSymbol), " ", ""); norm != "" {
				defMap[norm] = d.MinPriceIncrement
			}
		}
	}
	p.optionDefsBySym[sym] = defMap
	if anyWithInc {
		p.pennyBySym[sym] = anyPenny
	}
}

// IsPennyProgram reports whether symbol's cached OptionDefinitions indicate OCC Penny Interval Program participation.
func (p *ReplayProvider) IsPennyProgram(symbol string) (bool, bool) {
	sym := NormalizeSymbol(symbol)
	if sym == "" {
		return false, false
	}
	todayNY := p.clock.Now().In(NYLocation()).Format("2006-01-02")
	if err := p.ensureDate(todayNY); err != nil {
		return false, false
	}
	p.loadOptionDefinitions(sym, todayNY)
	v, ok := p.pennyBySym[sym]
	return v, ok
}

func (p *ReplayProvider) lookupOfficialIndexClose(sym, dateStr string) (float64, bool) {
	series, scale, ok := domain.SettlementCloseMapping(sym)
	if !ok || p.cache == nil {
		return 0, false
	}
	if !p.indexClosesLoaded[series] {
		p.indexClosesLoaded[series] = true
		if rows, err := p.cache.ReadIndexDailyCloses(series); err == nil && len(rows) > 0 {
			m := make(map[string]float64, len(rows))
			for _, r := range rows {
				if r.Date != "" && r.Close > 0 {
					m[r.Date] = r.Close
				}
			}
			p.indexClosesBySer[series] = m
		}
	}
	raw, found := p.indexClosesBySer[series][dateStr]
	if !found || raw <= 0 {
		return 0, false
	}
	return ScaleIndexClose(raw, scale), true
}

func (p *ReplayProvider) loadUnderlyingBars(sym, dateStr string) ([]UnderlyingBar, error) {
	if err := p.ensureDate(dateStr); err != nil {
		return nil, err
	}
	if p.loadedUnderlying[sym] {
		return p.underlyingBars[sym], nil
	}
	bars, err := p.cache.ReadUnderlyingBars(sym, dateStr)
	if err != nil {
		return nil, err
	}
	if len(bars) > 1 {
		sort.Slice(bars, func(i, j int) bool { return bars[i].TsNs < bars[j].TsNs })
	}
	if officialClose, ok := p.lookupOfficialIndexClose(sym, dateStr); ok {
		bars = CalibrateIndexClosingBar(dateStr, bars, officialClose)
	}
	p.underlyingBars[sym] = bars
	p.loadedUnderlying[sym] = true
	return bars, nil
}

func (p *ReplayProvider) loadExpirationCursor(sym, dateStr, exp string) (*expirationCursor, error) {
	if symMap, ok := p.optionQuotesByExp[sym]; ok {
		if cur, exists := symMap[exp]; exists {
			return cur, nil
		}
	}

	pooled := borrowCompactQuoteSlice()
	compact := CompactOptionExpirationData{
		Quotes: (*pooled)[:0],
	}

	if fastReader, ok := p.cache.(CompactOptionQuoteReader); ok {
		found, err := fastReader.ReadOptionExpirationCompact(sym, dateStr, exp, &compact)
		if err != nil {
			releaseCompactQuoteSlice(compact.Quotes)
			return nil, err
		}
		if !found || len(compact.Quotes) == 0 {
			releaseCompactQuoteSlice(compact.Quotes)
			cur := &expirationCursor{
				underlying: sym,
				expiration: exp,
				lastNs:     -1,
				dirty:      true,
			}
			if p.optionQuotesByExp[sym] == nil {
				p.optionQuotesByExp[sym] = make(map[string]*expirationCursor)
			}
			p.optionQuotesByExp[sym][exp] = cur
			return cur, nil
		}
	} else {
		rows, err := p.cache.ReadOptionExpirationQuotes(sym, dateStr, exp)
		if err != nil {
			releaseCompactQuoteSlice(compact.Quotes)
			return nil, err
		}
		if len(rows) == 0 {
			releaseCompactQuoteSlice(compact.Quotes)
			cur := &expirationCursor{
				underlying: sym,
				expiration: exp,
				lastNs:     -1,
				dirty:      true,
			}
			if p.optionQuotesByExp[sym] == nil {
				p.optionQuotesByExp[sym] = make(map[string]*expirationCursor)
			}
			p.optionQuotesByExp[sym][exp] = cur
			return cur, nil
		}
		symMap := make(map[string]uint32, 256)
		compact.Contracts = make([]CompactOptionContract, 0, 256)
		if cap(compact.Quotes) >= len(rows) {
			compact.Quotes = compact.Quotes[:len(rows)]
		} else {
			compact.Quotes = make([]CompactOptionQuote, len(rows))
		}
		sorted := true
		for i, q := range rows {
			if i > 0 && q.TsRecvNs < rows[i-1].TsRecvNs {
				sorted = false
			}
			cid, exists := symMap[q.RawSymbol]
			if !exists {
				cid = uint32(len(compact.Contracts))
				symMap[q.RawSymbol] = cid
				compact.Contracts = append(compact.Contracts, CompactOptionContract{
					RawSymbol:  q.RawSymbol,
					OptionType: q.OptionType,
					Strike:     q.Strike,
				})
			}
			compact.Quotes[i] = CompactOptionQuote{
				TsRecvNs:   q.TsRecvNs,
				Bid:        q.Bid,
				Ask:        q.Ask,
				Last:       q.Last,
				BidSize:    q.BidSize,
				AskSize:    q.AskSize,
				LastSize:   q.LastSize,
				ContractID: cid,
			}
		}
		compact.Sorted = sorted
	}

	if !compact.Sorted && len(compact.Quotes) > 1 {
		slices.SortStableFunc(compact.Quotes, func(a, b CompactOptionQuote) int {
			return cmp.Compare(a.TsRecvNs, b.TsRecvNs)
		})
	}

	defMap := p.optionDefsBySym[sym]
	symPenny, hasSymPenny := p.pennyBySym[sym]
	nContracts := len(compact.Contracts)
	contracts := make([]expirationContractMeta, nContracts)
	symToID := make(map[string]uint32, nContracts)
	sortedOrder := make([]uint32, nContracts)

	for i, c := range compact.Contracts {
		cid := uint32(i)
		var minInc float64
		if len(defMap) > 0 {
			minInc = defMap[c.RawSymbol]
			if minInc <= 0 {
				minInc = defMap[strings.ReplaceAll(strings.TrimSpace(c.RawSymbol), " ", "")]
			}
		}
		isPenny := symPenny
		if !hasSymPenny && minInc > 0 {
			isPenny = minInc <= 0.01+1e-6
		}
		contracts[i] = expirationContractMeta{
			symbol:            c.RawSymbol,
			optionType:        c.OptionType,
			strike:            c.Strike,
			minPriceIncrement: minInc,
			pennyProgram:      isPenny,
		}
		symToID[c.RawSymbol] = cid
		sortedOrder[i] = cid
	}

	sort.Slice(sortedOrder, func(i, j int) bool {
		a := contracts[sortedOrder[i]]
		b := contracts[sortedOrder[j]]
		if a.optionType != b.optionType {
			return a.optionType < b.optionType
		}
		if a.strike != b.strike {
			return a.strike < b.strike
		}
		return a.symbol < b.symbol
	})

	cur := &expirationCursor{
		underlying:  sym,
		expiration:  exp,
		contracts:   contracts,
		symToID:     symToID,
		sortedOrder: sortedOrder,
		quotes:      compact.Quotes,
		lastNs:      -1,
		latest:      make([]compactLatestQuote, nContracts),
		dirty:       true,
	}
	if p.optionQuotesByExp[sym] == nil {
		p.optionQuotesByExp[sym] = make(map[string]*expirationCursor)
	}
	p.optionQuotesByExp[sym][exp] = cur
	return cur, nil
}

// GetQuotes returns the latest causal underlying price at or before clock.Now() for each requested symbol.
// Stored 1-minute bars use TsNs = bar start (covering [TsNs, TsNs+1m)):
// - Completed bars (TsNs+1m <= nowNs) use bar.Close.
// - In-progress bars (TsNs <= nowNs < TsNs+1m) use bar.Open (or the prior completed bar's Close) to avoid lookahead.
func (p *ReplayProvider) GetQuotes(_ context.Context, symbols []string) (map[string]float64, error) {
	loc := NYLocation()
	now := p.clock.Now().In(loc)
	dateStr := now.Format("2006-01-02")
	if err := p.ensureDate(dateStr); err != nil {
		return nil, err
	}

	const barDurationNs = int64(time.Minute)
	nowNs := p.clock.Now().UnixNano()
	out := make(map[string]float64, len(symbols))

	for _, raw := range symbols {
		sym := NormalizeSymbol(raw)
		if sym == "" {
			continue
		}
		bars, err := p.loadUnderlyingBars(sym, dateStr)
		if err != nil {
			return nil, err
		}
		price := 0.0
		if len(bars) > 0 {
			idx := sort.Search(len(bars), func(i int) bool { return bars[i].TsNs > nowNs })
			if idx > 0 {
				b := bars[idx-1]
				if b.TsNs+barDurationNs <= nowNs {
					if b.Close > 0 {
						price = b.Close
					} else if b.Open > 0 {
						price = b.Open
					}
				} else if b.Open > 0 {
					price = b.Open
				} else {
					for j := idx - 2; j >= 0; j-- {
						if bars[j].TsNs+barDurationNs <= nowNs && bars[j].Close > 0 {
							price = bars[j].Close
							break
						}
					}
				}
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

// GetUnderlyingSnapshots returns point-in-time causal underlying price, regular-session open (available
// at 09:30:00 ET from the 09:30 bar's Open without lookahead), prior regular-session close, and cumulative
// regular-session VWAP up to clock.Now().
func (p *ReplayProvider) GetUnderlyingSnapshots(ctx context.Context, symbols []string) (map[string]broker.UnderlyingSnapshot, error) {
	quotes, err := p.GetQuotes(ctx, symbols)
	if err != nil {
		return nil, err
	}
	loc := NYLocation()
	now := p.clock.Now().In(loc)
	dateStr := now.Format("2006-01-02")
	nowNs := p.clock.Now().UnixNano()
	const barDurationNs = int64(time.Minute)

	openT, closeT, isTrading := marketclock.SessionBounds(now)
	if !isTrading {
		openT = time.Date(now.Year(), now.Month(), now.Day(), 9, 30, 0, 0, loc)
		closeT = time.Date(now.Year(), now.Month(), now.Day(), 16, 0, 0, 0, loc)
	}
	openNs := openT.UnixNano()
	closeNs := closeT.UnixNano()

	out := make(map[string]broker.UnderlyingSnapshot, len(symbols))
	for _, raw := range symbols {
		sym := NormalizeSymbol(raw)
		if sym == "" {
			continue
		}
		bars, bErr := p.loadUnderlyingBars(sym, dateStr)
		if bErr != nil {
			return nil, bErr
		}

		var sessionOpen, sessionClose, vwap float64
		if !now.Before(openT) && len(bars) > 0 {
			var sumPV, sumVol float64
			for _, b := range bars {
				if b.TsNs < openNs {
					continue
				}
				if b.TsNs >= closeNs || b.TsNs > nowNs {
					break
				}
				if sessionOpen <= 0 {
					if b.Open > 0 {
						sessionOpen = b.Open
					} else if b.TsNs+barDurationNs <= nowNs && b.Close > 0 {
						sessionOpen = b.Close
					}
				}
				if b.TsNs+barDurationNs <= nowNs {
					if b.Close > 0 {
						sessionClose = b.Close
					}
					if b.Volume > 0 {
						typPx := (b.High + b.Low + b.Close) / 3.0
						if typPx <= 0 {
							typPx = b.Close
						}
						sumPV += typPx * float64(b.Volume)
						sumVol += float64(b.Volume)
					}
				}
			}
			if sumVol > 0 {
				vwap = sumPV / sumVol
			} else if sessionOpen > 0 {
				vwap = sessionOpen
			}
			if now.Before(closeT) {
				sessionClose = 0
			}
		}

		priorClose := p.resolvePriorRegularClose(sym, now, dateStr)
		out[sym] = broker.UnderlyingSnapshot{
			Price:        quotes[sym],
			SessionOpen:  sessionOpen,
			SessionClose: sessionClose,
			PriorClose:   priorClose,
			VWAP:         vwap,
		}
	}
	return out, nil
}

func (p *ReplayProvider) resolvePriorRegularClose(sym string, nowET time.Time, dateStr string) float64 {
	cacheKey := sym + "|" + dateStr
	if v, ok := p.priorCloseByDay[cacheKey]; ok {
		return v
	}
	if p.cache == nil {
		return 0
	}
	var priorClose float64
	for d := 1; d <= 10; d++ {
		prevDay := nowET.AddDate(0, 0, -d)
		prevOpen, prevClose, isTrading := marketclock.SessionBounds(prevDay)
		if !isTrading {
			continue
		}
		prevDateStr := prevDay.Format("2006-01-02")
		if officialClose, ok := p.lookupOfficialIndexClose(sym, prevDateStr); ok {
			priorClose = officialClose
			break
		}
		if !p.cache.HasUnderlying(sym, prevDateStr) {
			continue
		}
		prevBars, err := p.cache.ReadUnderlyingBars(sym, prevDateStr)
		if err != nil || len(prevBars) == 0 {
			continue
		}
		if len(prevBars) > 1 {
			sort.Slice(prevBars, func(i, j int) bool { return prevBars[i].TsNs < prevBars[j].TsNs })
		}
		openNs := prevOpen.UnixNano()
		closeNs := prevClose.UnixNano()
		for i := len(prevBars) - 1; i >= 0; i-- {
			b := prevBars[i]
			if b.TsNs >= closeNs {
				continue
			}
			if b.TsNs < openNs {
				break
			}
			if b.Close > 0 {
				priorClose = b.Close
				break
			}
		}
		if priorClose > 0 {
			break
		}
	}
	p.priorCloseByDay[cacheKey] = priorClose
	return priorClose
}

// GetIntradayBars returns completed 1-minute OHLCV bars for symbol in [from, min(to, clock.Now())).
// A bar starting at TsNs is only included once it has completed (TsNs+1m <= clock.Now()).
func (p *ReplayProvider) GetIntradayBars(_ context.Context, symbol string, from, to time.Time) ([]broker.UnderlyingBar, error) {
	sym := NormalizeSymbol(symbol)
	if sym == "" {
		return nil, nil
	}

	now := p.clock.Now()
	effectiveTo := to
	if now.Before(effectiveTo) {
		effectiveTo = now
	}
	if !effectiveTo.After(from) {
		return nil, nil
	}

	loc := NYLocation()
	dateStr := from.In(loc).Format("2006-01-02")
	nowDateStr := now.In(loc).Format("2006-01-02")
	var bars []UnderlyingBar
	var err error
	if dateStr == nowDateStr {
		bars, err = p.loadUnderlyingBars(sym, dateStr)
	} else {
		if p.cache == nil {
			return nil, fmt.Errorf("marketdata cache store is nil")
		}
		bars, err = p.cache.ReadUnderlyingBars(sym, dateStr)
		if err == nil && len(bars) > 1 {
			sort.Slice(bars, func(i, j int) bool { return bars[i].TsNs < bars[j].TsNs })
		}
		if err == nil {
			if officialClose, ok := p.lookupOfficialIndexClose(sym, dateStr); ok {
				bars = CalibrateIndexClosingBar(dateStr, bars, officialClose)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if len(bars) == 0 {
		return nil, nil
	}

	const barDurationNs = int64(time.Minute)
	fromNs := from.UnixNano()
	toNs := effectiveTo.UnixNano()
	nowNs := now.UnixNano()
	startIdx := sort.Search(len(bars), func(i int) bool { return bars[i].TsNs >= fromNs })

	out := make([]broker.UnderlyingBar, 0, 32)
	for i := startIdx; i < len(bars); i++ {
		b := bars[i]
		if b.TsNs >= toNs || b.TsNs+barDurationNs > nowNs {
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

// GetExpirations returns sorted expiration dates (>= todayNY) available for symbol on the current trading day,
// filtered to the inclusive [minDate, maxDate] window when specified.
// Uses partition metadata without eagerly loading option quote files.
func (p *ReplayProvider) GetExpirations(_ context.Context, symbol, minDate, maxDate string) ([]string, error) {
	sym := NormalizeSymbol(symbol)
	if sym == "" {
		return nil, nil
	}

	loc := NYLocation()
	nowNY := p.clock.Now().In(loc)
	todayNY := nowNY.Format("2006-01-02")
	if err := p.ensureDate(todayNY); err != nil {
		return nil, err
	}

	if cached, ok := p.expirationsBySym[sym]; ok {
		return filterExpirationDates(cached, minDate, maxDate), nil
	}

	cachedExps, err := p.cache.ListOptionExpirations(sym, todayNY)
	if err != nil {
		return nil, err
	}
	var exps []string
	for _, exp := range cachedExps {
		if exp >= todayNY {
			exps = append(exps, exp)
		}
	}
	sort.Strings(exps)
	p.expirationsBySym[sym] = exps
	return filterExpirationDates(exps, minDate, maxDate), nil
}

func filterExpirationDates(dates []string, minDate, maxDate string) []string {
	if len(dates) == 0 {
		return nil
	}
	effMin := strings.TrimSpace(minDate)
	effMax := strings.TrimSpace(maxDate)
	if effMin != "" && effMax != "" && effMin > effMax {
		return nil
	}
	if effMin == "" && effMax == "" {
		out := make([]string, len(dates))
		copy(out, dates)
		return out
	}
	var out []string
	for _, d := range dates {
		if effMin != "" && d < effMin {
			continue
		}
		if effMax != "" && d > effMax {
			continue
		}
		out = append(out, d)
	}
	return out
}

func (p *ReplayProvider) advanceExpirationCursor(symbol, expiration string) (*expirationCursor, error) {
	sym := NormalizeSymbol(symbol)
	if sym == "" || strings.TrimSpace(expiration) == "" {
		return nil, nil
	}

	loc := NYLocation()
	nowNY := p.clock.Now().In(loc)
	todayNY := nowNY.Format("2006-01-02")
	if err := p.ensureDate(todayNY); err != nil {
		return nil, err
	}
	p.loadOptionDefinitions(sym, todayNY)

	cur, err := p.loadExpirationCursor(sym, todayNY, expiration)
	if err != nil {
		return nil, err
	}
	if len(cur.quotes) == 0 {
		return nil, nil
	}

	nowNs := p.clock.Now().UnixNano()
	if nowNs < cur.lastNs {
		cur.cursor = 0
		clear(cur.latest)
		cur.activeCount = 0
		cur.cached = cur.cached[:0]
		cur.dirty = true
	}

	for cur.cursor < len(cur.quotes) && cur.quotes[cur.cursor].TsRecvNs <= nowNs {
		q := cur.quotes[cur.cursor]
		cur.cursor++
		if !isValidOptionQuoteSnapshot(q.Bid, q.Ask) {
			continue
		}
		slot := &cur.latest[q.ContractID]
		if !slot.valid {
			cur.activeCount++
		}
		slot.bid = q.Bid
		slot.ask = q.Ask
		slot.last = q.Last
		slot.bidSize = q.BidSize
		slot.askSize = q.AskSize
		slot.lastSize = q.LastSize
		slot.tsNs = q.TsRecvNs
		slot.valid = true
		cur.dirty = true
	}
	if p.quoteTTL > 0 && cur.activeCount > 0 && nowNs != cur.lastNs {
		cutoffNs := nowNs - p.quoteTTL.Nanoseconds()
		for i := range cur.latest {
			if cur.latest[i].valid && cur.latest[i].tsNs < cutoffNs {
				cur.latest[i].valid = false
				cur.activeCount--
				cur.dirty = true
			}
		}
	}
	cur.lastNs = nowNs
	return cur, nil
}

// parseOCCExpiration extracts YYYY-MM-DD from an OCC option symbol (e.g. SPY260504P00500000 -> 2026-05-04).
func parseOCCExpiration(sym string) (string, bool) {
	s := strings.TrimSpace(sym)
	if len(s) < 15 {
		return "", false
	}
	tail := s[len(s)-15:]
	if tail[6] != 'C' && tail[6] != 'P' {
		return "", false
	}
	yy, mm, dd := tail[0:2], tail[2:4], tail[4:6]
	for _, ch := range yy + mm + dd {
		if ch < '0' || ch > '9' {
			return "", false
		}
	}
	return "20" + yy + "-" + mm + "-" + dd, true
}

// GetOptionContracts returns the latest quotes for specific OCC contract symbols at clock.Now()
// without materializing or sorting the full option chain. Supports cross-expiration legs (calendar/diagonal)
// by parsing each OCC contract's own expiration date.
func (p *ReplayProvider) GetOptionContracts(_ context.Context, symbol, expiration string, contractSymbols []string) ([]broker.OptionContract, error) {
	if len(contractSymbols) == 0 {
		return nil, nil
	}
	byExp := make(map[string][]string)
	expOrder := make([]string, 0, 2)
	for _, raw := range contractSymbols {
		sym := strings.TrimSpace(raw)
		if sym == "" {
			continue
		}
		legExp := expiration
		if parsed, ok := parseOCCExpiration(sym); ok {
			legExp = parsed
		}
		if _, seen := byExp[legExp]; !seen {
			expOrder = append(expOrder, legExp)
		}
		byExp[legExp] = append(byExp[legExp], sym)
	}

	out := make([]broker.OptionContract, 0, len(contractSymbols))
	for _, legExp := range expOrder {
		cur, err := p.advanceExpirationCursor(symbol, legExp)
		if err != nil || cur == nil || cur.activeCount == 0 {
			continue
		}
		for _, sym := range byExp[legExp] {
			if cid, ok := cur.symToID[sym]; ok && cur.latest[cid].valid {
				out = append(out, cur.contractAt(cid))
			}
		}
	}
	return out, nil
}

// GetOptionChain returns the latest option chain snapshot on the current NY trading day up to clock.Now().
// Maintains an amortized O(N) forward cursor per (symbol, expiration) for monotonic replay clocks.
func (p *ReplayProvider) GetOptionChain(_ context.Context, symbol, expiration string) ([]broker.OptionContract, error) {
	cur, err := p.advanceExpirationCursor(symbol, expiration)
	if err != nil || cur == nil {
		return nil, err
	}

	if cur.dirty {
		if cur.activeCount == 0 {
			cur.cached = cur.cached[:0]
		} else {
			if cap(cur.cached) < cur.activeCount {
				cur.cached = make([]broker.OptionContract, 0, cur.activeCount)
			} else {
				cur.cached = cur.cached[:0]
			}
			for _, cid := range cur.sortedOrder {
				if cur.latest[cid].valid {
					cur.cached = append(cur.cached, cur.contractAt(cid))
				}
			}
		}
		cur.dirty = false
	}

	if len(cur.cached) == 0 {
		return nil, nil
	}
	out := make([]broker.OptionContract, len(cur.cached))
	copy(out, cur.cached)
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
