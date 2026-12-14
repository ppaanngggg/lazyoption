package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"lazyoption/internal/engine"
	"lazyoption/internal/executor"
	"lazyoption/internal/scheduler"
	"lazyoption/internal/store"
)

// SignalsResult pairs a scan run with its matching signals.
type SignalsResult struct {
	Run     *store.ScanRunRecord `json:"run"`
	Signals []store.SignalRecord `json:"signals"`
	Total   int                  `json:"total,omitempty"`
}

// PayoffPoint represents one price/PnL coordinate on a signal's payoff curve.
type PayoffPoint struct {
	Price float64 `json:"price"`
	PnL   float64 `json:"pnl"`
}

// SignalPayoff describes a signal's expiration payoff series and key metrics.
type SignalPayoff struct {
	SignalID        int64         `json:"signal_id"`
	Symbol          string        `json:"symbol"`
	Structure       string        `json:"structure"`
	UnderlyingPrice float64       `json:"underlying_price"`
	MaxProfit       float64       `json:"max_profit"`
	MaxLoss         float64       `json:"max_loss"`
	Breakevens      []float64     `json:"breakevens"`
	Series          []PayoffPoint `json:"series"`
}

// ListSignalsInput filters persisted signals.
type ListSignalsInput struct {
	RunID          *int64
	StrategyID     *int64
	AllRuns        bool
	Structure      string
	Symbol         string
	OnlyAffordable bool
	Limit          int
	Offset         int
}

// RunScan executes a manual scan (optionally scoped to a single strategy) and runs auto-execution.
func (s *Service) RunScan(ctx context.Context, strategyID *int64) (store.ScanRunRecord, error) {
	return s.runScanAndExecute(ctx, "manual", strategyID)
}

func (s *Service) runScanAndExecute(ctx context.Context, triggerType string, strategyID *int64) (store.ScanRunRecord, error) {
	outcome, err := s.scanner.Scan(ctx, triggerType, strategyID)
	if err != nil {
		return store.ScanRunRecord{}, err
	}

	execAccounts := make(map[int64]executor.AccountContext, len(outcome.StrategyAccounts))
	for stratID, acc := range outcome.StrategyAccounts {
		execAccounts[stratID] = executor.AccountContext{
			BrokerAccountID:   acc.BrokerAccountID,
			BrokerAccountName: acc.BrokerAccountName,
			AccountID:         acc.AccountID,
			Mode:              acc.Mode,
			Credentials:       acc.Credentials,
			Positions:         acc.Positions,
			OptionBP:          acc.OptionBP,
			HasAccountBP:      acc.HasAccountBP,
		}
	}

	orderCount, execWarnings := s.executor.ExecuteAuto(ctx, executor.AutoExecuteInput{
		RunID:            outcome.Run.ID,
		Mode:             outcome.Mode,
		AccountID:        outcome.AccountID,
		Strategies:       outcome.Strategies,
		Positions:        outcome.Positions,
		OptionBP:         outcome.OptionBP,
		HasAccountBP:     outcome.HasAccountBP,
		StrategyAccounts: execAccounts,
	})

	finalRun := outcome.Run
	if len(execWarnings) > 0 {
		diag := outcome.Diagnostics
		diag.Warnings = append(diag.Warnings, execWarnings...)
		if diagBytes, mErr := json.Marshal(diag); mErr == nil {
			_ = s.store.SaveScanRunDiagnostics(outcome.Run.ID, string(diagBytes))
		}
	}
	if orderCount > 0 || len(execWarnings) > 0 {
		allErrors := append(append([]string{}, outcome.ScanErrors...), execWarnings...)
		errMsg := strings.Join(allErrors, "; ")
		if err := s.store.FinishScanRun(outcome.Run.ID, outcome.Run.Status, outcome.Run.SignalCount, orderCount, errMsg); err != nil {
			return store.ScanRunRecord{}, err
		}
		if updated, gErr := s.store.GetScanRun(outcome.Run.ID); gErr == nil && updated != nil {
			finalRun = *updated
		} else {
			finalRun.OrderCount = orderCount
			finalRun.ErrorMsg = errMsg
		}
	}

	// Persist daily equity snapshots for scanned live/sandbox accounts (zero extra API calls).
	if outcome.Mode != "replay" {
		now := time.Now()
		tradingDate := now.In(scheduler.NYLocation()).Format("2006-01-02")
		tsUTC := now.UTC().Format(time.RFC3339)
		recorded := make(map[int64]struct{})
		for _, acc := range outcome.StrategyAccounts {
			if acc.BrokerAccountID == nil || acc.Mode == "replay" {
				continue
			}
			id := *acc.BrokerAccountID
			if _, seen := recorded[id]; seen {
				continue
			}
			recorded[id] = struct{}{}
			if acc.Balance.TotalEquity > 0 || acc.Balance.TotalCash > 0 {
				_ = s.store.UpsertAccountEquitySnapshot(store.AccountEquitySnapshotRecord{
					BrokerAccountID: id,
					TradingDate:     tradingDate,
					Timestamp:       tsUTC,
					TotalEquity:     acc.Balance.TotalEquity,
					TotalCash:       acc.Balance.TotalCash,
					OptionBP:        acc.Balance.OptionBP,
					UnrealizedPL:    acc.Balance.UnrealizedPL,
				})
			}
		}
	}

	s.publish(TopicSignals, "scan_completed", finalRun.ID, fmt.Sprintf("Scan completed (%d signals)", finalRun.SignalCount))
	if orderCount > 0 {
		s.publish(TopicOrders, "created", finalRun.ID, fmt.Sprintf("Placed %d auto-executed order(s)", orderCount))
		s.publish(TopicTradeGroups, "updated", finalRun.ID, "Updated trade groups from scan execution")
	}

	return finalRun, nil
}

