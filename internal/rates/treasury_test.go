package rates

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func almostEq(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestYieldCurve_RateForDTE(t *testing.T) {
	var empty YieldCurve
	if _, ok := empty.RateForDTE(30); ok {
		t.Fatal("expected false for empty curve")
	}

	curve := YieldCurve{
		Points: []YieldPoint{
			{Days: 30, Rate: 0.0420},
			{Days: 60, Rate: 0.0440},
			{Days: 90, Rate: 0.0430},
			{Days: 365, Rate: 0.0410},
		},
	}

	// Clamp low
	r, ok := curve.RateForDTE(7)
	if !ok || !almostEq(r, 0.0420, 1e-9) {
		t.Fatalf("clamp low = %v (%v), want 0.0420", r, ok)
	}

	// Exact tenor
	r, ok = curve.RateForDTE(60)
	if !ok || !almostEq(r, 0.0440, 1e-9) {
		t.Fatalf("exact 60d = %v (%v), want 0.0440", r, ok)
	}

	// Linear interpolation at 45 DTE between 30d (0.0420) and 60d (0.0440) -> 0.0430
	r, ok = curve.RateForDTE(45)
	if !ok || !almostEq(r, 0.0430, 1e-9) {
		t.Fatalf("interp 45d = %v (%v), want 0.0430", r, ok)
	}

	// Clamp high
	r, ok = curve.RateForDTE(900)
	if !ok || !almostEq(r, 0.0410, 1e-9) {
		t.Fatalf("clamp high = %v (%v), want 0.0410", r, ok)
	}
}

const sampleTreasuryAtomXML = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:m="http://schemas.microsoft.com/ado/2007/08/dataservices/metadata" xmlns:d="http://schemas.microsoft.com/ado/2007/08/dataservices">
  <entry>
    <content type="application/xml">
      <m:properties>
        <d:NEW_DATE m:type="Edm.DateTime">2026-12-04T00:00:00</d:NEW_DATE>
        <d:BC_1MONTH m:type="Edm.Double">4.30</d:BC_1MONTH>
        <d:BC_2MONTH m:type="Edm.Double">4.32</d:BC_2MONTH>
        <d:BC_3MONTH m:type="Edm.Double">4.35</d:BC_3MONTH>
        <d:BC_6MONTH m:type="Edm.Double">4.28</d:BC_6MONTH>
        <d:BC_1YEAR m:type="Edm.Double">4.15</d:BC_1YEAR>
      </m:properties>
    </content>
  </entry>
  <entry>
    <content type="application/xml">
      <m:properties>
        <d:NEW_DATE m:type="Edm.DateTime">2026-12-07T00:00:00</d:NEW_DATE>
        <d:BC_1MONTH m:type="Edm.Double">4.20</d:BC_1MONTH>
        <d:BC_2MONTH m:type="Edm.Double">4.24</d:BC_2MONTH>
        <d:BC_3MONTH m:type="Edm.Double">4.26</d:BC_3MONTH>
        <d:BC_6MONTH m:type="Edm.Double">4.18</d:BC_6MONTH>
        <d:BC_1YEAR m:type="Edm.Double">4.05</d:BC_1YEAR>
      </m:properties>
    </content>
  </entry>
</feed>`

const emptyTreasuryAtomXML = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom"></feed>`

func TestFetchLatestTreasuryCurve(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	t.Run("current month XML", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("data") != "daily_treasury_yield_curve" {
				t.Fatalf("unexpected data param: %s", r.URL.Query().Get("data"))
			}
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(sampleTreasuryAtomXML))
		}))
		defer srv.Close()

		curve, err := FetchLatestTreasuryCurve(context.Background(), srv.Client(), srv.URL, now)
		if err != nil {
			t.Fatalf("FetchLatestTreasuryCurve error: %v", err)
		}
		if curve.AsOf != "2026-12-07" || curve.Source != "us_treasury" {
			t.Fatalf("unexpected curve metadata: %+v", curve)
		}
		if len(curve.Points) != 5 {
			t.Fatalf("expected 5 points, got %d", len(curve.Points))
		}
		r30, ok := curve.RateForDTE(30)
		if !ok || !almostEq(r30, 0.0420, 1e-9) {
			t.Fatalf("30d rate = %v, want 0.0420", r30)
		}
	})

	t.Run("empty current month falls back to previous month", func(t *testing.T) {
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			month := r.URL.Query().Get("field_tdr_date_value_month")
			w.Header().Set("Content-Type", "application/xml")
			if month == "202612" {
				_, _ = w.Write([]byte(emptyTreasuryAtomXML))
				return
			}
			if month == "202611" {
				_, _ = w.Write([]byte(sampleTreasuryAtomXML))
				return
			}
			t.Fatalf("unexpected month query: %s", month)
		}))
		defer srv.Close()

		curve, err := FetchLatestTreasuryCurve(context.Background(), srv.Client(), srv.URL, now)
		if err != nil {
			t.Fatalf("FetchLatestTreasuryCurve fallback error: %v", err)
		}
		if calls != 2 || curve.AsOf != "2026-12-07" {
			t.Fatalf("expected 2 calls and fallback curve, got calls=%d curve=%+v", calls, curve)
		}
	})
}

