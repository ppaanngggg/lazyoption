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
	"lazyoption/internal/marketdata"
)

const (
	defaultBaseURL       = "https://hist.databento.com"
	defaultOptionDataset = "OPRA.PILLAR"
	defaultEquityDataset = "EQUS.MINI"
	databentoUndefPrice  = int64(9223372036854775807)
)

// Config configures the Databento HistoricalSource client.
type Config struct {
	APIKey        string
	BaseURL       string
	OptionDataset string
	EquityDataset string
	HTTPClient    *http.Client
}

// Source implements marketdata.HistoricalSource using Databento's Historical HTTP API.
type Source struct {
	cfg Config
}

var (
	_ marketdata.HistoricalSource = (*Source)(nil)
	_ marketdata.CostEstimator    = (*Source)(nil)
)

// New constructs a Databento HistoricalSource with sensible defaults.
func New(cfg Config) *Source {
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
	return &Source{cfg: cfg}
}

// Name returns the historical data source identifier.
func (s *Source) Name() string {
	return "databento"
}

func (s *Source) requireAPIKey() error {
	if strings.TrimSpace(s.cfg.APIKey) == "" {
		return fmt.Errorf("databento API key is required to download missing market data (configure in Settings or set DATABENTO_API_KEY)")
	}
	return nil
}

func (s *Source) postGetRange(ctx context.Context, form url.Values, parseLine func([]byte) error) error {
	encoded := form.Encode()
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(1<<uint(attempt-1)) * time.Second
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
			}
		}

		req, err := http.NewRequestWithContext(
			ctx,
			http.MethodPost,
			s.cfg.BaseURL+"/v0/timeseries.get_range",
			strings.NewReader(encoded),
		)
		if err != nil {
			return fmt.Errorf("build request: %w", err)
		}
		req.SetBasicAuth(strings.TrimSpace(s.cfg.APIKey), "")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		resp, err := s.cfg.HTTPClient.Do(req)
		if err != nil {
			return fmt.Errorf("request failed: %w", err)
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
			bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("HTTP %d from Databento: %s", resp.StatusCode, extractDatabentoError(bodyBytes))
			continue
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			return fmt.Errorf("HTTP %d from Databento: %s", resp.StatusCode, extractDatabentoError(bodyBytes))
		}

		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
		var scanErr error
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			if err := parseLine([]byte(line)); err != nil {
				scanErr = err
				break
			}
		}
		if scanErr == nil {
			scanErr = scanner.Err()
		}
		_ = resp.Body.Close()
		if scanErr != nil {
			return fmt.Errorf("read response stream: %w", scanErr)
		}
		return nil
	}
	return lastErr
}

func (s *Source) postGetCost(ctx context.Context, form url.Values) (float64, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		s.cfg.BaseURL+"/v0/metadata.get_cost",
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return 0, fmt.Errorf("build cost request: %w", err)
	}
	req.SetBasicAuth(strings.TrimSpace(s.cfg.APIKey), "")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.cfg.HTTPClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("cost request failed: %w", err)
	}
	bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if readErr != nil {
		return 0, fmt.Errorf("read cost response: %w", readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("HTTP %d from Databento get_cost: %s", resp.StatusCode, extractDatabentoError(bodyBytes))
	}
	var cost float64
	if err := json.Unmarshal(bytesTrimSpace(bodyBytes), &cost); err != nil {
		return 0, fmt.Errorf("decode get_cost response: %w", err)
	}
	if cost < 0 {
		return 0, nil
	}
	return cost, nil
}

