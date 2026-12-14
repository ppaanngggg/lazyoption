package alpaca

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"lazyoption/internal/broker"
)

const (
	// PaperBaseURL is the Alpaca Paper Trading API base URL.
	PaperBaseURL = "https://paper-api.alpaca.markets"
	// LiveBaseURL is the Alpaca Live Trading API base URL.
	LiveBaseURL = "https://api.alpaca.markets"
	// DataBaseURL is the Alpaca Market Data API base URL.
	DataBaseURL = "https://data.alpaca.markets"
)

// Client implements broker.MarketDataProvider, broker.TradingBroker, and broker.Broker for Alpaca.
type Client struct {
	tradingBaseURL string
	dataBaseURL    string
	apiKey         string
	apiSecret      string
	httpClient     *http.Client
	nowFunc        func() time.Time
	cache          *marketDataCache
	limiter        *tokenBucket
	maxRetries     int
	retryBaseDelay time.Duration
}

var (
	_ broker.MarketDataProvider         = (*Client)(nil)
	_ broker.TradingBroker              = (*Client)(nil)
	_ broker.Broker                     = (*Client)(nil)
	_ broker.UnderlyingSnapshotProvider = (*Client)(nil)
	_ broker.ORBProvider                = (*Client)(nil)
	_ broker.OptionContractLookup       = (*Client)(nil)
	_ broker.PennyProgramProvider       = (*Client)(nil)
)

var (
	alpacaNYOnce sync.Once
	alpacaNYLoc  *time.Location
)

func alpacaNYLocation() *time.Location {
	alpacaNYOnce.Do(func() {
		loc, err := time.LoadLocation("America/New_York")
		if err != nil {
			loc = time.FixedZone("EST", -5*3600)
		}
		alpacaNYLoc = loc
	})
	return alpacaNYLoc
}

// NewClient creates an Alpaca API client for "sandbox" (paper) or "production" (live).
func NewClient(env, apiKey, apiSecret string) *Client {
	tradingURL := PaperBaseURL
	if strings.EqualFold(strings.TrimSpace(env), "production") {
		tradingURL = LiveBaseURL
	}
	return &Client{
		tradingBaseURL: tradingURL,
		dataBaseURL:    DataBaseURL,
		apiKey:         strings.TrimSpace(apiKey),
		apiSecret:      strings.TrimSpace(apiSecret),
		httpClient:     &http.Client{Timeout: 15 * time.Second},
		nowFunc:        time.Now,
		cache:          newMarketDataCache(),
		limiter:        newTokenBucket(defaultRatePerSec, defaultRateBurst),
		maxRetries:     2,
		retryBaseDelay: 250 * time.Millisecond,
	}
}

// NewClientWithBaseURLs creates an Alpaca client with custom base URLs (intended for tests).
func NewClientWithBaseURLs(tradingURL, dataURL, apiKey, apiSecret string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{
		tradingBaseURL: strings.TrimRight(tradingURL, "/"),
		dataBaseURL:    strings.TrimRight(dataURL, "/"),
		apiKey:         strings.TrimSpace(apiKey),
		apiSecret:      strings.TrimSpace(apiSecret),
		httpClient:     hc,
		nowFunc:        time.Now,
		cache:          newMarketDataCache(),
		limiter:        nil,
		maxRetries:     2,
		retryBaseDelay: 5 * time.Millisecond,
	}
}

// Name returns the provider identifier ("alpaca").
func (c *Client) Name() string {
	return "alpaca"
}

type apiError struct {
	Status int
	Body   string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("alpaca error (%d): %s", e.Status, e.Body)
}

func (c *Client) doRequest(ctx context.Context, method, fullURL string, body io.Reader) ([]byte, error) {
	// Only retry idempotent GET requests on 429 / 5xx; never blindly retry POST/PATCH/DELETE.
	attempts := 1
	if method == http.MethodGet && c.maxRetries > 0 {
		attempts += c.maxRetries
	}

	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if err := c.limiter.Wait(ctx); err != nil {
			return nil, err
		}

		req, err := http.NewRequestWithContext(ctx, method, fullURL, body)
		if err != nil {
			return nil, err
		}
		req.Header.Set("APCA-API-KEY-ID", c.apiKey)
		req.Header.Set("APCA-API-SECRET-KEY", c.apiSecret)
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			if attempt+1 < attempts && ctx.Err() == nil {
				if err := sleepWithContext(ctx, c.backoffDelay(attempt, "")); err != nil {
					return nil, err
				}
				continue
			}
			return nil, err
		}

		respBody, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}

		if resp.StatusCode < 400 {
			return respBody, nil
		}

		lastErr = &apiError{
			Status: resp.StatusCode,
			Body:   strings.TrimSpace(string(respBody)),
		}
		if attempt+1 < attempts && isRetryableHTTPStatus(resp.StatusCode) {
			if err := sleepWithContext(ctx, c.backoffDelay(attempt, resp.Header.Get("Retry-After"))); err != nil {
				return nil, err
			}
			continue
		}
		return nil, lastErr
	}
	return nil, lastErr
}

func isRetryableHTTPStatus(code int) bool {
	return code == http.StatusTooManyRequests ||
		code == http.StatusInternalServerError ||
		code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable ||
		code == http.StatusGatewayTimeout
}

