package alpaca

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"lazyoption/internal/broker"
)

const (
	// PaperBaseURL is the Alpaca Paper Trading API base URL.
	PaperBaseURL = "https://paper-api.alpaca.markets"
	// LiveBaseURL is the Alpaca Live Trading API base URL.
	LiveBaseURL = "https://api.alpaca.markets"
	// DataBaseURL is the Alpaca Market Data API base URL.
	DataBaseURL = "https://data.alpaca.markets"
)

// Client implements broker.MarketDataProvider, broker.TradingBroker, and broker.Broker for Alpaca.
type Client struct {
	tradingBaseURL string
	dataBaseURL    string
	apiKey         string
	apiSecret      string
	httpClient     *http.Client
	nowFunc        func() time.Time
}

var (
	_ broker.MarketDataProvider = (*Client)(nil)
	_ broker.TradingBroker      = (*Client)(nil)
	_ broker.Broker             = (*Client)(nil)
)

// NewClient creates an Alpaca API client for "sandbox" (paper) or "production" (live).
func NewClient(env, apiKey, apiSecret string) *Client {
	tradingURL := PaperBaseURL
	if strings.EqualFold(strings.TrimSpace(env), "production") {
		tradingURL = LiveBaseURL
	}
	return &Client{
		tradingBaseURL: tradingURL,
		dataBaseURL:    DataBaseURL,
		apiKey:         strings.TrimSpace(apiKey),
		apiSecret:      strings.TrimSpace(apiSecret),
		httpClient:     &http.Client{Timeout: 15 * time.Second},
		nowFunc:        time.Now,
	}
}

// NewClientWithBaseURLs creates an Alpaca client with custom base URLs (intended for tests).
func NewClientWithBaseURLs(tradingURL, dataURL, apiKey, apiSecret string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{
		tradingBaseURL: strings.TrimRight(tradingURL, "/"),
		dataBaseURL:    strings.TrimRight(dataURL, "/"),
		apiKey:         strings.TrimSpace(apiKey),
		apiSecret:      strings.TrimSpace(apiSecret),
		httpClient:     hc,
		nowFunc:        time.Now,
	}
}

// Name returns the provider identifier ("alpaca").
func (c *Client) Name() string {
	return "alpaca"
}

type apiError struct {
	Status int
	Body   string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("alpaca error (%d): %s", e.Status, e.Body)
}

func (c *Client) doRequest(ctx context.Context, method, fullURL string, body io.Reader) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, fullURL, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("APCA-API-KEY-ID", c.apiKey)
	req.Header.Set("APCA-API-SECRET-KEY", c.apiSecret)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, &apiError{
			Status: resp.StatusCode,
			Body:   strings.TrimSpace(string(respBody)),
		}
	}
	return respBody, nil
}

// --- TradingBroker: Balances, Positions, Orders ---

type alpacaAccount struct {
	Equity             string `json:"equity"`
	LastEquity         string `json:"last_equity"`
	Cash               string `json:"cash"`
	BuyingPower        string `json:"buying_power"`
	OptionsBuyingPower string `json:"options_buying_power"`
	LongMarketValue    string `json:"long_market_value"`
	ShortMarketValue   string `json:"short_market_value"`
}

// GetBalances fetches equity, cash, and options buying power via GET /v2/account.
func (c *Client) GetBalances(ctx context.Context, _ string) (broker.Balance, error) {
	raw, err := c.doRequest(ctx, http.MethodGet, c.tradingBaseURL+"/v2/account", nil)
	if err != nil {
		return broker.Balance{}, err
	}
	var acct alpacaAccount
	if err := json.Unmarshal(raw, &acct); err != nil {
		return broker.Balance{}, fmt.Errorf("decode alpaca account: %w", err)
	}

	equity := parseFloat(acct.Equity)
	lastEquity := parseFloat(acct.LastEquity)
	cash := parseFloat(acct.Cash)
	optionBP := parseFloat(acct.OptionsBuyingPower)
	if optionBP <= 0 {
		optionBP = parseFloat(acct.BuyingPower)
	}
	marketValue := parseFloat(acct.LongMarketValue) + parseFloat(acct.ShortMarketValue)
	var unrealizedPL float64
	if lastEquity > 0 {
		unrealizedPL = equity - lastEquity
	}

	return broker.Balance{
		TotalEquity:  equity,
		TotalCash:    cash,
		OptionBP:     optionBP,
		MarketValue:  marketValue,
		UnrealizedPL: unrealizedPL,
	}, nil
}

