package indexclose

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"lazyoption/internal/marketclock"
	"lazyoption/internal/marketdata"
)

const (
	// DefaultFREDBaseURL is the keyless St. Louis Fed CSV endpoint for official S&P 500 daily closes.
	DefaultFREDBaseURL = "https://fred.stlouisfed.org/graph/fredgraph.csv"
	// DefaultYahooBaseURL is the Yahoo Finance v8 Chart JSON endpoint used as a fallback/supplement (^GSPC).
	DefaultYahooBaseURL = "https://query1.finance.yahoo.com/v8/finance/chart"
)

// Config configures the free official index daily close fetcher.
type Config struct {
	HTTPClient   *http.Client
	FREDBaseURL  string
	YahooBaseURL string
	Now          func() time.Time
}

// Fetcher retrieves official daily closing prices for canonical index series (currently "SP500")
// using FRED as the primary authoritative source and Yahoo Finance (^GSPC) as a fallback/supplement.
type Fetcher struct {
	client   *http.Client
	fredURL  string
	yahooURL string
	nowFn    func() time.Time
}

var _ marketdata.IndexCloseFetcher = (*Fetcher)(nil)

// New constructs a Fetcher with sensible defaults.
func New(cfg Config) *Fetcher {
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	fredURL := strings.TrimSpace(cfg.FREDBaseURL)
	if fredURL == "" {
		fredURL = DefaultFREDBaseURL
	}
	yahooURL := strings.TrimRight(strings.TrimSpace(cfg.YahooBaseURL), "/")
	if yahooURL == "" {
		yahooURL = DefaultYahooBaseURL
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Fetcher{
		client:   client,
		fredURL:  fredURL,
		yahooURL: yahooURL,
		nowFn:    nowFn,
	}
}

// FetchIndexDailyCloses fetches official daily closing prices for series ("SP500").
// Optional fromDate/toDate (YYYY-MM-DD) bound the requested window; empty strings fetch the full available window.
func (f *Fetcher) FetchIndexDailyCloses(ctx context.Context, series, fromDate, toDate string) ([]marketdata.IndexDailyClose, error) {
	normSeries := marketdata.NormalizeSymbol(series)
	if normSeries == "" {
		normSeries = "SP500"
	}
	if normSeries != "SP500" {
		return nil, fmt.Errorf("unsupported index close series %q (supported: SP500)", series)
	}
	fromDate = strings.TrimSpace(fromDate)
	toDate = strings.TrimSpace(toDate)

	fredRows, fredErr := f.fetchFRED(ctx, normSeries, fromDate, toDate)

	needYahoo := fredErr != nil || len(fredRows) == 0
	if !needYahoo {
		fredMin := fredRows[0].Date
		fredMax := fredRows[len(fredRows)-1].Date
		if fromDate != "" && fredMin > fromDate {
			needYahoo = true
		}
		if toDate != "" && fredMax < toDate {
			needYahoo = true
		}
		if toDate == "" {
			if latestCompleted := latestCompletedTradingDate(f.nowFn()); latestCompleted != "" && fredMax < latestCompleted {
				needYahoo = true
			}
		}
	}

	var yahooRows []marketdata.IndexDailyClose
	var yahooErr error
	if needYahoo {
		yahooRows, yahooErr = f.fetchYahoo(ctx, "%5EGSPC", fromDate, toDate)
	}

	merged := marketdata.MergeIndexDailyCloses(yahooRows, fredRows)
	if len(merged) > 0 {
		return merged, nil
	}
	if fredErr != nil && yahooErr != nil {
		return nil, fmt.Errorf("fred failed (%v); yahoo fallback failed (%v)", fredErr, yahooErr)
	}
	if fredErr != nil {
		return nil, fmt.Errorf("fred failed: %w", fredErr)
	}
	if yahooErr != nil {
		return nil, fmt.Errorf("yahoo failed: %w", yahooErr)
	}
	return nil, fmt.Errorf("no official daily closes returned for %s", normSeries)
}

func (f *Fetcher) fetchFRED(ctx context.Context, series, fromDate, toDate string) ([]marketdata.IndexDailyClose, error) {
	u, err := url.Parse(f.fredURL)
	if err != nil {
		return nil, fmt.Errorf("parse fred url: %w", err)
	}
	q := u.Query()
	q.Set("id", series)
	if fromDate != "" {
		q.Set("cosd", fromDate)
	}
	if toDate != "" {
		q.Set("coed", toDate)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "LazyOption/1.0")
	req.Header.Set("Accept", "text/csv, text/plain")

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request fred csv: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read fred csv: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("fred HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	reader := csv.NewReader(strings.NewReader(string(body)))
	reader.FieldsPerRecord = -1
	var rows []marketdata.IndexDailyClose
	first := true
	for {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse fred csv: %w", err)
		}
		if first {
			first = false
			continue // skip header ("observation_date,SP500" or "DATE,SP500")
		}
		if len(rec) < 2 {
			continue
		}
		dateStr := strings.TrimSpace(rec[0])
		valStr := strings.TrimSpace(rec[1])
		if dateStr == "" || valStr == "" || valStr == "." {
			continue
		}
		if _, err := time.Parse("2006-01-02", dateStr); err != nil {
			continue
		}
		if fromDate != "" && dateStr < fromDate {
			continue
		}
		if toDate != "" && dateStr > toDate {
			continue
		}
		px, err := strconv.ParseFloat(valStr, 64)
		if err != nil || px <= 0 || math.IsNaN(px) || math.IsInf(px, 0) {
			continue
		}
		rows = append(rows, marketdata.IndexDailyClose{
			Date:   dateStr,
			Close:  math.Round(px*100.0) / 100.0,
			Source: "fred",
		})
	}
	return marketdata.MergeIndexDailyCloses(nil, rows), nil
}

func (f *Fetcher) fetchYahoo(ctx context.Context, encodedSymbol, fromDate, toDate string) ([]marketdata.IndexDailyClose, error) {
	loc := marketdata.NYLocation()
	now := f.nowFn()
	nowET := now.In(loc)
	todayET := nowET.Format("2006-01-02")

	var query string
	if fromDate != "" || toDate != "" {
		var p1, p2 int64
		if fromDate != "" {
			if t0, err := time.ParseInLocation("2006-01-02", fromDate, loc); err == nil {
				p1 = t0.AddDate(0, 0, -1).Unix()
			}
		} else {
			p1 = nowET.AddDate(-10, 0, 0).Unix()
		}
		if toDate != "" {
			if t1, err := time.ParseInLocation("2006-01-02", toDate, loc); err == nil {
				p2 = t1.AddDate(0, 0, 2).Unix()
			}
		} else {
			p2 = now.AddDate(0, 0, 1).Unix()
		}
		query = fmt.Sprintf("interval=1d&period1=%d&period2=%d", p1, p2)
	} else {
		query = "interval=1d&range=10y"
	}

	reqURL := fmt.Sprintf("%s/%s?%s", f.yahooURL, encodedSymbol, query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; LazyOption/1.0)")
	req.Header.Set("Accept", "application/json")

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request yahoo chart: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read yahoo chart: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("yahoo HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var payload struct {
		Chart struct {
			Result []struct {
				Timestamp  []int64 `json:"timestamp"`
				Indicators struct {
					Quote []struct {
						Close []*float64 `json:"close"`
					} `json:"quote"`
				} `json:"indicators"`
			} `json:"result"`
			Error any `json:"error"`
		} `json:"chart"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode yahoo chart json: %w", err)
	}
	if len(payload.Chart.Result) == 0 || len(payload.Chart.Result[0].Indicators.Quote) == 0 {
		return nil, fmt.Errorf("yahoo chart returned empty result")
	}

	tsList := payload.Chart.Result[0].Timestamp
	closes := payload.Chart.Result[0].Indicators.Quote[0].Close
	n := len(tsList)
	if len(closes) < n {
		n = len(closes)
	}

	var rows []marketdata.IndexDailyClose
	for i := 0; i < n; i++ {
		if closes[i] == nil {
			continue
		}
		px := *closes[i]
		if px <= 0 || math.IsNaN(px) || math.IsInf(px, 0) {
			continue
		}
		dateStr := time.Unix(tsList[i], 0).In(loc).Format("2006-01-02")
		if dateStr > todayET {
			continue
		}
		// Guard against storing an unclosed intraday candle for today before NYSE session close.
		if dateStr == todayET {
			_, closeT, isTrading := marketclock.SessionBounds(nowET)
			if !isTrading || nowET.Before(closeT) {
				continue
			}
		}
		if fromDate != "" && dateStr < fromDate {
			continue
		}
		if toDate != "" && dateStr > toDate {
			continue
		}
		rows = append(rows, marketdata.IndexDailyClose{
			Date:   dateStr,
			Close:  math.Round(px*100.0) / 100.0,
			Source: "yahoo",
		})
	}
	return marketdata.MergeIndexDailyCloses(nil, rows), nil
}

// latestCompletedTradingDate returns the most recent NYSE trading date whose regular session has closed as of now.
func latestCompletedTradingDate(now time.Time) string {
	loc := marketdata.NYLocation()
	nowET := now.In(loc)
	for d := 0; d <= 10; d++ {
		candidate := nowET.AddDate(0, 0, -d)
		_, closeT, isTrading := marketclock.SessionBounds(candidate)
		if !isTrading {
			continue
		}
		if d == 0 && nowET.Before(closeT) {
			continue
		}
		return candidate.Format("2006-01-02")
	}
	return ""
}