func (c *Client) backoffDelay(attempt int, retryAfterHeader string) time.Duration {
	if s := strings.TrimSpace(retryAfterHeader); s != "" {
		if secs, err := strconv.Atoi(s); err == nil && secs > 0 {
			d := time.Duration(secs) * time.Second
			if d > 5*time.Second {
				d = 5 * time.Second
			}
			return d
		}
	}
	base := c.retryBaseDelay
	if base <= 0 {
		base = 250 * time.Millisecond
	}
	return base * time.Duration(1<<attempt)
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// --- TradingBroker: Balances, Positions, Orders ---

type alpacaAccount struct {
	Equity             string `json:"equity"`
	LastEquity         string `json:"last_equity"`
	Cash               string `json:"cash"`
	BuyingPower        string `json:"buying_power"`
	OptionsBuyingPower string `json:"options_buying_power"`
	LongMarketValue    string `json:"long_market_value"`
	ShortMarketValue   string `json:"short_market_value"`
}

// GetBalances fetches equity, cash, and options buying power via GET /v2/account.
func (c *Client) GetBalances(ctx context.Context, _ string) (broker.Balance, error) {
	raw, err := c.doRequest(ctx, http.MethodGet, c.tradingBaseURL+"/v2/account", nil)
	if err != nil {
		return broker.Balance{}, err
	}
	var acct alpacaAccount
	if err := json.Unmarshal(raw, &acct); err != nil {
		return broker.Balance{}, fmt.Errorf("decode alpaca account: %w", err)
	}

	equity := parseFloat(acct.Equity)
	lastEquity := parseFloat(acct.LastEquity)
	cash := parseFloat(acct.Cash)
	optionBP := parseFloat(acct.OptionsBuyingPower)
	if optionBP <= 0 {
		optionBP = parseFloat(acct.BuyingPower)
	}
	marketValue := parseFloat(acct.LongMarketValue) + parseFloat(acct.ShortMarketValue)
	var unrealizedPL float64
	if lastEquity > 0 {
		unrealizedPL = equity - lastEquity
	}

	return broker.Balance{
		TotalEquity:  equity,
		TotalCash:    cash,
		OptionBP:     optionBP,
		MarketValue:  marketValue,
		UnrealizedPL: unrealizedPL,
	}, nil
}

type alpacaPosition struct {
	Symbol    string `json:"symbol"`
	Qty       string `json:"qty"`
	CostBasis string `json:"cost_basis"`
}

// GetPositions fetches open equity and option positions via GET /v2/positions.
func (c *Client) GetPositions(ctx context.Context, _ string) ([]broker.Position, error) {
	raw, err := c.doRequest(ctx, http.MethodGet, c.tradingBaseURL+"/v2/positions", nil)
	if err != nil {
		return nil, err
	}
	var items []alpacaPosition
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("decode alpaca positions: %w", err)
	}
	out := make([]broker.Position, 0, len(items))
	for _, it := range items {
		out = append(out, broker.Position{
			Symbol:    strings.TrimSpace(it.Symbol),
			Quantity:  parseFloat(it.Qty),
			CostBasis: parseFloat(it.CostBasis),
		})
	}
	return out, nil
}

// --- MarketDataProvider: Quotes, Expirations, Option Chains ---

type stockSnapshot struct {
	LatestTrade *struct {
		P float64 `json:"p"`
	} `json:"latestTrade"`
	LatestQuote *struct {
		BP float64 `json:"bp"`
		AP float64 `json:"ap"`
	} `json:"latestQuote"`
	DailyBar *struct {
		O  float64 `json:"o"`
		C  float64 `json:"c"`
		VW float64 `json:"vw"`
	} `json:"dailyBar"`
	PrevDailyBar *struct {
		C float64 `json:"c"`
	} `json:"prevDailyBar"`
}

// GetUnderlyingSnapshots fetches price, session open, prior close, and cumulative VWAP
// via GET /v2/stocks/snapshots (falling back to feed=iex on 403) with per-symbol short-TTL caching.
func (c *Client) GetUnderlyingSnapshots(ctx context.Context, symbols []string) (map[string]broker.UnderlyingSnapshot, error) {
	cleaned := make([]string, 0, len(symbols))
	seen := make(map[string]struct{}, len(symbols))
	for _, s := range symbols {
		u := strings.ToUpper(strings.TrimSpace(s))
		if u == "" {
			continue
		}
		if _, ok := seen[u]; ok {
			continue
		}
		seen[u] = struct{}{}
		cleaned = append(cleaned, u)
	}
	if len(cleaned) == 0 {
		return map[string]broker.UnderlyingSnapshot{}, nil
	}

	now := c.nowFunc()
	out := make(map[string]broker.UnderlyingSnapshot, len(cleaned))
	var missing []string

	if c.cache != nil && c.cache.snapshotTTL > 0 {
		c.cache.mu.RLock()
		for _, sym := range cleaned {
			if entry, ok := c.cache.snapshots[sym]; ok && now.Before(entry.expiresAt) {
				out[sym] = entry.snap
			} else {
				missing = append(missing, sym)
			}
		}
		c.cache.mu.RUnlock()
	} else {
		missing = cleaned
	}

	if len(missing) == 0 {
		return out, nil
	}

	sort.Strings(missing)
	flightKey := "snap:" + strings.Join(missing, ",")
	fetchFn := func() (any, error) {
		raw, err := c.fetchStockSnapshots(ctx, missing, "")
		if err != nil {
			if aErr, ok := err.(*apiError); ok && aErr.Status == http.StatusForbidden {
				raw, err = c.fetchStockSnapshots(ctx, missing, "iex")
			}
			if err != nil {
				return nil, err
			}
		}

		var snapshots map[string]stockSnapshot
		if err := json.Unmarshal(raw, &snapshots); err != nil {
			return nil, fmt.Errorf("decode alpaca stock snapshots: %w", err)
		}

		fetched := make(map[string]broker.UnderlyingSnapshot, len(snapshots))
		for sym, snap := range snapshots {
			normSym := strings.ToUpper(strings.TrimSpace(sym))
			px := extractStockPrice(snap)
			var sessOpen, priorClose, vwap float64
			if snap.DailyBar != nil {
				sessOpen = snap.DailyBar.O
				vwap = snap.DailyBar.VW
			}
			if snap.PrevDailyBar != nil {
				priorClose = snap.PrevDailyBar.C
			}
			if px > 0 || sessOpen > 0 || priorClose > 0 || vwap > 0 {
				fetched[normSym] = broker.UnderlyingSnapshot{
					Price:       px,
					SessionOpen: sessOpen,
					PriorClose:  priorClose,
					VWAP:        vwap,
				}
			}
		}

		if c.cache != nil && c.cache.snapshotTTL > 0 {
			exp := c.nowFunc().Add(c.cache.snapshotTTL)
			c.cache.mu.Lock()
			for sym, v := range fetched {
				c.cache.snapshots[sym] = cachedSnapshot{snap: v, expiresAt: exp}
			}
			c.cache.mu.Unlock()
		}
		return fetched, nil
	}

	var (
		val any
		err error
	)
	if c.cache != nil {
		val, err = c.cache.flights.Do(flightKey, fetchFn)
	} else {
		val, err = fetchFn()
	}
	if err != nil {
		return nil, err
	}
	for sym, v := range val.(map[string]broker.UnderlyingSnapshot) {
		out[sym] = v
	}
	return out, nil
}

