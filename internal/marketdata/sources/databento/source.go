package databento

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"lazyoption/internal/domain"
	"lazyoption/internal/marketdata"
)

const (
	defaultBaseURL       = "https://hist.databento.com"
	defaultOptionDataset = "OPRA.PILLAR"
	defaultEquityDataset = "EQUS.MINI"
	defaultIndexDataset  = "DBIX.CORE"
	databentoUndefPrice  = int64(9223372036854775807)
)

// Config configures the Databento HistoricalSource client.
type Config struct {
	APIKey        string
	BaseURL       string
	OptionDataset string
	EquityDataset string
	IndexDataset  string
	HTTPClient    *http.Client
}

// Source implements marketdata.HistoricalSource using Databento's Historical HTTP API.
type Source struct {
	cfg                 Config
	mu                  sync.RWMutex
	indexAvailableStart string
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
	if strings.TrimSpace(cfg.IndexDataset) == "" {
		cfg.IndexDataset = defaultIndexDataset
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

func (s *Source) underlyingDataset(sym string) string {
	if domain.IsIndexSymbol(sym) {
		return s.cfg.IndexDataset
	}
	return s.cfg.EquityDataset
}

type databentoHTTPError struct {
	StatusCode int
	Endpoint   string
	Detail     string
}

func (e *databentoHTTPError) Error() string {
	if e.Endpoint != "" {
		return fmt.Sprintf("HTTP %d from Databento %s: %s", e.StatusCode, e.Endpoint, e.Detail)
	}
	return fmt.Sprintf("HTTP %d from Databento: %s", e.StatusCode, e.Detail)
}

func (s *Source) getIndexAvailableStart() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.indexAvailableStart
}

func (s *Source) setIndexAvailableStart(dateStr string) {
	if len(dateStr) < 10 {
		return
	}
	day := dateStr[:10]
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return
	}
	s.mu.Lock()
	if s.indexAvailableStart == "" || day > s.indexAvailableStart {
		s.indexAvailableStart = day
	}
	s.mu.Unlock()
}

func parseDatabentoAvailableStart(detail string) string {
	var env struct {
		Payload struct {
			AvailableStart string `json:"available_start"`
		} `json:"payload"`
		Detail struct {
			Payload struct {
				AvailableStart string `json:"available_start"`
			} `json:"payload"`
		} `json:"detail"`
	}
	if err := json.Unmarshal([]byte(detail), &env); err == nil {
		if len(env.Payload.AvailableStart) >= 10 {
			return env.Payload.AvailableStart[:10]
		}
		if len(env.Detail.Payload.AvailableStart) >= 10 {
			return env.Detail.Payload.AvailableStart[:10]
		}
	}
	return ""
}

