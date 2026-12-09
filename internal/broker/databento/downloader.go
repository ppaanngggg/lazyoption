package databento

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"lazyoption/internal/broker/sim"
)

const (
	defaultBaseURL       = "https://hist.databento.com"
	defaultOptionDataset = "OPRA.PILLAR"
	defaultEquityDataset = "EQUS.MINI"
	databentoUndefPrice  = int64(9223372036854775807)
)

// DownloadConfig configures automatic Databento historical market-data downloads.
type DownloadConfig struct {
	APIKey        string
	BaseURL       string
	OptionDataset string
	EquityDataset string
	Force         bool
	HTTPClient    *http.Client
}

// DownloadSummary reports what was downloaded vs. reused from the local Parquet lake.
type DownloadSummary struct {
	DownloadedFiles int
	SkippedFiles    int
	RowsWritten     int64
}

// Downloader fetches historical market data from Databento HTTP API into a ParquetLake.
type Downloader struct {
	cfg DownloadConfig
}

// NewDownloader creates a Downloader with sensible defaults.
func NewDownloader(cfg DownloadConfig) *Downloader {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		cfg.BaseURL = defaultBaseURL
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if strings.TrimSpace(cfg.OptionDataset) == "" {
		cfg.OptionDataset = defaultOptionDataset
	}
	if strings.TrimSpace(cfg.EquityDataset) == "" {
		cfg.EquityDataset = defaultEquityDataset
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 5 * time.Minute}
	}
	return &Downloader{cfg: cfg}
}

// WeekdaysInRange returns all Mon-Fri calendar dates (YYYY-MM-DD in America/New_York) within [from, to].
func WeekdaysInRange(from, to time.Time) []string {
	loc := nyLocation()
	start := from.In(loc)
	end := to.In(loc)
	cur := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
	endDay := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, loc)

	var dates []string
	for !cur.After(endDay) {
		wd := cur.Weekday()
		if wd != time.Saturday && wd != time.Sunday {
			dates = append(dates, cur.Format("2006-01-02"))
		}
		cur = cur.AddDate(0, 0, 1)
	}
	return dates
}

// EnsureRange ensures all weekday Parquet partitions for symbols in [from, to] exist in lake,
// downloading any missing partitions from Databento and skipping already-cached ones.
func (d *Downloader) EnsureRange(ctx context.Context, lake *ParquetLake, symbols []string, from, to time.Time) (DownloadSummary, error) {
	var summary DownloadSummary
	if lake == nil {
		return summary, fmt.Errorf("parquet lake is required")
	}
	if to.Before(from) {
		return summary, fmt.Errorf("download end time %s is before start time %s", to, from)
	}

	normSyms := normalizeSymbolList(symbols)
	if len(normSyms) == 0 {
		return summary, fmt.Errorf("at least one symbol is required")
	}

	dates := WeekdaysInRange(from, to)
	loc := nyLocation()

	for _, sym := range normSyms {
		for _, dateStr := range dates {
			dayStart, err := time.ParseInLocation("2006-01-02", dateStr, loc)
			if err != nil {
				return summary, err
			}
			dayEnd := dayStart.AddDate(0, 0, 1)
			startISO := dayStart.UTC().Format(time.RFC3339)
			endISO := dayEnd.UTC().Format(time.RFC3339)

			// 1. Equities ohlcv-1m
			undPath := lake.UnderlyingPath(sym, dateStr)
			if !d.cfg.Force && lake.HasFile(undPath) {
				summary.SkippedFiles++
			} else {
				if err := d.requireAPIKey(); err != nil {
					return summary, err
				}
				rows, err := d.fetchUnderlyingBars(ctx, sym, startISO, endISO)
				if err != nil {
					return summary, fmt.Errorf("download ohlcv-1m for %s on %s: %w", sym, dateStr, err)
				}
				if err := lake.WriteUnderlyingBars(sym, dateStr, rows); err != nil {
					return summary, err
				}
				summary.DownloadedFiles++
				summary.RowsWritten += int64(len(rows))
			}

			// 2. OPRA cbbo-1m
			cbboPath := lake.OptionQuotesPath(sym, dateStr)
			if !d.cfg.Force && lake.HasFile(cbboPath) {
				summary.SkippedFiles++
			} else {
				if err := d.requireAPIKey(); err != nil {
					return summary, err
				}
				rows, err := d.fetchOptionQuotes(ctx, sym, startISO, endISO)
				if err != nil {
					return summary, fmt.Errorf("download cbbo-1m for %s on %s: %w", sym, dateStr, err)
				}
				if err := lake.WriteOptionQuotes(sym, dateStr, rows); err != nil {
					return summary, err
				}
				summary.DownloadedFiles++
				summary.RowsWritten += int64(len(rows))
			}

			// 3. OPRA statistics (Open Interest)
			oiPath := lake.OptionOIPath(sym, dateStr)
			if !d.cfg.Force && lake.HasFile(oiPath) {
				summary.SkippedFiles++
			} else {
				if err := d.requireAPIKey(); err != nil {
					return summary, err
				}
				rows, err := d.fetchOptionOI(ctx, sym, dateStr, startISO, endISO)
				if err != nil {
					return summary, fmt.Errorf("download statistics for %s on %s: %w", sym, dateStr, err)
				}
				if err := lake.WriteOptionOI(sym, dateStr, rows); err != nil {
					return summary, err
				}
				summary.DownloadedFiles++
				summary.RowsWritten += int64(len(rows))
			}
		}
	}

	return summary, nil
}

