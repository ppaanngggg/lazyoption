package app

import (
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lazyoption/internal/engine"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/marketdata/parquet"
	"lazyoption/internal/store"
)

func TestExperimentTimelineAndTradeGroupTrack(t *testing.T) {
	svc, st, dir := setupTestAppService(t)
	cache, err := parquet.Open(filepath.Join(dir, "market"))
	if err != nil {
		t.Fatal(err)
	}

	loc := nyLocation()
	t1000 := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	t1010 := time.Date(2026, 5, 4, 10, 10, 0, 0, loc)
	t1020 := time.Date(2026, 5, 4, 10, 20, 0, 0, loc)

	if _, err := cache.WriteUnderlyingBars("SPY", "2026-05-04", []marketdata.UnderlyingBar{
		{TsNs: t1000.UnixNano(), Open: 510, High: 510.5, Low: 509.5, Close: 510.0, Volume: 1000},
		{TsNs: t1010.UnixNano(), Open: 510, High: 512.0, Low: 510.0, Close: 511.5, Volume: 1000},
		{TsNs: t1020.UnixNano(), Open: 511.5, High: 513.0, Low: 511.0, Close: 512.8, Volume: 1000},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.WriteOptionExpirationQuotes("SPY", "2026-05-04", "2026-05-04", []marketdata.OptionQuote{
		{TsRecvNs: t1000.UnixNano(), RawSymbol: "SPY   260504P00505000", OptionType: "put", Strike: 505, Bid: 0.95, Ask: 1.05},
		{TsRecvNs: t1000.UnixNano(), RawSymbol: "SPY   260504P00500000", OptionType: "put", Strike: 500, Bid: 0.45, Ask: 0.55},
		{TsRecvNs: t1010.UnixNano(), RawSymbol: "SPY   260504P00505000", OptionType: "put", Strike: 505, Bid: 0.65, Ask: 0.75},
		{TsRecvNs: t1010.UnixNano(), RawSymbol: "SPY   260504P00500000", OptionType: "put", Strike: 500, Bid: 0.30, Ask: 0.40},
		{TsRecvNs: t1020.UnixNano(), RawSymbol: "SPY   260504P00505000", OptionType: "put", Strike: 505, Bid: 0.35, Ask: 0.45},
		{TsRecvNs: t1020.UnixNano(), RawSymbol: "SPY   260504P00500000", OptionType: "put", Strike: 500, Bid: 0.15, Ask: 0.25},
	}); err != nil {
		t.Fatal(err)
	}

	stratID := int64(-1)
	expRec, err := st.CreateExperiment(store.ExperimentRecord{
		Name:     "Analytics Test",
		Status:   "completed",
		FromDate: "2026-05-04",
		ToDate:   "2026-05-04",
		StrategiesSnapshot: []store.StrategyRecord{{
			ID:        stratID,
			Name:      "SPY 0DTE BPS",
			Structure: "bull_put_spread",
			Spec: engine.StrategySpec{
				Symbols: []string{"SPY"},
				Exits: []engine.ExitRuleSpec{
					{Name: "tp", Trigger: engine.ExitTrigger{Type: "profit_pct", Value: 0.50}, OrderType: "market"},
					{Name: "sl", Trigger: engine.ExitTrigger{Type: "loss_pct", Value: 2.0}, OrderType: "market"},
				},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	legs := []store.SignalLegRecord{
		{LegIndex: 0, Action: "buy", OptionType: "put", ContractSymbol: "SPY   260504P00500000", Strike: 500, Expiration: "2026-05-04", Quantity: 1},
		{LegIndex: 1, Action: "sell", OptionType: "put", ContractSymbol: "SPY   260504P00505000", Strike: 505, Expiration: "2026-05-04", Quantity: 1},
	}
	memRunID := int64(1)
	memSig1ID := int64(1)
	memOpenOrdID := int64(1)
	memTGID := int64(1)
	closedAtStr := t1020.UTC().Format(time.RFC3339)
	if err := st.PersistExperimentRun(expRec.ID, store.ExperimentRunData{
		Experiment: expRec,
		ScanRuns: []store.ScanRunRecord{
			{ID: memRunID, TriggerType: "replay", StrategyID: &stratID, Mode: "replay", Status: "completed", SignalCount: 2, OrderCount: 1, StartedAt: t1000.UTC().Format(time.RFC3339)},
		},
		Signals: []store.SignalRecord{
			{ID: memSig1ID, StrategyID: &stratID, RunID: memRunID, Symbol: "SPY", Structure: "bull_put_spread", Strike: 505, Expiration: "2026-05-04", NetCredit: 0.50, Breakevens: []float64{504.5}, Legs: legs, CreatedAt: t1000.UTC().Format(time.RFC3339)},
			{ID: 2, StrategyID: &stratID, RunID: memRunID, Symbol: "SPY", Structure: "bull_put_spread", Strike: 504, Expiration: "2026-05-04", NetCredit: 0.35, Breakevens: []float64{503.65}, Legs: legs, CreatedAt: t1000.UTC().Format(time.RFC3339)},
		},
		TradeOrders: []store.TradeOrderRecord{
			{
				ID:             memOpenOrdID,
				StrategyID:     &stratID,
				StrategyName:   "SPY 0DTE BPS",
				SignalID:       &memSig1ID,
				RunID:          &memRunID,
				Symbol:         "SPY",
				Structure:      "bull_put_spread",
				Expiration:     "2026-05-04",
				Legs:           legs,
				Quantity:       1,
				FilledQuantity: 1,
				OrderType:      "credit",
				LimitPrice:     0.50,
				AvgFillPrice:   0.50,
				Status:         "filled",
				OrderIntent:    "open",
				CreatedAt:      t1000.UTC().Format(time.RFC3339),
			},
			{
				ID:             2,
				StrategyID:     &stratID,
				StrategyName:   "SPY 0DTE BPS",
				TradeGroupID:   &memTGID,
				Symbol:         "SPY",
				Structure:      "bull_put_spread",
				Expiration:     "2026-05-04",
				Legs:           legs,
				Quantity:       1,
				FilledQuantity: 1,
				OrderType:      "market",
				AvgFillPrice:   0.20,
				Status:         "filled",
				TriggerSource:  "auto_tp",
				OrderIntent:    "close",
				CreatedAt:      t1020.UTC().Format(time.RFC3339),
			},
		},
		TradeGroups: []store.TradeGroupRecord{
			{
				ID:                memTGID,
				StrategyID:        &stratID,
				StrategyName:      "SPY 0DTE BPS",
				OpenOrderID:       &memOpenOrdID,
				Symbol:            "SPY",
				Structure:         "bull_put_spread",
				Expiration:        "2026-05-04",
				Legs:              legs,
				OpenQuantity:      1,
				RemainingQuantity: 0,
				EntryCredit:       0.50,
				RealizedPL:        30.0,
				Status:            "closed",
				CloseReason:       "take_profit",
				OpenedAt:          t1000.UTC().Format(time.RFC3339),
				ClosedAt:          &closedAtStr,
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	sigs, _, err := st.QueryExperimentSignals(expRec.ID, store.SignalFilter{SortDir: "asc"})
	if err != nil || len(sigs) != 2 {
		t.Fatalf("QueryExperimentSignals = (%d, %v)", len(sigs), err)
	}
	tgs, err := st.ListExperimentTradeGroups(expRec.ID, store.TradeGroupFilter{Limit: 10})
	if err != nil || len(tgs) != 1 {
		t.Fatalf("ListExperimentTradeGroups = (%d, %v)", len(tgs), err)
	}
	tg := tgs[0]

	tl, err := svc.GetExperimentTimeline(expRec.ID, ExperimentTimelineQuery{IncludeChartTrades: true})
	if err != nil {
		t.Fatalf("GetExperimentTimeline: %v", err)
	}
	if tl.Summary.TotalScans != 1 || tl.Summary.TotalSignals != 2 || tl.Summary.Wins != 1 || tl.Summary.WinRate != 1.0 {
		t.Fatalf("unexpected timeline summary: %+v", tl.Summary)
	}
	if len(tl.Items) != 1 || tl.Total != 1 || tl.TotalAll != 1 || tl.HasMore || len(tl.Items[0].Signals) != 2 || len(tl.Items[0].SelectedSignalIDs) != 1 || tl.Items[0].SelectedSignalIDs[0] != sigs[0].ID {
		t.Fatalf("unexpected timeline items: %+v", tl.Items)
	}
	if len(tl.Items[0].TradeGroups) != 1 || len(tl.Items[0].TradeGroups[0].CloseOrders) != 1 || tl.Items[0].TradeGroups[0].HoldMinutes != 20 {
		t.Fatalf("unexpected trade groups: %+v", tl.Items[0].TradeGroups)
	}
	if len(tl.ChartTrades) != 1 || tl.ChartTrades[0].TradeGroupID != tg.ID || tl.ChartTrades[0].RealizedPL != 30 {
		t.Fatalf("unexpected chart trades: %+v", tl.ChartTrades)
	}

	track, err := svc.GetExperimentTradeGroupTrack(expRec.ID, tg.ID)
	if err != nil {
		t.Fatalf("GetExperimentTradeGroupTrack: %v", err)
	}
	if len(track.Points) != 3 {
		t.Fatalf("expected 3 minute track points, got %d: %+v", len(track.Points), track.Points)
	}
	// At 10:00: short 1.00 - long 0.50 = 0.50 -> PnL = 0
	// At 10:10: short 0.70 - long 0.35 = 0.35 -> PnL = +15
	// At 10:20: short 0.40 - long 0.20 = 0.20 -> PnL = +30
	if track.Points[0].UnrealizedPL != 0 || track.Points[1].UnrealizedPL != 15 || track.Points[2].UnrealizedPL != 30 {
		t.Fatalf("unexpected track PnL trajectory: %+v", track.Points)
	}
	if track.TPTargetPL == nil || *track.TPTargetPL != 25 || track.SLTargetPL == nil || *track.SLTargetPL != -100 {
		t.Fatalf("unexpected TP/SL targets: tp=%v sl=%v", track.TPTargetPL, track.SLTargetPL)
	}
	if len(track.ShortStrikes) != 1 || track.ShortStrikes[0] != 505 {
		t.Fatalf("unexpected short strikes: %+v", track.ShortStrikes)
	}
	if len(track.FillQuotes) != 2 {
		t.Fatalf("expected 2 fill quote snapshots (open + close), got %d: %+v", len(track.FillQuotes), track.FillQuotes)
	}
	if track.FillQuotes[0].OrderIntent != "open" || len(track.FillQuotes[0].Legs) != 2 || math.Abs(track.FillQuotes[0].NetMid-0.50) > 1e-6 {
		t.Fatalf("unexpected open fill quote snapshot: %+v", track.FillQuotes[0])
	}
	if track.FillQuotes[1].OrderIntent != "close" || len(track.FillQuotes[1].Legs) != 2 {
		t.Fatalf("unexpected close fill quote snapshot: %+v", track.FillQuotes[1])
	}

	// Invalid IDs return clean domain errors.
	if _, err := svc.GetExperimentTimeline(9999, ExperimentTimelineQuery{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing experiment timeline, got %v", err)
	}
	if _, err := svc.GetExperimentTradeGroupTrack(expRec.ID, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing trade group track, got %v", err)
	}
}

func TestExperimentTimeline_ExpiredAssignedAndMultiLegLedger(t *testing.T) {
	svc, st, _ := setupTestAppService(t)
	loc := nyLocation()
	tOpen := time.Date(2026, 5, 4, 10, 0, 0, 0, loc)
	tClose := time.Date(2026, 5, 4, 16, 0, 0, 0, loc)
	closedAtStr := tClose.UTC().Format(time.RFC3339)

	stratID := int64(-1)
	expRec, err := st.CreateExperiment(store.ExperimentRecord{
		Name:     "0DTE Expiry & Multi-Leg Ledger Test",
		Status:   "completed",
		FromDate: "2026-05-04",
		ToDate:   "2026-05-05",
		StrategiesSnapshot: []store.StrategyRecord{{
			ID:        stratID,
			Name:      "SPY 0DTE",
			Structure: "bull_put_spread",
			Spec:      engine.StrategySpec{Symbols: []string{"SPY"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	legs1 := []store.SignalLegRecord{
		{LegIndex: 0, Action: "sell", OptionType: "put", ContractSymbol: "SPY   260504P00505000", Strike: 505, Expiration: "2026-05-04", Quantity: 1},
		{LegIndex: 1, Action: "buy", OptionType: "put", ContractSymbol: "SPY   260504P00500000", Strike: 500, Expiration: "2026-05-04", Quantity: 1},
	}
	legs2 := []store.SignalLegRecord{
		{LegIndex: 0, Action: "sell", OptionType: "put", ContractSymbol: "SPY   260505P00505000", Strike: 505, Expiration: "2026-05-05", Quantity: 1},
	}
	tOpen2 := time.Date(2026, 5, 5, 10, 0, 0, 0, loc)
	tClose2 := time.Date(2026, 5, 5, 16, 0, 0, 0, loc)
	closedAtStr2 := tClose2.UTC().Format(time.RFC3339)
	if err := st.PersistExperimentRun(expRec.ID, store.ExperimentRunData{
		Experiment: expRec,
		TradeGroups: []store.TradeGroupRecord{
			{
				ID:                1,
				StrategyID:        &stratID,
				StrategyName:      "SPY 0DTE",
				Symbol:            "SPY",
				Structure:         "bull_put_spread",
				Expiration:        "2026-05-04",
				Legs:              legs1,
				OpenQuantity:      1,
				RemainingQuantity: 0,
				EntryCredit:       0.60,
				RealizedPL:        60.0,
				Status:            "expired",
				CloseReason:       "expired",
				OpenedAt:          tOpen.UTC().Format(time.RFC3339),
				ClosedAt:          &closedAtStr,
			},
			{
				ID:                2,
				StrategyID:        &stratID,
				StrategyName:      "SPY 0DTE",
				Symbol:            "SPY",
				Structure:         "csp",
				Expiration:        "2026-05-05",
				Legs:              legs2,
				OpenQuantity:      1,
				RemainingQuantity: 0,
				EntryCredit:       1.00,
				RealizedPL:        -200.0,
				Status:            "assigned",
				CloseReason:       "assigned",
				OpenedAt:          tOpen2.UTC().Format(time.RFC3339),
				ClosedAt:          &closedAtStr2,
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Save multi-leg ledger events ("LEG1 / LEG2") for TradeGroup 1.
	if err := st.SaveExperimentLedger(expRec.ID, []store.LedgerEventRecord{
		{
			Timestamp:       tOpen.UTC().Format(time.RFC3339),
			EventType:       "fill",
			Symbol:          "SPY",
			ContractSymbol:  "SPY   260504P00505000 / SPY   260504P00500000",
			Quantity:        1,
			CashDelta:       60,
			RealizedPLDelta: 0,
		},
		{
			Timestamp:       tClose.UTC().Format(time.RFC3339),
			EventType:       "spread_settle",
			Symbol:          "SPY",
			ContractSymbol:  "SPY   260504P00505000 / SPY   260504P00500000",
			Quantity:        1,
			CashDelta:       0,
			RealizedPLDelta: 60,
		},
	}); err != nil {
		t.Fatal(err)
	}

	tl, err := svc.GetExperimentTimeline(expRec.ID, ExperimentTimelineQuery{IncludeChartTrades: true})
	if err != nil {
		t.Fatalf("GetExperimentTimeline: %v", err)
	}
	if tl.Summary.ClosedTrades != 2 || tl.Summary.OpenTrades != 0 {
		t.Fatalf("expected 2 closed / 0 open trades, got closed=%d open=%d", tl.Summary.ClosedTrades, tl.Summary.OpenTrades)
	}
	if tl.Summary.Wins != 1 || tl.Summary.Losses != 1 || math.Abs(tl.Summary.WinRate-0.5) > 1e-6 {
		t.Fatalf("expected 1 win / 1 loss / 0.5 winRate, got %+v", tl.Summary)
	}
	if len(tl.ChartTrades) != 2 {
		t.Fatalf("expected 2 chart trades, got %d", len(tl.ChartTrades))
	}
	// Find the bull_put_spread trade inside Items and verify its multi-leg ledger events are linked.
	var bpsTrade *ExperimentTradeItem
	for i := range tl.Items {
		for j := range tl.Items[i].TradeGroups {
			if tl.Items[i].TradeGroups[j].TradeGroup.Structure == "bull_put_spread" {
				bpsTrade = &tl.Items[i].TradeGroups[j]
			}
		}
	}
	if bpsTrade == nil || len(bpsTrade.LedgerEvents) != 2 {
		t.Fatalf("expected 2 linked multi-leg ledger events for BPS trade, got %+v", bpsTrade)
	}

	// Verify backend pagination, filtering, sorting, and trade_group_id jump.
	page1, err := svc.GetExperimentTimeline(expRec.ID, ExperimentTimelineQuery{
		SortBy:  "realized_pl",
		SortDir: "desc",
		Limit:   1,
		Offset:  0,
	})
	if err != nil {
		t.Fatalf("GetExperimentTimeline page1: %v", err)
	}
	if len(page1.Items) != 1 || page1.Total != 2 || page1.TotalAll != 2 || !page1.HasMore || len(page1.ChartTrades) != 0 {
		t.Fatalf("unexpected page1 metadata: len=%d total=%d totalAll=%d hasMore=%v chartTrades=%d",
			len(page1.Items), page1.Total, page1.TotalAll, page1.HasMore, len(page1.ChartTrades))
	}
	if page1.Items[0].TradeGroups[0].TradeGroup.RealizedPL <= 0 {
		t.Fatalf("expected highest realized_pl first on desc sort, got %+v", page1.Items[0].TradeGroups[0].TradeGroup.RealizedPL)
	}

	losersOnly, err := svc.GetExperimentTimeline(expRec.ID, ExperimentTimelineQuery{Filter: "losers"})
	if err != nil {
		t.Fatalf("GetExperimentTimeline losers: %v", err)
	}
	if losersOnly.Total != 1 || losersOnly.TotalAll != 2 || len(losersOnly.Items) != 1 || losersOnly.Items[0].TradeGroups[0].TradeGroup.RealizedPL >= 0 {
		t.Fatalf("unexpected losers filter result: total=%d totalAll=%d items=%d", losersOnly.Total, losersOnly.TotalAll, len(losersOnly.Items))
	}

	jumped, err := svc.GetExperimentTimeline(expRec.ID, ExperimentTimelineQuery{TradeGroupID: bpsTrade.TradeGroup.ID})
	if err != nil {
		t.Fatalf("GetExperimentTimeline trade_group_id jump: %v", err)
	}
	if jumped.Total != 1 || len(jumped.Items) != 1 || jumped.Items[0].TradeGroups[0].TradeGroup.ID != bpsTrade.TradeGroup.ID {
		t.Fatalf("unexpected trade_group_id jump result: %+v", jumped)
	}
}

func TestAssessAssignmentRisk(t *testing.T) {
	icLegs := []store.SignalLegRecord{
		{Action: "buy", OptionType: "put", Strike: 575, ContractSymbol: "SPY   250102P00575000"},
		{Action: "sell", OptionType: "put", Strike: 580, ContractSymbol: "SPY   250102P00580000"},
		{Action: "sell", OptionType: "call", Strike: 585, ContractSymbol: "SPY   250102C00585000"},
		{Action: "buy", OptionType: "call", Strike: 590, ContractSymbol: "SPY   250102C00590000"},
	}

	cases := []struct {
		name      string
		status    string
		spot      float64
		legs      []store.SignalLegRecord
		wantLevel string // "" means nil
	}{
		{
			name:      "intraday closed has no assignment risk",
			status:    "closed",
			spot:      582.0,
			legs:      icLegs,
			wantLevel: "",
		},
		{
			name:      "expired safe OTM beyond $1",
			status:    "expired",
			spot:      582.50,
			legs:      icLegs,
			wantLevel: "",
		},
		{
			name:      "expired near pin within $1 of short call",
			status:    "expired",
			spot:      584.64,
			legs:      icLegs,
			wantLevel: "near_pin",
		},
		{
			name:      "expired pin risk between short put and long put",
			status:    "expired",
			spot:      578.20,
			legs:      icLegs,
			wantLevel: "pin_risk",
		},
		{
			name:      "expired pin risk between short call and long call",
			status:    "expired",
			spot:      587.10,
			legs:      icLegs,
			wantLevel: "pin_risk",
		},
		{
			name:      "expired full ITM below long put",
			status:    "expired",
			spot:      573.50,
			legs:      icLegs,
			wantLevel: "full_itm",
		},
		{
			name:      "single-leg assigned CSP",
			status:    "assigned",
			spot:      579.10,
			legs:      []store.SignalLegRecord{{Action: "sell", OptionType: "put", Strike: 580}},
			wantLevel: "assigned",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tg := store.TradeGroupRecord{Status: tc.status, Legs: tc.legs}
			evType := "spread_settle"
			if tc.status == "assigned" {
				evType = "assign_put"
			}
			ledger := []store.LedgerEventRecord{{EventType: evType, UnderlyingPrice: tc.spot}}
			got := assessAssignmentRisk(tg, nil, ledger)
			if tc.wantLevel == "" {
				if got != nil {
					t.Fatalf("expected nil assignment risk, got %+v", got)
				}
				return
			}
			if got == nil || got.Level != tc.wantLevel {
				t.Fatalf("expected level=%q, got %+v", tc.wantLevel, got)
			}
			if got.Summary == "" {
				t.Fatalf("expected non-empty summary for %+v", got)
			}
		})
	}
}

func TestAssessAssignmentRisk_StrangleAssignedLegSelection(t *testing.T) {
	strangleLegs := []store.SignalLegRecord{
		{Action: "sell", OptionType: "put", Strike: 585},
		{Action: "sell", OptionType: "call", Strike: 591},
	}

	// Call leg assigned, put leg expired OTM (BUG-04 exact repro).
	tg := store.TradeGroupRecord{Status: "assigned", Legs: strangleLegs}
	ledger := []store.LedgerEventRecord{
		{EventType: "expire_otm", UnderlyingPrice: 591.90},
		{EventType: "assign_call", UnderlyingPrice: 591.90},
	}
	got := assessAssignmentRisk(tg, nil, ledger)
	if got == nil || got.Level != "assigned" {
		t.Fatalf("expected assigned risk, got %+v", got)
	}
	if got.BreachedStrike != 591 {
		t.Fatalf("expected breached_strike=591 (short call), got %.2f (summary=%q)", got.BreachedStrike, got.Summary)
	}
	if got.DistanceToShort != 0.90 {
		t.Fatalf("expected distance_to_short=0.90, got %.2f", got.DistanceToShort)
	}
	if !strings.Contains(got.Summary, "$591.00C") {
		t.Fatalf("expected summary to reference $591.00C, got %q", got.Summary)
	}

	// Put leg assigned, call leg expired OTM.
	ledgerPut := []store.LedgerEventRecord{
		{EventType: "assign_put", UnderlyingPrice: 583.50},
		{EventType: "expire_otm", UnderlyingPrice: 583.50},
	}
	gotPut := assessAssignmentRisk(tg, nil, ledgerPut)
	if gotPut == nil || gotPut.BreachedStrike != 585 || gotPut.DistanceToShort != 1.50 || !strings.Contains(gotPut.Summary, "$585.00P") {
		t.Fatalf("unexpected put assignment result: %+v", gotPut)
	}
}

func TestDownsampleTrackPoints_PreservesExtremes(t *testing.T) {
	pts := make([]TradeTrackPoint, 100)
	for i := range pts {
		pts[i] = TradeTrackPoint{
			Timestamp:    time.Date(2026, 5, 4, 10, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Minute).Format(time.RFC3339),
			UnrealizedPL: float64(i % 10),
		}
	}
	pts[17].UnrealizedPL = -420.5 // global min
	pts[63].UnrealizedPL = 310.25 // global max

	sampled := downsampleTrackPoints(pts, 20)
	if len(sampled) > 20 || len(sampled) < 4 {
		t.Fatalf("unexpected sampled len=%d (want 4..20)", len(sampled))
	}
	if sampled[0].Timestamp != pts[0].Timestamp || sampled[len(sampled)-1].Timestamp != pts[99].Timestamp {
		t.Fatalf("first/last points not preserved")
	}
	hasMin, hasMax := false, false
	for _, p := range sampled {
		if p.UnrealizedPL == -420.5 {
			hasMin = true
		}
		if p.UnrealizedPL == 310.25 {
			hasMax = true
		}
	}
	if !hasMin || !hasMax {
		t.Fatalf("expected min and max PnL extremes preserved, hasMin=%v hasMax=%v", hasMin, hasMax)
	}

	// Regression check for BUG-01: len(sampled) must never exceed maxPoints across boundary values.
	for _, maxPts := range []int{1, 2, 3, 4, 10, 20} {
		got := downsampleTrackPoints(pts, maxPts)
		if len(got) > maxPts {
			t.Fatalf("maxPoints=%d: got len=%d, exceeds maxPoints", maxPts, len(got))
		}
		if maxPts >= 2 && (got[0].Timestamp != pts[0].Timestamp || got[len(got)-1].Timestamp != pts[99].Timestamp) {
			t.Fatalf("maxPoints=%d: first/last points not preserved", maxPts)
		}
		if maxPts >= 4 {
			gotMin, gotMax := false, false
			for _, p := range got {
				if p.UnrealizedPL == -420.5 {
					gotMin = true
				}
				if p.UnrealizedPL == 310.25 {
					gotMax = true
				}
			}
			if !gotMin || !gotMax {
				t.Fatalf("maxPoints=%d: min/max not preserved (gotMin=%v gotMax=%v)", maxPts, gotMin, gotMax)
			}
		}
	}
}

func TestMatchesTimelineFilter_DateStrategyAndAssignmentRisk(t *testing.T) {
	loc := nyLocation()
	sid1 := int64(-1)
	sid2 := int64(-2)

	entryNearPin := ExperimentLifecycleEntry{
		ScanRun: &store.ScanRunRecord{ID: 1, StrategyID: &sid1, StartedAt: "2026-06-10T14:30:00Z"},
		TradeGroups: []ExperimentTradeItem{
			{
				TradeGroup:     store.TradeGroupRecord{ID: 10, StrategyID: &sid1, Expiration: "2026-06-10", Status: "expired"},
				AssignmentRisk: &AssignmentRiskInfo{Level: "near_pin"},
			},
		},
	}
	entryPin := ExperimentLifecycleEntry{
		ScanRun: &store.ScanRunRecord{ID: 2, StrategyID: &sid2, StartedAt: "2026-07-02T14:30:00Z"},
		TradeGroups: []ExperimentTradeItem{
			{
				TradeGroup:     store.TradeGroupRecord{ID: 11, StrategyID: &sid2, Expiration: "2026-07-02", Status: "expired"},
				AssignmentRisk: &AssignmentRiskInfo{Level: "pin_risk"},
			},
		},
	}

	if !matchesTimelineFilter(entryNearPin, ExperimentTimelineQuery{Filter: "assignment_risk"}, loc) {
		t.Fatalf("assignment_risk should match near_pin")
	}
	if matchesTimelineFilter(entryNearPin, ExperimentTimelineQuery{Filter: "pin_risk"}, loc) {
		t.Fatalf("strict pin_risk should NOT match near_pin")
	}
	if !matchesTimelineFilter(entryPin, ExperimentTimelineQuery{Filter: "pin_risk"}, loc) {
		t.Fatalf("strict pin_risk should match pin_risk")
	}
	if !matchesTimelineFilter(entryNearPin, ExperimentTimelineQuery{FromDate: "2026-06-01", ToDate: "2026-06-30"}, loc) {
		t.Fatalf("date range 2026-06 should match entryNearPin")
	}
	if matchesTimelineFilter(entryPin, ExperimentTimelineQuery{FromDate: "2026-06-01", ToDate: "2026-06-30"}, loc) {
		t.Fatalf("date range 2026-06 should exclude 2026-07 entryPin")
	}
	if !matchesTimelineFilter(entryPin, ExperimentTimelineQuery{StrategyID: &sid2}, loc) ||
		matchesTimelineFilter(entryNearPin, ExperimentTimelineQuery{StrategyID: &sid2}, loc) {
		t.Fatalf("strategy_id filter mismatch")
	}
}

func TestComputeLegsCloseMid_DebitSpreadNegativeCloseCost(t *testing.T) {
	legs := []store.SignalLegRecord{
		{Action: "buy", OptionType: "call", Strike: 500, ContractSymbol: "SPY260504C00500000", Quantity: 1},
		{Action: "sell", OptionType: "call", Strike: 505, ContractSymbol: "SPY260504C00505000", Quantity: 1},
	}
	mids := map[string]float64{
		"SPY260504C00500000": 4.00,
		"SPY260504C00505000": 1.00,
	}
	got, ok := computeLegsCloseMid(legs, mids)
	if !ok {
		t.Fatalf("expected ok=true")
	}
	if math.Abs(got-(-3.00)) > 1e-6 {
		t.Fatalf("computeLegsCloseMid = %.4f, want -3.0000", got)
	}
}

func TestExperimentTimeline_DebitTradePLPct(t *testing.T) {
	svc, st, _ := setupTestAppService(t)
	t1000 := time.Date(2026, 5, 4, 14, 0, 0, 0, time.UTC)
	exp, err := st.CreateExperiment(store.ExperimentRecord{
		Name:        "debit-pl-pct-test",
		Status:      "completed",
		FromDate:    "2026-05-04",
		ToDate:      "2026-05-04",
		InitialCash: 100000,
	})
	if err != nil {
		t.Fatal(err)
	}
	stratID := int64(-1)
	closedAt := "2026-05-04T15:00:00Z"
	_ = t1000
	if err := st.PersistExperimentRun(exp.ID, store.ExperimentRunData{
		Experiment: exp,
		TradeGroups: []store.TradeGroupRecord{
			{
				ID:                1,
				StrategyID:        &stratID,
				StrategyName:      "SPY Debit BCS",
				Symbol:            "SPY",
				Structure:         "bull_call_spread",
				Expiration:        "2026-05-04",
				Legs:              []store.SignalLegRecord{{Action: "buy", OptionType: "call", Strike: 500, ContractSymbol: "SPY260504C00500000", Quantity: 1}},
				OpenQuantity:      1,
				RemainingQuantity: 0,
				EntryCredit:       -2.00,
				RealizedPL:        100.0,
				Status:            "closed",
				CloseReason:       "take_profit",
				OpenedAt:          "2026-05-04T14:00:00Z",
				ClosedAt:          &closedAt,
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	tl, err := svc.GetExperimentTimeline(exp.ID, ExperimentTimelineQuery{})
	if err != nil {
		t.Fatalf("GetExperimentTimeline: %v", err)
	}
	if len(tl.Items) != 1 || len(tl.Items[0].TradeGroups) != 1 {
		t.Fatalf("expected 1 entry with 1 trade group, got %+v", tl.Items)
	}
	gotPLPct := tl.Items[0].TradeGroups[0].PLPct
	if math.Abs(gotPLPct-0.50) > 1e-6 {
		t.Fatalf("debit TradeGroup PLPct = %.4f, want 0.5000", gotPLPct)
	}
}

func TestAssessAssignmentRisk_DebitVerticalBetweenStrikesNotFullITM(t *testing.T) {
	// Bull Call Spread (debit): long 500C, short 505C. Spot settles at 502 (between strikes: long ITM, short OTM).
	// Must NOT be misclassified as full_itm!
	bullCall := store.TradeGroupRecord{
		Status: "expired",
		Legs: []store.SignalLegRecord{
			{Action: "buy", OptionType: "call", Strike: 500},
			{Action: "sell", OptionType: "call", Strike: 505},
		},
	}
	gotCall := assessAssignmentRisk(bullCall, nil, []store.LedgerEventRecord{
		{EventType: "spread_settle", UnderlyingPrice: 502.0},
	})
	if gotCall != nil && gotCall.Level == "full_itm" {
		t.Fatalf("bull_call_spread between strikes (spot=502, long=500, short=505) misclassified as full_itm: %+v", gotCall)
	}

	// Bear Put Spread (debit): long 505P, short 500P. Spot settles at 502 (between strikes: long ITM, short OTM).
	bearPut := store.TradeGroupRecord{
		Status: "expired",
		Legs: []store.SignalLegRecord{
			{Action: "buy", OptionType: "put", Strike: 505},
			{Action: "sell", OptionType: "put", Strike: 500},
		},
	}
	gotPut := assessAssignmentRisk(bearPut, nil, []store.LedgerEventRecord{
		{EventType: "spread_settle", UnderlyingPrice: 502.0},
	})
	if gotPut != nil && gotPut.Level == "full_itm" {
		t.Fatalf("bear_put_spread between strikes (spot=502, long=505, short=500) misclassified as full_itm: %+v", gotPut)
	}
}

func TestGetExperimentTimeline_CrossStrategySpreadSettlePreservesPinRisk(t *testing.T) {
	svc, st, _ := setupTestAppService(t)

	exp, err := st.CreateExperiment(store.ExperimentRecord{
		Name: "Cross-Strategy Settlement Pin Risk", FromDate: "2026-05-04", ToDate: "2026-05-04",
		Status: "completed", InitialCash: 100000, FinalEquity: 99800,
	})
	if err != nil {
		t.Fatal(err)
	}

	tOpen := time.Date(2026, 5, 4, 14, 0, 0, 0, time.UTC)
	tClose := time.Date(2026, 5, 4, 20, 0, 0, 0, time.UTC)
	closedTS := tClose.Format(time.RFC3339)
	// Strategy A holds 500P/490P ($10 wide); Strategy B holds 498P/495P ($3 wide).
	// sim/broker.go pairs globally by descending strike -> emits cross-paired spread_settle:
	// "SPY260504P00500000 / SPY260504P00495000" and "SPY260504P00498000 / SPY260504P00490000" at spot 497.0.
	stratA := int64(-1)
	if err := st.PersistExperimentRun(exp.ID, store.ExperimentRunData{
		Experiment: exp,
		TradeGroups: []store.TradeGroupRecord{
			{
				ID:           1,
				StrategyID:   &stratA,
				StrategyName: "Strat A 10-wide",
				Symbol:       "SPY",
				Structure:    "bull_put_spread",
				Expiration:   "2026-05-04",
				Legs: []store.SignalLegRecord{
					{Action: "sell", OptionType: "put", Strike: 500, ContractSymbol: "SPY260504P00500000", Quantity: 1},
					{Action: "buy", OptionType: "put", Strike: 490, ContractSymbol: "SPY260504P00490000", Quantity: 1},
				},
				OpenQuantity: 1, RemainingQuantity: 0, EntryCredit: 1.00, RealizedPL: -200.0,
				Status: "expired", CloseReason: "expired", OpenedAt: tOpen.Format(time.RFC3339), ClosedAt: &closedTS,
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveExperimentLedger(exp.ID, []store.LedgerEventRecord{
		{
			Timestamp:       closedTS,
			EventType:       "spread_settle",
			Symbol:          "SPY",
			ContractSymbol:  "SPY260504P00500000 / SPY260504P00495000",
			UnderlyingPrice: 497.0,
			Quantity:        1,
		},
		{
			Timestamp:       closedTS,
			EventType:       "spread_settle",
			Symbol:          "SPY",
			ContractSymbol:  "SPY260504P00498000 / SPY260504P00490000",
			UnderlyingPrice: 497.0,
			Quantity:        1,
		},
	}); err != nil {
		t.Fatal(err)
	}

	tl, err := svc.GetExperimentTimeline(exp.ID, ExperimentTimelineQuery{})
	if err != nil {
		t.Fatalf("GetExperimentTimeline: %v", err)
	}
	if len(tl.Items) != 1 || len(tl.Items[0].TradeGroups) != 1 {
		t.Fatalf("expected 1 trade group, got %+v", tl.Items)
	}
	ar := tl.Items[0].TradeGroups[0].AssignmentRisk
	if ar == nil || ar.Level != "pin_risk" || math.Abs(ar.SettlementSpot-497.0) > 1e-6 {
		t.Fatalf("cross-strategy spread_settle dropped Pin Risk: got %+v, want pin_risk @ spot 497.0", ar)
	}
}

func TestComputeEquityRiskMetrics(t *testing.T) {
	// Empty curve with zero drawdown -> all zero, no NaN/Inf.
	empty := computeEquityRiskMetrics(nil, 100000, 0, 0)
	if empty != (equityRiskMetrics{}) {
		t.Fatalf("empty metrics = %+v, want zero", empty)
	}

	// Deterministic 5-day equity path from 100,000:
	// Day 1: 101,000 (+1,000, peak 101,000, dd 0)
	// Day 2: 100,500 (-500, underwater 1)
	// Day 3:  99,500 (-1,000, underwater 2)
	// Day 4: 100,200 (+700, underwater 3)
	// Day 5: 102,000 (+1,800, recovered -> peak 102,000, dd 0)
	pts := []store.EquityPointRecord{
		{Timestamp: "2026-01-02T20:00:00Z", TotalEquity: 101000},
		{Timestamp: "2026-01-05T20:00:00Z", TotalEquity: 100500},
		{Timestamp: "2026-01-06T20:00:00Z", TotalEquity: 99500},
		{Timestamp: "2026-01-07T20:00:00Z", TotalEquity: 100200},
		{Timestamp: "2026-01-08T20:00:00Z", TotalEquity: 102000},
	}
	m := computeEquityRiskMetrics(pts, 100000, 12.0, 1.5)
	if m.calmarRatio != 8.0 {
		t.Fatalf("calmarRatio = %.2f, want 8.00", m.calmarRatio)
	}
	if m.longestDrawdownDays != 3 {
		t.Fatalf("longestDrawdownDays = %d, want 3", m.longestDrawdownDays)
	}
	if m.worstDayPL != -1000.0 {
		t.Fatalf("worstDayPL = %.2f, want -1000.00", m.worstDayPL)
	}
	// ceil(0.05 * 5) = 1 -> worst 1 day = -1000.
	if m.cvar95 != -1000.0 {
		t.Fatalf("cvar95 = %.2f, want -1000.00", m.cvar95)
	}
	if m.sharpeRatio <= 0 || m.sortinoRatio <= 0 || m.sortinoRatio <= m.sharpeRatio {
		t.Fatalf("expected positive sharpe < sortino, got sharpe=%.2f sortino=%.2f", m.sharpeRatio, m.sortinoRatio)
	}

	// 25-day curve where ceil(0.05*25) = 2 -> CVaR95 averages worst 2 days (-500 and -300 => -400).
	pts25 := make([]store.EquityPointRecord, 25)
	eq := 100000.0
	for i := 0; i < 25; i++ {
		delta := 100.0
		if i == 3 {
			delta = -500.0
		} else if i == 10 {
			delta = -300.0
		}
		eq += delta
		pts25[i] = store.EquityPointRecord{Timestamp: time.Date(2026, 2, 1+i, 20, 0, 0, 0, time.UTC).Format(time.RFC3339), TotalEquity: eq}
	}
	m25 := computeEquityRiskMetrics(pts25, 100000, 10.0, 0.5)
	if m25.worstDayPL != -500.0 {
		t.Fatalf("m25 worstDayPL = %.2f, want -500.00", m25.worstDayPL)
	}
	if m25.cvar95 != -400.0 {
		t.Fatalf("m25 cvar95 = %.2f, want -400.00", m25.cvar95)
	}
	if m25.sharpeRatio <= 0 || m25.sortinoRatio <= 0 {
		t.Fatalf("expected positive rf=0 Sharpe/Sortino on profitable path, got %.2f / %.2f", m25.sharpeRatio, m25.sortinoRatio)
	}

	// Scale invariance across initial_cash (rf = 0): same daily USD P&L on $100k vs $1,000k cash
	// must produce consistent positive Sharpe & Sortino (not dragged negative by idle-cash rf deduction).
	pts1M := make([]store.EquityPointRecord, len(pts25))
	for i, pt := range pts25 {
		pts1M[i] = store.EquityPointRecord{
			Timestamp:   pt.Timestamp,
			TotalEquity: 1000000.0 + (pt.TotalEquity - 100000.0),
		}
	}
	m1M := computeEquityRiskMetrics(pts1M, 1000000, 1.0, 0.05)
	if math.Abs(m1M.sharpeRatio-m25.sharpeRatio) > 0.10 || math.Abs(m1M.sortinoRatio-m25.sortinoRatio) > 0.10 {
		t.Fatalf("expected scale-invariant rf=0 Sharpe/Sortino across initial_cash: $100k=(%.2f, %.2f) vs $1M=(%.2f, %.2f)",
			m25.sharpeRatio, m25.sortinoRatio, m1M.sharpeRatio, m1M.sortinoRatio)
	}
}

func TestGetExperimentTimeline_InstitutionalRiskMetrics(t *testing.T) {
	svc, st, _ := setupTestAppService(t)

	exp, err := st.CreateExperiment(store.ExperimentRecord{
		Name: "Institutional Metrics Test", FromDate: "2026-01-02", ToDate: "2026-01-08",
		Status: "completed", InitialCash: 100000, InitialEquity: 100000, FinalEquity: 100300,
		AnnualizedReturnPct: 9.0, MaxDrawdownPct: 1.5, RiskFreeRate: 0.0, RealizedPL: 300,
	})
	if err != nil {
		t.Fatal(err)
	}

	tOpen := time.Date(2026, 1, 2, 14, 0, 0, 0, time.UTC)
	closedTS := time.Date(2026, 1, 2, 20, 0, 0, 0, time.UTC).Format(time.RFC3339)

	// 4 settled trades: +400, -100, -200, +200 -> expectancy = +75.00, max_consecutive_losses = 2.
	pls := []float64{400, -100, -200, 200}
	tgs := make([]store.TradeGroupRecord, 0, len(pls))
	for i, pl := range pls {
		tgs = append(tgs, store.TradeGroupRecord{
			Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-01-02",
			OpenQuantity: 1, RemainingQuantity: 0, EntryCredit: 1.0, RealizedPL: pl,
			Status: "expired", CloseReason: "expired",
			OpenedAt: tOpen.Add(time.Duration(i) * time.Minute).Format(time.RFC3339),
			ClosedAt: &closedTS,
		})
	}
	if err := st.PersistExperimentRun(exp.ID, store.ExperimentRunData{
		Experiment:  exp,
		TradeGroups: tgs,
		EquityPoints: []store.EquityPointRecord{
			{Timestamp: "2026-01-02T20:00:00Z", TotalEquity: 100400},
			{Timestamp: "2026-01-05T20:00:00Z", TotalEquity: 100300},
			{Timestamp: "2026-01-06T20:00:00Z", TotalEquity: 100100},
			{Timestamp: "2026-01-07T20:00:00Z", TotalEquity: 100300},
		},
	}); err != nil {
		t.Fatal(err)
	}

	tl, err := svc.GetExperimentTimeline(exp.ID, ExperimentTimelineQuery{})
	if err != nil {
		t.Fatalf("GetExperimentTimeline: %v", err)
	}
	s := tl.Summary
	if s.Expectancy != 75.0 {
		t.Fatalf("Expectancy = %.2f, want 75.00", s.Expectancy)
	}
	if s.MaxConsecutiveLosses != 2 {
		t.Fatalf("MaxConsecutiveLosses = %d, want 2", s.MaxConsecutiveLosses)
	}
	if s.CalmarRatio != 6.0 {
		t.Fatalf("CalmarRatio = %.2f, want 6.00", s.CalmarRatio)
	}
	if s.LongestDrawdownDays != 3 {
		t.Fatalf("LongestDrawdownDays = %d, want 3 (unrecovered after Day 1 peak)", s.LongestDrawdownDays)
	}
	if s.WorstDayPL != -200.0 || s.CVaR95 != -200.0 {
		t.Fatalf("WorstDayPL=%.2f CVaR95=%.2f, want -200/-200", s.WorstDayPL, s.CVaR95)
	}
	if s.SharpeRatio == 0 || s.SortinoRatio == 0 {
		t.Fatalf("expected non-zero Sharpe/Sortino, got %.2f / %.2f", s.SharpeRatio, s.SortinoRatio)
	}
}

func TestGetExperimentTimeline_SQLitePushdownAndScopedSignals(t *testing.T) {
	svc, st, _ := setupTestAppService(t)

	exp, err := st.CreateExperiment(store.ExperimentRecord{
		Name:          "SQLite Pushdown Test",
		FromDate:      "2026-01-02",
		ToDate:        "2026-01-05",
		Status:        "completed",
		InitialEquity: 100000,
		FinalEquity:   100250,
		RealizedPL:    250,
	})
	if err != nil {
		t.Fatal(err)
	}
	run1, run2 := int64(1), int64(2)
	ord1, ord2 := int64(1), int64(2)
	closed1 := "2026-01-02T20:00:00Z"
	closed2 := "2026-01-05T20:00:00Z"
	if err := st.PersistExperimentRun(exp.ID, store.ExperimentRunData{
		Experiment: exp,
		ScanRuns: []store.ScanRunRecord{
			{ID: run1, TriggerType: "schedule", Status: "completed", StartedAt: "2026-01-02T15:00:00Z"},
			{ID: run2, TriggerType: "schedule", Status: "completed", StartedAt: "2026-01-05T15:00:00Z"},
		},
		Signals: []store.SignalRecord{
			{ID: 1, RunID: run1, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-01-02"},
			{ID: 2, RunID: run2, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-01-05"},
		},
		TradeOrders: []store.TradeOrderRecord{
			{ID: ord1, RunID: &run1, Symbol: "SPY", Structure: "bull_put_spread", OrderIntent: "open", Status: "filled"},
			{ID: ord2, RunID: &run2, Symbol: "SPY", Structure: "bull_put_spread", OrderIntent: "open", Status: "filled"},
		},
		TradeGroups: []store.TradeGroupRecord{
			{
				ID: 1, OpenOrderID: &ord1, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-01-02",
				Status: "expired", CloseReason: "expired", OpenQuantity: 1, EntryCredit: 1.0,
				OpenedAt: "2026-01-02T15:00:00Z", ClosedAt: &closed1, RealizedPL: 400, Collateral: 1000,
			},
			{
				ID: 2, OpenOrderID: &ord2, Symbol: "SPY", Structure: "bull_put_spread", Expiration: "2026-01-05",
				Status: "closed", CloseReason: "delta_exit", OpenQuantity: 1, EntryCredit: 1.0,
				OpenedAt: "2026-01-05T15:00:00Z", ClosedAt: &closed2, RealizedPL: -150, Collateral: 1000,
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	overview, err := svc.GetExperimentTimeline(exp.ID, ExperimentTimelineQuery{Limit: 1, IncludeChartTrades: true})
	if err != nil {
		t.Fatalf("overview GetExperimentTimeline: %v", err)
	}
	if overview.Summary.TotalSignals != 2 || len(overview.ChartTrades) != 2 || len(overview.Items) != 1 || len(overview.Items[0].Signals) != 1 {
		t.Fatalf("unexpected overview: signals=%d chart=%d items=%d item0Sigs=%d",
			overview.Summary.TotalSignals, len(overview.ChartTrades), len(overview.Items), len(overview.Items[0].Signals))
	}

	noSummary := false
	page, err := svc.GetExperimentTimeline(exp.ID, ExperimentTimelineQuery{
		Filter:         "losers",
		SortBy:         "realized_pl",
		SortDir:        "asc",
		Limit:          50,
		IncludeSummary: &noSummary,
	})
	if err != nil {
		t.Fatalf("pushdown GetExperimentTimeline: %v", err)
	}
	if page.Total != 1 || page.TotalAll != 2 || len(page.Items) != 1 {
		t.Fatalf("expected Total=1 TotalAll=2 Items=1, got Total=%d TotalAll=%d Items=%d", page.Total, page.TotalAll, len(page.Items))
	}
	if len(page.Items[0].Signals) != 1 || len(page.Items[0].TradeGroups) != 1 || page.Items[0].TradeGroups[0].TradeGroup.RealizedPL != -150 {
		t.Fatalf("expected hydrated loser signal & trade group, got %+v", page.Items[0])
	}
	if page.Summary.TotalScans != 0 || len(page.ChartTrades) != 0 {
		t.Fatalf("expected summary & chart_trades omitted when include_summary=false")
	}
}
