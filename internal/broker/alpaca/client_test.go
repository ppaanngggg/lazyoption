package alpaca

import (
	"context"
	"encoding/json"
	"io"
	"math"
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
				{
					"symbol":"AAPL","side":"long","qty":"100","cost_basis":"18000.00",
					"avg_entry_price":"180.00","current_price":"183.5025","market_value":"18350.25",
					"unrealized_pl":"350.25","unrealized_plpc":"0.019458"
				},
				{
					"symbol":"SPY261218P00580000","side":"short","qty":"-1","cost_basis":"-420.00",
					"avg_entry_price":"4.20","current_price":"4.7025","market_value":"-470.25",
					"unrealized_pl":"-50.25","unrealized_plpc":"-0.119643"
				}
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
			if r.URL.Query().Get("limit") != "500" || r.URL.Query().Get("nested") != "true" {
				t.Fatalf("unexpected /v2/orders query: %s", r.URL.RawQuery)
			}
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
					"filled_at": "2026-12-09T15:01:00Z",
					"legs": [
						{"id":"leg-1","symbol":"SPY261218P00580000","side":"sell","position_intent":"sell_to_open","qty":"2","filled_qty":"2","filled_avg_price":"3.40","status":"filled"},
						{"id":"leg-2","symbol":"SPY261218P00575000","side":"buy","position_intent":"buy_to_open","qty":"2","filled_qty":"2","filled_avg_price":"2.12","status":"filled"}
					]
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

		case r.Method == http.MethodGet && r.URL.Path == "/v2/orders/ord-123":
			if r.URL.Query().Get("nested") != "true" {
				t.Fatalf("unexpected /v2/orders/ord-123 query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{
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
				"filled_at": "2026-12-09T15:01:00Z",
				"legs": [
					{"id":"leg-1","symbol":"SPY261218P00580000","side":"sell","position_intent":"sell_to_open","qty":"2","filled_qty":"2","filled_avg_price":"3.40","status":"filled"},
					{"id":"leg-2","symbol":"SPY261218P00575000","side":"buy","position_intent":"buy_to_open","qty":"2","filled_qty":"2","filled_avg_price":"2.12","status":"filled"}
				]
			}`))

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
	if bal.TotalEquity != 105000.50 || bal.OptionBP != 95000.00 || bal.TotalCash != 95000.00 || bal.UnrealizedPL != 300.00 {
		t.Fatalf("unexpected balance: %+v", bal)
	}

	pos, err := c.GetPositions(ctx, "")
	if err != nil || len(pos) != 2 || pos[0].Symbol != "AAPL" || pos[0].Side != "long" || pos[0].UnrealizedPL != 350.25 ||
		pos[1].Quantity != -1 || pos[1].Side != "short" || pos[1].CurrentPrice != 4.7025 || pos[1].MarketValue != -470.25 {
		t.Fatalf("unexpected positions: %+v (err=%v)", pos, err)
	}

	quotes, err := c.GetQuotes(ctx, []string{"spy", "AAPL", "SPY"})
	if err != nil {
		t.Fatalf("GetQuotes: %v", err)
	}
	if quoteCalls != 2 || quotes["SPY"] != 590.25 || quotes["AAPL"] != 220.10 {
		t.Fatalf("unexpected quotes=%+v calls=%d", quotes, quoteCalls)
	}

	exps, err := c.GetExpirations(ctx, "spy", "", "")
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
	if orders[0].Status != "filled" || orders[0].AvgFillPrice != 1.28 || orders[0].NetFillCredit == nil || *orders[0].NetFillCredit != 1.28 ||
		orders[0].Symbol != "SPY" || orders[0].FilledAt != "2026-12-09T15:01:00Z" || len(orders[0].Legs) != 2 ||
		orders[1].Status != "open" || orders[1].ReplacedBy != "ord-125" || orders[1].NetFillCredit != nil {
		t.Fatalf("unexpected normalized orders: %+v", orders)
	}

	singleOrd, err := c.GetOrder(ctx, "", "ord-123")
	if err != nil || singleOrd == nil || singleOrd.ID != "ord-123" || singleOrd.NetFillCredit == nil || *singleOrd.NetFillCredit != 1.28 || len(singleOrd.Legs) != 2 {
		t.Fatalf("GetOrder: got=%+v err=%v", singleOrd, err)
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

func TestAlpacaClient_GetBalances_BuyingPowerAndUnrealizedPL(t *testing.T) {
	tests := []struct {
		name         string
		accountJSON  string
		posJSON      string
		wantOptionBP float64
		wantUnrlPL   float64
	}{
		{
			name: "zero options_buying_power must NOT fallback to buying_power",
			accountJSON: `{
				"equity":"50000.00","last_equity":"48000.00","cash":"0.00",
				"buying_power":"100000.00","options_buying_power":"0.00",
				"long_market_value":"50000.00","short_market_value":"0.00"
			}`,
			posJSON:      `[{"symbol":"SPY","side":"long","qty":"100","cost_basis":"49500","unrealized_pl":"500.00"}]`,
			wantOptionBP: 0,
			wantUnrlPL:   500.00,
		},
		{
			name: "negative options_buying_power must NOT fallback to buying_power",
			accountJSON: `{
				"equity":"50000.00","last_equity":"50000.00","cash":"-250.50",
				"buying_power":"100000.00","options_buying_power":"-250.50",
				"long_market_value":"50250.50","short_market_value":"0.00"
			}`,
			posJSON:      `[{"symbol":"SPY","side":"long","qty":"100","cost_basis":"50350.50","unrealized_pl":"-100.00"}]`,
			wantOptionBP: -250.50,
			wantUnrlPL:   -100.00,
		},
		{
			name: "empty options_buying_power falls back to buying_power",
			accountJSON: `{
				"equity":"50000.00","last_equity":"49000.00","cash":"50000.00",
				"buying_power":"100000.00","options_buying_power":"",
				"long_market_value":"0.00","short_market_value":"0.00"
			}`,
			posJSON:      `[]`,
			wantOptionBP: 100000.00,
			wantUnrlPL:   0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/v2/account":
					_, _ = w.Write([]byte(tc.accountJSON))
				case "/v2/positions":
					_, _ = w.Write([]byte(tc.posJSON))
				default:
					t.Fatalf("unexpected request: %s", r.URL.Path)
				}
			}))
			defer srv.Close()

			c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
			bal, err := c.GetBalances(context.Background(), "")
			if err != nil {
				t.Fatalf("GetBalances: %v", err)
			}
			if bal.OptionBP != tc.wantOptionBP {
				t.Fatalf("OptionBP = %v, want %v", bal.OptionBP, tc.wantOptionBP)
			}
			if bal.UnrealizedPL != tc.wantUnrlPL {
				t.Fatalf("UnrealizedPL = %v, want %v", bal.UnrealizedPL, tc.wantUnrlPL)
			}
		})
	}
}

func TestAlpacaClient_GetPositions_ShortSideDefense(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{
				"symbol":"SPY261218P00580000","side":"short","qty":"3","cost_basis":"-900.00",
				"avg_entry_price":"3.00","current_price":"2.50","market_value":"-750.00",
				"unrealized_pl":"150.00","unrealized_plpc":"0.1667"
			},
			{
				"symbol":"SPY261218C00620000","side":"","qty":"-2","cost_basis":"-400.00",
				"avg_entry_price":"2.00","current_price":"2.20","market_value":"-440.00",
				"unrealized_pl":"-40.00","unrealized_plpc":"-0.10"
			}
		]`))
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	pos, err := c.GetPositions(context.Background(), "")
	if err != nil {
		t.Fatalf("GetPositions: %v", err)
	}
	if len(pos) != 2 {
		t.Fatalf("len(pos) = %d, want 2", len(pos))
	}
	if pos[0].Quantity != -3 || pos[0].Side != "short" || pos[0].AvgEntryPrice != 3.00 || pos[0].CurrentPrice != 2.50 ||
		pos[0].MarketValue != -750.00 || pos[0].UnrealizedPL != 150.00 || pos[0].UnrealizedPLPct != 0.1667 {
		t.Fatalf("unexpected pos[0]: %+v", pos[0])
	}
	if pos[1].Quantity != -2 || pos[1].Side != "short" {
		t.Fatalf("unexpected pos[1]: %+v", pos[1])
	}
}

