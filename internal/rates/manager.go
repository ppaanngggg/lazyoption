package rates

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"lazyoption/internal/store"
)

// Store defines the narrow persistence interface required by Manager.
// *store.SQLiteStore satisfies this interface automatically.
type Store interface {
	SaveTreasuryCurves(curves []store.TreasuryCurveRecord) error
	GetLatestTreasuryCurve() (*store.TreasuryCurveRecord, error)
	GetTreasuryCurveOnOrBefore(asOf string) (*store.TreasuryCurveRecord, error)
	ListTreasuryCurves(fromDate, toDate string, limit int) ([]store.TreasuryCurveRecord, error)
}

// Manager owns thread-safe caching, persistence, and Treasury XML syncing for US Treasury yield curves.
type Manager struct {
	mu         sync.RWMutex
	store      Store
	curve      *YieldCurve
	baseURL    string
	httpClient *http.Client
	nowFunc    func() time.Time
}

// NewManager loads the latest persisted Treasury yield curve from st (if non-nil) and initializes a Manager.
func NewManager(st Store) (*Manager, error) {
	m := &Manager{
		store:   st,
		baseURL: DefaultTreasuryXMLURL,
		nowFunc: time.Now,
	}

	if st != nil {
		latestRec, err := st.GetLatestTreasuryCurve()
		if err != nil {
			return nil, fmt.Errorf("load latest treasury curve: %w", err)
		}
		if curve := recordToYieldCurve(latestRec); curve != nil {
			m.curve = curve
		}
	}

	return m, nil
}

// SetBaseURL overrides the Treasury XML feed base URL (intended for tests).
func (m *Manager) SetBaseURL(url string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.TrimSpace(url) == "" {
		m.baseURL = DefaultTreasuryXMLURL
		return
	}
	m.baseURL = url
}

// SetHTTPClient overrides the HTTP client used for Treasury XML fetches (intended for tests).
func (m *Manager) SetHTTPClient(client *http.Client) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.httpClient = client
}

// SetClock overrides the clock used when fetching Treasury curves (intended for tests).
func (m *Manager) SetClock(fn func() time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if fn == nil {
		m.nowFunc = time.Now
		return
	}
	m.nowFunc = fn
}

// GetCurve returns a concurrency-safe deep copy of the cached latest YieldCurve, or nil if none is loaded.
func (m *Manager) GetCurve() *YieldCurve {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneCurve(m.curve)
}

// SetCurve persists a single US Treasury yield curve snapshot and updates the in-memory latest curve.
func (m *Manager) SetCurve(c YieldCurve) error {
	return m.SaveCurves([]YieldCurve{c})
}