// GetQuotes fetches latest underlying prices via GetUnderlyingSnapshots.
func (c *Client) GetQuotes(ctx context.Context, symbols []string) (map[string]float64, error) {
	snaps, err := c.GetUnderlyingSnapshots(ctx, symbols)
	if err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(snaps))
	for sym, snap := range snaps {
		if snap.Price > 0 {
			out[sym] = snap.Price
		}
	}
	return out, nil
}

func (c *Client) fetchStockSnapshots(ctx context.Context, symbols []string, feed string) ([]byte, error) {
	q := url.Values{}
	q.Set("symbols", strings.Join(symbols, ","))
	if feed != "" {
		q.Set("feed", feed)
	}
	return c.doRequest(ctx, http.MethodGet, c.dataBaseURL+"/v2/stocks/snapshots?"+q.Encode(), nil)
}

func extractStockPrice(snap stockSnapshot) float64 {
	if snap.LatestTrade != nil && snap.LatestTrade.P > 0 {
		return snap.LatestTrade.P
	}
	if snap.LatestQuote != nil && snap.LatestQuote.BP > 0 && snap.LatestQuote.AP > 0 {
		return (snap.LatestQuote.BP + snap.LatestQuote.AP) / 2.0
	}
	if snap.DailyBar != nil && snap.DailyBar.C > 0 {
		return snap.DailyBar.C
	}
	if snap.PrevDailyBar != nil && snap.PrevDailyBar.C > 0 {
		return snap.PrevDailyBar.C
	}
	return 0
}

type alpacaOptionContract struct {
	Symbol           string `json:"symbol"`
	UnderlyingSymbol string `json:"underlying_symbol"`
	Type             string `json:"type"`
	StrikePrice      string `json:"strike_price"`
	ExpirationDate   string `json:"expiration_date"`
	OpenInterest     string `json:"open_interest"`
	ClosePrice       string `json:"close_price"`
	PPInd            bool   `json:"ppind"`
}

type optionContractsResponse struct {
	OptionContracts []alpacaOptionContract `json:"option_contracts"`
	NextPageToken   *string                `json:"next_page_token"`
}

const maxOptionPages = 20

// IsPennyProgram reports whether symbol participates in the OCC Penny Interval Program
// based on cached /v2/options/contracts ppind metadata.
func (c *Client) IsPennyProgram(symbol string) (bool, bool) {
	return c.cache.getPenny(symbol)
}

// GetExpirations returns sorted unique option expiration dates (YYYY-MM-DD) for symbol within the next 365 days (US Eastern).
func (c *Client) GetExpirations(ctx context.Context, symbol string) ([]string, error) {
	sym := strings.ToUpper(strings.TrimSpace(symbol))
	now := c.nowFunc()

	if c.cache != nil && c.cache.expirationsTTL > 0 {
		c.cache.mu.RLock()
		if entry, ok := c.cache.expirations[sym]; ok && now.Before(entry.expiresAt) {
			out := slices.Clone(entry.dates)
			c.cache.mu.RUnlock()
			return out, nil
		}
		c.cache.mu.RUnlock()
	}

	fetchFn := func() (any, error) {
		nowET := c.nowFunc().In(alpacaNYLocation())
		today := nowET.Format("2006-01-02")
		maxDate := nowET.AddDate(1, 0, 0).Format("2006-01-02")

		contracts, err := c.fetchOptionContracts(ctx, sym, "", today, maxDate)
		if err != nil {
			return nil, err
		}

		seen := make(map[string]struct{})
		out := make([]string, 0)
		for _, ct := range contracts {
			if ct.PPInd {
				c.cache.setPenny(sym, true)
			} else if _, known := c.cache.getPenny(sym); !known {
				c.cache.setPenny(sym, false)
			}
			exp := strings.TrimSpace(ct.ExpirationDate)
			if exp == "" {
				continue
			}
			if _, ok := seen[exp]; !ok {
				seen[exp] = struct{}{}
				out = append(out, exp)
			}
		}
		sort.Strings(out)

		if c.cache != nil && c.cache.expirationsTTL > 0 {
			c.cache.mu.Lock()
			c.cache.expirations[sym] = cachedExpirations{
				dates:     slices.Clone(out),
				expiresAt: c.nowFunc().Add(c.cache.expirationsTTL),
			}
			c.cache.mu.Unlock()
		}
		return out, nil
	}

	var (
		val any
		err error
	)
	if c.cache != nil {
		val, err = c.cache.flights.Do("exp:"+sym, fetchFn)
	} else {
		val, err = fetchFn()
	}
	if err != nil {
		return nil, err
	}
	return slices.Clone(val.([]string)), nil
}

