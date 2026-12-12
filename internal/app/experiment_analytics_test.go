package app

import (
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"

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
		{Symbol: "SPY", TsNs: t1000.UnixNano(), Open: 510, High: 510.5, Low: 509.5, Close: 510.0, Volume: 1000},
		{Symbol: "SPY", TsNs: t1010.UnixNano(), Open: 510, High: 512.0, Low: 510.0, Close: 511.5, Volume: 1000},
		{Symbol: "SPY", TsNs: t1020.UnixNano(), Open: 511.5, High: 513.0, Low: 511.0, Close: 512.8, Volume: 1000},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.WriteOptionExpirationQuotes("SPY", "2026-05-04", "2026-05-04", []marketdata.OptionQuote{
		{Underlying: "SPY", Expiration: "2026-05-04", TsNs: t1000.UnixNano(), RawSymbol: "SPY   260504P00505000", OptionType: "put", Strike: 505, Bid: 0.95, Ask: 1.05},
		{Underlying: "SPY", Expiration: "2026-05-04", TsNs: t1000.UnixNano(), RawSymbol: "SPY   260504P00500000", OptionType: "put", Strike: 500, Bid: 0.45, Ask: 0.55},
		{Underlying: "SPY", Expiration: "2026-05-04", TsNs: t1010.UnixNano(), RawSymbol: "SPY   260504P00505000", OptionType: "put", Strike: 505, Bid: 0.65, Ask: 0.75},
		{Underlying: "SPY", Expiration: "2026-05-04", TsNs: t1010.UnixNano(), RawSymbol: "SPY   260504P00500000", OptionType: "put", Strike: 500, Bid: 0.30, Ask: 0.40},
		{Underlying: "SPY", Expiration: "2026-05-04", TsNs: t1020.UnixNano(), RawSymbol: "SPY   260504P00505000", OptionType: "put", Strike: 505, Bid: 0.35, Ask: 0.45},
		{Underlying: "SPY", Expiration: "2026-05-04", TsNs: t1020.UnixNano(), RawSymbol: "SPY   260504P00500000", OptionType: "put", Strike: 500, Bid: 0.15, Ask: 0.25},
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
			ID:            stratID,
			Name:          "SPY 0DTE BPS",
			Structure:     "bull_put_spread",
			Symbols:       []string{"SPY"},
			ExitEnabled:   true,
			TakeProfitPct: 0.50,
			StopLossPct:   2.0,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	sq := st.(*store.SQLiteStore)
	scoped := sq.ForExperiment(expRec.ID, func() time.Time { return t1000 }, expRec.StrategiesSnapshot)

	run, err := scoped.CreateScanRun("replay", &stratID, "replay")
	if err != nil {
		t.Fatal(err)
	}
	legs := []store.SignalLegRecord{
		{LegIndex: 0, Action: "buy", OptionType: "put", ContractSymbol: "SPY   260504P00500000", Strike: 500, Expiration: "2026-05-04", Quantity: 1},
		{LegIndex: 1, Action: "sell", OptionType: "put", ContractSymbol: "SPY   260504P00505000", Strike: 505, Expiration: "2026-05-04", Quantity: 1},
	}
	if err := scoped.SaveScanSignals(run.ID, []store.SignalRecord{
		{StrategyID: &stratID, Symbol: "SPY", Structure: "bull_put_spread", Strike: 505, Expiration: "2026-05-04", NetCredit: 0.50, Breakevens: []float64{504.5}, Legs: legs},
		{StrategyID: &stratID, Symbol: "SPY", Structure: "bull_put_spread", Strike: 504, Expiration: "2026-05-04", NetCredit: 0.35, Breakevens: []float64{503.65}, Legs: legs},
	}); err != nil {
		t.Fatal(err)
	}
	sigs, err := scoped.ListSignals(store.SignalFilter{RunID: &run.ID})
	if err != nil || len(sigs) != 2 {
		t.Fatalf("ListSignals = (%d, %v)", len(sigs), err)
	}

	openOrd, err := scoped.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:   &stratID,
		StrategyName: "SPY 0DTE BPS",
		SignalID:     &sigs[0].ID,
		RunID:        &run.ID,
		Symbol:       "SPY",
		Structure:    "bull_put_spread",
		Expiration:   "2026-05-04",
		Legs:         legs,
		Quantity:       1,
		FilledQuantity: 1,
		OrderType:    "credit",
		LimitPrice:   0.50,
		AvgFillPrice: 0.50,
		Status:       "filled",
		OrderIntent:  "open",
	})
	if err != nil {
		t.Fatal(err)
	}

	closedAtStr := t1020.UTC().Format(time.RFC3339)
	tg, err := scoped.CreateTradeGroup(store.TradeGroupRecord{
		StrategyID:        &stratID,
		StrategyName:      "SPY 0DTE BPS",
		OpenOrderID:       &openOrd.ID,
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
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := scoped.CreateTradeOrder(store.TradeOrderRecord{
		StrategyID:    &stratID,
		StrategyName:  "SPY 0DTE BPS",
		TradeGroupID:  &tg.ID,
		Symbol:        "SPY",
		Structure:     "bull_put_spread",
		Expiration:    "2026-05-04",
		Legs:          legs,
		Quantity:       1,
		FilledQuantity: 1,
		OrderType:     "market",
		AvgFillPrice:  0.20,
		Status:        "filled",
		TriggerSource: "auto_tp",
		OrderIntent:   "close",
	}); err != nil {
		t.Fatal(err)
	}

	tl, err := svc.GetExperimentTimeline(expRec.ID)
	if err != nil {
		t.Fatalf("GetExperimentTimeline: %v", err)
	}
	if tl.Summary.TotalScans != 1 || tl.Summary.TotalSignals != 2 || tl.Summary.Wins != 1 || tl.Summary.WinRate != 1.0 {
		t.Fatalf("unexpected timeline summary: %+v", tl.Summary)
	}
	if len(tl.Entries) != 1 || len(tl.Entries[0].Signals) != 2 || len(tl.Entries[0].SelectedSignalIDs) != 1 || tl.Entries[0].SelectedSignalIDs[0] != sigs[0].ID {
		t.Fatalf("unexpected timeline entries: %+v", tl.Entries)
	}
	if len(tl.Trades) != 1 || len(tl.Trades[0].CloseOrders) != 1 || tl.Trades[0].HoldMinutes != 20 {
		t.Fatalf("unexpected trades: %+v", tl.Trades)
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
	if _, err := svc.GetExperimentTimeline(9999); !errors.Is(err, ErrNotFound) {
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
			Symbols:   []string{"SPY"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	sq := st.(*store.SQLiteStore)
	scoped := sq.ForExperiment(expRec.ID, func() time.Time { return tOpen }, expRec.StrategiesSnapshot)

	legs1 := []store.SignalLegRecord{
		{LegIndex: 0, Action: "sell", OptionType: "put", ContractSymbol: "SPY   260504P00505000", Strike: 505, Expiration: "2026-05-04", Quantity: 1},
		{LegIndex: 1, Action: "buy", OptionType: "put", ContractSymbol: "SPY   260504P00500000", Strike: 500, Expiration: "2026-05-04", Quantity: 1},
	}
	if _, err := scoped.CreateTradeGroup(store.TradeGroupRecord{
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
	}); err != nil {
		t.Fatal(err)
	}

	legs2 := []store.SignalLegRecord{
		{LegIndex: 0, Action: "sell", OptionType: "put", ContractSymbol: "SPY   260505P00505000", Strike: 505, Expiration: "2026-05-05", Quantity: 1},
	}
	tOpen2 := time.Date(2026, 5, 5, 10, 0, 0, 0, loc)
	tClose2 := time.Date(2026, 5, 5, 16, 0, 0, 0, loc)
	closedAtStr2 := tClose2.UTC().Format(time.RFC3339)
	if _, err := scoped.CreateTradeGroup(store.TradeGroupRecord{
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

	tl, err := svc.GetExperimentTimeline(expRec.ID)
	if err != nil {
		t.Fatalf("GetExperimentTimeline: %v", err)
	}
	if tl.Summary.ClosedTrades != 2 || tl.Summary.OpenTrades != 0 {
		t.Fatalf("expected 2 closed / 0 open trades, got closed=%d open=%d", tl.Summary.ClosedTrades, tl.Summary.OpenTrades)
	}
	if tl.Summary.Wins != 1 || tl.Summary.Losses != 1 || math.Abs(tl.Summary.WinRate-0.5) > 1e-6 {
		t.Fatalf("expected 1 win / 1 loss / 0.5 winRate, got %+v", tl.Summary)
	}
	if len(tl.Trades) != 2 {
		t.Fatalf("expected 2 trades, got %d", len(tl.Trades))
	}
	// Find the bull_put_spread trade and verify its multi-leg ledger events are linked.
	var bpsTrade *ExperimentTradeItem
	for i := range tl.Trades {
		if tl.Trades[i].TradeGroup.Structure == "bull_put_spread" {
			bpsTrade = &tl.Trades[i]
		}
	}
	if bpsTrade == nil || len(bpsTrade.LedgerEvents) != 2 {
		t.Fatalf("expected 2 linked multi-leg ledger events for BPS trade, got %+v", bpsTrade)
	}
}
