package app_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/marketdata/parquet"
	databentosrc "lazyoption/internal/marketdata/sources/databento"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func strPtr(v string) *string     { return &v }
func intPtr(v int) *int           { return &v }
func int64Ptr(v int64) *int64     { return &v }
func floatPtr(v float64) *float64 { return &v }
func boolPtr(v bool) *bool        { return &v }

const mockTreasuryXML = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:m="http://schemas.microsoft.com/ado/2007/08/dataservices/metadata" xmlns:d="http://schemas.microsoft.com/ado/2007/08/dataservices">
  <entry><content type="application/xml"><m:properties>
    <d:NEW_DATE>2026-12-04T00:00:00</d:NEW_DATE>
    <d:BC_1MONTH>4.30</d:BC_1MONTH>
    <d:BC_2MONTH>4.32</d:BC_2MONTH>
    <d:BC_3MONTH>4.35</d:BC_3MONTH>
    <d:BC_6MONTH>4.28</d:BC_6MONTH>
    <d:BC_1YEAR>4.15</d:BC_1YEAR>
  </m:properties></content></entry>
  <entry><content type="application/xml"><m:properties>
    <d:NEW_DATE>2026-12-07T00:00:00</d:NEW_DATE>
    <d:BC_1MONTH>4.20</d:BC_1MONTH>
    <d:BC_2MONTH>4.24</d:BC_2MONTH>
    <d:BC_3MONTH>4.26</d:BC_3MONTH>
    <d:BC_6MONTH>4.18</d:BC_6MONTH>
    <d:BC_1YEAR>4.05</d:BC_1YEAR>
  </m:properties></content></entry>
