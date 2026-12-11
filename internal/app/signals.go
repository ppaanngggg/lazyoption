package app

import (
	"context"
	"strings"

	"lazyoption/internal/engine"
	"lazyoption/internal/executor"
	"lazyoption/internal/store"
)

// SignalsResult pairs a scan run with its matching signals.
type SignalsResult struct {
	Run     *store.ScanRunRecord `json:"run"`
	Signals []store.SignalRecord `json:"signals"`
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
	Structure      string
	Symbol         string
	OnlyAffordable bool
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

	if orderCount > 0 || len(execWarnings) > 0 {
		allErrors := append(append([]string{}, outcome.ScanErrors...), execWarnings...)
		errMsg := strings.Join(allErrors, "; ")
		if err := s.store.FinishScanRun(outcome.Run.ID, outcome.Run.Status, outcome.Run.SignalCount, orderCount, errMsg); err != nil {
			return store.ScanRunRecord{}, err
		}
		if updated, gErr := s.store.GetScanRun(outcome.Run.ID); gErr == nil && updated != nil {
			return *updated, nil
		}
		outcome.Run.OrderCount = orderCount
		outcome.Run.ErrorMsg = errMsg
	}

	return outcome.Run, nil
}

// ListScanRuns returns the most recent scan runs.
func (s *Service) ListScanRuns(limit int) ([]store.ScanRunRecord, error) {
	if limit <= 0 {
		limit = 30
	}
	return s.store.ListScanRuns(limit)
}

// ListSignals returns signals for a specific scan run (or the latest completed run when RunID is nil).
func (s *Service) ListSignals(input ListSignalsInput) (SignalsResult, error) {
	var (
		run   *store.ScanRunRecord
		runID *int64
		err   error
	)

	if input.RunID == nil {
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
	} else {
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
	}

	signals, err := s.store.ListSignals(store.SignalFilter{
		RunID:          runID,
		Structure:      strings.TrimSpace(input.Structure),
		Symbol:         strings.TrimSpace(input.Symbol),
		OnlyAffordable: input.OnlyAffordable,
	})
	if err != nil {
		return SignalsResult{}, err
	}
	if signals == nil {
		signals = []store.SignalRecord{}
	}

	return SignalsResult{
		Run:     run,
		Signals: signals,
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
