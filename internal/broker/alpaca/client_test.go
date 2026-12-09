package alpaca

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"lazyoption/internal/broker"
)

func TestAlpacaClient_AllEndpoints(t *testing.T) {
	var (
		capturedOrders []alpacaOrderRequest
		quoteCalls     int
	)

	tradingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("APCA-API-KEY-ID") != "PKTEST123" || r.Header.Get("APCA-API-SECRET-KEY") != "SECRET456" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/account":
			_, _ = w.Write([]byte(`{
				"equity": "105000.50",
				"last_equity": "104000.00",
				"cash": "95000.00",
				"buying_power": "200000.00",
				"options_buying_power": "95000.00",
				"long_market_value": "12000.00",
				"short_market_value": "-1999.50"
			}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/positions":
			_, _ = w.Write([]byte(`[
				{"symbol":"AAPL","qty":"100","cost_basis":"18000.00"},
				{"symbol":"SPY261218P00580000","qty":"-1","cost_basis":"-420.00"}
			]`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/options/contracts":
			if r.URL.Query().Get("expiration_date") == "2026-12-18" {
				_, _ = w.Write([]byte(`{
					"option_contracts": [
						{"symbol":"SPY261218P00580000","underlying_symbol":"SPY","type":"put","strike_price":"580.00","expiration_date":"2026-12-18","open_interest":"1500","close_price":"3.40"},
						{"symbol":"SPY261218P00575000","underlying_symbol":"SPY","type":"put","strike_price":"575.00","expiration_date":"2026-12-18","open_interest":"900","close_price":"2.10"}
					],
					"next_page_token": null
				}`))
				return
			}
			if r.URL.Query().Get("page_token") == "" {
				_, _ = w.Write([]byte(`{
					"option_contracts": [
						{"expiration_date":"2026-12-18"},
						{"expiration_date":"2026-12-11"}
					],
					"next_page_token": "page2"
				}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"option_contracts": [
					{"expiration_date":"2026-12-18"},
					{"expiration_date":"2027-01-15"}
				],
				"next_page_token": null
			}`))

		case r.Method == http.MethodPost && r.URL.Path == "/v2/orders":
			body, _ := io.ReadAll(r.Body)
			var req alpacaOrderRequest
			if err := json.Unmarshal(body, &req); err != nil {
				t.Fatalf("unmarshal order req: %v", err)
			}
			capturedOrders = append(capturedOrders, req)
			_, _ = w.Write([]byte(`{"id":"ord-123","status":"accepted"}`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/orders":
			_, _ = w.Write([]byte(`[
				{
					"id": "ord-123",
					"client_order_id": "lazyoption-s1-1",
					"order_class": "mleg",
					"symbol": "",
					"qty": "2",
					"filled_qty": "2",
					"type": "limit",
					"time_in_force": "day",
					"limit_price": "-1.25",
					"filled_avg_price": "-1.28",
					"status": "filled",
					"created_at": "2026-12-09T15:00:00Z",
					"updated_at": "2026-12-09T15:01:00Z",
					"legs": [{"id":"leg-1"},{"id":"leg-2"}]
				},
				{
					"id": "ord-124",
					"order_class": "simple",
					"symbol": "SPY261218P00580000",
					"side": "sell",
					"qty": "1",
					"filled_qty": "0",
					"type": "limit",
					"time_in_force": "day",
					"limit_price": "3.50",
					"filled_avg_price": null,
					"status": "new",
					"replaced_by": "ord-125",
					"created_at": "2026-12-09T15:05:00Z",
					"updated_at": "2026-12-09T15:05:00Z"
				}
			]`))

		case r.Method == http.MethodDelete && r.URL.Path == "/v2/orders/ord-124":
			w.WriteHeader(http.StatusNoContent)

		default:
			t.Fatalf("unexpected trading request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer tradingSrv.Close()

	dataSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("APCA-API-KEY-ID") != "PKTEST123" || r.Header.Get("APCA-API-SECRET-KEY") != "SECRET456" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/stocks/snapshots":
			quoteCalls++
			if r.URL.Query().Get("feed") == "" {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"message":"subscription does not permit querying SIP"}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"SPY": {"latestTrade":{"p":590.25},"latestQuote":{"bp":590.20,"ap":590.30}},
				"AAPL": {"latestQuote":{"bp":220.00,"ap":220.20}}
			}`))

		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1beta1/options/snapshots/SPY"):
			// Include Alpaca-supplied greeks to assert we ignore them and keep OptionContract.Greeks zeroed.
			_, _ = w.Write([]byte(`{
				"snapshots": {
					"SPY261218P00580000": {
						"latestQuote": {"bp": 3.30, "ap": 3.50},
						"latestTrade": {"p": 3.40, "s": 120},
						"impliedVolatility": 0.19,
						"greeks": {"delta": -0.25, "gamma": 0.02, "theta": -0.05, "vega": 0.12}
					},
					"SPY261218P00575000": {
						"latestQuote": {"bp": 2.00, "ap": 2.20},
						"latestTrade": {"p": 2.10, "s": 45},
						"greeks": {"delta": -0.15}
					}
				},
				"next_page_token": null
			}`))

		default:
			t.Fatalf("unexpected data request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer dataSrv.Close()

	c := NewClientWithBaseURLs(tradingSrv.URL, dataSrv.URL, "PKTEST123", "SECRET456", nil)
	c.nowFunc = func() time.Time { return time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC) }
	ctx := context.Background()

	if c.Name() != "alpaca" {
		t.Fatalf("Name() = %q, want alpaca", c.Name())
	}

	bal, err := c.GetBalances(ctx, "")
	if err != nil {
		t.Fatalf("GetBalances: %v", err)
	}
	if bal.TotalEquity != 105000.50 || bal.OptionBP != 95000.00 || bal.TotalCash != 95000.00 || bal.UnrealizedPL != 1000.50 {
		t.Fatalf("unexpected balance: %+v", bal)
	}

	pos, err := c.GetPositions(ctx, "")
	if err != nil || len(pos) != 2 || pos[0].Symbol != "AAPL" || pos[1].Quantity != -1 {
		t.Fatalf("unexpected positions: %+v (err=%v)", pos, err)
	}

	quotes, err := c.GetQuotes(ctx, []string{"spy", "AAPL", "SPY"})
	if err != nil {
		t.Fatalf("GetQuotes: %v", err)
	}
	if quoteCalls != 2 || quotes["SPY"] != 590.25 || quotes["AAPL"] != 220.10 {
		t.Fatalf("unexpected quotes=%+v calls=%d", quotes, quoteCalls)
	}

	exps, err := c.GetExpirations(ctx, "spy")
	if err != nil {
		t.Fatalf("GetExpirations: %v", err)
	}
	wantExps := []string{"2026-12-11", "2026-12-18", "2027-01-15"}
	if len(exps) != len(wantExps) {
		t.Fatalf("expirations = %v, want %v", exps, wantExps)
	}
	for i := range wantExps {
		if exps[i] != wantExps[i] {
			t.Fatalf("expirations[%d] = %s, want %s", i, exps[i], wantExps[i])
		}
	}

	chain, err := c.GetOptionChain(ctx, "SPY", "2026-12-18")
	if err != nil {
		t.Fatalf("GetOptionChain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("expected 2 contracts, got %d", len(chain))
	}
	if chain[0].Bid != 3.30 || chain[0].Ask != 3.50 || chain[0].OpenInterest != 1500 || chain[0].Volume != 120 {
		t.Fatalf("unexpected chain[0]: %+v", chain[0])
	}
	if chain[0].Greeks != (broker.Greeks{}) {
		t.Fatalf("expected zeroed Greeks (computed locally via BS), got %+v", chain[0].Greeks)
	}

	// Single-leg CSP limit order
	resp1, err := c.PlaceOrder(ctx, "", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "option",
		OrderType: "limit",
		Duration:  "day",
		Price:     3.40,
		Tag:       "lazyoption-s1",
		Legs: []broker.OrderLeg{
			{Action: "sell_to_open", OptionSymbol: "SPY261218P00580000", Quantity: 1},
		},
	})
	if err != nil || resp1.ID != "ord-123" || resp1.Status != "open" {
		t.Fatalf("PlaceOrder single-leg: resp=%+v err=%v", resp1, err)
	}

	// Multi-leg credit spread -> order_class=mleg, negative limit_price
	resp2, err := c.PlaceOrder(ctx, "", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "credit",
		Duration:  "day",
		Price:     1.30,
		Tag:       "lazyoption-s2",
		Legs: []broker.OrderLeg{
			{Action: "sell_to_open", OptionSymbol: "SPY261218P00580000", Quantity: 2},
			{Action: "buy_to_open", OptionSymbol: "SPY261218P00575000", Quantity: 2},
		},
	})
	if err != nil || resp2.ID != "ord-123" {
		t.Fatalf("PlaceOrder mleg: resp=%+v err=%v", resp2, err)
	}
	if len(capturedOrders) != 2 {
		t.Fatalf("expected 2 captured orders, got %d", len(capturedOrders))
	}
	if capturedOrders[0].Side != "sell" || capturedOrders[0].PositionIntent != "sell_to_open" || capturedOrders[0].LimitPrice != "3.40" || capturedOrders[0].ClientOrderID != "lazyoption-s1" {
		t.Fatalf("unexpected single-leg payload: %+v", capturedOrders[0])
	}
	mleg := capturedOrders[1]
	if mleg.OrderClass != "mleg" || mleg.Qty != "2" || mleg.LimitPrice != "-1.30" || len(mleg.Legs) != 2 {
		t.Fatalf("unexpected mleg payload: %+v", mleg)
	}
	if mleg.Legs[0].RatioQty != "1" || mleg.Legs[0].PositionIntent != "sell_to_open" ||
		mleg.Legs[1].RatioQty != "1" || mleg.Legs[1].PositionIntent != "buy_to_open" {
		t.Fatalf("unexpected mleg legs: %+v", mleg.Legs)
	}

	orders, err := c.GetOrders(ctx, "")
	if err != nil || len(orders) != 2 {
		t.Fatalf("GetOrders: len=%d err=%v", len(orders), err)
	}
	if orders[0].Status != "filled" || orders[0].AvgFillPrice != 1.28 || orders[1].Status != "open" || orders[1].ReplacedBy != "ord-125" {
		t.Fatalf("unexpected normalized orders: %+v", orders)
	}

	if err := c.CancelOrder(ctx, "", "ord-124"); err != nil {
		t.Fatalf("CancelOrder: %v", err)
	}
}

func TestAlpacaClient_ModifyOrder(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"ord-new-456","status":"accepted"}`))
	}))
	defer srv.Close()

	c := NewClient("sandbox", "PKTEST123", "SECRET456")
	c.tradingBaseURL = srv.URL

	resp, err := c.ModifyOrder(context.Background(), "", "ord-old-123", broker.ModifyOrderRequest{
		OrderType: "credit",
		Duration:  "day",
		Price:     1.25,
		Quantity:  2,
		MultiLeg:  true,
	})
	if err != nil {
		t.Fatalf("ModifyOrder error: %v", err)
	}
	if gotMethod != http.MethodPatch || gotPath != "/v2/orders/ord-old-123" {
		t.Fatalf("unexpected request: %s %s", gotMethod, gotPath)
	}
	if resp.ID != "ord-new-456" || resp.Status != "open" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if gotBody["limit_price"] != "-1.25" || gotBody["qty"] != "2" || gotBody["time_in_force"] != "day" {
		t.Fatalf("unexpected patch payload: %+v", gotBody)
	}
}