type optionSnapshot struct {
	LatestQuote *struct {
		BP float64 `json:"bp"`
		AP float64 `json:"ap"`
		BS uint32  `json:"bs"`
		AS uint32  `json:"as"`
	} `json:"latestQuote"`
	LatestTrade *struct {
		P float64 `json:"p"`
		S int64   `json:"s"`
	} `json:"latestTrade"`
}

type optionSnapshotsResponse struct {
	Snapshots     map[string]optionSnapshot `json:"snapshots"`
	NextPageToken *string                   `json:"next_page_token"`
}

// GetOptionChain fetches active option contracts and raw quotes for symbol & expiration.
// Greeks and IV are intentionally left zeroed so LazyOption computes them locally via Black-Scholes.
func (c *Client) GetOptionChain(ctx context.Context, symbol, expiration string) ([]broker.OptionContract, error) {
	sym := strings.ToUpper(strings.TrimSpace(symbol))
	exp := strings.TrimSpace(expiration)
	cacheKey := sym + "|" + exp
	now := c.nowFunc()

	if c.cache != nil && c.cache.chainTTL > 0 {
		c.cache.mu.RLock()
		if entry, ok := c.cache.chains[cacheKey]; ok && now.Before(entry.expiresAt) {
			out := slices.Clone(entry.contracts)
			c.cache.mu.RUnlock()
			return out, nil
		}
		c.cache.mu.RUnlock()
	}

	fetchFn := func() (any, error) {
		contracts, err := c.fetchOptionContracts(ctx, sym, exp, "", "")
		if err != nil {
			return nil, err
		}
		if len(contracts) == 0 {
			return []broker.OptionContract{}, nil
		}

		snaps, err := c.fetchOptionSnapshots(ctx, sym, exp)
		if err != nil {
			return nil, err
		}

		out := make([]broker.OptionContract, 0, len(contracts))
		for _, ct := range contracts {
			occ := normalizeOCCSymbol(ct.Symbol)
			if occ == "" {
				continue
			}
			underlying := strings.ToUpper(strings.TrimSpace(ct.UnderlyingSymbol))
			if underlying == "" {
				underlying = sym
			}
			if ct.PPInd {
				c.cache.setPenny(underlying, true)
			} else if _, known := c.cache.getPenny(underlying); !known {
				c.cache.setPenny(underlying, false)
			}
			optType := strings.ToLower(strings.TrimSpace(ct.Type))
			strike := parseFloat(ct.StrikePrice)
			oi, _ := strconv.ParseInt(strings.TrimSpace(ct.OpenInterest), 10, 64)

			var bid, ask, last float64
			var bidSz, askSz uint32
			var vol int64
			if snap, ok := snaps[occ]; ok {
				if snap.LatestQuote != nil {
					bid = snap.LatestQuote.BP
					ask = snap.LatestQuote.AP
					bidSz = snap.LatestQuote.BS
					askSz = snap.LatestQuote.AS
				}
				if snap.LatestTrade != nil {
					last = snap.LatestTrade.P
					vol = snap.LatestTrade.S
				}
			}
			if last <= 0 {
				last = parseFloat(ct.ClosePrice)
			}

			out = append(out, broker.OptionContract{
				Symbol:         occ,
				Underlying:     underlying,
				OptionType:     optType,
				Strike:         strike,
				ExpirationDate: strings.TrimSpace(ct.ExpirationDate),
				Bid:            bid,
				Ask:            ask,
				BidSize:        bidSz,
				AskSize:        askSz,
				Last:           last,
				Volume:         vol,
				OpenInterest:   oi,
				PennyProgram:   ct.PPInd,
			})
		}

		if c.cache != nil && c.cache.chainTTL > 0 {
			c.cache.mu.Lock()
			c.cache.chains[cacheKey] = cachedChain{
				contracts: slices.Clone(out),
				expiresAt: c.nowFunc().Add(c.cache.chainTTL),
			}
			c.cache.mu.Unlock()
		}
		return out, nil
	}

	var (
		val any
		err error
	)
	if c.cache != nil {
		val, err = c.cache.flights.Do("chain:"+cacheKey, fetchFn)
	} else {
		val, err = fetchFn()
	}
	if err != nil {
		return nil, err
	}
	return slices.Clone(val.([]broker.OptionContract)), nil
}

