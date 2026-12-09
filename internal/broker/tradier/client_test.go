package tradier

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"lazyoption/internal/broker"
)

func TestGetQuotes(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		symbols  []string
		want     map[string]float64
	}{
		{
			name:    "single quote object",
			symbols: []string{"AAPL"},
			body:    `{"quotes":{"quote":{"symbol":"AAPL","last":191.25,"bid":191.20,"ask":191.30}}}`,
			want:    map[string]float64{"AAPL": 191.25},
		},
		{
			name:    "array of quotes with fallback to mid",
			symbols: []string{"AAPL", "MSFT"},
			body:    `{"quotes":{"quote":[{"symbol":"AAPL","last":190.0},{"symbol":"MSFT","last":0,"bid":424.0,"ask":426.0}]}}`,
			want:    map[string]float64{"AAPL": 190.0, "MSFT": 425.0},
		},
		{
			name:    "null quotes",
			symbols: []string{"UNKNOWN"},
			body:    `{"quotes":null}`,
			want:    map[string]float64{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/markets/quotes" {
					t.Fatalf("unexpected path: %s", r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			c := NewClient("sandbox", "test-token")
			c.baseURL = srv.URL

			got, err := c.GetQuotes(context.Background(), tc.symbols)
			if err != nil {
				t.Fatalf("GetQuotes error: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("len(got) = %d, want %d (%v)", len(got), len(tc.want), got)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Errorf("got[%s] = %v, want %v", k, got[k], v)
				}
			}
		})
	}
}

func TestPlaceOrderSingleAndMultileg(t *testing.T) {
	t.Run("single leg option limit", func(t *testing.T) {
		var gotMethod, gotPath string
		var gotForm url.Values
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			body, _ := io.ReadAll(r.Body)
			gotForm, _ = url.ParseQuery(string(body))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"order":{"id":123456,"status":"ok"}}`))
		}))
		defer srv.Close()

		c := NewClient("sandbox", "test-token")
		c.baseURL = srv.URL

		resp, err := c.PlaceOrder(context.Background(), "VA123", broker.OrderRequest{
			Symbol:    "AAPL",
			Class:     "option",
			OrderType: "limit",
			Duration:  "day",
			Price:     2.45,
			Tag:       "lazyoption-s1",
			Legs: []broker.OrderLeg{
				{Action: "sell", OptionSymbol: "AAPL260116P00185000", Quantity: 2},
			},
		})
		if err != nil {
			t.Fatalf("PlaceOrder error: %v", err)
		}
		if gotMethod != http.MethodPost || gotPath != "/accounts/VA123/orders" {
			t.Fatalf("unexpected request %s %s", gotMethod, gotPath)
		}
		if gotForm.Get("class") != "option" || gotForm.Get("side") != "sell_to_open" ||
			gotForm.Get("quantity") != "2" || gotForm.Get("type") != "limit" ||
			gotForm.Get("price") != "2.45" || gotForm.Get("tag") != "lazyoption-s1" {
			t.Fatalf("unexpected form values: %v", gotForm)
		}
		if resp.ID != "123456" || resp.Status != "ok" {
			t.Fatalf("unexpected resp: %+v", resp)
		}
	})

	t.Run("multileg credit spread", func(t *testing.T) {
		var gotForm url.Values
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			gotForm, _ = url.ParseQuery(string(body))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"order":{"id":7890,"status":"ok"}}`))
		}))
		defer srv.Close()

		c := NewClient("sandbox", "test-token")
		c.baseURL = srv.URL

		resp, err := c.PlaceOrder(context.Background(), "VA123", broker.OrderRequest{
			Symbol:    "SPY",
			Class:     "multileg",
			OrderType: "credit",
			Duration:  "gtc",
			Price:     1.35,
			Tag:       "lazyoption-s2",
			Legs: []broker.OrderLeg{
				{Action: "sell", OptionSymbol: "SPY260116P00565000", Quantity: 1},
				{Action: "buy", OptionSymbol: "SPY260116P00560000", Quantity: 1},
			},
		})
		if err != nil {
			t.Fatalf("PlaceOrder multileg error: %v", err)
		}
		if gotForm.Get("class") != "multileg" || gotForm.Get("type") != "credit" ||
			gotForm.Get("duration") != "gtc" || gotForm.Get("price") != "1.35" ||
			gotForm.Get("option_symbol[0]") != "SPY260116P00565000" || gotForm.Get("side[0]") != "sell_to_open" ||
			gotForm.Get("option_symbol[1]") != "SPY260116P00560000" || gotForm.Get("side[1]") != "buy_to_open" {
			t.Fatalf("unexpected multileg form: %v", gotForm)
		}
		if resp.ID != "7890" {
			t.Fatalf("unexpected resp: %+v", resp)
		}
	})
}

