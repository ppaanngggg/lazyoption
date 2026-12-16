package rates_test

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"lazyoption/internal/rates"
	"lazyoption/internal/store"
)

// Ensure both *store.SQLiteStore and store.Store satisfy rates.Store automatically.
var (
	_ rates.Store = (*store.SQLiteStore)(nil)
	_ rates.Store = (store.Store)(nil)
)

type errStore struct {
	getLatestErr error
	saveErr      error
}

func (e errStore) SaveTreasuryCurves([]store.TreasuryCurveRecord) error { return e.saveErr }
func (e errStore) GetLatestTreasuryCurve() (*store.TreasuryCurveRecord, error) {
	return nil, e.getLatestErr
}
func (e errStore) GetTreasuryCurveOnOrBefore(string) (*store.TreasuryCurveRecord, error) {
	return nil, nil
}
func (e errStore) ListTreasuryCurves(string, string, int) ([]store.TreasuryCurveRecord, error) {
	return nil, nil
}

func openTestSQLite(t *testing.T) store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestNewManager_LoadsPersistedLatestCurve(t *testing.T) {
	st := openTestSQLite(t)

	mgr1, err := rates.NewManager(st)
	if err != nil {
		t.Fatalf("NewManager empty: %v", err)
	}
	if got := mgr1.GetCurve(); got != nil {
		t.Fatalf("expected nil curve on empty store, got %+v", got)
	}

	c1 := rates.YieldCurve{
		AsOf:      "2026-03-10",
		FetchedAt: "2026-03-10T21:00:00Z",
		Points: []rates.YieldPoint{
			{Days: 30, Rate: 0.043},
			{Days: 90, Rate: 0.044},
		},
	}
	c2 := rates.YieldCurve{
		AsOf:      "2026-03-12",
		Source:    "custom_src",
		FetchedAt: "2026-03-12T21:00:00Z",
		Points: []rates.YieldPoint{
			{Days: 30, Rate: 0.041},
			{Days: 90, Rate: 0.042},
		},
	}
	if err := mgr1.SaveCurves([]rates.YieldCurve{c1, c2}); err != nil {
		t.Fatalf("SaveCurves: %v", err)
	}

	// Reload from the same SQLite store to verify persistence and latest selection.
	mgr2, err := rates.NewManager(st)
	if err != nil {
		t.Fatalf("NewManager reload: %v", err)
	}
	got := mgr2.GetCurve()
	if got == nil {
		t.Fatal("expected persisted curve on reload, got nil")
	}
	if got.AsOf != "2026-03-12" || got.Source != "custom_src" || len(got.Points) != 2 {
		t.Fatalf("unexpected reloaded curve: %+v", got)
	}

	// Historical queries through Manager.
	hist, err := mgr2.GetCurveOnOrBefore("2026-03-11")
	if err != nil || hist == nil || hist.AsOf != "2026-03-10" || hist.Source != "us_treasury" {
		t.Fatalf("unexpected GetCurveOnOrBefore: curve=%+v err=%v", hist, err)
	}

	list, err := mgr2.ListCurves("2026-03-01", "2026-03-31", 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("expected 2 curves from ListCurves, got %d (err=%v)", len(list), err)
	}
}

func TestNewManager_StoreErrorAndNilStore(t *testing.T) {
	wantErr := errors.New("boom")
	if _, err := rates.NewManager(errStore{getLatestErr: wantErr}); !errors.Is(err, wantErr) {
		t.Fatalf("expected wrapped store error, got %v", err)
	}

	// Nil store should operate purely in memory.
	mgr, err := rates.NewManager(nil)
	if err != nil {
		t.Fatalf("NewManager(nil): %v", err)
	}
	if err := mgr.SetCurve(rates.YieldCurve{
		AsOf:   "2026-04-01",
		Points: []rates.YieldPoint{{Days: 30, Rate: 0.04}},
	}); err != nil {
		t.Fatalf("SetCurve in-memory: %v", err)
	}
	if got := mgr.GetCurve(); got == nil || got.AsOf != "2026-04-01" || got.Source != "us_treasury" {
		t.Fatalf("unexpected in-memory curve: %+v", got)
	}
}

func TestManager_SetCurveOrderingAndDeepCopy(t *testing.T) {
	st := openTestSQLite(t)
	mgr, err := rates.NewManager(st)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// Empty or point-less curves are ignored cleanly.
	if err := mgr.SetCurve(rates.YieldCurve{AsOf: "", Points: []rates.YieldPoint{{Days: 30, Rate: 0.05}}}); err != nil {
		t.Fatalf("SetCurve empty AsOf: %v", err)
	}
	if err := mgr.SetCurve(rates.YieldCurve{AsOf: "2026-04-01"}); err != nil {
		t.Fatalf("SetCurve empty Points: %v", err)
	}
	if mgr.GetCurve() != nil {
		t.Fatal("expected nil curve after invalid inputs")
	}

	// Set newer curve first.
	if err := mgr.SetCurve(rates.YieldCurve{
		AsOf:   "2026-04-10",
		Points: []rates.YieldPoint{{Days: 30, Rate: 0.045}},
	}); err != nil {
		t.Fatalf("SetCurve newer: %v", err)
	}

	// Saving an older curve persists historically without downgrading the cached latest curve.
	if err := mgr.SetCurve(rates.YieldCurve{
		AsOf:   "2026-04-05",
		Points: []rates.YieldPoint{{Days: 30, Rate: 0.039}},
	}); err != nil {
		t.Fatalf("SetCurve older: %v", err)
	}
	got := mgr.GetCurve()
	if got == nil || got.AsOf != "2026-04-10" || got.Points[0].Rate != 0.045 {
		t.Fatalf("older curve should not replace newer cache: got %+v", got)
	}

	// Mutating the returned copy must not affect internal cache.
	got.Points[0].Rate = 0.99
	got.AsOf = "1999-01-01"
	again := mgr.GetCurve()
	if again.AsOf != "2026-04-10" || again.Points[0].Rate != 0.045 {
		t.Fatalf("GetCurve did not return an isolated deep copy: got %+v", again)
	}
}