func (d *Downloader) requireAPIKey() error {
	if strings.TrimSpace(d.cfg.APIKey) == "" {
		return fmt.Errorf("databento API key is required to download missing market data (pass --api-key or set DATABENTO_API_KEY)")
	}
	return nil
}

func (d *Downloader) postGetRange(ctx context.Context, form url.Values, parseLine func([]byte) error) error {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		d.cfg.BaseURL+"/v0/timeseries.get_range",
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.SetBasicAuth(strings.TrimSpace(d.cfg.APIKey), "")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := d.cfg.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := extractDatabentoError(bodyBytes)
		return fmt.Errorf("HTTP %d from Databento: %s", resp.StatusCode, msg)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if err := parseLine([]byte(line)); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read response stream: %w", err)
	}
	return nil
}

func (d *Downloader) fetchUnderlyingBars(ctx context.Context, sym, startISO, endISO string) ([]UnderlyingBarRow, error) {
	form := url.Values{
		"dataset":     {d.cfg.EquityDataset},
		"schema":      {"ohlcv-1m"},
		"stype_in":    {"raw_symbol"},
		"symbols":     {sym},
		"start":       {startISO},
		"end":         {endISO},
		"encoding":    {"json"},
		"map_symbols": {"true"},
		"pretty_px":   {"true"},
		"pretty_ts":   {"false"},
	}

	var rows []UnderlyingBarRow
	err := d.postGetRange(ctx, form, func(line []byte) error {
		var rec dbnJSONRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return fmt.Errorf("decode ohlcv-1m JSON: %w", err)
		}
		tsNs := rec.eventTsNs()
		if tsNs <= 0 {
			return nil
		}
		closePx := parseFlexibleFloat(rec.Close)
		if closePx <= 0 {
			closePx = parseFlexibleFloat(rec.Price)
		}
		if closePx <= 0 {
			return nil
		}
		openPx := parseFlexibleFloat(rec.Open)
		if openPx <= 0 {
			openPx = closePx
		}
		highPx := parseFlexibleFloat(rec.High)
		if highPx <= 0 {
			highPx = closePx
		}
		lowPx := parseFlexibleFloat(rec.Low)
		if lowPx <= 0 {
			lowPx = closePx
		}
		rows = append(rows, UnderlyingBarRow{
			Symbol: sym,
			TsNs:   tsNs,
			Open:   openPx,
			High:   highPx,
			Low:    lowPx,
			Close:  closePx,
			Volume: parseFlexibleInt64(rec.Volume),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(rows, func(i, j int) bool {
		return rows[i].TsNs < rows[j].TsNs
	})
	return rows, nil
}

func (d *Downloader) fetchOptionQuotes(ctx context.Context, sym, startISO, endISO string) ([]OptionQuoteRow, error) {
	form := url.Values{
		"dataset":     {d.cfg.OptionDataset},
		"schema":      {"cbbo-1m"},
		"stype_in":    {"parent"},
		"symbols":     {sym + ".OPT"},
		"start":       {startISO},
		"end":         {endISO},
		"encoding":    {"json"},
		"map_symbols": {"true"},
		"pretty_px":   {"true"},
		"pretty_ts":   {"false"},
	}

	var rows []OptionQuoteRow
	err := d.postGetRange(ctx, form, func(line []byte) error {
		var rec dbnJSONRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return fmt.Errorf("decode cbbo-1m JSON: %w", err)
		}
		rawSym := strings.TrimSpace(rec.Symbol)
		if rawSym == "" {
			return nil
		}
		occ, err := sim.ParseOCC(rawSym)
		if err != nil {
			return nil
		}
		tsNs := rec.recvOrEventTsNs()
		if tsNs <= 0 {
			return nil
		}

		bid, ask := rec.bidAsk()
		if bid <= 0 && ask <= 0 {
			return nil
		}
		rows = append(rows, OptionQuoteRow{
			Underlying: occ.Underlying,
			Expiration: occ.Expiration,
			TsNs:       tsNs,
			RawSymbol:  rawSym,
			OptionType: occ.OptionType,
			Strike:     occ.Strike,
			Bid:        bid,
			Ask:        ask,
			Last:       parseFlexibleFloat(rec.Price),
			Volume:     parseFlexibleInt64(rec.Size),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].TsNs != rows[j].TsNs {
			return rows[i].TsNs < rows[j].TsNs
		}
		return rows[i].RawSymbol < rows[j].RawSymbol
	})
	return rows, nil
}

func (d *Downloader) fetchOptionOI(ctx context.Context, sym, dateStr, startISO, endISO string) ([]OptionOIRow, error) {
	form := url.Values{
		"dataset":     {d.cfg.OptionDataset},
		"schema":      {"statistics"},
		"stype_in":    {"parent"},
		"symbols":     {sym + ".OPT"},
		"start":       {startISO},
		"end":         {endISO},
		"encoding":    {"json"},
		"map_symbols": {"true"},
		"pretty_px":   {"true"},
		"pretty_ts":   {"false"},
	}

	bySymbol := make(map[string]OptionOIRow)
	err := d.postGetRange(ctx, form, func(line []byte) error {
		var rec dbnJSONRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return fmt.Errorf("decode statistics JSON: %w", err)
		}
		if parseFlexibleInt64(rec.StatType) != 9 {
			return nil
		}
		rawSym := strings.TrimSpace(rec.Symbol)
		if rawSym == "" {
			return nil
		}
		qty := parseFlexibleInt64(rec.Quantity)
		if qty < 0 {
			return nil
		}
		occ, err := sim.ParseOCC(rawSym)
		if err != nil {
			return nil
		}
		bySymbol[rawSym] = OptionOIRow{
			Underlying:   occ.Underlying,
			RawSymbol:    rawSym,
			TradeDate:    dateStr,
			OpenInterest: qty,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	rows := make([]OptionOIRow, 0, len(bySymbol))
	for _, r := range bySymbol {
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].RawSymbol < rows[j].RawSymbol
	})
	return rows, nil
}

type dbnHeaderJSON struct {
	TsEvent json.RawMessage `json:"ts_event"`
	TsRecv  json.RawMessage `json:"ts_recv"`
}

type dbnLevelJSON struct {
	BidPx json.RawMessage `json:"bid_px"`
	AskPx json.RawMessage `json:"ask_px"`
}

type dbnJSONRecord struct {
	Hd       *dbnHeaderJSON  `json:"hd"`
	TsEvent  json.RawMessage `json:"ts_event"`
	TsRecv   json.RawMessage `json:"ts_recv"`
	Symbol   string          `json:"symbol"`
	Open     json.RawMessage `json:"open"`
	High     json.RawMessage `json:"high"`
	Low      json.RawMessage `json:"low"`
	Close    json.RawMessage `json:"close"`
	Volume   json.RawMessage `json:"volume"`
	Price    json.RawMessage `json:"price"`
	Size     json.RawMessage `json:"size"`
	BidPx00  json.RawMessage `json:"bid_px_00"`
	AskPx00  json.RawMessage `json:"ask_px_00"`
	Levels   []dbnLevelJSON  `json:"levels"`
	StatType json.RawMessage `json:"stat_type"`
	Quantity json.RawMessage `json:"quantity"`
}

func (r *dbnJSONRecord) eventTsNs() int64 {
	if ts := parseFlexibleInt64(r.TsEvent); ts > 0 {
		return ts
	}
	if r.Hd != nil {
		if ts := parseFlexibleInt64(r.Hd.TsEvent); ts > 0 {
			return ts
		}
	}
	return parseFlexibleInt64(r.TsRecv)
}

func (r *dbnJSONRecord) recvOrEventTsNs() int64 {
	if ts := parseFlexibleInt64(r.TsRecv); ts > 0 {
		return ts
	}
	if r.Hd != nil {
		if ts := parseFlexibleInt64(r.Hd.TsRecv); ts > 0 {
			return ts
		}
	}
	return r.eventTsNs()
}

func (r *dbnJSONRecord) bidAsk() (float64, float64) {
	if len(r.Levels) > 0 {
		bid := parseFlexibleFloat(r.Levels[0].BidPx)
		ask := parseFlexibleFloat(r.Levels[0].AskPx)
		if bid > 0 || ask > 0 {
			return bid, ask
		}
	}
	return parseFlexibleFloat(r.BidPx00), parseFlexibleFloat(r.AskPx00)
}

func parseFlexibleInt64(raw json.RawMessage) int64 {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0
	}
	s = strings.Trim(s, `"`)
	if s == "" || s == "null" {
		return 0
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func parseFlexibleFloat(raw json.RawMessage) float64 {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0
	}
	s = strings.Trim(s, `"`)
	if s == "" || s == "null" || strings.EqualFold(s, "nan") {
		return 0
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n == databentoUndefPrice || n < 0 {
			return 0
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func extractDatabentoError(body []byte) string {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return "empty error response"
	}
	var payload struct {
		Detail any    `json:"detail"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err == nil {
		if payload.Detail != nil {
			switch d := payload.Detail.(type) {
			case string:
				if strings.TrimSpace(d) != "" {
					return strings.TrimSpace(d)
				}
			default:
				if b, err := json.Marshal(d); err == nil {
					return string(b)
				}
			}
		}
		if strings.TrimSpace(payload.Error) != "" {
			return strings.TrimSpace(payload.Error)
		}
	}
	return trimmed
}

func normalizeSymbolList(symbols []string) []string {
	seen := make(map[string]struct{}, len(symbols))
	out := make([]string, 0, len(symbols))
	for _, raw := range symbols {
		sym := normalizeSym(raw)
		if sym == "" {
			continue
		}
		if _, ok := seen[sym]; ok {
			continue
		}
		seen[sym] = struct{}{}
		out = append(out, sym)
	}
	return out
}