func TestAlpacaClient_GetOrdersAndGetOrder_SignedFillsStatusesAndLegs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/orders":
			if r.URL.Query().Get("limit") != "500" || r.URL.Query().Get("nested") != "true" || r.URL.Query().Get("status") != "all" {
				t.Fatalf("unexpected query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[
				{
					"id":"mleg-credit","order_class":"mleg","symbol":"","qty":"2","filled_qty":"2",
					"type":"limit","time_in_force":"day","limit_price":"-1.40","filled_avg_price":"-1.45",
					"status":"filled","filled_at":"2026-12-09T15:01:00Z",
					"legs":[
						{"id":"l1","symbol":"SPY261218P00580000","side":"sell","position_intent":"sell_to_open","qty":"2","filled_qty":"2","filled_avg_price":"3.45","status":"filled"},
						{"id":"l2","symbol":"SPY261218P00575000","side":"buy","position_intent":"buy_to_open","qty":"2","filled_qty":"2","filled_avg_price":"2.00","status":"filled"}
					]
				},
				{
					"id":"mleg-debit","order_class":"mleg","symbol":"","qty":"1","filled_qty":"1",
					"type":"limit","time_in_force":"day","limit_price":"0.90","filled_avg_price":"0.85",
					"status":"filled",
					"legs":[{"id":"l3","symbol":"SPY261218P00580000","side":"buy","position_intent":"buy_to_close","qty":"1","filled_qty":"1","filled_avg_price":"1.85","status":"filled"}]
				},
				{
					"id":"mleg-zero","order_class":"mleg","symbol":"","qty":"1","filled_qty":"1",
					"type":"market","time_in_force":"day","filled_avg_price":"0.00","status":"filled",
					"legs":[{"id":"l4","symbol":"SPY261218P00580000","side":"buy","qty":"1","filled_qty":"1","status":"filled"}]
				},
				{
					"id":"single-sell","order_class":"simple","symbol":"SPY261218P00580000","side":"sell",
					"qty":"1","filled_qty":"1","type":"limit","time_in_force":"day","filled_avg_price":"2.10","status":"filled"
				},
				{
					"id":"single-buy","order_class":"simple","symbol":"SPY261218P00580000","side":"buy",
					"qty":"1","filled_qty":"1","type":"limit","time_in_force":"day","filled_avg_price":"1.05","status":"filled"
				},
				{"id":"st-pr","order_class":"simple","symbol":"SPY261218P00580000","side":"sell","qty":"1","status":"pending_replace"},
				{"id":"st-stopped","order_class":"simple","symbol":"SPY261218P00580000","side":"sell","qty":"1","status":"stopped"},
				{"id":"st-calc","order_class":"simple","symbol":"SPY261218P00580000","side":"sell","qty":"1","status":"calculated"}
			]`))
		case "/v2/orders/mleg-credit":
			if r.URL.Query().Get("nested") != "true" {
				t.Fatalf("GetOrder must pass nested=true, got %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{
				"id":"mleg-credit","order_class":"mleg","symbol":"","qty":"2","filled_qty":"2",
				"type":"limit","time_in_force":"day","limit_price":"-1.40","filled_avg_price":"-1.45",
				"status":"filled","filled_at":"2026-12-09T15:01:00Z",
				"legs":[
					{"id":"l1","symbol":"SPY261218P00580000","side":"sell","position_intent":"sell_to_open","qty":"2","filled_qty":"2","filled_avg_price":"3.45","status":"filled"},
					{"id":"l2","symbol":"SPY261218P00575000","side":"buy","position_intent":"buy_to_open","qty":"2","filled_qty":"2","filled_avg_price":"2.00","status":"filled"}
				]
			}`))
		default:
			t.Fatalf("unexpected request: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	ctx := context.Background()

	orders, err := c.GetOrders(ctx, "")
	if err != nil {
		t.Fatalf("GetOrders: %v", err)
	}
	byID := make(map[string]broker.BrokerOrder, len(orders))
	for _, o := range orders {
		byID[o.ID] = o
	}

	// mleg credit: -1.45 -> AvgFillPrice=1.45, NetFillCredit=+1.45
	mc := byID["mleg-credit"]
	if mc.AvgFillPrice != 1.45 || mc.NetFillCredit == nil || *mc.NetFillCredit != 1.45 || mc.Symbol != "SPY" || mc.FilledAt != "2026-12-09T15:01:00Z" || len(mc.Legs) != 2 {
		t.Fatalf("unexpected mleg-credit: %+v", mc)
	}
	if mc.Legs[0].Symbol != "SPY261218P00580000" || mc.Legs[0].PositionIntent != "sell_to_open" || mc.Legs[0].AvgFillPrice != 3.45 {
		t.Fatalf("unexpected mleg-credit leg[0]: %+v", mc.Legs[0])
	}

	// mleg debit: +0.85 -> AvgFillPrice=0.85, NetFillCredit=-0.85
	md := byID["mleg-debit"]
	if md.AvgFillPrice != 0.85 || md.NetFillCredit == nil || *md.NetFillCredit != -0.85 {
		t.Fatalf("unexpected mleg-debit: %+v", md)
	}

	// mleg exact zero: 0.00 -> AvgFillPrice=0, NetFillCredit=&0
	mz := byID["mleg-zero"]
	if mz.AvgFillPrice != 0 || mz.NetFillCredit == nil || *mz.NetFillCredit != 0 {
		t.Fatalf("unexpected mleg-zero: %+v", mz)
	}

	// single-leg sell: +2.10
	ss := byID["single-sell"]
	if ss.AvgFillPrice != 2.10 || ss.NetFillCredit == nil || *ss.NetFillCredit != 2.10 {
		t.Fatalf("unexpected single-sell: %+v", ss)
	}

	// single-leg buy: -1.05
	sb := byID["single-buy"]
	if sb.AvgFillPrice != 1.05 || sb.NetFillCredit == nil || *sb.NetFillCredit != -1.05 {
		t.Fatalf("unexpected single-buy: %+v", sb)
	}

	// status normalization
	for _, id := range []string{"st-pr", "st-stopped", "st-calc"} {
		if byID[id].Status != "open" {
			t.Fatalf("%s status = %q, want open", id, byID[id].Status)
		}
	}

	// GetOrder point lookup
	got, err := c.GetOrder(ctx, "", "mleg-credit")
	if err != nil || got == nil || got.ID != "mleg-credit" || got.NetFillCredit == nil || *got.NetFillCredit != 1.45 || len(got.Legs) != 2 {
		t.Fatalf("GetOrder: got=%+v err=%v", got, err)
	}
	if _, err := c.GetOrder(ctx, "", "   "); err == nil {
		t.Fatal("expected error for empty orderID in GetOrder")
	}
}