type alpacaPosition struct {
	Symbol    string `json:"symbol"`
	Qty       string `json:"qty"`
	CostBasis string `json:"cost_basis"`
}

// GetPositions fetches open equity and option positions via GET /v2/positions.
func (c *Client) GetPositions(ctx context.Context, _ string) ([]broker.Position, error) {
	raw, err := c.doRequest(ctx, http.MethodGet, c.tradingBaseURL+"/v2/positions", nil)
	if err != nil {
		return nil, err
	}
	var items []alpacaPosition
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("decode alpaca positions: %w", err)
	}
	out := make([]broker.Position, 0, len(items))
	for _, it := range items {
		out = append(out, broker.Position{
			Symbol:    strings.TrimSpace(it.Symbol),
			Quantity:  parseFloat(it.Qty),
			CostBasis: parseFloat(it.CostBasis),
		})
	}
	return out, nil
}

// --- MarketDataProvider: Quotes, Expirations, Option Chains ---

type stockSnapshot struct {
	LatestTrade *struct {
		P float64 `json:"p"`
	} `json:"latestTrade"`
	LatestQuote *struct {
		BP float64 `json:"bp"`
		AP float64 `json:"ap"`
	} `json:"latestQuote"`
	DailyBar *struct {
		C float64 `json:"c"`
	} `json:"dailyBar"`
	PrevDailyBar *struct {
		C float64 `json:"c"`
	} `json:"prevDailyBar"`
}

// GetQuotes fetches latest underlying prices via GET /v2/stocks/snapshots (falling back to feed=iex on 403).
func (c *Client) GetQuotes(ctx context.Context, symbols []string) (map[string]float64, error) {
	cleaned := make([]string, 0, len(symbols))
	seen := make(map[string]struct{}, len(symbols))
	for _, s := range symbols {
		u := strings.ToUpper(strings.TrimSpace(s))
		if u == "" {
			continue
		}
		if _, ok := seen[u]; ok {
			continue
		}
		seen[u] = struct{}{}
		cleaned = append(cleaned, u)
	}
	if len(cleaned) == 0 {
		return map[string]float64{}, nil
	}

	raw, err := c.fetchStockSnapshots(ctx, cleaned, "")
	if err != nil {
		if aErr, ok := err.(*apiError); ok && aErr.Status == http.StatusForbidden {
			raw, err = c.fetchStockSnapshots(ctx, cleaned, "iex")
		}
		if err != nil {
			return nil, err
		}
	}

	var snapshots map[string]stockSnapshot
	if err := json.Unmarshal(raw, &snapshots); err != nil {
		return nil, fmt.Errorf("decode alpaca stock snapshots: %w", err)
	}

	out := make(map[string]float64, len(snapshots))
	for sym, snap := range snapshots {
		if px := extractStockPrice(snap); px > 0 {
			out[strings.ToUpper(strings.TrimSpace(sym))] = px
		}
	}
	return out, nil
}

func (c *Client) fetchStockSnapshots(ctx context.Context, symbols []string, feed string) ([]byte, error) {
	q := url.Values{}
	q.Set("symbols", strings.Join(symbols, ","))
	if feed != "" {
		q.Set("feed", feed)
	}
	return c.doRequest(ctx, http.MethodGet, c.dataBaseURL+"/v2/stocks/snapshots?"+q.Encode(), nil)
}

func extractStockPrice(snap stockSnapshot) float64 {
	if snap.LatestTrade != nil && snap.LatestTrade.P > 0 {
		return snap.LatestTrade.P
	}
	if snap.LatestQuote != nil && snap.LatestQuote.BP > 0 && snap.LatestQuote.AP > 0 {
		return (snap.LatestQuote.BP + snap.LatestQuote.AP) / 2.0
	}
	if snap.DailyBar != nil && snap.DailyBar.C > 0 {
		return snap.DailyBar.C
	}
	if snap.PrevDailyBar != nil && snap.PrevDailyBar.C > 0 {
		return snap.PrevDailyBar.C
	}
	return 0
}