// GetOptionContracts fetches latest quotes for specific OCC option contract symbols via
// GET /v1beta1/options/snapshots?symbols=... (checking unexpired chain & contract caches first).
func (c *Client) GetOptionContracts(ctx context.Context, symbol, expiration string, contractSymbols []string) ([]broker.OptionContract, error) {
	cleaned := make([]string, 0, len(contractSymbols))
	seen := make(map[string]struct{}, len(contractSymbols))
	for _, s := range contractSymbols {
		occ := normalizeOCCSymbol(s)
		if occ == "" {
			continue
		}
		if _, ok := seen[occ]; ok {
			continue
		}
		seen[occ] = struct{}{}
		cleaned = append(cleaned, occ)
	}
	if len(cleaned) == 0 {
		return []broker.OptionContract{}, nil
	}

	now := c.nowFunc()
	found := make(map[string]broker.OptionContract, len(cleaned))
	var missing []string

	if c.cache != nil {
		sym := strings.ToUpper(strings.TrimSpace(symbol))
		exp := strings.TrimSpace(expiration)
		c.cache.mu.RLock()
		// 1. Prefer an unexpired full-chain cache entry if available.
		if sym != "" && exp != "" {
			if chainEntry, ok := c.cache.chains[sym+"|"+exp]; ok && now.Before(chainEntry.expiresAt) {
				bySym := make(map[string]broker.OptionContract, len(chainEntry.contracts))
				for _, ct := range chainEntry.contracts {
					bySym[ct.Symbol] = ct
				}
				for _, occ := range cleaned {
					if ct, ok := bySym[occ]; ok {
						found[occ] = ct
					}
				}
			}
		}
		// 2. Check per-contract short-TTL cache for any remaining symbols.
		for _, occ := range cleaned {
			if _, ok := found[occ]; ok {
				continue
			}
			if c.cache.contractsTTL > 0 {
				if entry, ok := c.cache.optionContracts[occ]; ok && now.Before(entry.expiresAt) {
					found[occ] = entry.contract
					continue
				}
			}
			missing = append(missing, occ)
		}
		c.cache.mu.RUnlock()
	} else {
		missing = cleaned
	}

	if len(missing) > 0 {
		sort.Strings(missing)
		flightKey := "contracts:" + strings.Join(missing, ",")
		fetchFn := func() (any, error) {
			fetched := make(map[string]broker.OptionContract, len(missing))
			const chunkSize = 100
			for start := 0; start < len(missing); start += chunkSize {
				end := start + chunkSize
				if end > len(missing) {
					end = len(missing)
				}
				q := url.Values{}
				q.Set("symbols", strings.Join(missing[start:end], ","))
				endpoint := fmt.Sprintf("%s/v1beta1/options/snapshots?%s", c.dataBaseURL, q.Encode())
				raw, err := c.doRequest(ctx, http.MethodGet, endpoint, nil)
				if err != nil {
					return nil, err
				}
				var resp optionSnapshotsResponse
				if err := json.Unmarshal(raw, &resp); err != nil {
					return nil, fmt.Errorf("decode alpaca option contract snapshots: %w", err)
				}
				for k, snap := range resp.Snapshots {
					occ := normalizeOCCSymbol(k)
					if occ == "" {
						continue
					}
					und, expDate, optType, strike, pErr := parseOCCSymbol(occ)
					if pErr != nil {
						und = strings.ToUpper(strings.TrimSpace(symbol))
						expDate = strings.TrimSpace(expiration)
					}
					var bid, ask, last float64
					var bidSz, askSz uint32
					var vol int64
					if snap.LatestQuote != nil {
						bid = snap.LatestQuote.BP
						ask = snap.LatestQuote.AP
						bidSz = snap.LatestQuote.BS
						askSz = snap.LatestQuote.AS
					}
					if snap.LatestTrade != nil {
						last = snap.LatestTrade.P
						vol = snap.LatestTrade.S
					}
					isPenny, _ := c.cache.getPenny(und)
					fetched[occ] = broker.OptionContract{
						Symbol:         occ,
						Underlying:     und,
						OptionType:     optType,
						Strike:         strike,
						ExpirationDate: expDate,
						Bid:            bid,
						Ask:            ask,
						BidSize:        bidSz,
						AskSize:        askSz,
						Last:           last,
						Volume:         vol,
						PennyProgram:   isPenny,
					}
				}
			}
			if c.cache != nil && c.cache.contractsTTL > 0 {
				expAt := c.nowFunc().Add(c.cache.contractsTTL)
				c.cache.mu.Lock()
				for occ, ct := range fetched {
					c.cache.optionContracts[occ] = cachedOptionQuote{contract: ct, expiresAt: expAt}
				}
				c.cache.mu.Unlock()
			}
			return fetched, nil
		}

		var (
			val any
			err error
		)
		if c.cache != nil {
			val, err = c.cache.flights.Do(flightKey, fetchFn)
		} else {
			val, err = fetchFn()
		}
		if err != nil {
			return nil, err
		}
		for occ, ct := range val.(map[string]broker.OptionContract) {
			found[occ] = ct
		}
	}

	out := make([]broker.OptionContract, 0, len(found))
	for _, occ := range cleaned {
		if ct, ok := found[occ]; ok {
			out = append(out, ct)
		}
	}
	return out, nil
}

type stockBarItem struct {
	T string  `json:"t"`
	O float64 `json:"o"`
	H float64 `json:"h"`
	L float64 `json:"l"`
	C float64 `json:"c"`
	V int64   `json:"v"`
}

type stockBarsResponse struct {
	Bars          []stockBarItem `json:"bars"`
	NextPageToken *string        `json:"next_page_token"`
}

