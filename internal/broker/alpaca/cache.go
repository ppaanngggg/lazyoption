package alpaca

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"lazyoption/internal/broker"
)

const (
	defaultExpirationsTTL = 15 * time.Minute
	defaultChainTTL       = 20 * time.Second
	defaultSnapshotTTL    = 5 * time.Second
	defaultContractsTTL   = 5 * time.Second
	defaultRatePerSec     = 3.0
	defaultRateBurst      = 10.0
)

// sharedClientKey uniquely identifies a reusable Alpaca client instance.
type sharedClientKey struct {
	env       string
	apiKey    string
	apiSecret string
}

var (
	sharedClientsMu sync.Mutex
	sharedClients   = make(map[sharedClientKey]*Client)

	// globalPennyMu guards globalPennyBySym so separate market-data and trading Alpaca
	// Client instances share OCC Penny Interval Program (ppind) metadata across accounts.
	globalPennyMu    sync.RWMutex
	globalPennyBySym = make(map[string]bool)
)

// SharedClient returns a process-wide shared Alpaca client for the given credentials
// so Scanner, Scheduler, and OrderSupervisor share caches, singleflight deduplication,
// and rate limiting.
func SharedClient(env, apiKey, apiSecret string) *Client {
	normEnv := "sandbox"
	if strings.EqualFold(strings.TrimSpace(env), "production") {
		normEnv = "production"
	}
	key := sharedClientKey{
		env:       normEnv,
		apiKey:    strings.TrimSpace(apiKey),
		apiSecret: strings.TrimSpace(apiSecret),
	}
	sharedClientsMu.Lock()
	defer sharedClientsMu.Unlock()
	if c, ok := sharedClients[key]; ok {
		return c
	}
	c := NewClient(normEnv, key.apiKey, key.apiSecret)
	sharedClients[key] = c
	return c
}

// flightCall tracks an in-flight deduplicated call.
type flightCall struct {
	wg  sync.WaitGroup
	val any
	err error
}

// flightGroup coalesces concurrent calls with the same key (singleflight).
type flightGroup struct {
	mu    sync.Mutex
	calls map[string]*flightCall
}

func (g *flightGroup) Do(key string, fn func() (any, error)) (any, error) {
	g.mu.Lock()
	if g.calls == nil {
		g.calls = make(map[string]*flightCall)
	}
	if c, ok := g.calls[key]; ok {
		g.mu.Unlock()
		c.wg.Wait()
		return c.val, c.err
	}
	c := &flightCall{}
	c.wg.Add(1)
	g.calls[key] = c
	g.mu.Unlock()

	defer func() {
		g.mu.Lock()
		delete(g.calls, key)
		g.mu.Unlock()
		c.wg.Done()
	}()

	c.val, c.err = fn()
	return c.val, c.err
}

// tokenBucket implements a lightweight, context-aware token bucket rate limiter.
type tokenBucket struct {
	mu         sync.Mutex
	ratePerSec float64
	burst      float64
	tokens     float64
	last       time.Time
}

func newTokenBucket(ratePerSec, burst float64) *tokenBucket {
	if ratePerSec <= 0 || burst <= 0 {
		return nil
	}
	return &tokenBucket{
		ratePerSec: ratePerSec,
		burst:      burst,
		tokens:     burst,
		last:       time.Now(),
	}
}