type alpacaOptionContract struct {
	Symbol           string `json:"symbol"`
	UnderlyingSymbol string `json:"underlying_symbol"`
	Type             string `json:"type"`
	StrikePrice      string `json:"strike_price"`
	ExpirationDate   string `json:"expiration_date"`
	OpenInterest     string `json:"open_interest"`
	ClosePrice       string `json:"close_price"`
}

type optionContractsResponse struct {
	OptionContracts []alpacaOptionContract `json:"option_contracts"`
	NextPageToken   *string                `json:"next_page_token"`
}

const maxOptionPages = 20

// GetExpirations returns sorted unique option expiration dates (YYYY-MM-DD) for symbol within the next 365 days.
func (c *Client) GetExpirations(ctx context.Context, symbol string) ([]string, error) {
	sym := strings.ToUpper(strings.TrimSpace(symbol))
	today := c.nowFunc().UTC().Format("2006-01-02")
	maxDate := c.nowFunc().UTC().AddDate(1, 0, 0).Format("2006-01-02")

	contracts, err := c.fetchOptionContracts(ctx, sym, "", today, maxDate)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, ct := range contracts {
		exp := strings.TrimSpace(ct.ExpirationDate)
		if exp == "" {
			continue
		}
		if _, ok := seen[exp]; !ok {
			seen[exp] = struct{}{}
			out = append(out, exp)
		}
	}
	sort.Strings(out)
	return out, nil
}

type optionSnapshot struct {
	LatestQuote *struct {
		BP float64 `json:"bp"`
		AP float64 `json:"ap"`
	} `json:"latestQuote"`
	LatestTrade *struct {
		P float64 `json:"p"`
		S int64   `json:"s"`
	} `json:"latestTrade"`
}

type optionSnapshotsResponse struct {
	Snapshots     map[string]optionSnapshot `json:"snapshots"`
	NextPageToken *string                   `json:"next_page_token"`
}

// GetOptionChain fetches active option contracts and raw quotes for symbol & expiration.
// Greeks and IV are intentionally left zeroed so LazyOption computes them locally via Black-Scholes.
func (c *Client) GetOptionChain(ctx context.Context, symbol, expiration string) ([]broker.OptionContract, error) {
	sym := strings.ToUpper(strings.TrimSpace(symbol))
	exp := strings.TrimSpace(expiration)

	contracts, err := c.fetchOptionContracts(ctx, sym, exp, "", "")
	if err != nil {
		return nil, err
	}
	if len(contracts) == 0 {
		return []broker.OptionContract{}, nil
	}

	snaps, err := c.fetchOptionSnapshots(ctx, sym, exp)
	if err != nil {
		return nil, err
	}

	out := make([]broker.OptionContract, 0, len(contracts))
	for _, ct := range contracts {
		occ := normalizeOCCSymbol(ct.Symbol)
		if occ == "" {
			continue
		}
		underlying := strings.ToUpper(strings.TrimSpace(ct.UnderlyingSymbol))
		if underlying == "" {
			underlying = sym
		}
		optType := strings.ToLower(strings.TrimSpace(ct.Type))
		strike := parseFloat(ct.StrikePrice)
		oi, _ := strconv.ParseInt(strings.TrimSpace(ct.OpenInterest), 10, 64)

		var bid, ask, last float64
		var vol int64
		if snap, ok := snaps[occ]; ok {
			if snap.LatestQuote != nil {
				bid = snap.LatestQuote.BP
				ask = snap.LatestQuote.AP
			}
			if snap.LatestTrade != nil {
				last = snap.LatestTrade.P
				vol = snap.LatestTrade.S
			}
		}
		if last <= 0 {
			last = parseFloat(ct.ClosePrice)
		}

		out = append(out, broker.OptionContract{
			Symbol:         occ,
			Underlying:     underlying,
			OptionType:     optType,
			Strike:         strike,
			ExpirationDate: strings.TrimSpace(ct.ExpirationDate),
			Bid:            bid,
			Ask:            ask,
			Last:           last,
			Volume:         vol,
			OpenInterest:   oi,
		})
	}
	return out, nil
}