// GetORBRange fetches (and permanently caches per trading day & window) the Opening Range High/Low
// over [sessionOpen, sessionOpen + windowMin) via GET /v2/stocks/{symbol}/bars?timeframe=1Min.
func (c *Client) GetORBRange(ctx context.Context, symbol string, sessionOpen time.Time, windowMin int) (broker.ORBRange, error) {
	sym := strings.ToUpper(strings.TrimSpace(symbol))
	if windowMin <= 0 {
		windowMin = 30
	}
	end := sessionOpen.Add(time.Duration(windowMin) * time.Minute)
	if c.nowFunc().Before(end) {
		return broker.ORBRange{Ready: false}, nil
	}

	dateKey := sessionOpen.In(alpacaNYLocation()).Format("2006-01-02")
	cacheKey := fmt.Sprintf("%s|%s|%d", sym, dateKey, windowMin)

	if c.cache != nil {
		c.cache.mu.RLock()
		if rng, ok := c.cache.orb[cacheKey]; ok {
			c.cache.mu.RUnlock()
			return rng, nil
		}
		c.cache.mu.RUnlock()
	}

	fetchFn := func() (any, error) {
		bars, err := c.fetchStockBars(ctx, sym, sessionOpen, end, "")
		if err != nil {
			if aErr, ok := err.(*apiError); ok && aErr.Status == http.StatusForbidden {
				bars, err = c.fetchStockBars(ctx, sym, sessionOpen, end, "iex")
			}
			if err != nil {
				return nil, err
			}
		}

		high := -math.MaxFloat64
		low := math.MaxFloat64
		count := 0
		for _, b := range bars {
			ts, pErr := time.Parse(time.RFC3339, b.T)
			if pErr == nil {
				if ts.Before(sessionOpen) || !ts.Before(end) {
					continue
				}
			}
			if b.H > high {
				high = b.H
			}
			if b.L < low {
				low = b.L
			}
			count++
		}
		if count == 0 {
			return broker.ORBRange{Ready: false}, nil
		}
		rng := broker.ORBRange{High: high, Low: low, Ready: true}
		if c.cache != nil {
			c.cache.mu.Lock()
			c.cache.orb[cacheKey] = rng
			c.cache.mu.Unlock()
		}
		return rng, nil
	}

	var (
		val any
		err error
	)
	if c.cache != nil {
		val, err = c.cache.flights.Do("orb:"+cacheKey, fetchFn)
	} else {
		val, err = fetchFn()
	}
	if err != nil {
		return broker.ORBRange{}, err
	}
	return val.(broker.ORBRange), nil
}

func (c *Client) fetchStockBars(ctx context.Context, symbol string, start, end time.Time, feed string) ([]stockBarItem, error) {
	q := url.Values{}
	q.Set("timeframe", "1Min")
	q.Set("start", start.UTC().Format(time.RFC3339))
	// Alpaca bars `end` is inclusive on bar start timestamps; subtract 1s so [start, end) excludes the bar starting at `end`.
	q.Set("end", end.Add(-time.Second).UTC().Format(time.RFC3339))
	q.Set("limit", "1000")
	if feed != "" {
		q.Set("feed", feed)
	}
	endpoint := fmt.Sprintf("%s/v2/stocks/%s/bars?%s", c.dataBaseURL, url.PathEscape(symbol), q.Encode())
	raw, err := c.doRequest(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	var resp stockBarsResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("decode alpaca stock bars: %w", err)
	}
	return resp.Bars, nil
}

func (c *Client) fetchOptionContracts(ctx context.Context, symbol, exactExp, expGTE, expLTE string) ([]alpacaOptionContract, error) {
	var all []alpacaOptionContract
	pageToken := ""
	for page := 0; page < maxOptionPages; page++ {
		q := url.Values{}
		q.Set("underlying_symbols", symbol)
		q.Set("status", "active")
		q.Set("limit", "1000")
		if exactExp != "" {
			q.Set("expiration_date", exactExp)
		} else {
			if expGTE != "" {
				q.Set("expiration_date_gte", expGTE)
			}
			if expLTE != "" {
				q.Set("expiration_date_lte", expLTE)
			}
		}
		if pageToken != "" {
			q.Set("page_token", pageToken)
		}

		raw, err := c.doRequest(ctx, http.MethodGet, c.tradingBaseURL+"/v2/options/contracts?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		var resp optionContractsResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, fmt.Errorf("decode alpaca option contracts: %w", err)
		}
		all = append(all, resp.OptionContracts...)
		if resp.NextPageToken == nil || strings.TrimSpace(*resp.NextPageToken) == "" {
			break
		}
		pageToken = strings.TrimSpace(*resp.NextPageToken)
	}
	return all, nil
}

func (c *Client) fetchOptionSnapshots(ctx context.Context, symbol, exactExp string) (map[string]optionSnapshot, error) {
	out := make(map[string]optionSnapshot)
	pageToken := ""
	for page := 0; page < maxOptionPages; page++ {
		q := url.Values{}
		q.Set("limit", "1000")
		if exactExp != "" {
			q.Set("expiration_date", exactExp)
		}
		if pageToken != "" {
			q.Set("page_token", pageToken)
		}

		endpoint := fmt.Sprintf("%s/v1beta1/options/snapshots/%s?%s", c.dataBaseURL, url.PathEscape(symbol), q.Encode())
		raw, err := c.doRequest(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		var resp optionSnapshotsResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, fmt.Errorf("decode alpaca option snapshots: %w", err)
		}
		for k, v := range resp.Snapshots {
			norm := normalizeOCCSymbol(k)
			if norm != "" {
				out[norm] = v
			}
		}
		if resp.NextPageToken == nil || strings.TrimSpace(*resp.NextPageToken) == "" {
			break
		}
		pageToken = strings.TrimSpace(*resp.NextPageToken)
	}
	return out, nil
}