func TestAlpacaClient_PlaceOrder_ValidationSafety(t *testing.T) {
	var hits int
	var captured []alpacaOrderRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		body, _ := io.ReadAll(r.Body)
		var req alpacaOrderRequest
		_ = json.Unmarshal(body, &req)
		captured = append(captured, req)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"ord-ok","status":"accepted"}`))
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	ctx := context.Background()

	badCases := []struct {
		name string
		req  broker.OrderRequest
	}{
		{
			name: "unrecognized single-leg action",
			req: broker.OrderRequest{
				OrderType: "limit", Price: 1.50,
				Legs: []broker.OrderLeg{{Action: "short_open", OptionSymbol: "SPY261218P00580000", Quantity: 1}},
			},
		},
		{
			name: "empty leg action",
			req: broker.OrderRequest{
				OrderType: "limit", Price: 1.50,
				Legs: []broker.OrderLeg{{Action: "", OptionSymbol: "SPY261218P00580000", Quantity: 1}},
			},
		},
		{
			name: "zero quantity single-leg",
			req: broker.OrderRequest{
				OrderType: "limit", Price: 1.50,
				Legs: []broker.OrderLeg{{Action: "sell_to_open", OptionSymbol: "SPY261218P00580000", Quantity: 0}},
			},
		},
		{
			name: "negative quantity multi-leg",
			req: broker.OrderRequest{
				OrderType: "credit", Price: 1.50,
				Legs: []broker.OrderLeg{
					{Action: "sell_to_open", OptionSymbol: "SPY261218P00580000", Quantity: 1},
					{Action: "buy_to_open", OptionSymbol: "SPY261218P00575000", Quantity: -1},
				},
			},
		},
		{
			name: "zero price limit order",
			req: broker.OrderRequest{
				OrderType: "limit", Price: 0,
				Legs: []broker.OrderLeg{{Action: "sell_to_open", OptionSymbol: "SPY261218P00580000", Quantity: 1}},
			},
		},
		{
			name: "negative price credit order",
			req: broker.OrderRequest{
				OrderType: "credit", Price: -1.20,
				Legs: []broker.OrderLeg{
					{Action: "sell_to_open", OptionSymbol: "SPY261218P00580000", Quantity: 1},
					{Action: "buy_to_open", OptionSymbol: "SPY261218P00575000", Quantity: 1},
				},
			},
		},
		{
			name: "NaN price limit order",
			req: broker.OrderRequest{
				OrderType: "limit", Price: math.NaN(),
				Legs: []broker.OrderLeg{{Action: "sell_to_open", OptionSymbol: "SPY261218P00580000", Quantity: 1}},
			},
		},
		{
			name: "ambiguous limit order_type on multi-leg",
			req: broker.OrderRequest{
				OrderType: "limit", Price: 1.25,
				Legs: []broker.OrderLeg{
					{Action: "sell_to_open", OptionSymbol: "SPY261218P00580000", Quantity: 1},
					{Action: "buy_to_open", OptionSymbol: "SPY261218P00575000", Quantity: 1},
				},
			},
		},
		{
			name: "unrecognized action on multi-leg",
			req: broker.OrderRequest{
				OrderType: "credit", Price: 1.25,
				Legs: []broker.OrderLeg{
					{Action: "sell_to_open", OptionSymbol: "SPY261218P00580000", Quantity: 1},
					{Action: "bogus", OptionSymbol: "SPY261218P00575000", Quantity: 1},
				},
			},
		},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := c.PlaceOrder(ctx, "", tc.req); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
	if hits != 0 {
		t.Fatalf("invalid orders must not hit Alpaca API, got %d HTTP calls", hits)
	}

	// Valid multi-leg debit order -> positive limit_price
	if _, err := c.PlaceOrder(ctx, "", broker.OrderRequest{
		OrderType: "debit", Price: 0.95,
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: "SPY261218P00580000", Quantity: 2},
			{Action: "sell_to_close", OptionSymbol: "SPY261218P00575000", Quantity: 2},
		},
	}); err != nil {
		t.Fatalf("valid mleg debit order failed: %v", err)
	}
	// Valid multi-leg market order with Price == 0
	if _, err := c.PlaceOrder(ctx, "", broker.OrderRequest{
		OrderType: "market", Price: 0,
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: "SPY261218P00580000", Quantity: 1},
			{Action: "sell_to_close", OptionSymbol: "SPY261218P00575000", Quantity: 1},
		},
	}); err != nil {
		t.Fatalf("valid mleg market order failed: %v", err)
	}
	if len(captured) != 2 || captured[0].LimitPrice != "0.95" || captured[1].LimitPrice != "" || captured[1].Type != "market" {
		t.Fatalf("unexpected valid captured orders: %+v", captured)
	}
}

func TestAlpacaClient_GetIntradayBars_PaginationIEXFallbackAndSessionClose(t *testing.T) {
	var barCalls int
	var iexCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/stocks/snapshots":
			_, _ = w.Write([]byte(`{"SPY":{"latestTrade":{"p":508.25},"dailyBar":{"o":501.00,"c":505.50,"vw":503.20},"prevDailyBar":{"c":499.75}}}`))
		case "/v2/stocks/SPY/bars":
			barCalls++
			feed := r.URL.Query().Get("feed")
			if feed == "" {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"message":"subscription does not permit querying recent SIP data"}`))
				return
			}
			iexCalls++
			if r.URL.Query().Get("page_token") == "" {
				_, _ = w.Write([]byte(`{"bars":[{"t":"2026-05-01T13:29:00Z","o":499,"h":500,"l":499,"c":499.5,"v":100},{"t":"2026-05-01T13:30:00Z","o":500,"h":501,"l":499.8,"c":500.5,"v":200}],"next_page_token":"p2"}`))
			} else {
				_, _ = w.Write([]byte(`{"bars":[{"t":"2026-05-01T19:59:00Z","o":504.8,"h":505.6,"l":504.7,"c":505.5,"v":350},{"t":"2026-05-01T20:00:00Z","o":505.5,"h":509.0,"l":505.5,"c":508.9,"v":50}],"next_page_token":null}`))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewClientWithBaseURLs(srv.URL, srv.URL, "PK", "SEC", srv.Client())
	ctx := context.Background()

	snaps, err := c.GetUnderlyingSnapshots(ctx, []string{"SPY"})
	if err != nil {
		t.Fatalf("GetUnderlyingSnapshots: %v", err)
	}
	if snaps["SPY"].SessionClose != 505.50 || snaps["SPY"].Price != 508.25 || snaps["SPY"].PriorClose != 499.75 {
		t.Fatalf("expected SessionClose=505.50 Price=508.25 PriorClose=499.75, got %+v", snaps["SPY"])
	}

	// Regular session [09:30, 16:00) EDT = [13:30, 20:00) UTC: must exclude 13:29Z pre-market and 20:00Z after-hours!
	from := time.Date(2026, 5, 1, 13, 30, 0, 0, time.UTC)
	to := time.Date(2026, 5, 1, 20, 0, 0, 0, time.UTC)
	bars, err := c.GetIntradayBars(ctx, "SPY", from, to)
	if err != nil {
		t.Fatalf("GetIntradayBars: %v", err)
	}
	if barCalls != 3 || iexCalls != 2 {
		t.Fatalf("expected 1 SIP 403 + 2 paginated IEX bar calls, got barCalls=%d iexCalls=%d", barCalls, iexCalls)
	}
	if len(bars) != 2 || bars[0].Close != 500.5 || bars[1].Close != 505.5 {
		t.Fatalf("expected strictly [from, to) bars [500.5, 505.5], got %+v", bars)
	}
}