func (c *Client) fetchOptionContracts(ctx context.Context, symbol, exactExp, expGTE, expLTE string) ([]alpacaOptionContract, error) {
	var all []alpacaOptionContract
	pageToken := ""
	for page := 0; page < maxOptionPages; page++ {
		q := url.Values{}
		q.Set("underlying_symbols", symbol)
		q.Set("status", "active")
		q.Set("limit", "1000")
		if exactExp != "" {
			q.Set("expiration_date", exactExp)
		} else {
			if expGTE != "" {
				q.Set("expiration_date_gte", expGTE)
			}
			if expLTE != "" {
				q.Set("expiration_date_lte", expLTE)
			}
		}
		if pageToken != "" {
			q.Set("page_token", pageToken)
		}

		raw, err := c.doRequest(ctx, http.MethodGet, c.tradingBaseURL+"/v2/options/contracts?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		var resp optionContractsResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, fmt.Errorf("decode alpaca option contracts: %w", err)
		}
		all = append(all, resp.OptionContracts...)
		if resp.NextPageToken == nil || strings.TrimSpace(*resp.NextPageToken) == "" {
			break
		}
		pageToken = strings.TrimSpace(*resp.NextPageToken)
	}
	return all, nil
}

func (c *Client) fetchOptionSnapshots(ctx context.Context, symbol, exactExp string) (map[string]optionSnapshot, error) {
	out := make(map[string]optionSnapshot)
	pageToken := ""
	for page := 0; page < maxOptionPages; page++ {
		q := url.Values{}
		q.Set("limit", "1000")
		if exactExp != "" {
			q.Set("expiration_date", exactExp)
		}
		if pageToken != "" {
			q.Set("page_token", pageToken)
		}

		endpoint := fmt.Sprintf("%s/v1beta1/options/snapshots/%s?%s", c.dataBaseURL, url.PathEscape(symbol), q.Encode())
		raw, err := c.doRequest(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		var resp optionSnapshotsResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, fmt.Errorf("decode alpaca option snapshots: %w", err)
		}
		for k, v := range resp.Snapshots {
			norm := normalizeOCCSymbol(k)
			if norm != "" {
				out[norm] = v
			}
		}
		if resp.NextPageToken == nil || strings.TrimSpace(*resp.NextPageToken) == "" {
			break
		}
		pageToken = strings.TrimSpace(*resp.NextPageToken)
	}
	return out, nil
}

// --- TradingBroker: Order Execution ---

type alpacaMlegLeg struct {
	Symbol         string `json:"symbol"`
	Side           string `json:"side"`
	RatioQty       string `json:"ratio_qty"`
	PositionIntent string `json:"position_intent"`
}

type alpacaOrderRequest struct {
	Symbol         string          `json:"symbol,omitempty"`
	Qty            string          `json:"qty"`
	Side           string          `json:"side,omitempty"`
	PositionIntent string          `json:"position_intent,omitempty"`
	Type           string          `json:"type"`
	TimeInForce    string          `json:"time_in_force"`
	LimitPrice     string          `json:"limit_price,omitempty"`
	OrderClass     string          `json:"order_class,omitempty"`
	ClientOrderID  string          `json:"client_order_id,omitempty"`
	Legs           []alpacaMlegLeg `json:"legs,omitempty"`
}

type alpacaOrderResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// PlaceOrder submits a single-leg or multi-leg (order_class="mleg") options order via POST /v2/orders.
func (c *Client) PlaceOrder(ctx context.Context, _ string, req broker.OrderRequest) (broker.OrderResponse, error) {
	if len(req.Legs) == 0 {
		return broker.OrderResponse{}, fmt.Errorf("alpaca PlaceOrder requires at least 1 leg")
	}

	orderType := "limit"
	if strings.EqualFold(strings.TrimSpace(req.OrderType), "market") {
		orderType = "market"
	}
	tif := "day"
	if strings.EqualFold(strings.TrimSpace(req.Duration), "gtc") {
		tif = "gtc"
	}

	var clientOrderID string
	if tag := strings.TrimSpace(req.Tag); tag != "" {
		clientOrderID = tag
		if len(clientOrderID) > 48 {
			clientOrderID = clientOrderID[:48]
		}
	}

	var payload alpacaOrderRequest
	if len(req.Legs) == 1 {
		leg := req.Legs[0]
		qty := leg.Quantity
		if qty < 1 {
			qty = 1
		}
		side, intent := mapLegSideAndIntent(leg.Action)
		payload = alpacaOrderRequest{
			Symbol:         normalizeOCCSymbol(leg.OptionSymbol),
			Qty:            strconv.Itoa(qty),
			Side:           side,
			PositionIntent: intent,
			Type:           orderType,
			TimeInForce:    tif,
			ClientOrderID:  clientOrderID,
		}
		if orderType == "limit" {
			payload.LimitPrice = fmt.Sprintf("%.2f", math.Abs(req.Price))
		}
	} else {
		rootQty := req.Legs[0].Quantity
		if rootQty < 1 {
			rootQty = 1
		}
		for _, l := range req.Legs[1:] {
			q := l.Quantity
			if q < 1 {
				q = 1
			}
			rootQty = gcd(rootQty, q)
		}
		if rootQty < 1 {
			rootQty = 1
		}

		legs := make([]alpacaMlegLeg, 0, len(req.Legs))
		for _, l := range req.Legs {
			q := l.Quantity
			if q < 1 {
				q = 1
			}
			side, intent := mapLegSideAndIntent(l.Action)
			legs = append(legs, alpacaMlegLeg{
				Symbol:         normalizeOCCSymbol(l.OptionSymbol),
				Side:           side,
				RatioQty:       strconv.Itoa(q / rootQty),
				PositionIntent: intent,
			})
		}

		payload = alpacaOrderRequest{
			OrderClass:    "mleg",
			Qty:           strconv.Itoa(rootQty),
			Type:          orderType,
			TimeInForce:   "day",
			ClientOrderID: clientOrderID,
			Legs:          legs,
		}
		if orderType == "limit" {
			// Alpaca mleg net limit_price: negative = net credit, positive = net debit.
			price := math.Abs(req.Price)
			if strings.EqualFold(strings.TrimSpace(req.OrderType), "credit") {
				price = -price
			}
			payload.LimitPrice = fmt.Sprintf("%.2f", price)
		}
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return broker.OrderResponse{}, fmt.Errorf("marshal alpaca order: %w", err)
	}
	raw, err := c.doRequest(ctx, http.MethodPost, c.tradingBaseURL+"/v2/orders", bytes.NewReader(bodyBytes))
	if err != nil {
		return broker.OrderResponse{}, err
	}
	var resp alpacaOrderResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return broker.OrderResponse{}, fmt.Errorf("decode alpaca place order: %w", err)
	}
	if strings.TrimSpace(resp.ID) == "" {
		return broker.OrderResponse{}, fmt.Errorf("alpaca place order returned empty order id: %s", strings.TrimSpace(string(raw)))
	}
	return broker.OrderResponse{
		ID:     resp.ID,
		Status: normalizeAlpacaStatus(resp.Status),
	}, nil
}

type alpacaOrder struct {
	ID             string        `json:"id"`
	ClientOrderID  string        `json:"client_order_id"`
	OrderClass     string        `json:"order_class"`
	Symbol         string        `json:"symbol"`
	Side           string        `json:"side"`
	Qty            string        `json:"qty"`
	FilledQty      string        `json:"filled_qty"`
	Type           string        `json:"type"`
	TimeInForce    string        `json:"time_in_force"`
	LimitPrice     *string       `json:"limit_price"`
	FilledAvgPrice *string       `json:"filled_avg_price"`
	Status         string        `json:"status"`
	ReplacedBy     *string       `json:"replaced_by"`
	CreatedAt      string        `json:"created_at"`
	UpdatedAt      string        `json:"updated_at"`
	Legs           []alpacaOrder `json:"legs"`
}

// GetOrders fetches recent orders via GET /v2/orders?status=all&limit=100&nested=true.
func (c *Client) GetOrders(ctx context.Context, _ string) ([]broker.BrokerOrder, error) {
	raw, err := c.doRequest(ctx, http.MethodGet, c.tradingBaseURL+"/v2/orders?status=all&limit=100&nested=true", nil)
	if err != nil {
		return nil, err
	}
	var items []alpacaOrder
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("decode alpaca orders: %w", err)
	}

	out := make([]broker.BrokerOrder, 0, len(items))
	for _, it := range items {
		var limitPx, fillPx float64
		if it.LimitPrice != nil {
			limitPx = math.Abs(parseFloat(*it.LimitPrice))
		}
		if it.FilledAvgPrice != nil {
			fillPx = math.Abs(parseFloat(*it.FilledAvgPrice))
		}
		optSym := ""
		if len(it.Legs) == 0 && len(it.Symbol) > 6 {
			optSym = it.Symbol
		}
		var replacedBy string
		if it.ReplacedBy != nil {
			replacedBy = strings.TrimSpace(*it.ReplacedBy)
		}
		out = append(out, broker.BrokerOrder{
			ID:              it.ID,
			Class:           it.OrderClass,
			Symbol:          it.Symbol,
			OptionSymbol:    optSym,
			Side:            it.Side,
			Quantity:        parseFloat(it.Qty),
			Type:            it.Type,
			Duration:        it.TimeInForce,
			Price:           limitPx,
			AvgFillPrice:    fillPx,
			ExecQuantity:    parseFloat(it.FilledQty),
			Status:          normalizeAlpacaStatus(it.Status),
			Tag:             it.ClientOrderID,
			ReplacedBy:      replacedBy,
			CreateDate:      it.CreatedAt,
			TransactionDate: it.UpdatedAt,
		})
	}
	return out, nil
}