// --- TradingBroker: Order Execution ---

type alpacaMlegLeg struct {
	Symbol         string `json:"symbol"`
	Side           string `json:"side"`
	RatioQty       string `json:"ratio_qty"`
	PositionIntent string `json:"position_intent"`
}

type alpacaOrderRequest struct {
	Symbol         string          `json:"symbol,omitempty"`
	Qty            string          `json:"qty"`
	Side           string          `json:"side,omitempty"`
	PositionIntent string          `json:"position_intent,omitempty"`
	Type           string          `json:"type"`
	TimeInForce    string          `json:"time_in_force"`
	LimitPrice     string          `json:"limit_price,omitempty"`
	OrderClass     string          `json:"order_class,omitempty"`
	ClientOrderID  string          `json:"client_order_id,omitempty"`
	Legs           []alpacaMlegLeg `json:"legs,omitempty"`
}

type alpacaOrderResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// PlaceOrder submits a single-leg or multi-leg (order_class="mleg") options order via POST /v2/orders.
func (c *Client) PlaceOrder(ctx context.Context, _ string, req broker.OrderRequest) (broker.OrderResponse, error) {
	if len(req.Legs) == 0 {
		return broker.OrderResponse{}, fmt.Errorf("alpaca PlaceOrder requires at least 1 leg")
	}

	orderType := "limit"
	if strings.EqualFold(strings.TrimSpace(req.OrderType), "market") {
		orderType = "market"
	}
	tif := "day"
	if strings.EqualFold(strings.TrimSpace(req.Duration), "gtc") {
		tif = "gtc"
	}

	var clientOrderID string
	if tag := strings.TrimSpace(req.Tag); tag != "" {
		clientOrderID = tag
		if len(clientOrderID) > 48 {
			clientOrderID = clientOrderID[:48]
		}
	}

	var payload alpacaOrderRequest
	if len(req.Legs) == 1 {
		leg := req.Legs[0]
		qty := leg.Quantity
		if qty < 1 {
			qty = 1
		}
		side, intent := mapLegSideAndIntent(leg.Action)
		payload = alpacaOrderRequest{
			Symbol:         normalizeOCCSymbol(leg.OptionSymbol),
			Qty:            strconv.Itoa(qty),
			Side:           side,
			PositionIntent: intent,
			Type:           orderType,
			TimeInForce:    tif,
			ClientOrderID:  clientOrderID,
		}
		if orderType == "limit" {
			payload.LimitPrice = fmt.Sprintf("%.2f", math.Abs(req.Price))
		}
	} else {
		rootQty := req.Legs[0].Quantity
		if rootQty < 1 {
			rootQty = 1
		}
		for _, l := range req.Legs[1:] {
			q := l.Quantity
			if q < 1 {
				q = 1
			}
			rootQty = gcd(rootQty, q)
		}
		if rootQty < 1 {
			rootQty = 1
		}

		legs := make([]alpacaMlegLeg, 0, len(req.Legs))
		for _, l := range req.Legs {
			q := l.Quantity
			if q < 1 {
				q = 1
			}
			side, intent := mapLegSideAndIntent(l.Action)
			legs = append(legs, alpacaMlegLeg{
				Symbol:         normalizeOCCSymbol(l.OptionSymbol),
				Side:           side,
				RatioQty:       strconv.Itoa(q / rootQty),
				PositionIntent: intent,
			})
		}

		payload = alpacaOrderRequest{
			OrderClass:    "mleg",
			Qty:           strconv.Itoa(rootQty),
			Type:          orderType,
			TimeInForce:   "day",
			ClientOrderID: clientOrderID,
			Legs:          legs,
		}
		if orderType == "limit" {
			// Alpaca mleg net limit_price: negative = net credit, positive = net debit.
			price := math.Abs(req.Price)
			if strings.EqualFold(strings.TrimSpace(req.OrderType), "credit") {
				price = -price
			}
			payload.LimitPrice = fmt.Sprintf("%.2f", price)
		}
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return broker.OrderResponse{}, fmt.Errorf("marshal alpaca order: %w", err)
	}
	raw, err := c.doRequest(ctx, http.MethodPost, c.tradingBaseURL+"/v2/orders", bytes.NewReader(bodyBytes))
	if err != nil {
		return broker.OrderResponse{}, err
	}
	var resp alpacaOrderResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return broker.OrderResponse{}, fmt.Errorf("decode alpaca place order: %w", err)
	}
	if strings.TrimSpace(resp.ID) == "" {
		return broker.OrderResponse{}, fmt.Errorf("alpaca place order returned empty order id: %s", strings.TrimSpace(string(raw)))
	}
	return broker.OrderResponse{
		ID:     resp.ID,
		Status: normalizeAlpacaStatus(resp.Status),
	}, nil
}

type alpacaOrder struct {
	ID             string        `json:"id"`
	ClientOrderID  string        `json:"client_order_id"`
	OrderClass     string        `json:"order_class"`
	Symbol         string        `json:"symbol"`
	Side           string        `json:"side"`
	Qty            string        `json:"qty"`
	FilledQty      string        `json:"filled_qty"`
	Type           string        `json:"type"`
	TimeInForce    string        `json:"time_in_force"`
	LimitPrice     *string       `json:"limit_price"`
	FilledAvgPrice *string       `json:"filled_avg_price"`
	Status         string        `json:"status"`
	ReplacedBy     *string       `json:"replaced_by"`
	CreatedAt      string        `json:"created_at"`
	UpdatedAt      string        `json:"updated_at"`
	Legs           []alpacaOrder `json:"legs"`
}