</feed>`

type testEnv struct {
	svc      *app.Service
	store    store.Store
	cfgMgr   *settings.Manager
	dataDir  string
	treasury *httptest.Server
}

func setupTestService(t *testing.T) *testEnv {
	t.Helper()

	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}

	svc := app.New(st, cfgMgr, app.Options{
		DataDir: dataDir,
		CacheStoreFactory: func(dir string) (marketdata.CacheStore, error) {
			return parquet.Open(dir)
		},
		HistoricalSourceFactory: func(cfg marketdata.SourceConfig) (marketdata.HistoricalSource, error) {
			switch cfg.Provider {
			case "", "databento":
				return databentosrc.New(databentosrc.Config{
					APIKey:  cfg.APIKey,
					BaseURL: cfg.BaseURL,
				}), nil
			default:
				return nil, fmt.Errorf("%w: unsupported historical market data source %q", app.ErrInvalidInput, cfg.Provider)
			}
		},
	})

	mockTreasury := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(mockTreasuryXML))
	}))
	t.Cleanup(mockTreasury.Close)
	svc.SetTreasuryBaseURL(mockTreasury.URL)

	return &testEnv{
		svc:      svc,
		store:    st,
		cfgMgr:   cfgMgr,
		dataDir:  dataDir,
		treasury: mockTreasury,
	}
}

// fakeBroker implements both broker.MarketDataProvider and broker.TradingBroker
// with mutable order/position state for end-to-end app service testing.
type fakeBroker struct {
	mu sync.Mutex

	name        string
	quotes      map[string]float64
	expirations map[string][]string
	chains      map[string]map[string][]broker.OptionContract // symbol -> exp -> contracts
	balances    broker.Balance
	positions   []broker.Position
	orders      map[string]broker.BrokerOrder
	nextOrderID int

	quoteCalls int
	orderCalls int
	cancelErr  error
	placeErr   error
}

func newFakeBroker(name string) *fakeBroker {
	exp := time.Now().AddDate(0, 0, 21).Format("2006-01-02")
	expShort := time.Now().AddDate(0, 0, 21).Format("060102")
	return &fakeBroker{
		name: name,
		quotes: map[string]float64{
			"SPY":  510.0,
			"AAPL": 200.0,
		},
		expirations: map[string][]string{
			"SPY":  {exp},
			"AAPL": {exp},
		},
		chains: map[string]map[string][]broker.OptionContract{
			"SPY": {
				exp: {
					{
						Symbol:         fmt.Sprintf("SPY%sP00490000", expShort),
						Underlying:     "SPY",
						OptionType:     "put",
						Strike:         490,
						ExpirationDate: exp,
						Bid:            1.35,
						Ask:            1.45,
						Last:           1.40,
						OpenInterest:   800,
						Volume:         200,
					},
					{
						Symbol:         fmt.Sprintf("SPY%sP00500000", expShort),
						Underlying:     "SPY",
						OptionType:     "put",
						Strike:         500,
						ExpirationDate: exp,
						Bid:            3.20,
						Ask:            3.40,
						Last:           3.30,
						OpenInterest:   1200,
						Volume:         400,
					},
					{
						Symbol:         fmt.Sprintf("SPY%sC00520000", expShort),
						Underlying:     "SPY",
						OptionType:     "call",
						Strike:         520,
						ExpirationDate: exp,
						Bid:            2.60,
						Ask:            2.80,
						Last:           2.70,
						OpenInterest:   900,
						Volume:         300,
					},
					{
						Symbol:         fmt.Sprintf("SPY%sC00530000", expShort),
						Underlying:     "SPY",
						OptionType:     "call",
						Strike:         530,
						ExpirationDate: exp,
						Bid:            0.90,
						Ask:            1.00,
						Last:           0.95,
						OpenInterest:   700,
						Volume:         150,
					},
				},
			},
			"AAPL": {
				exp: {
					{
						Symbol:         fmt.Sprintf("AAPL%sP00190000", expShort),
						Underlying:     "AAPL",
						OptionType:     "put",
						Strike:         190,
						ExpirationDate: exp,
						Bid:            1.80,
						Ask:            1.90,
						Last:           1.85,
						OpenInterest:   600,
						Volume:         180,
					},
					{
						Symbol:         fmt.Sprintf("AAPL%sP00195000", expShort),
						Underlying:     "AAPL",
						OptionType:     "put",
						Strike:         195,
						ExpirationDate: exp,
						Bid:            3.10,
						Ask:            3.25,
						Last:           3.18,
						OpenInterest:   900,
						Volume:         250,
					},
				},
			},
		},
		balances: broker.Balance{
			TotalEquity: 120000,
			TotalCash:   80000,
			OptionBP:    100000,
		},
		positions:   []broker.Position{},
		orders:      make(map[string]broker.BrokerOrder),
		nextOrderID: 1000,
	}
}

func (f *fakeBroker) Name() string { return f.name }

func (f *fakeBroker) GetQuotes(_ context.Context, symbols []string) (map[string]float64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.quoteCalls++
	out := make(map[string]float64, len(symbols))
	for _, s := range symbols {
		if px, ok := f.quotes[s]; ok {
			out[s] = px
		}
	}
	return out, nil
}

func (f *fakeBroker) GetExpirations(_ context.Context, symbol, _, _ string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.expirations[symbol]...), nil
}

func (f *fakeBroker) GetOptionChain(_ context.Context, symbol, expiration string) ([]broker.OptionContract, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	byExp := f.chains[symbol]
	if byExp == nil {
		return nil, nil
	}
	return append([]broker.OptionContract{}, byExp[expiration]...), nil
}

func (f *fakeBroker) GetBalances(_ context.Context, _ string) (broker.Balance, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.balances, nil
}

func (f *fakeBroker) GetPositions(_ context.Context, _ string) ([]broker.Position, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]broker.Position{}, f.positions...), nil
}

func (f *fakeBroker) PlaceOrder(_ context.Context, _ string, req broker.OrderRequest) (broker.OrderResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.orderCalls++
	if f.placeErr != nil {
		return broker.OrderResponse{}, f.placeErr
	}
	f.nextOrderID++
	id := fmt.Sprintf("ORD-%d", f.nextOrderID)
	price := req.Price
	if price <= 0 {
		price = 2.50
	}
	qty := 1.0
	if len(req.Legs) > 0 && req.Legs[0].Quantity > 0 {
		qty = float64(req.Legs[0].Quantity)
	}
	f.orders[id] = broker.BrokerOrder{
		ID:              id,
		Class:           req.Class,
		Symbol:          req.Symbol,
		Quantity:        qty,
		Status:          "open",
		Type:            req.OrderType,
		Price:           price,
		AvgFillPrice:    0,
		Duration:        req.Duration,
		Tag:             req.Tag,
		TransactionDate: time.Now().UTC().Format(time.RFC3339),
	}
	return broker.OrderResponse{ID: id, Status: "open"}, nil
}

func (f *fakeBroker) GetOrders(_ context.Context, _ string) ([]broker.BrokerOrder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]broker.BrokerOrder, 0, len(f.orders))
	for _, o := range f.orders {
		out = append(out, o)
	}
	return out, nil
}

func (f *fakeBroker) GetOrder(_ context.Context, _ string, orderID string) (*broker.BrokerOrder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if o, ok := f.orders[orderID]; ok {
		cp := o
		return &cp, nil
	}
	return nil, nil
}

func (f *fakeBroker) CancelOrder(_ context.Context, _ string, orderID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cancelErr != nil {
		return f.cancelErr
	}
	if o, ok := f.orders[orderID]; ok {
		o.Status = "canceled"
		f.orders[orderID] = o
	}
	return nil
}

func (f *fakeBroker) ModifyOrder(_ context.Context, _ string, orderID string, req broker.ModifyOrderRequest) (broker.OrderResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.orders[orderID]
	if !ok {
		return broker.OrderResponse{}, fmt.Errorf("order %s not found", orderID)
	}
	if req.Price > 0 {
		o.Price = req.Price
	}
	if req.Duration != "" {
		o.Duration = req.Duration
	}
	f.orders[orderID] = o
	return broker.OrderResponse{ID: orderID, Status: o.Status}, nil
}

func (f *fakeBroker) markOrderFilled(orderID string, avgFillPrice float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if o, ok := f.orders[orderID]; ok {
		o.Status = "filled"
		o.AvgFillPrice = avgFillPrice
		o.ExecQuantity = o.Quantity
		f.orders[orderID] = o
	}
}

func (f *fakeBroker) setPositions(pos []broker.Position) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.positions = append([]broker.Position{}, pos...)
}

func (f *fakeBroker) counts() (quoteCalls, orderCalls int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.quoteCalls, f.orderCalls
}

func validCSPStrategy(name string, _ *int64) store.StrategyRecord {
	spec, err := engine.BuildPreset("csp", engine.PresetOptions{
		Symbols:  []string{"SPY"},
		MinDTE:   1,
		MaxDTE:   45,
		MinDelta: 0.05,
		MaxDelta: 0.45,
	})
	if err != nil {
		panic(err)
	}
	spec.Schedule = engine.ScheduleSpec{Mode: "fixed_times", FixedTimes: []string{"10:00"}}
	spec.Legs[0].Liquidity.MaxSpreadPct = 0.30
	spec.Constraints.MinAnnualReturn = 0.01
	spec.Entry.ValuationMode = engine.ValuationMid
	spec.Entry.OrderType = "limit"
	spec.Sizing = engine.SizingSpec{Mode: "fixed", Quantity: 1}
	spec.MaxOpenPositions = 5
	return store.StrategyRecord{
		Name:      name,
		Structure: "csp",
		Spec:      spec,
	}
}

// seedMarketLake populates a deterministic two-date Parquet cache for replay tests.
func seedMarketLake(t *testing.T, dataDir string) {
	t.Helper()
	cache, err := parquet.Open(filepath.Join(dataDir, "market"))
	if err != nil {
		t.Fatalf("parquet.Open: %v", err)
	}
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		loc = time.FixedZone("EST", -5*3600)
	}
	t1 := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	t2 := time.Date(2026, 5, 15, 16, 0, 0, 0, loc)

	if _, err := cache.WriteUnderlyingBars("SPY", "2026-05-04", []marketdata.UnderlyingBar{
		{TsNs: t1.UnixNano(), Open: 510, High: 511, Low: 509, Close: 510, Volume: 1000},
	}); err != nil {
		t.Fatalf("WriteUnderlyingBars day1: %v", err)
	}
	if _, err := cache.WriteOptionExpirationQuotes("SPY", "2026-05-04", "2026-05-15", []marketdata.OptionQuote{
		{
			TsRecvNs:   t1.UnixNano(),
			RawSymbol:  "SPY   260515P00500000",
			OptionType: "put",
			Strike:     500,
			Bid:        2.40,
			Ask:        2.60,
			Last:       2.50,
			LastSize:   50,
		},
	}); err != nil {
		t.Fatalf("WriteOptionExpirationQuotes: %v", err)
	}
	if _, err := cache.WriteUnderlyingBars("SPY", "2026-05-15", []marketdata.UnderlyingBar{
		{TsNs: t2.UnixNano(), Open: 505, High: 506, Low: 504, Close: 505, Volume: 1000},
	}); err != nil {
		t.Fatalf("WriteUnderlyingBars day2: %v", err)
	}
}

func waitForExperimentTerminal(t *testing.T, svc *app.Service, id int64) app.ExperimentDetail {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		detail, err := svc.GetExperiment(id)
		if err != nil {
			t.Fatalf("GetExperiment(%d): %v", id, err)
		}
		if detail.Status == "completed" || detail.Status == "failed" {
			return detail
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("experiment %d did not reach terminal state before timeout", id)
	return app.ExperimentDetail{}
}