func TestYieldCurve_MultiSegmentInterpolation(t *testing.T) {
	curve := YieldCurve{
		Points: []YieldPoint{
			{Days: 30, Rate: 0.0420},
			{Days: 60, Rate: 0.0440},
			{Days: 90, Rate: 0.0430},
			{Days: 180, Rate: 0.0410},
			{Days: 365, Rate: 0.0400},
			{Days: 730, Rate: 0.0420},
		},
	}

	tests := []struct {
		dte  int
		want float64
	}{
		{45, 0.0430},  // midpoint 30..60
		{75, 0.0435},  // midpoint 60..90
		{135, 0.0420}, // midpoint 90..180
		{272, 0.0400 + (0.0410-0.0400)*(365.0-272.0)/(365.0-180.0)},
		{547, 0.0400 + (0.0420-0.0400)*(547.0-365.0)/(730.0-365.0)},
	}
	for _, tc := range tests {
		r, ok := curve.RateForDTE(tc.dte)
		if !ok || !almostEq(r, tc.want, 1e-6) {
			t.Errorf("RateForDTE(%d) = %v (%v), want %v", tc.dte, r, ok, tc.want)
		}
	}
}

func TestFetchLatestTreasuryCurve_MissingTenorsAndErrors(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	t.Run("skips empty/null tenor tags cleanly", func(t *testing.T) {
		xmlWithNull := `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:m="http://schemas.microsoft.com/ado/2007/08/dataservices/metadata" xmlns:d="http://schemas.microsoft.com/ado/2007/08/dataservices">
  <entry><content type="application/xml"><m:properties>
    <d:NEW_DATE>2026-12-07T00:00:00</d:NEW_DATE>
    <d:BC_1MONTH>4.20</d:BC_1MONTH>
    <d:BC_2MONTH m:null="true" />
    <d:BC_3MONTH></d:BC_3MONTH>
    <d:BC_6MONTH>4.10</d:BC_6MONTH>
  </m:properties></content></entry>
</feed>`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(xmlWithNull))
		}))
		defer srv.Close()

		curve, err := FetchLatestTreasuryCurve(context.Background(), srv.Client(), srv.URL, now)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(curve.Points) != 2 {
			t.Fatalf("expected 2 valid points, got %d (%+v)", len(curve.Points), curve.Points)
		}
		// 105 DTE is midpoint between 30d (4.20%) and 180d (4.10%) => 4.15%
		r, ok := curve.RateForDTE(105)
		if !ok || !almostEq(r, 0.0415, 1e-6) {
			t.Fatalf("RateForDTE(105) = %v (%v), want 0.0415", r, ok)
		}
	})

	t.Run("malformed XML returns error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("<feed><broken"))
		}))
		defer srv.Close()

		if _, err := FetchLatestTreasuryCurve(context.Background(), srv.Client(), srv.URL, now); err == nil {
			t.Fatal("expected error for malformed XML")
		}
	})

	t.Run("HTTP 500 returns error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("upstream error"))
		}))
		defer srv.Close()

		if _, err := FetchLatestTreasuryCurve(context.Background(), srv.Client(), srv.URL, now); err == nil {
			t.Fatal("expected error for HTTP 500")
		}
	})

	t.Run("both months empty returns error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(emptyTreasuryAtomXML))
		}))
		defer srv.Close()

		if _, err := FetchLatestTreasuryCurve(context.Background(), srv.Client(), srv.URL, now); err == nil {
			t.Fatal("expected error when both current and previous month are empty")
		}
	})
}

func TestFetchRecentTreasuryCurves_ReturnsAllDailyEntriesSortedNewestFirst(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(sampleTreasuryAtomXML))
	}))
	defer srv.Close()

	curves, err := FetchRecentTreasuryCurves(context.Background(), srv.Client(), srv.URL, now)
	if err != nil {
		t.Fatalf("FetchRecentTreasuryCurves error: %v", err)
	}
	if len(curves) != 2 {
		t.Fatalf("expected 2 daily curves, got %d", len(curves))
	}
	if curves[0].AsOf != "2026-12-07" || curves[1].AsOf != "2026-12-04" {
		t.Fatalf("expected [2026-12-07, 2026-12-04], got [%s, %s]", curves[0].AsOf, curves[1].AsOf)
	}
	for _, c := range curves {
		for i := 1; i < len(c.Points); i++ {
			if c.Points[i].Days < c.Points[i-1].Days {
				t.Fatalf("points not sorted ascending for %s: %+v", c.AsOf, c.Points)
			}
		}
	}
}