// GetOrders fetches recent orders via GET /v2/orders?status=all&limit=100&nested=true.
func (c *Client) GetOrders(ctx context.Context, _ string) ([]broker.BrokerOrder, error) {
	raw, err := c.doRequest(ctx, http.MethodGet, c.tradingBaseURL+"/v2/orders?status=all&limit=100&nested=true", nil)
	if err != nil {
		return nil, err
	}
	var items []alpacaOrder
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("decode alpaca orders: %w", err)
	}

	out := make([]broker.BrokerOrder, 0, len(items))
	for _, it := range items {
		var limitPx, fillPx float64
		if it.LimitPrice != nil {
			limitPx = math.Abs(parseFloat(*it.LimitPrice))
		}
		if it.FilledAvgPrice != nil {
			fillPx = math.Abs(parseFloat(*it.FilledAvgPrice))
		}
		optSym := ""
		if len(it.Legs) == 0 && len(it.Symbol) > 6 {
			optSym = it.Symbol
		}
		var replacedBy string
		if it.ReplacedBy != nil {
			replacedBy = strings.TrimSpace(*it.ReplacedBy)
		}
		out = append(out, broker.BrokerOrder{
			ID:              it.ID,
			Class:           it.OrderClass,
			Symbol:          it.Symbol,
			OptionSymbol:    optSym,
			Side:            it.Side,
			Quantity:        parseFloat(it.Qty),
			Type:            it.Type,
			Duration:        it.TimeInForce,
			Price:           limitPx,
			AvgFillPrice:    fillPx,
			ExecQuantity:    parseFloat(it.FilledQty),
			Status:          normalizeAlpacaStatus(it.Status),
			Tag:             it.ClientOrderID,
			ReplacedBy:      replacedBy,
			CreateDate:      it.CreatedAt,
			TransactionDate: it.UpdatedAt,
		})
	}
	return out, nil
}

// CancelOrder cancels an open order via DELETE /v2/orders/{orderID}.
func (c *Client) CancelOrder(ctx context.Context, _ string, orderID string) error {
	_, err := c.doRequest(ctx, http.MethodDelete, c.tradingBaseURL+"/v2/orders/"+url.PathEscape(strings.TrimSpace(orderID)), nil)
	return err
}

// ModifyOrder replaces an open order via PATCH /v2/orders/{orderID} and returns the new replacement order ID.
func (c *Client) ModifyOrder(ctx context.Context, _ string, orderID string, req broker.ModifyOrderRequest) (broker.OrderResponse, error) {
	tif := "day"
	if !req.MultiLeg && strings.EqualFold(strings.TrimSpace(req.Duration), "gtc") {
		tif = "gtc"
	}

	payload := struct {
		Qty         string `json:"qty,omitempty"`
		TimeInForce string `json:"time_in_force,omitempty"`
		LimitPrice  string `json:"limit_price,omitempty"`
	}{
		TimeInForce: tif,
	}
	if req.Quantity > 0 {
		payload.Qty = strconv.Itoa(req.Quantity)
	}
	if !strings.EqualFold(strings.TrimSpace(req.OrderType), "market") {
		price := math.Abs(req.Price)
		if req.MultiLeg && strings.EqualFold(strings.TrimSpace(req.OrderType), "credit") {
			price = -price
		}
		payload.LimitPrice = fmt.Sprintf("%.2f", price)
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return broker.OrderResponse{}, fmt.Errorf("marshal alpaca modify order: %w", err)
	}
	raw, err := c.doRequest(ctx, http.MethodPatch, c.tradingBaseURL+"/v2/orders/"+url.PathEscape(strings.TrimSpace(orderID)), bytes.NewReader(bodyBytes))
	if err != nil {
		return broker.OrderResponse{}, err
	}
	var resp alpacaOrderResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return broker.OrderResponse{}, fmt.Errorf("decode alpaca modify order: %w", err)
	}
	if strings.TrimSpace(resp.ID) == "" {
		return broker.OrderResponse{}, fmt.Errorf("alpaca modify order returned empty order id: %s", strings.TrimSpace(string(raw)))
	}
	return broker.OrderResponse{
		ID:     resp.ID,
		Status: normalizeAlpacaStatus(resp.Status),
	}, nil
}

func mapLegSideAndIntent(action string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "buy", "buy_to_open":
		return "buy", "buy_to_open"
	case "buy_to_close":
		return "buy", "buy_to_close"
	case "sell_to_close":
		return "sell", "sell_to_close"
	default:
		return "sell", "sell_to_open"
	}
}

func normalizeAlpacaStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "new", "accepted", "pending_new", "accepted_for_bidding", "held":
		return "open"
	case "partially_filled":
		return "partially_filled"
	case "filled":
		return "filled"
	case "pending_cancel":
		return "pending_cancel"
	case "canceled", "replaced", "done_for_day":
		return "canceled"
	case "expired":
		return "expired"
	case "rejected", "suspended":
		return "rejected"
	default:
		return strings.ToLower(strings.TrimSpace(status))
	}
}

func normalizeOCCSymbol(sym string) string {
	return strings.ReplaceAll(strings.TrimSpace(sym), " ", "")
}

func parseFloat(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return v
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	if a < 0 {
		return -a
	}
	return a
}