func TestManager_RiskFreeRateForDTE(t *testing.T) {
	mgr, err := rates.NewManager(nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	const fallback = 0.045
	if got := mgr.RiskFreeRateForDTE(30, fallback); got != fallback {
		t.Fatalf("expected fallback %v with nil curve, got %v", fallback, got)
	}

	if err := mgr.SetCurve(rates.YieldCurve{
		AsOf: "2026-04-01",
		Points: []rates.YieldPoint{
			{Days: 30, Rate: 0.040},
			{Days: 90, Rate: 0.046},
			{Days: 365, Rate: 0.050},
		},
	}); err != nil {
		t.Fatalf("SetCurve: %v", err)
	}

	cases := []struct {
		name string
		dte  float64
		want float64
	}{
		{"below min clamps", 5, 0.040},
		{"exact min", 30, 0.040},
		{"midpoint integer", 60, 0.043},
		{"fractional dte", 45.0, 0.0415},
		{"exact middle", 90, 0.046},
		{"above max clamps", 500, 0.050},
		{"NaN returns fallback", math.NaN(), fallback},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mgr.RiskFreeRateForDTE(tc.dte, fallback)
			if math.Abs(got-tc.want) > 1e-9 {
				t.Fatalf("RiskFreeRateForDTE(%v) = %.8f, want %.8f", tc.dte, got, tc.want)
			}
		})
	}
}

func TestManager_SyncFromTreasury(t *testing.T) {
	const sampleXML = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom"
      xmlns:m="http://schemas.microsoft.com/ado/2007/08/dataservices/metadata"
      xmlns:d="http://schemas.microsoft.com/ado/2007/08/dataservices">
  <entry>
    <content type="application/xml">
      <m:properties>
        <d:NEW_DATE>2026-03-04T00:00:00</d:NEW_DATE>
        <d:BC_1MONTH>4.30</d:BC_1MONTH>
        <d:BC_3MONTH>4.40</d:BC_3MONTH>
      </m:properties>
    </content>
  </entry>
  <entry>
    <content type="application/xml">
      <m:properties>
        <d:NEW_DATE>2026-03-05T00:00:00</d:NEW_DATE>
        <d:BC_1MONTH>4.25</d:BC_1MONTH>
        <d:BC_3MONTH>4.35</d:BC_3MONTH>
      </m:properties>
    </content>
  </entry>
</feed>`

	var failNext bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failNext {
			http.Error(w, "upstream down", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(sampleXML))
	}))
	defer srv.Close()

	st := openTestSQLite(t)
	mgr, err := rates.NewManager(st)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	mgr.SetBaseURL(srv.URL)
	mgr.SetHTTPClient(srv.Client())
	fixedNow := time.Date(2026, 3, 6, 15, 0, 0, 0, time.UTC)
	mgr.SetClock(func() time.Time { return fixedNow })

	curve, err := mgr.SyncFromTreasury(context.Background())
	if err != nil {
		t.Fatalf("SyncFromTreasury: %v", err)
	}
	if curve.AsOf != "2026-03-05" || len(curve.Points) != 2 {
		t.Fatalf("unexpected synced curve: %+v", curve)
	}
	if got := mgr.RiskFreeRateForDTE(60, 0.05); math.Abs(got-0.043) > 1e-9 {
		t.Fatalf("expected interpolated 60d rate 0.043, got %v", got)
	}

	// Upstream error must not clobber cached curve.
	failNext = true
	if _, err := mgr.SyncFromTreasury(context.Background()); err == nil {
		t.Fatal("expected error when treasury server fails")
	}
	if got := mgr.GetCurve(); got == nil || got.AsOf != "2026-03-05" {
		t.Fatalf("cached curve was clobbered after failed sync: %+v", got)
	}
}

func TestManager_ConcurrentAccess(t *testing.T) {
	mgr, err := rates.NewManager(nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	_ = mgr.SetCurve(rates.YieldCurve{
		AsOf: "2026-04-01",
		Points: []rates.YieldPoint{
			{Days: 30, Rate: 0.04},
			{Days: 90, Rate: 0.05},
		},
	})

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if id%2 == 0 {
					_ = mgr.SetCurve(rates.YieldCurve{
						AsOf: "2026-04-02",
						Points: []rates.YieldPoint{
							{Days: 30, Rate: 0.041},
							{Days: 90, Rate: 0.051},
						},
					})
				} else {
					_ = mgr.GetCurve()
					r := mgr.RiskFreeRateForDTE(60, 0.045)
					if r <= 0 {
						t.Errorf("unexpected non-positive rate %v", r)
					}
				}
			}
		}(i)
	}
	wg.Wait()
}
