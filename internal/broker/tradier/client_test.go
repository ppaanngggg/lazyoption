package tradier

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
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
