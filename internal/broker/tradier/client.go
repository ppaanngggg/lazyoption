package tradier

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"lazyoption/internal/broker"
)

const (
	SandboxBaseURL    = "https://sandbox.tradier.com/v1"
	ProductionBaseURL = "https://api.tradier.com/v1"
)

// Client implements broker.Broker for Tradier.
type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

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

func (c *Client) get(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("tradier error (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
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