func TestGetOrdersAndCancelOrder(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantLen int
		wantID  string
	}{
		{
			name:    "null orders",
			body:    `{"orders":null}`,
			wantLen: 0,
		},
		{
			name:    "single order object",
			body:    `{"orders":{"order":{"id":101,"symbol":"AAPL","status":"open","avg_fill_price":0}}}`,
			wantLen: 1,
			wantID:  "101",
		},
		{
			name:    "array of orders",
			body:    `{"orders":{"order":[{"id":201,"symbol":"AAPL","status":"filled","avg_fill_price":2.40},{"id":202,"symbol":"SPY","status":"canceled"}]}}`,
			wantLen: 2,
			wantID:  "201",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					if r.URL.Path != "/accounts/VA123/orders/201" {
						t.Fatalf("unexpected cancel path: %s", r.URL.Path)
					}
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(`{"order":{"id":201,"status":"ok"}}`))
					return
				}
				if r.URL.Path != "/accounts/VA123/orders" {
					t.Fatalf("unexpected path: %s", r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			c := NewClient("sandbox", "test-token")
			c.baseURL = srv.URL

			orders, err := c.GetOrders(context.Background(), "VA123")
			if err != nil {
				t.Fatalf("GetOrders error: %v", err)
			}
			if len(orders) != tc.wantLen {
				t.Fatalf("len(orders) = %d, want %d", len(orders), tc.wantLen)
			}
			if tc.wantLen > 0 && orders[0].ID != tc.wantID {
				t.Fatalf("orders[0].ID = %s, want %s", orders[0].ID, tc.wantID)
			}

			if err := c.CancelOrder(context.Background(), "VA123", "201"); err != nil {
				t.Fatalf("CancelOrder error: %v", err)
			}
		})
	}
}

func TestPlaceOrderMultilegCloseDebit(t *testing.T) {
	var gotForm url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotForm, _ = url.ParseQuery(string(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"order":{"id":555,"status":"ok"}}`))
	}))
	defer srv.Close()

	c := NewClient("sandbox", "test-token")
	c.baseURL = srv.URL

	resp, err := c.PlaceOrder(context.Background(), "VA123", broker.OrderRequest{
		Symbol:    "SPY",
		Class:     "multileg",
		OrderType: "debit",
		Duration:  "day",
		Price:     1.15,
		Tag:       "lazyoption-close",
		Legs: []broker.OrderLeg{
			{Action: "buy_to_close", OptionSymbol: "SPY261218P00550000", Quantity: 2},
			{Action: "sell_to_close", OptionSymbol: "SPY261218P00545000", Quantity: 2},
		},
	})
	if err != nil {
		t.Fatalf("PlaceOrder error: %v", err)
	}
	if resp.ID != "555" {
		t.Fatalf("resp.ID = %s, want 555", resp.ID)
	}
	if gotForm.Get("class") != "multileg" || gotForm.Get("type") != "debit" || gotForm.Get("price") != "1.15" {
		t.Fatalf("unexpected form params: %v", gotForm)
	}
	if gotForm.Get("side[0]") != "buy_to_close" || gotForm.Get("side[1]") != "sell_to_close" {
		t.Fatalf("unexpected leg sides: side[0]=%s side[1]=%s", gotForm.Get("side[0]"), gotForm.Get("side[1]"))
	}
}

func TestModifyOrder(t *testing.T) {
	var gotMethod, gotPath string
	var gotForm url.Values

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		gotForm, _ = url.ParseQuery(string(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"order":{"id":777,"status":"ok"}}`))
	}))
	defer srv.Close()

	c := NewClient("sandbox", "test-token")
	c.baseURL = srv.URL

	// Single-leg modify
	resp1, err := c.ModifyOrder(context.Background(), "VA123", "777", broker.ModifyOrderRequest{
		OrderType: "limit",
		Duration:  "day",
		Price:     1.45,
		MultiLeg:  false,
	})
	if err != nil {
		t.Fatalf("ModifyOrder single-leg error: %v", err)
	}
	if gotMethod != http.MethodPut || gotPath != "/accounts/VA123/orders/777" {
		t.Fatalf("unexpected request: %s %s", gotMethod, gotPath)
	}
	if resp1.ID != "777" || gotForm.Get("type") != "limit" || gotForm.Get("duration") != "day" || gotForm.Get("price") != "1.45" {
		t.Fatalf("unexpected single-leg modify: resp=%+v form=%v", resp1, gotForm)
	}

	// Multileg credit modify
	resp2, err := c.ModifyOrder(context.Background(), "VA123", "777", broker.ModifyOrderRequest{
		OrderType: "credit",
		Duration:  "day",
		Price:     1.32,
		MultiLeg:  true,
	})
	if err != nil {
		t.Fatalf("ModifyOrder multileg error: %v", err)
	}
	if resp2.ID != "777" || gotForm.Get("type") != "credit" || gotForm.Get("price") != "1.32" {
		t.Fatalf("unexpected multileg modify: resp=%+v form=%v", resp2, gotForm)
	}
}
