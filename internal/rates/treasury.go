package rates

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DefaultTreasuryXMLURL is the official U.S. Department of the Treasury Daily Par Yield Curve XML feed.
const DefaultTreasuryXMLURL = "https://home.treasury.gov/resource-center/data-chart-center/interest-rates/pages/xml"

// YieldPoint represents a single tenor point on the Treasury yield curve.
type YieldPoint struct {
	Days int     `json:"days"`
	Rate float64 `json:"rate"` // decimal, e.g. 0.0435 for 4.35%
}

// YieldCurve represents a snapshot of the US Treasury Par Yield Curve.
type YieldCurve struct {
	AsOf      string       `json:"as_of"`
	Source    string       `json:"source"`
	FetchedAt string       `json:"fetched_at"`
	Points    []YieldPoint `json:"points"`
}

// RateForDTE linearly interpolates (or clamps) the risk-free rate for a given DTE.
func (c YieldCurve) RateForDTE(dte int) (float64, bool) {
	if len(c.Points) == 0 {
		return 0, false
	}
	if dte <= c.Points[0].Days {
		return c.Points[0].Rate, true
	}
	last := c.Points[len(c.Points)-1]
	if dte >= last.Days {
		return last.Rate, true
	}
	for i := 1; i < len(c.Points); i++ {
		p0 := c.Points[i-1]
		p1 := c.Points[i]
		if dte <= p1.Days {
			if p1.Days == p0.Days {
				return p1.Rate, true
			}
			frac := float64(dte-p0.Days) / float64(p1.Days-p0.Days)
			return p0.Rate + frac*(p1.Rate-p0.Rate), true
		}
	}
	return last.Rate, true
}

var tenorDays = map[string]int{
	"BC_1MONTH": 30,
	"BC_2MONTH": 60,
	"BC_3MONTH": 90,
	"BC_4MONTH": 120,
	"BC_6MONTH": 180,
	"BC_1YEAR":  365,
	"BC_2YEAR":  730,
}

// FetchLatestTreasuryCurve fetches the most recent Daily Treasury Par Yield Curve Rates.
// It queries the current month first and falls back to the previous month if no entries are published yet.
func FetchLatestTreasuryCurve(ctx context.Context, httpClient *http.Client, baseURL string, now time.Time) (YieldCurve, error) {
	curves, err := FetchRecentTreasuryCurves(ctx, httpClient, baseURL, now)
	if err != nil {
		return YieldCurve{}, err
	}
	return curves[0], nil
}

// FetchRecentTreasuryCurves fetches all Daily Treasury Par Yield Curve entries for the most recent available month,
// ordered newest-first by AsOf date.
func FetchRecentTreasuryCurves(ctx context.Context, httpClient *http.Client, baseURL string, now time.Time) ([]YieldCurve, error) {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultTreasuryXMLURL
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	months := []time.Time{now, now.AddDate(0, -1, 0)}
	var lastErr error
	for _, m := range months {
		curves, err := fetchMonthCurves(ctx, httpClient, baseURL, m, now)
		if err == nil && len(curves) > 0 {
			return curves, nil
		}
		if err != nil {
			lastErr = err
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("no treasury yield curve entries found")
}

func fetchMonthCurves(ctx context.Context, httpClient *http.Client, baseURL string, monthTime, now time.Time) ([]YieldCurve, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("parse treasury url: %w", err)
	}
	q := u.Query()
	q.Set("data", "daily_treasury_yield_curve")
	q.Set("field_tdr_date_value_month", monthTime.Format("200601"))
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/xml, application/atom+xml, text/xml")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch treasury feed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read treasury feed: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("treasury feed HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	return parseTreasuryXML(body, now)
}

func parseTreasuryXML(raw []byte, now time.Time) ([]YieldCurve, error) {
	dec := xml.NewDecoder(strings.NewReader(string(raw)))

	type entry struct {
		date   string
		points []YieldPoint
	}

	var (
		entries []entry
		inProps bool
		curr    entry
	)

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse treasury xml: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			local := t.Name.Local
			if local == "properties" {
				inProps = true
				curr = entry{}
				continue
			}
			if !inProps {
				continue
			}
			if local == "NEW_DATE" {
				var val string
				if err := dec.DecodeElement(&val, &t); err == nil {
					val = strings.TrimSpace(val)
					if len(val) >= 10 {
						curr.date = val[:10]
					} else {
						curr.date = val
					}
				}
				continue
			}
			if days, ok := tenorDays[local]; ok {
				var val string
				if err := dec.DecodeElement(&val, &t); err == nil {
					val = strings.TrimSpace(val)
					if val != "" {
						if pct, pErr := strconv.ParseFloat(val, 64); pErr == nil && pct >= 0 {
							curr.points = append(curr.points, YieldPoint{
								Days: days,
								Rate: pct / 100.0,
							})
						}
					}
				}
			}
		case xml.EndElement:
			if t.Name.Local == "properties" && inProps {
				inProps = false
				if curr.date != "" && len(curr.points) > 0 {
					entries = append(entries, curr)
				}
			}
		}
	}

	if len(entries) == 0 {
		return nil, nil
	}

	// Deduplicate by date (keep last seen) and sort newest-first.
	byDate := make(map[string][]YieldPoint, len(entries))
	for _, e := range entries {
		byDate[e.date] = e.points
	}

	fetchedAt := now.UTC().Format(time.RFC3339)
	out := make([]YieldCurve, 0, len(byDate))
	for date, pts := range byDate {
		sort.Slice(pts, func(i, j int) bool {
			return pts[i].Days < pts[j].Days
		})
		out = append(out, YieldCurve{
			AsOf:      date,
			Source:    "us_treasury",
			FetchedAt: fetchedAt,
			Points:    pts,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].AsOf > out[j].AsOf
	})
	return out, nil
}