// ListScanRuns returns the most recent scan runs.
func (s *Service) ListScanRuns(limit int) ([]store.ScanRunRecord, error) {
	if limit <= 0 {
		limit = 30
	}
	return s.store.ListScanRuns(limit)
}

// ListSignals returns signals for a specific scan run, across all runs (when AllRuns is true),
// or for the latest completed run when RunID is nil and AllRuns is false.
func (s *Service) ListSignals(input ListSignalsInput) (SignalsResult, error) {
	if input.StrategyID != nil && *input.StrategyID <= 0 {
		return SignalsResult{}, invalidInput("invalid strategy_id")
	}

	var (
		run   *store.ScanRunRecord
		runID *int64
		limit int
		err   error
	)

	switch {
	case input.RunID != nil:
		if *input.RunID <= 0 {
			return SignalsResult{}, invalidInput("invalid run_id")
		}
		run, err = s.store.GetScanRun(*input.RunID)
		if err != nil {
			return SignalsResult{}, err
		}
		if run == nil {
			return SignalsResult{}, ErrNotFound
		}
		id := *input.RunID
		runID = &id
		if input.Limit > 0 {
			limit = min(input.Limit, 500)
		}
	case input.AllRuns:
		limit = input.Limit
		if limit <= 0 {
			limit = 200
		} else if limit > 500 {
			limit = 500
		}
	default:
		run, err = s.store.GetLatestCompletedScanRun()
		if err != nil {
			return SignalsResult{}, err
		}
		if run == nil {
			return SignalsResult{
				Run:     nil,
				Signals: []store.SignalRecord{},
			}, nil
		}
		id := run.ID
		runID = &id
		if input.Limit > 0 {
			limit = min(input.Limit, 500)
		}
	}

	offset := input.Offset
	if offset < 0 {
		offset = 0
	}
	sigFilter := store.SignalFilter{
		RunID:          runID,
		StrategyID:     input.StrategyID,
		Structure:      strings.TrimSpace(input.Structure),
		Symbol:         strings.TrimSpace(input.Symbol),
		OnlyAffordable: input.OnlyAffordable,
		Limit:          limit,
		Offset:         offset,
	}
	total, err := s.store.CountSignals(sigFilter)
	if err != nil {
		return SignalsResult{}, err
	}
	signals, err := s.store.ListSignals(sigFilter)
	if err != nil {
		return SignalsResult{}, err
	}
	if signals == nil {
		signals = []store.SignalRecord{}
	}

	return SignalsResult{
		Run:     run,
		Signals: signals,
		Total:   total,
	}, nil
}

// GetSignalPayoff computes the expiration payoff curve and breakevens for a persisted signal.
func (s *Service) GetSignalPayoff(signalID int64) (SignalPayoff, error) {
	if signalID <= 0 {
		return SignalPayoff{}, invalidInput("invalid signal id")
	}
	sig, err := s.store.GetSignalByID(signalID)
	if err != nil {
		return SignalPayoff{}, err
	}
	if sig == nil {
		return SignalPayoff{}, ErrNotFound
	}

	legs := make([]engine.Leg, 0, len(sig.Legs))
	for _, l := range sig.Legs {
		legs = append(legs, engine.Leg{
			Action:         l.Action,
			OptionType:     l.OptionType,
			Strike:         l.Strike,
			Expiration:     l.Expiration,
			ContractSymbol: l.ContractSymbol,
			Delta:          l.Delta,
			Theta:          l.Theta,
			IV:             l.IV,
			Bid:            l.Bid,
			Ask:            l.Ask,
			Mid:            l.Mid,
			OpenInterest:   int64(l.OpenInterest),
			Volume:         int64(l.Volume),
		})
	}

	pts := engine.BuildPayoffSeries(
		engine.StrategyType(sig.Structure),
		legs,
		sig.UnderlyingPrice,
		sig.CostBasis,
		sig.NetCredit,
	)
	series := make([]PayoffPoint, 0, len(pts))
	for _, p := range pts {
		series = append(series, PayoffPoint{Price: p.Price, PnL: p.PL})
	}

	breakevens := sig.Breakevens
	if breakevens == nil {
		breakevens = []float64{}
	}

	return SignalPayoff{
		SignalID:        sig.ID,
		Symbol:          sig.Symbol,
		Structure:       sig.Structure,
		UnderlyingPrice: sig.UnderlyingPrice,
		MaxProfit:       sig.MaxProfit,
		MaxLoss:         sig.MaxLoss,
		Breakevens:      breakevens,
		Series:          series,
	}, nil
}
