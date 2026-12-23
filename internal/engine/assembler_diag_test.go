package engine

import (
	"strings"
	"testing"
	"time"

	"lazyoption/internal/domain"
	"lazyoption/internal/marketclock"
)

func TestEvaluateStrategySpecWithDiagnostics_SkipReasons(t *testing.T) {
	loc, _ := time.LoadLocation("America/New_York")
	now := time.Date(2026, 6, 16, 13, 30, 0, 0, loc)
	exp := "2026-06-16"
	ctx := MarketContext{
		UnderlyingPrice: 730.0,
		RiskFreeRate:    0.04,
		OverwriteGreeks: true,
		Now:             now,
	}

	makeBCSSpec := func() StrategySpec {
		return StrategySpec{
			Symbols: []string{"XSP"},
			Legs: []LegSpec{
				{
					ID:       "short_call",
					Side:     "sell",
					Right:    "call",
					QtyRatio: 1,
					DTE:      DTERange{Min: 0, Max: 0},
					Selector: LegSelector{Mode: "delta", MinDelta: 0.15, MaxDelta: 0.25},
				},
				{
					ID:       "long_call",
					Side:     "buy",
					Right:    "call",
					QtyRatio: 1,
					DTE:      DTERange{Min: 0, Max: 0},
					Selector: LegSelector{Mode: "offset_from", AnchorLegID: "short_call", StrikeOffset: 10, MaxTolerance: 1},
				},
			},
			Entry: EntrySpec{OrderType: "limit", ValuationMode: ValuationMid, PriceConcession: 0.5},
		}
	}

	t.Run("no matching chains in DTE window", func(t *testing.T) {
		cands, diag, err := EvaluateStrategySpecWithDiagnostics(makeBCSSpec(), "XSP", ctx, nil)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(cands) != 0 || diag.SkipReason != "no matching option chains in DTE window" {
			t.Fatalf("got cands=%d skip_reason=%q", len(cands), diag.SkipReason)
		}
	})

	t.Run("delta leg miss", func(t *testing.T) {
		chains := map[string][]domain.OptionContract{
			exp: {
				{Symbol: "XSP260616C00750000", Underlying: "XSP", OptionType: "call", Strike: 750, ExpirationDate: exp, Bid: 0.01, Ask: 0.02},
			},
		}
		cands, diag, err := EvaluateStrategySpecWithDiagnostics(makeBCSSpec(), "XSP", ctx, chains)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := "leg short_call: 0 matched (call delta 0.15-0.25)"
		if len(cands) != 0 || diag.SkipReason != want {
			t.Fatalf("got cands=%d skip_reason=%q, want %q", len(cands), diag.SkipReason, want)
		}
	})

	t.Run("offset_from leg miss", func(t *testing.T) {
		chains := map[string][]domain.OptionContract{
			exp: {
				// Price chosen so BS delta sits inside [0.15, 0.25] at 13:30 ET, spot=730.
				{Symbol: "XSP260616C00732000", Underlying: "XSP", OptionType: "call", Strike: 732, ExpirationDate: exp, Bid: 0.20, Ask: 0.22},
				// Long call at +10 has zero quotes (bid=0, ask=0).
				{Symbol: "XSP260616C00742000", Underlying: "XSP", OptionType: "call", Strike: 742, ExpirationDate: exp, Bid: 0, Ask: 0},
			},
		}
		cands, diag, err := EvaluateStrategySpecWithDiagnostics(makeBCSSpec(), "XSP", ctx, chains)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := "leg long_call: 0 matched (call offset +10±1 from short_call)"
		if len(cands) != 0 || diag.SkipReason != want {
			t.Fatalf("got cands=%d skip_reason=%q, want %q", len(cands), diag.SkipReason, want)
		}
	})

	t.Run("combo rejected by min_net_credit", func(t *testing.T) {
		spec := makeBCSSpec()
		spec.Constraints.MinNetCredit = 1.00
		chains := map[string][]domain.OptionContract{
			exp: {
				{Symbol: "XSP260616C00732000", Underlying: "XSP", OptionType: "call", Strike: 732, ExpirationDate: exp, Bid: 0.20, Ask: 0.22},
				{Symbol: "XSP260616C00742000", Underlying: "XSP", OptionType: "call", Strike: 742, ExpirationDate: exp, Bid: 0.01, Ask: 0.02},
			},
		}
		cands, diag, err := EvaluateStrategySpecWithDiagnostics(spec, "XSP", ctx, chains)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := "rejected 1 combo: min_net_credit=1"
		if len(cands) != 0 || diag.SkipReason != want {
			t.Fatalf("got cands=%d skip_reason=%q, want %q", len(cands), diag.SkipReason, want)
		}
	})

	t.Run("combo rejected by invalid_limit_credit", func(t *testing.T) {
		spec := makeBCSSpec()
		spec.Entry.PriceConcession = 1.0
		chains := map[string][]domain.OptionContract{
			exp: {
				{Symbol: "XSP260616C00732000", Underlying: "XSP", OptionType: "call", Strike: 732, ExpirationDate: exp, Bid: 0.16, Ask: 0.30},
				{Symbol: "XSP260616C00742000", Underlying: "XSP", OptionType: "call", Strike: 742, ExpirationDate: exp, Bid: 0.01, Ask: 0.20},
			},
		}
		cands, diag, err := EvaluateStrategySpecWithDiagnostics(spec, "XSP", ctx, chains)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		want := "rejected 1 combo: invalid_limit_credit=1"
		if len(cands) != 0 || diag.SkipReason != want {
			t.Fatalf("got cands=%d skip_reason=%q, want %q", len(cands), diag.SkipReason, want)
		}
	})

	t.Run("blackout filter takes precedence over SkipReason", func(t *testing.T) {
		raw := []byte(`{
			"event_type": "FOMC",
			"name": "FOMC Rate Decision",
			"coverage_start": "2026-01-01",
			"coverage_end": "2026-12-31",
			"source": "https://www.federalreserve.gov/monetarypolicy/fomccalendars.htm",
			"fetched_at": "2026-12-20T00:00:00Z",
			"events": [{"date": "2026-06-16", "time_et": "14:00", "status": "confirmed"}]
		}`)
		if _, err := marketclock.SetEventCalendar(raw); err != nil {
			t.Fatalf("SetEventCalendar: %v", err)
		}
		t.Cleanup(func() { marketclock.ClearEventCalendar("FOMC") })

		spec := makeBCSSpec()
		spec.Schedule.BlackoutEvents = []string{"FOMC"}
		chains := map[string][]domain.OptionContract{
			exp: {
				{Symbol: "XSP260616C00732000", Underlying: "XSP", OptionType: "call", Strike: 732, ExpirationDate: exp, Bid: 0.20, Ask: 0.22},
				{Symbol: "XSP260616C00742000", Underlying: "XSP", OptionType: "call", Strike: 742, ExpirationDate: exp, Bid: 0.01, Ask: 0.02},
			},
		}
		cands, diag, err := EvaluateStrategySpecWithDiagnostics(spec, "XSP", ctx, chains)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(cands) != 0 || diag.FilterBlockedCount != 1 || !strings.Contains(diag.FilterBlockReason, "FOMC") || diag.SkipReason != "" {
			t.Fatalf("unexpected blackout diag: cands=%d diag=%+v", len(cands), diag)
		}
	})

	t.Run("successful match leaves SkipReason empty", func(t *testing.T) {
		chains := map[string][]domain.OptionContract{
			exp: {
				{Symbol: "XSP260616C00732000", Underlying: "XSP", OptionType: "call", Strike: 732, ExpirationDate: exp, Bid: 0.20, Ask: 0.22},
				{Symbol: "XSP260616C00742000", Underlying: "XSP", OptionType: "call", Strike: 742, ExpirationDate: exp, Bid: 0.01, Ask: 0.02},
			},
		}
		cands, diag, err := EvaluateStrategySpecWithDiagnostics(makeBCSSpec(), "XSP", ctx, chains)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(cands) != 1 || diag.SkipReason != "" {
			t.Fatalf("got cands=%d skip_reason=%q, want 1 cand and empty skip_reason", len(cands), diag.SkipReason)
		}
	})
}