// CancelOrder cancels an open order via DELETE /v2/orders/{orderID}.
func (c *Client) CancelOrder(ctx context.Context, _ string, orderID string) error {
	_, err := c.doRequest(ctx, http.MethodDelete, c.tradingBaseURL+"/v2/orders/"+url.PathEscape(strings.TrimSpace(orderID)), nil)
	return err
}

// ModifyOrder replaces an open order via PATCH /v2/orders/{orderID} and returns the new replacement order ID.
func (c *Client) ModifyOrder(ctx context.Context, _ string, orderID string, req broker.ModifyOrderRequest) (broker.OrderResponse, error) {
	tif := "day"
	if !req.MultiLeg && strings.EqualFold(strings.TrimSpace(req.Duration), "gtc") {
		tif = "gtc"
	}

	payload := struct {
		Qty         string `json:"qty,omitempty"`
		TimeInForce string `json:"time_in_force,omitempty"`
		LimitPrice  string `json:"limit_price,omitempty"`
	}{
		TimeInForce: tif,
	}
	if req.Quantity > 0 {
		payload.Qty = strconv.Itoa(req.Quantity)
	}
	if !strings.EqualFold(strings.TrimSpace(req.OrderType), "market") {
		price := math.Abs(req.Price)
		if req.MultiLeg && strings.EqualFold(strings.TrimSpace(req.OrderType), "credit") {
			price = -price
		}
		payload.LimitPrice = fmt.Sprintf("%.2f", price)
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return broker.OrderResponse{}, fmt.Errorf("marshal alpaca modify order: %w", err)
	}
	raw, err := c.doRequest(ctx, http.MethodPatch, c.tradingBaseURL+"/v2/orders/"+url.PathEscape(strings.TrimSpace(orderID)), bytes.NewReader(bodyBytes))
	if err != nil {
		return broker.OrderResponse{}, err
	}
	var resp alpacaOrderResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return broker.OrderResponse{}, fmt.Errorf("decode alpaca modify order: %w", err)
	}
	if strings.TrimSpace(resp.ID) == "" {
		return broker.OrderResponse{}, fmt.Errorf("alpaca modify order returned empty order id: %s", strings.TrimSpace(string(raw)))
	}
	return broker.OrderResponse{
		ID:     resp.ID,
		Status: normalizeAlpacaStatus(resp.Status),
	}, nil
}

func mapLegSideAndIntent(action string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "buy", "buy_to_open":
		return "buy", "buy_to_open"
	case "buy_to_close":
		return "buy", "buy_to_close"
	case "sell_to_close":
		return "sell", "sell_to_close"
	default:
		return "sell", "sell_to_open"
	}
}

func normalizeAlpacaStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "new", "accepted", "pending_new", "accepted_for_bidding", "held":
		return "open"
	case "partially_filled":
		return "partially_filled"
	case "filled":
		return "filled"
	case "pending_cancel":
		return "pending_cancel"
	case "canceled", "replaced", "done_for_day":
		return "canceled"
	case "expired":
		return "expired"
	case "rejected", "suspended":
		return "rejected"
	default:
		return strings.ToLower(strings.TrimSpace(status))
	}
}

func normalizeOCCSymbol(sym string) string {
	return strings.ReplaceAll(strings.TrimSpace(sym), " ", "")
}

func parseFloat(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return v
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	if a < 0 {
		return -a
	}
	return a
}