func (s *Source) wrapIndexUnderlyingError(sym, dataset string, err error) error {
	if err == nil || !domain.IsIndexSymbol(sym) {
		return err
	}
	var httpErr *databentoHTTPError
	if errors.As(err, &httpErr) {
		if httpErr.StatusCode == http.StatusUnprocessableEntity &&
			(strings.Contains(httpErr.Detail, "dataset_unavailable_range") ||
				strings.Contains(httpErr.Detail, "data_start_before_available_start") ||
				strings.Contains(httpErr.Detail, "available_start")) {
			if avail := parseDatabentoAvailableStart(httpErr.Detail); avail != "" {
				s.setIndexAvailableStart(avail)
			}
			return fmt.Errorf("%w: %v", marketdata.ErrUnderlyingUnavailable, err)
		}
		if httpErr.StatusCode == http.StatusPaymentRequired || httpErr.StatusCode == http.StatusForbidden {
			return fmt.Errorf("%w: %v (hint: index symbol %s requires Databento %s dataset entitlement)", marketdata.ErrUnderlyingUnavailable, err, sym, dataset)
		}
	}
	return err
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
			return &databentoHTTPError{
				StatusCode: resp.StatusCode,
				Detail:     extractDatabentoError(bodyBytes),
			}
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
		return 0, &databentoHTTPError{
			StatusCode: resp.StatusCode,
			Endpoint:   "get_cost",
			Detail:     extractDatabentoError(bodyBytes),
		}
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

// EstimateUnderlyingDayCost returns the USD cost of fetching 1-minute underlying OHLCV bars for (sym, dateStr).
func (s *Source) EstimateUnderlyingDayCost(ctx context.Context, sym, dateStr string) (float64, error) {
	if err := s.requireAPIKey(); err != nil {
		return 0, err
	}
	startISO, endISO, err := marketdata.DayBoundsISO(dateStr)
	if err != nil {
		return 0, err
	}
	normSym := marketdata.NormalizeSymbol(sym)
	dataset := s.underlyingDataset(normSym)
	if domain.IsIndexSymbol(normSym) {
		if avail := s.getIndexAvailableStart(); avail != "" && dateStr < avail {
			return 0, fmt.Errorf("%w: %s %s precedes %s available_start %s", marketdata.ErrUnderlyingUnavailable, normSym, dateStr, dataset, avail)
		}
	}
	cost, err := s.postGetCost(ctx, url.Values{
		"dataset":  {dataset},
		"schema":   {"ohlcv-1m"},
		"stype_in": {"raw_symbol"},
		"symbols":  {normSym},
		"start":    {startISO},
		"end":      {endISO},
	})
	if err != nil {
		return 0, s.wrapIndexUnderlyingError(normSym, dataset, err)
	}
	return cost, nil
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

// FetchUnderlyingDay downloads 1-minute underlying OHLCV bars for (sym, dateStr).
func (s *Source) FetchUnderlyingDay(ctx context.Context, sym, dateStr string) ([]marketdata.UnderlyingBar, error) {
	if err := s.requireAPIKey(); err != nil {
		return nil, err
	}
	startISO, endISO, err := marketdata.DayBoundsISO(dateStr)
	if err != nil {
		return nil, err
	}
	normSym := marketdata.NormalizeSymbol(sym)
	dataset := s.underlyingDataset(normSym)
	if domain.IsIndexSymbol(normSym) {
		if avail := s.getIndexAvailableStart(); avail != "" && dateStr < avail {
			return nil, fmt.Errorf("%w: %s %s precedes %s available_start %s", marketdata.ErrUnderlyingUnavailable, normSym, dateStr, dataset, avail)
		}
	}
	form := url.Values{
		"dataset":     {dataset},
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
		return nil, s.wrapIndexUnderlyingError(normSym, dataset, err)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].TsNs < rows[j].TsNs })
	return rows, nil
}