func (tb *tokenBucket) Wait(ctx context.Context) error {
	if tb == nil {
		return nil
	}
	for {
		tb.mu.Lock()
		now := time.Now()
		elapsed := now.Sub(tb.last).Seconds()
		if elapsed > 0 {
			tb.tokens += elapsed * tb.ratePerSec
			if tb.tokens > tb.burst {
				tb.tokens = tb.burst
			}
			tb.last = now
		}
		if tb.tokens >= 1.0 {
			tb.tokens -= 1.0
			tb.mu.Unlock()
			return nil
		}
		waitSec := (1.0 - tb.tokens) / tb.ratePerSec
		tb.mu.Unlock()

		waitDur := time.Duration(waitSec * float64(time.Second))
		if waitDur < time.Millisecond {
			waitDur = time.Millisecond
		}
		timer := time.NewTimer(waitDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

type cachedExpirations struct {
	minDate   string
	maxDate   string
	dates     []string
	expiresAt time.Time
}

type cachedChain struct {
	contracts []broker.OptionContract
	expiresAt time.Time
}

type cachedSnapshot struct {
	snap      broker.UnderlyingSnapshot
	expiresAt time.Time
}

type cachedOptionQuote struct {
	contract  broker.OptionContract
	expiresAt time.Time
}

type marketDataCache struct {
	mu              sync.RWMutex
	expirationsTTL  time.Duration
	chainTTL        time.Duration
	snapshotTTL     time.Duration
	contractsTTL    time.Duration
	expirations     map[string][]cachedExpirations
	chains          map[string]cachedChain
	snapshots       map[string]cachedSnapshot
	optionContracts map[string]cachedOptionQuote
	orb             map[string]broker.ORBRange
	pennyBySym      map[string]bool
	lastIndexSpot   map[string]float64
	flights         flightGroup
}

func newMarketDataCache() *marketDataCache {
	return &marketDataCache{
		expirationsTTL:  defaultExpirationsTTL,
		chainTTL:        defaultChainTTL,
		snapshotTTL:     defaultSnapshotTTL,
		contractsTTL:    defaultContractsTTL,
		expirations:     make(map[string][]cachedExpirations),
		chains:          make(map[string]cachedChain),
		snapshots:       make(map[string]cachedSnapshot),
		optionContracts: make(map[string]cachedOptionQuote),
		orb:             make(map[string]broker.ORBRange),
		pennyBySym:      make(map[string]bool),
		lastIndexSpot:   make(map[string]float64),
	}
}

func (m *marketDataCache) setPenny(sym string, isPenny bool) {
	norm := strings.ToUpper(strings.TrimSpace(sym))
	if norm == "" {
		return
	}
	if m != nil {
		m.mu.Lock()
		m.pennyBySym[norm] = isPenny
		m.mu.Unlock()
	}
	globalPennyMu.Lock()
	globalPennyBySym[norm] = isPenny
	globalPennyMu.Unlock()
}

func (m *marketDataCache) getPenny(sym string) (bool, bool) {
	norm := strings.ToUpper(strings.TrimSpace(sym))
	if norm == "" {
		return false, false
	}
	if m != nil {
		m.mu.RLock()
		v, ok := m.pennyBySym[norm]
		m.mu.RUnlock()
		if ok {
			return v, true
		}
	}
	globalPennyMu.RLock()
	v, ok := globalPennyBySym[norm]
	globalPennyMu.RUnlock()
	return v, ok
}

// parseOCCSymbol decodes a normalized OCC option symbol (e.g. "SPY261218P00580000")
// into underlying, expiration (YYYY-MM-DD), optionType ("call"|"put"), and strike.
func parseOCCSymbol(raw string) (underlying, expiration, optionType string, strike float64, err error) {
	occ := normalizeOCCSymbol(raw)
	if len(occ) < 16 {
		return "", "", "", 0, fmt.Errorf("invalid OCC symbol %q", raw)
	}
	suffix := occ[len(occ)-15:]
	underlying = strings.ToUpper(occ[:len(occ)-15])
	datePart := suffix[:6]
	cp := suffix[6]
	strikePart := suffix[7:]

	t, err := time.Parse("060102", datePart)
	if err != nil {
		return "", "", "", 0, fmt.Errorf("invalid OCC expiration in %q: %w", raw, err)
	}
	expiration = t.Format("2006-01-02")

	switch cp {
	case 'C', 'c':
		optionType = "call"
	case 'P', 'p':
		optionType = "put"
	default:
		return "", "", "", 0, fmt.Errorf("invalid OCC option type %q in %q", string(cp), raw)
	}

	strikeInt, err := strconv.ParseInt(strikePart, 10, 64)
	if err != nil {
		return "", "", "", 0, fmt.Errorf("invalid OCC strike in %q: %w", raw, err)
	}
	strike = float64(strikeInt) / 1000.0
	return underlying, expiration, optionType, strike, nil
}