func bytesTrimSpace(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

// EstimateUnderlyingDayCost returns the USD cost of fetching 1-minute equity OHLCV bars for (sym, dateStr).
func (s *Source) EstimateUnderlyingDayCost(ctx context.Context, sym, dateStr string) (float64, error) {
	if err := s.requireAPIKey(); err != nil {
		return 0, err
	}
	startISO, endISO, err := marketdata.DayBoundsISO(dateStr)
	if err != nil {
		return 0, err
	}
	return s.postGetCost(ctx, url.Values{
		"dataset":  {s.cfg.EquityDataset},
		"schema":   {"ohlcv-1m"},
		"stype_in": {"raw_symbol"},
		"symbols":  {marketdata.NormalizeSymbol(sym)},
		"start":    {startISO},
		"end":      {endISO},
	})
}

// EstimateOptionDefinitionsDayCost returns the USD cost of fetching OPRA definitions for (sym, dateStr).
func (s *Source) EstimateOptionDefinitionsDayCost(ctx context.Context, sym, dateStr string) (float64, error) {
	if err := s.requireAPIKey(); err != nil {
		return 0, err
	}
	startISO, endISO, err := marketdata.DayBoundsISO(dateStr)
	if err != nil {
		return 0, err
	}
	return s.postGetCost(ctx, url.Values{
		"dataset":  {s.cfg.OptionDataset},
		"schema":   {"definition"},
		"stype_in": {"parent"},
		"symbols":  {marketdata.NormalizeSymbol(sym) + ".OPT"},
		"start":    {startISO},
		"end":      {endISO},
	})
}

// EstimateOptionQuotesCost returns the USD cost of fetching 1-minute OPRA cbbo-1m quotes for rawSymbols.
func (s *Source) EstimateOptionQuotesCost(ctx context.Context, sym, dateStr string, rawSymbols []string) (float64, error) {
	if err := s.requireAPIKey(); err != nil {
		return 0, err
	}
	if len(rawSymbols) == 0 {
		return 0, nil
	}
	startISO, endISO, err := marketdata.DayBoundsISO(dateStr)
	if err != nil {
		return 0, err
	}
	const maxChunk = 1500
	var total float64
	for i := 0; i < len(rawSymbols); i += maxChunk {
		end := i + maxChunk
		if end > len(rawSymbols) {
			end = len(rawSymbols)
		}
		c, err := s.postGetCost(ctx, url.Values{
			"dataset":  {s.cfg.OptionDataset},
			"schema":   {"cbbo-1m"},
			"stype_in": {"raw_symbol"},
			"symbols":  {strings.Join(rawSymbols[i:end], ",")},
			"start":    {startISO},
			"end":      {endISO},
		})
		if err != nil {
			return total, err
		}
		total += c
	}
	return total, nil
}

// FetchUnderlyingDay downloads 1-minute equity OHLCV bars for (sym, dateStr).
func (s *Source) FetchUnderlyingDay(ctx context.Context, sym, dateStr string) ([]marketdata.UnderlyingBar, error) {
	if err := s.requireAPIKey(); err != nil {
		return nil, err
	}
	startISO, endISO, err := marketdata.DayBoundsISO(dateStr)
	if err != nil {
		return nil, err
	}
	normSym := marketdata.NormalizeSymbol(sym)
	form := url.Values{
		"dataset":     {s.cfg.EquityDataset},
		"schema":      {"ohlcv-1m"},
		"stype_in":    {"raw_symbol"},
		"symbols":     {normSym},
		"start":       {startISO},
		"end":         {endISO},
		"encoding":    {"json"},
		"map_symbols": {"true"},
		"pretty_px":   {"true"},
		"pretty_ts":   {"false"},
	}

	var rows []marketdata.UnderlyingBar
	err = s.postGetRange(ctx, form, func(line []byte) error {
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
			return nil
		}
		rows = append(rows, marketdata.UnderlyingBar{
			Symbol: normSym,
			TsNs:   tsNs,
			Open:   parseFlexibleFloat(rec.Open),
			High:   parseFlexibleFloat(rec.High),
			Low:    parseFlexibleFloat(rec.Low),
			Close:  closePx,
			Volume: parseFlexibleInt64(rec.Volume),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].TsNs < rows[j].TsNs })
	return rows, nil
}

// FetchOptionDefinitionsDay fetches OPRA instrument definitions for (sym, dateStr)
// and groups active OCC raw symbols by expiration date (YYYY-MM-DD).
func (s *Source) FetchOptionDefinitionsDay(ctx context.Context, sym, dateStr string) (map[string][]string, error) {
	if err := s.requireAPIKey(); err != nil {
		return nil, err
	}
	startISO, endISO, err := marketdata.DayBoundsISO(dateStr)
	if err != nil {
		return nil, err
	}
	normSym := marketdata.NormalizeSymbol(sym)
	form := url.Values{
		"dataset":     {s.cfg.OptionDataset},
		"schema":      {"definition"},
		"stype_in":    {"parent"},
		"symbols":     {normSym + ".OPT"},
		"start":       {startISO},
		"end":         {endISO},
		"encoding":    {"json"},
		"map_symbols": {"true"},
		"pretty_px":   {"true"},
		"pretty_ts":   {"false"},
	}

	byExpSet := make(map[string]map[string]struct{})
	err = s.postGetRange(ctx, form, func(line []byte) error {
		var rec struct {
			RawSymbol string `json:"raw_symbol"`
			Symbol    string `json:"symbol"`
		}
		if err := json.Unmarshal(line, &rec); err != nil {
			return fmt.Errorf("decode definition JSON: %w", err)
		}
		rawSym := strings.TrimSpace(rec.RawSymbol)
		if rawSym == "" {
			rawSym = strings.TrimSpace(rec.Symbol)
		}
		if rawSym == "" {
			return nil
		}
		occ, err := sim.ParseOCC(rawSym)
		if err != nil || occ.Expiration < dateStr {
			return nil
		}
		m, ok := byExpSet[occ.Expiration]
		if !ok {
			m = make(map[string]struct{})
			byExpSet[occ.Expiration] = m
		}
		m[rawSym] = struct{}{}
		return nil
	})
	if err != nil {
		return nil, err
	}

	out := make(map[string][]string, len(byExpSet))
	for exp, set := range byExpSet {
		syms := make([]string, 0, len(set))
		for raw := range set {
			syms = append(syms, raw)
		}
		sort.Strings(syms)
		out[exp] = syms
	}
	return out, nil
}

// FetchOptionQuotesForExpiration downloads 1-minute OPRA cbbo-1m quotes for a single expiration's
// OCC raw symbols using stype_in=raw_symbol (chunked to stay under Databento's 2,000-symbol limit).
func (s *Source) FetchOptionQuotesForExpiration(ctx context.Context, sym, dateStr, exp string, rawSymbols []string) ([]marketdata.OptionQuote, error) {
	if err := s.requireAPIKey(); err != nil {
		return nil, err
	}
	if len(rawSymbols) == 0 {
		return nil, nil
	}
	startISO, endISO, err := marketdata.DayBoundsISO(dateStr)
	if err != nil {
		return nil, err
	}

	const maxChunk = 1500
	var rows []marketdata.OptionQuote
	for i := 0; i < len(rawSymbols); i += maxChunk {
		end := i + maxChunk
		if end > len(rawSymbols) {
			end = len(rawSymbols)
		}
		chunk := rawSymbols[i:end]
		form := url.Values{
			"dataset":     {s.cfg.OptionDataset},
			"schema":      {"cbbo-1m"},
			"stype_in":    {"raw_symbol"},
			"symbols":     {strings.Join(chunk, ",")},
			"start":       {startISO},
			"end":         {endISO},
			"encoding":    {"json"},
			"map_symbols": {"true"},
			"pretty_px":   {"true"},
			"pretty_ts":   {"false"},
		}
		err := s.postGetRange(ctx, form, func(line []byte) error {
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
			if exp != "" && occ.Expiration != exp {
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
			rows = append(rows, marketdata.OptionQuote{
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
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].TsNs != rows[j].TsNs {
			return rows[i].TsNs < rows[j].TsNs
		}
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