// SaveCurves persists daily US Treasury yield curve snapshots and updates the in-memory latest curve.
func (m *Manager) SaveCurves(curves []YieldCurve) error {
	records := make([]store.TreasuryCurveRecord, 0, len(curves))
	var newest *YieldCurve
	for i := range curves {
		c := curves[i]
		asOf := strings.TrimSpace(c.AsOf)
		if asOf == "" || len(c.Points) == 0 {
			continue
		}
		ptsJSON, err := json.Marshal(c.Points)
		if err != nil {
			return fmt.Errorf("serialize treasury curve points: %w", err)
		}
		src := strings.TrimSpace(c.Source)
		if src == "" {
			src = "us_treasury"
		}
		c.AsOf = asOf
		c.Source = src
		records = append(records, store.TreasuryCurveRecord{
			AsOf:       asOf,
			Source:     src,
			PointsJSON: string(ptsJSON),
			FetchedAt:  c.FetchedAt,
		})
		if newest == nil || c.AsOf >= newest.AsOf {
			newest = cloneCurve(&c)
		}
	}
	if len(records) == 0 {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.store != nil {
		if err := m.store.SaveTreasuryCurves(records); err != nil {
			return err
		}
	}
	if newest != nil && (m.curve == nil || newest.AsOf >= m.curve.AsOf) {
		m.curve = newest
	}
	return nil
}

// SyncFromTreasury fetches recent Daily Treasury Par Yield Curve entries, persists them, and updates the cache.
func (m *Manager) SyncFromTreasury(ctx context.Context) (YieldCurve, error) {
	m.mu.RLock()
	baseURL := m.baseURL
	httpClient := m.httpClient
	nowFn := m.nowFunc
	m.mu.RUnlock()

	if nowFn == nil {
		nowFn = time.Now
	}

	curves, err := FetchRecentTreasuryCurves(ctx, httpClient, baseURL, nowFn())
	if err != nil {
		return YieldCurve{}, err
	}
	if err := m.SaveCurves(curves); err != nil {
		return YieldCurve{}, err
	}
	return *cloneCurve(&curves[0]), nil
}

// GetCurveOnOrBefore returns the most recent persisted YieldCurve on or before asOf (YYYY-MM-DD).
func (m *Manager) GetCurveOnOrBefore(asOf string) (*YieldCurve, error) {
	if m.store == nil {
		return nil, nil
	}
	rec, err := m.store.GetTreasuryCurveOnOrBefore(asOf)
	if err != nil {
		return nil, err
	}
	return recordToYieldCurve(rec), nil
}

// ListCurves returns persisted YieldCurves within [fromDate, toDate] up to limit.
func (m *Manager) ListCurves(fromDate, toDate string, limit int) ([]YieldCurve, error) {
	if m.store == nil {
		return nil, nil
	}
	recs, err := m.store.ListTreasuryCurves(fromDate, toDate, limit)
	if err != nil {
		return nil, err
	}
	out := make([]YieldCurve, 0, len(recs))
	for i := range recs {
		if c := recordToYieldCurve(&recs[i]); c != nil {
			out = append(out, *c)
		}
	}
	return out, nil
}

// RiskFreeRateForDTE linearly interpolates (or clamps) the risk-free rate for dte days from the cached curve,
// returning fallback if no curve is loaded or dte is NaN.
func (m *Manager) RiskFreeRateForDTE(dte float64, fallback float64) float64 {
	if math.IsNaN(dte) {
		return fallback
	}
	m.mu.RLock()
	curve := m.curve
	if curve == nil || len(curve.Points) == 0 {
		m.mu.RUnlock()
		return fallback
	}
	pts := curve.Points
	rate := interpolateRate(pts, dte)
	m.mu.RUnlock()
	return rate
}

func interpolateRate(pts []YieldPoint, dte float64) float64 {
	if dte <= float64(pts[0].Days) {
		return pts[0].Rate
	}
	last := pts[len(pts)-1]
	if dte >= float64(last.Days) {
		return last.Rate
	}
	for i := 1; i < len(pts); i++ {
		p0 := pts[i-1]
		p1 := pts[i]
		if dte <= float64(p1.Days) {
			if p1.Days == p0.Days {
				return p1.Rate
			}
			frac := (dte - float64(p0.Days)) / float64(p1.Days-p0.Days)
			return p0.Rate + frac*(p1.Rate-p0.Rate)
		}
	}
	return last.Rate
}

func recordToYieldCurve(rec *store.TreasuryCurveRecord) *YieldCurve {
	if rec == nil {
		return nil
	}
	var pts []YieldPoint
	if err := json.Unmarshal([]byte(rec.PointsJSON), &pts); err != nil || len(pts) == 0 {
		return nil
	}
	return &YieldCurve{
		AsOf:      rec.AsOf,
		Source:    rec.Source,
		FetchedAt: rec.FetchedAt,
		Points:    pts,
	}
}

func cloneCurve(src *YieldCurve) *YieldCurve {
	if src == nil {
		return nil
	}
	cp := *src
	if src.Points != nil {
		cp.Points = make([]YieldPoint, len(src.Points))
		copy(cp.Points, src.Points)
	}
	return &cp
}
