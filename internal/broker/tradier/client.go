package tradier

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"lazyoption/internal/broker"
)

const (
	SandboxBaseURL    = "https://sandbox.tradier.com/v1"
	ProductionBaseURL = "https://api.tradier.com/v1"
)

// Client implements broker.MarketDataProvider, broker.TradingBroker, and broker.Broker for Tradier.
type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

var (
	_ broker.MarketDataProvider = (*Client)(nil)
	_ broker.TradingBroker      = (*Client)(nil)
	_ broker.Broker             = (*Client)(nil)
)

// NewClient creates a new Tradier API client.
func NewClient(env, token string) *Client {
	base := SandboxBaseURL
	if strings.EqualFold(env, "production") {
		base = ProductionBaseURL
	}
	return &Client{
		baseURL: base,
		token:   token,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

func (c *Client) Name() string {
	return "tradier"
}

func (c *Client) doRequest(ctx context.Context, method, path string, body io.Reader, contentType string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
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
		return nil, fmt.Errorf("tradier error (%d): %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return respBody, nil
}

func (c *Client) get(ctx context.Context, path string) ([]byte, error) {
	return c.doRequest(ctx, http.MethodGet, path, nil, "")
}

func (c *Client) postForm(ctx context.Context, path string, form url.Values) ([]byte, error) {
	return c.doRequest(ctx, http.MethodPost, path, strings.NewReader(form.Encode()), "application/x-www-form-urlencoded")
}

func (c *Client) putForm(ctx context.Context, path string, form url.Values) ([]byte, error) {
	return c.doRequest(ctx, http.MethodPut, path, strings.NewReader(form.Encode()), "application/x-www-form-urlencoded")
}

func (c *Client) delete(ctx context.Context, path string) ([]byte, error) {
	return c.doRequest(ctx, http.MethodDelete, path, nil, "")
}

func (c *Client) GetBalances(ctx context.Context, accountID string) (broker.Balance, error) {
	raw, err := c.get(ctx, fmt.Sprintf("/accounts/%s/balances", url.PathEscape(accountID)))
	if err != nil {
		return broker.Balance{}, err
	}

	var payload struct {
		Balances struct {
			TotalEquity float64 `json:"total_equity"`
			TotalCash   float64 `json:"total_cash"`
			MarketValue float64 `json:"market_value"`
			OpenPL      float64 `json:"open_pl"`
			Margin      struct {
				OptionBuyingPower float64 `json:"option_buying_power"`
			} `json:"margin"`
			Cash struct {
				CashAvailable float64 `json:"cash_available"`
			} `json:"cash"`
		} `json:"balances"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return broker.Balance{}, fmt.Errorf("decode tradier balances: %w", err)
	}

	bp := payload.Balances.Margin.OptionBuyingPower
	if bp == 0 {
		bp = payload.Balances.Cash.CashAvailable
	}

	return broker.Balance{
		TotalEquity:  payload.Balances.TotalEquity,
		TotalCash:    payload.Balances.TotalCash,
		OptionBP:     bp,
		MarketValue:  payload.Balances.MarketValue,
		UnrealizedPL: payload.Balances.OpenPL,
	}, nil
}

func (c *Client) GetPositions(ctx context.Context, accountID string) ([]broker.Position, error) {
	raw, err := c.get(ctx, fmt.Sprintf("/accounts/%s/positions", url.PathEscape(accountID)))
	if err != nil {
		return nil, err
	}

	var root struct {
		Positions json.RawMessage `json:"positions"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("decode tradier positions root: %w", err)
	}
	if len(root.Positions) == 0 || string(root.Positions) == "null" {
		return nil, nil
	}

	var holder struct {
		Position json.RawMessage `json:"position"`
	}
	if err := json.Unmarshal(root.Positions, &holder); err != nil {
		return nil, nil
	}
	if len(holder.Position) == 0 || string(holder.Position) == "null" {
		return nil, nil
	}

	type tradierPos struct {
		Symbol       string  `json:"symbol"`
		Quantity     float64 `json:"quantity"`
		CostBasis    float64 `json:"cost_basis"`
		DateAcquired string  `json:"date_acquired"`
	}

	var items []tradierPos
	if trimmed := strings.TrimSpace(string(holder.Position)); strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(holder.Position, &items); err != nil {
			return nil, fmt.Errorf("decode tradier position array: %w", err)
		}
	} else {
		var single tradierPos
		if err := json.Unmarshal(holder.Position, &single); err != nil {
			return nil, fmt.Errorf("decode tradier position item: %w", err)
		}
		items = append(items, single)
	}

	out := make([]broker.Position, 0, len(items))
	for _, it := range items {
		out = append(out, broker.Position{
			Symbol:       it.Symbol,
			Quantity:     it.Quantity,
			CostBasis:    it.CostBasis,
			DateAcquired: it.DateAcquired,
		})
	}
	return out, nil
}

func (c *Client) GetQuotes(ctx context.Context, symbols []string) (map[string]float64, error) {
	cleaned := make([]string, 0, len(symbols))
	for _, s := range symbols {
		s = strings.ToUpper(strings.TrimSpace(s))
		if s != "" {
			cleaned = append(cleaned, s)
		}
	}
	if len(cleaned) == 0 {
		return map[string]float64{}, nil
	}

	q := url.Values{}
	q.Set("symbols", strings.Join(cleaned, ","))
	raw, err := c.get(ctx, "/markets/quotes?"+q.Encode())
	if err != nil {
		return nil, err
	}

	var root struct {
		Quotes json.RawMessage `json:"quotes"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("decode tradier quotes root: %w", err)
	}
	if len(root.Quotes) == 0 || string(root.Quotes) == "null" {
		return map[string]float64{}, nil
	}

	var holder struct {
		Quote json.RawMessage `json:"quote"`
	}
	if err := json.Unmarshal(root.Quotes, &holder); err != nil {
		return nil, fmt.Errorf("decode tradier quotes holder: %w", err)
	}
	if len(holder.Quote) == 0 || string(holder.Quote) == "null" {
		return map[string]float64{}, nil
	}

	type tradierQuote struct {
		Symbol string  `json:"symbol"`
		Last   float64 `json:"last"`
		Bid    float64 `json:"bid"`
		Ask    float64 `json:"ask"`
		Close  float64 `json:"close"`
	}

	var items []tradierQuote
	if trimmed := strings.TrimSpace(string(holder.Quote)); strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(holder.Quote, &items); err != nil {
			return nil, fmt.Errorf("decode tradier quote array: %w", err)
		}
	} else {
		var single tradierQuote
		if err := json.Unmarshal(holder.Quote, &single); err != nil {
			return nil, fmt.Errorf("decode tradier quote item: %w", err)
		}
		items = append(items, single)
	}

	out := make(map[string]float64, len(items))
	for _, it := range items {
		sym := strings.ToUpper(strings.TrimSpace(it.Symbol))
		if sym == "" {
			continue
		}
		price := it.Last
		if price <= 0 && it.Bid > 0 && it.Ask > 0 {
			price = (it.Bid + it.Ask) / 2.0
		}
		if price <= 0 && it.Close > 0 {
			price = it.Close
		}
		if price > 0 {
			out[sym] = price
		}
	}
	return out, nil
}

func (c *Client) GetExpirations(ctx context.Context, symbol string) ([]string, error) {
	q := url.Values{}
	q.Set("symbol", strings.ToUpper(symbol))
	q.Set("includeAllRoots", "true")

	raw, err := c.get(ctx, "/markets/options/expirations?"+q.Encode())
	if err != nil {
		return nil, err
	}

	var payload struct {
		Expirations struct {
			Date json.RawMessage `json:"date"`
		} `json:"expirations"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("decode tradier expirations: %w", err)
	}
	if len(payload.Expirations.Date) == 0 || string(payload.Expirations.Date) == "null" {
		return nil, nil
	}

	var dates []string
	if strings.HasPrefix(strings.TrimSpace(string(payload.Expirations.Date)), "[") {
		if err := json.Unmarshal(payload.Expirations.Date, &dates); err != nil {
			return nil, err
		}
	} else {
		var single string
		if err := json.Unmarshal(payload.Expirations.Date, &single); err != nil {
			return nil, err
		}
		dates = []string{single}
	}
	return dates, nil
}

func (c *Client) GetOptionChain(ctx context.Context, symbol, expiration string) ([]broker.OptionContract, error) {
	q := url.Values{}
	q.Set("symbol", strings.ToUpper(symbol))
	q.Set("expiration", expiration)
	q.Set("greeks", "false")

	raw, err := c.get(ctx, "/markets/options/chains?"+q.Encode())
	if err != nil {
		return nil, err
	}

	var payload struct {
		Options struct {
			Option []struct {
				Symbol         string  `json:"symbol"`
				Underlying     string  `json:"underlying"`
				OptionType     string  `json:"option_type"`
				Strike         float64 `json:"strike"`
				ExpirationDate string  `json:"expiration_date"`
				Bid            float64 `json:"bid"`
				Ask            float64 `json:"ask"`
				Last           float64 `json:"last"`
				Volume         int64   `json:"volume"`
				OpenInterest   int64   `json:"open_interest"`
			} `json:"option"`
		} `json:"options"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("decode tradier option chain: %w", err)
	}

	out := make([]broker.OptionContract, 0, len(payload.Options.Option))
	for _, opt := range payload.Options.Option {
		out = append(out, broker.OptionContract{
			Symbol:         opt.Symbol,
			Underlying:     opt.Underlying,
			OptionType:     opt.OptionType,
			Strike:         opt.Strike,
			ExpirationDate: opt.ExpirationDate,
			Bid:            opt.Bid,
			Ask:            opt.Ask,
			Last:           opt.Last,
			Volume:         opt.Volume,
			OpenInterest:   opt.OpenInterest,
		})
	}
	return out, nil
}

func mapTradierOptionSide(action string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "sell", "sell_to_open":
		return "sell_to_open", nil
	case "buy", "buy_to_open":
		return "buy_to_open", nil
	case "buy_to_close":
		return "buy_to_close", nil
	case "sell_to_close":
		return "sell_to_close", nil
	default:
		return "", fmt.Errorf("unsupported leg action %q", action)
	}
}

func (c *Client) PlaceOrder(ctx context.Context, accountID string, req broker.OrderRequest) (broker.OrderResponse, error) {
	if len(req.Legs) == 0 {
		return broker.OrderResponse{}, fmt.Errorf("order must contain at least one leg")
	}

	duration := strings.ToLower(strings.TrimSpace(req.Duration))
	if duration != "gtc" {
		duration = "day"
	}

	form := url.Values{}
	form.Set("symbol", strings.ToUpper(strings.TrimSpace(req.Symbol)))
	form.Set("duration", duration)
	if tag := strings.TrimSpace(req.Tag); tag != "" {
		form.Set("tag", tag)
	}

	rawType := strings.ToLower(strings.TrimSpace(req.OrderType))
	if len(req.Legs) == 1 {
		leg := req.Legs[0]
		side, err := mapTradierOptionSide(leg.Action)
		if err != nil {
			return broker.OrderResponse{}, err
		}
		qty := leg.Quantity
		if qty <= 0 {
			qty = 1
		}
		orderType := "limit"
		if rawType == "market" {
			orderType = "market"
		}
		form.Set("class", "option")
		form.Set("option_symbol", leg.OptionSymbol)
		form.Set("side", side)
		form.Set("quantity", strconv.Itoa(qty))
		form.Set("type", orderType)
		if orderType == "limit" {
			form.Set("price", fmt.Sprintf("%.2f", req.Price))
		}
	} else {
		orderType := "credit"
		switch rawType {
		case "market":
			orderType = "market"
		case "debit":
			orderType = "debit"
		}
		form.Set("class", "multileg")
		form.Set("type", orderType)
		if orderType == "credit" || orderType == "debit" {
			form.Set("price", fmt.Sprintf("%.2f", req.Price))
		}
		for i, leg := range req.Legs {
			side, err := mapTradierOptionSide(leg.Action)
			if err != nil {
				return broker.OrderResponse{}, err
			}
			qty := leg.Quantity
			if qty <= 0 {
				qty = 1
			}
			form.Set(fmt.Sprintf("option_symbol[%d]", i), leg.OptionSymbol)
			form.Set(fmt.Sprintf("side[%d]", i), side)
			form.Set(fmt.Sprintf("quantity[%d]", i), strconv.Itoa(qty))
		}
	}

	raw, err := c.postForm(ctx, fmt.Sprintf("/accounts/%s/orders", url.PathEscape(accountID)), form)
	if err != nil {
		return broker.OrderResponse{}, err
	}

	var payload struct {
		Order *struct {
			ID     json.Number `json:"id"`
			Status string      `json:"status"`
		} `json:"order"`
		Errors *struct {
			Error json.RawMessage `json:"error"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return broker.OrderResponse{}, fmt.Errorf("decode tradier place order: %w", err)
	}
	if payload.Errors != nil && len(payload.Errors.Error) > 0 && string(payload.Errors.Error) != "null" {
		return broker.OrderResponse{}, fmt.Errorf("tradier order rejected: %s", strings.TrimSpace(string(payload.Errors.Error)))
	}
	if payload.Order == nil || payload.Order.ID.String() == "" {
		return broker.OrderResponse{}, fmt.Errorf("tradier place order returned empty order id: %s", strings.TrimSpace(string(raw)))
	}

	return broker.OrderResponse{
		ID:     payload.Order.ID.String(),
		Status: payload.Order.Status,
	}, nil
}

func (c *Client) GetOrders(ctx context.Context, accountID string) ([]broker.BrokerOrder, error) {
	raw, err := c.get(ctx, fmt.Sprintf("/accounts/%s/orders?includeTags=true", url.PathEscape(accountID)))
	if err != nil {
		return nil, err
	}

	var root struct {
		Orders json.RawMessage `json:"orders"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("decode tradier orders root: %w", err)
	}
	if len(root.Orders) == 0 || string(root.Orders) == "null" {
		return nil, nil
	}

	var holder struct {
		Order json.RawMessage `json:"order"`
	}
	if err := json.Unmarshal(root.Orders, &holder); err != nil {
		return nil, fmt.Errorf("decode tradier orders holder: %w", err)
	}
	if len(holder.Order) == 0 || string(holder.Order) == "null" {
		return nil, nil
	}

	type tradierOrder struct {
		ID              json.Number `json:"id"`
		Class           string      `json:"class"`
		Symbol          string      `json:"symbol"`
		OptionSymbol    string      `json:"option_symbol"`
		Side            string      `json:"side"`
		Quantity        float64     `json:"quantity"`
		Type            string      `json:"type"`
		Duration        string      `json:"duration"`
		Price           float64     `json:"price"`
		AvgFillPrice    float64     `json:"avg_fill_price"`
		ExecQuantity    float64     `json:"exec_quantity"`
		Status          string      `json:"status"`
		Tag             string      `json:"tag"`
		Reason          string      `json:"reason_description"`
		CreateDate      string      `json:"create_date"`
		TransactionDate string      `json:"transaction_date"`
	}

	var items []tradierOrder
	if trimmed := strings.TrimSpace(string(holder.Order)); strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(holder.Order, &items); err != nil {
			return nil, fmt.Errorf("decode tradier order array: %w", err)
		}
	} else {
		var single tradierOrder
		if err := json.Unmarshal(holder.Order, &single); err != nil {
			return nil, fmt.Errorf("decode tradier order item: %w", err)
		}
		items = append(items, single)
	}

	out := make([]broker.BrokerOrder, 0, len(items))
	for _, it := range items {
		out = append(out, broker.BrokerOrder{
			ID:              it.ID.String(),
			Class:           it.Class,
			Symbol:          it.Symbol,
			OptionSymbol:    it.OptionSymbol,
			Side:            it.Side,
			Quantity:        it.Quantity,
			Type:            it.Type,
			Duration:        it.Duration,
			Price:           it.Price,
			AvgFillPrice:    it.AvgFillPrice,
			ExecQuantity:    it.ExecQuantity,
			Status:          it.Status,
			Tag:             it.Tag,
			Reason:          it.Reason,
			CreateDate:      it.CreateDate,
			TransactionDate: it.TransactionDate,
		})
	}
	return out, nil
}

func (c *Client) CancelOrder(ctx context.Context, accountID string, orderID string) error {
	_, err := c.delete(ctx, fmt.Sprintf("/accounts/%s/orders/%s", url.PathEscape(accountID), url.PathEscape(orderID)))
	return err
}

// ModifyOrder updates price, type, or duration on an existing open order via PUT /accounts/{account_id}/orders/{id}.
func (c *Client) ModifyOrder(ctx context.Context, accountID string, orderID string, req broker.ModifyOrderRequest) (broker.OrderResponse, error) {
	duration := strings.ToLower(strings.TrimSpace(req.Duration))
	if duration != "gtc" {
		duration = "day"
	}

	rawType := strings.ToLower(strings.TrimSpace(req.OrderType))
	var orderType string
	if req.MultiLeg {
		switch rawType {
		case "market":
			orderType = "market"
		case "debit":
			orderType = "debit"
		default:
			orderType = "credit"
		}
	} else {
		if rawType == "market" {
			orderType = "market"
		} else {
			orderType = "limit"
		}
	}

	form := url.Values{}
	form.Set("type", orderType)
	form.Set("duration", duration)
	if orderType != "market" {
		form.Set("price", fmt.Sprintf("%.2f", math.Abs(req.Price)))
	}

	path := fmt.Sprintf("/accounts/%s/orders/%s", url.PathEscape(accountID), url.PathEscape(orderID))
	raw, err := c.putForm(ctx, path, form)
	if err != nil {
		return broker.OrderResponse{}, err
	}

	var payload struct {
		Order *struct {
			ID     json.Number `json:"id"`
			Status string      `json:"status"`
		} `json:"order"`
		Errors *struct {
			Error json.RawMessage `json:"error"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return broker.OrderResponse{}, fmt.Errorf("decode tradier modify order: %w", err)
	}
	if payload.Errors != nil && len(payload.Errors.Error) > 0 && string(payload.Errors.Error) != "null" {
		return broker.OrderResponse{}, fmt.Errorf("tradier modify order rejected: %s", strings.TrimSpace(string(payload.Errors.Error)))
	}

	id := orderID
	status := "open"
	if payload.Order != nil {
		if oid := strings.TrimSpace(payload.Order.ID.String()); oid != "" {
			id = oid
		}
		if st := strings.TrimSpace(payload.Order.Status); st != "" {
			status = st
		}
	}
	return broker.OrderResponse{
		ID:     id,
		Status: status,
	}, nil
}