// FetchOptionDefinitionsDay fetches OPRA instrument definitions for (sym, dateStr)
// and returns sorted active OCC option definitions with contract metadata.
func (s *Source) FetchOptionDefinitionsDay(ctx context.Context, sym, dateStr string) ([]marketdata.OptionDefinition, error) {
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

	byRaw := make(map[string]marketdata.OptionDefinition)
	err = s.postGetRange(ctx, form, func(line []byte) error {
		var rec struct {
			Hd                *dbnHeaderJSON  `json:"hd"`
			InstrumentID      json.RawMessage `json:"instrument_id"`
			RawSymbol         string          `json:"raw_symbol"`
			Symbol            string          `json:"symbol"`
			InstrumentClass   string          `json:"instrument_class"`
			StrikePrice       json.RawMessage `json:"strike_price"`
			UnitOfMeasureQty  json.RawMessage `json:"unit_of_measure_qty"`
			MinPriceIncrement json.RawMessage `json:"min_price_increment"`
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
		occ, err := domain.ParseOCC(rawSym)
		if err != nil || occ.Expiration < dateStr {
			return nil
		}

		instID := parseFlexibleUint32(rec.InstrumentID)
		if instID == 0 && rec.Hd != nil {
			instID = parseFlexibleUint32(rec.Hd.InstrumentID)
		}

		optType := occ.OptionType
		switch strings.ToUpper(strings.TrimSpace(rec.InstrumentClass)) {
		case "C":
			optType = "call"
		case "P":
			optType = "put"
		}

		strike := parseFlexibleFloat(rec.StrikePrice)
		if strike <= 0 {
			strike = occ.Strike
		}

		byRaw[rawSym] = marketdata.OptionDefinition{
			RawSymbol:          rawSym,
			InstrumentID:       instID,
			Expiration:         occ.Expiration,
			OptionType:         optType,
			Strike:             strike,
			ContractMultiplier: parseFlexibleFloat(rec.UnitOfMeasureQty),
			MinPriceIncrement:  parseFlexibleFloat(rec.MinPriceIncrement),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	out := make([]marketdata.OptionDefinition, 0, len(byRaw))
	for _, def := range byRaw {
		out = append(out, def)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Expiration != out[j].Expiration {
			return out[i].Expiration < out[j].Expiration
		}
		return out[i].RawSymbol < out[j].RawSymbol
	})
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
			occ, err := domain.ParseOCC(rawSym)
			if err != nil {
				return nil
			}
			if exp != "" && occ.Expiration != exp {
				return nil
			}
			tsRecvNs := rec.recvOrEventTsNs()
			if tsRecvNs <= 0 {
				return nil
			}
			tsEventNs := rec.strictEventTsNs()
			bid, ask := rec.bidAsk()
			if bid <= 0 && ask <= 0 {
				return nil
			}
			bidSz, askSz := rec.bidAskSize()
			rows = append(rows, marketdata.OptionQuote{
				TsRecvNs:   tsRecvNs,
				TsEventNs:  tsEventNs,
				RawSymbol:  rawSym,
				OptionType: occ.OptionType,
				Strike:     occ.Strike,
				Bid:        bid,
				Ask:        ask,
				BidSize:    bidSz,
				AskSize:    askSz,
				Last:       parseFlexibleFloat(rec.Price),
				LastSize:   parseFlexibleUint32(rec.Size),
				Side:       strings.TrimSpace(rec.Side),
				Flags:      parseFlexibleUint8(rec.Flags),
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].TsRecvNs != rows[j].TsRecvNs {
			return rows[i].TsRecvNs < rows[j].TsRecvNs
		}
		return rows[i].RawSymbol < rows[j].RawSymbol
	})
	return rows, nil
}

type dbnHeaderJSON struct {
	TsEvent      json.RawMessage `json:"ts_event"`
	TsRecv       json.RawMessage `json:"ts_recv"`
	InstrumentID json.RawMessage `json:"instrument_id"`
}

type dbnLevelJSON struct {
	BidPx json.RawMessage `json:"bid_px"`
	AskPx json.RawMessage `json:"ask_px"`
	BidSz json.RawMessage `json:"bid_sz"`
	AskSz json.RawMessage `json:"ask_sz"`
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
	Side     string          `json:"side"`
	Flags    json.RawMessage `json:"flags"`
	BidPx00  json.RawMessage `json:"bid_px_00"`
	AskPx00  json.RawMessage `json:"ask_px_00"`
	BidSz00  json.RawMessage `json:"bid_sz_00"`
	AskSz00  json.RawMessage `json:"ask_sz_00"`
	Levels   []dbnLevelJSON  `json:"levels"`
	StatType json.RawMessage `json:"stat_type"`
	Quantity json.RawMessage `json:"quantity"`
}

func (r *dbnJSONRecord) strictEventTsNs() int64 {
	if ts := parseFlexibleInt64(r.TsEvent); ts > 0 {
		return ts
	}
	if r.Hd != nil {
		if ts := parseFlexibleInt64(r.Hd.TsEvent); ts > 0 {
			return ts
		}
	}
	return 0
}

func (r *dbnJSONRecord) eventTsNs() int64 {
	if ts := r.strictEventTsNs(); ts > 0 {
		return ts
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

func (r *dbnJSONRecord) bidAskSize() (uint32, uint32) {
	if len(r.Levels) > 0 {
		bidSz := parseFlexibleUint32(r.Levels[0].BidSz)
		askSz := parseFlexibleUint32(r.Levels[0].AskSz)
		if bidSz > 0 || askSz > 0 {
			return bidSz, askSz
		}
	}
	return parseFlexibleUint32(r.BidSz00), parseFlexibleUint32(r.AskSz00)
}

func parseFlexibleUint32(raw json.RawMessage) uint32 {
	v := parseFlexibleInt64(raw)
	if v <= 0 {
		return 0
	}
	if v > int64(^uint32(0)) {
		return ^uint32(0)
	}
	return uint32(v)
}

func parseFlexibleUint8(raw json.RawMessage) uint8 {
	v := parseFlexibleInt64(raw)
	if v <= 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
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
