package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/executor"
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
	RunID           *int64
	BrokerAccountID *int64
	StrategyID      *int64
	AllRuns         bool
	Structure       string
	Symbol          string
	OnlyAffordable  bool
	Limit           int
	Offset          int
}

// runScheduledStrategy executes one scheduled tick for strategyID:
// 1. Loads all enabled account_strategies bindings for strategyID (exits early if none).
// 2. Resolves ONE market-data credential (explicit settings.MarketDataAccountID, or first enabled account).
// 3. Fetches live balances/positions for each enabled "auto" account (recording daily equity snapshots).
// 4. Scans market data ONCE and persists 1 ScanRun + 1 set of SignalRecords.
// 5. Records delivery via RecordAccountScanRuns for ALL enabled accounts (signal_only + auto).
// 6. Fans out execution ONLY to enabled "auto" accounts, each isolated by broker_account_id.
func (s *Service) runScheduledStrategy(ctx context.Context, strategyID int64) (store.ScanRunRecord, error) {
	strat, err := s.store.GetStrategy(strategyID)
	if err != nil {
		return store.ScanRunRecord{}, fmt.Errorf("get strategy %d: %w", strategyID, err)
	}
	if strat == nil {
		return store.ScanRunRecord{}, ErrNotFound
	}

	enabledTrue := true
	bindings, err := s.store.ListAccountStrategies(store.AccountStrategyFilter{
		StrategyID: &strategyID,
		Enabled:    &enabledTrue,
	})
	if err != nil {
		return store.ScanRunRecord{}, fmt.Errorf("list enabled account strategies for strategy %d: %w", strategyID, err)
	}
	if len(bindings) == 0 {
		return store.ScanRunRecord{}, nil
	}

	var autoBindings []store.AccountStrategyRecord
	for _, b := range bindings {
		if strings.EqualFold(b.Mode, store.AccountStrategyModeAuto) {
			autoBindings = append(autoBindings, b)
		}
	}

	// Resolve ONE market-data credential: prefer explicit settings.MarketDataAccountID;
	// fallback to first auto binding's account, or first enabled binding's account.
	var mdAccount *store.BrokerAccountRecord
	cfg := s.settings.Get()
	if cfg.MarketDataAccountID != nil {
		acc, aErr := s.store.GetBrokerAccount(*cfg.MarketDataAccountID)
		if aErr != nil {
			return store.ScanRunRecord{}, fmt.Errorf("get market data account %d: %w", *cfg.MarketDataAccountID, aErr)
		}
		mdAccount = acc
	}
	if mdAccount == nil && len(autoBindings) > 0 {
		acc, aErr := s.store.GetBrokerAccount(autoBindings[0].BrokerAccountID)
		if aErr != nil {
			return store.ScanRunRecord{}, fmt.Errorf("get auto account %d: %w", autoBindings[0].BrokerAccountID, aErr)
		}
		mdAccount = acc
	}
	if mdAccount == nil && len(bindings) > 0 {
		acc, aErr := s.store.GetBrokerAccount(bindings[0].BrokerAccountID)
		if aErr != nil {
			return store.ScanRunRecord{}, fmt.Errorf("get account %d: %w", bindings[0].BrokerAccountID, aErr)
		}
		mdAccount = acc
	}
	if mdAccount == nil {
		return store.ScanRunRecord{}, fmt.Errorf("strategy %d (%s): no market data source account configured; set market_data_account_id in Settings", strat.ID, strat.Name)
	}

	mdCreds := broker.Credentials{
		Provider:  mdAccount.Provider,
		Env:       mdAccount.Env,
		AccountID: mdAccount.AccountID,
		Token:     mdAccount.Token,
	}

	// Pre-fetch balances & positions for each unique auto account (once per account).
	type autoAccountState struct {
		acc      store.BrokerAccountRecord
		creds    broker.Credentials
		mode     string
		bal      broker.Balance
		pos      []broker.Position
		optionBP float64
		hasBP    bool
		err      error
	}
	accountStates := make(map[int64]*autoAccountState, len(autoBindings))
	runMode := "signal_only"

	for _, b := range autoBindings {
		accID := b.BrokerAccountID
		if _, seen := accountStates[accID]; seen {
			continue
		}
		acc, aErr := s.store.GetBrokerAccount(accID)
		if aErr != nil || acc == nil {
			accountStates[accID] = &autoAccountState{err: fmt.Errorf("broker account %d not found", accID)}
			continue
		}
		creds := broker.Credentials{
			Provider:  acc.Provider,
			Env:       acc.Env,
			AccountID: acc.AccountID,
			Token:     acc.Token,
		}
		client, mode, rErr := s.executor.ResolveTradingBroker(creds)
		if rErr != nil {
			accountStates[accID] = &autoAccountState{acc: *acc, creds: creds, err: rErr}
			continue
		}
		bal, bErr := client.GetBalances(ctx, creds.AccountID)
		pos, pErr := client.GetPositions(ctx, creds.AccountID)
		if bErr != nil || pErr != nil {
			accountStates[accID] = &autoAccountState{acc: *acc, creds: creds, mode: mode, err: fmt.Errorf("fetch broker account data: balanceErr=%v positionsErr=%v", bErr, pErr)}
			continue
		}
		optBP := bal.OptionBP
		if bal.TotalEquity == 0 && bal.OptionBP == 0 && bal.TotalCash > 0 {
			optBP = bal.TotalCash
		}
		hasBP := bal.TotalEquity > 0 || bal.TotalCash > 0 || bal.OptionBP > 0
		if runMode == "signal_only" {
			runMode = mode
		} else if runMode != mode {
			runMode = "multi"
		}
		accountStates[accID] = &autoAccountState{
			acc:      *acc,
			creds:    creds,
			mode:     mode,
			bal:      bal,
			pos:      pos,
			optionBP: optBP,
			hasBP:    hasBP,
		}
	}

	// Scan market data ONCE purely without account positions/BP and persist 1 ScanRun + 1 set of signals.
	outcome, err := s.scanner.ScanStrategy(ctx, "scheduled", *strat, mdCreds, runMode)
	if err != nil {
		return store.ScanRunRecord{}, err
	}

	// Record delivery of this scan run to every enabled account (both signal_only and auto)
	// so each account permanently tracks all signals it received even if strategies are later unlinked/deleted.
	accountIDs := make([]int64, 0, len(bindings))
	for _, b := range bindings {
		accountIDs = append(accountIDs, b.BrokerAccountID)
	}
	if err := s.store.RecordAccountScanRuns(outcome.Run.ID, strat.Name, accountIDs); err != nil {
		return store.ScanRunRecord{}, fmt.Errorf("record account scan runs: %w", err)
	}
	scanErrMsg := strings.Join(outcome.ScanErrors, "; ")
	if scanErrMsg != "" {
		for _, accID := range accountIDs {
			_ = s.store.UpdateAccountScanRunOutcome(accID, outcome.Run.ID, 0, scanErrMsg)
		}
	}

	// Fan out execution ONLY to enabled "auto" accounts, recording each account's isolated outcome.
	totalOrders := 0
	var execWarnings []string
	for _, b := range autoBindings {
		accID := b.BrokerAccountID
		st := accountStates[accID]
		if st == nil || st.err != nil {
			if st != nil && st.err != nil {
				acctErr := fmt.Sprintf("account %d: %v", accID, st.err)
				execWarnings = append(execWarnings, acctErr)
				perAcctErrs := append(append([]string{}, outcome.ScanErrors...), st.err.Error())
				_ = s.store.UpdateAccountScanRunOutcome(accID, outcome.Run.ID, 0, strings.Join(perAcctErrs, "; "))
			}
			continue
		}
		accIDCopy := accID
		placed, warns := s.executor.ExecuteAuto(ctx, executor.AutoExecuteInput{
			RunID:           outcome.Run.ID,
			BrokerAccountID: &accIDCopy,
			Mode:            st.mode,
			AccountID:       st.creds.AccountID,
			Strategies:      []store.StrategyRecord{*strat},
			Positions:       st.pos,
			OptionBP:        st.optionBP,
			HasAccountBP:    st.hasBP,
			AccountEquity:   st.bal.TotalEquity,
			PortfolioRisk:   st.acc.RiskPolicy,
			StrategyAccounts: map[int64]executor.AccountContext{
				strat.ID: {
					BrokerAccountID:   &accIDCopy,
					BrokerAccountName: st.acc.Name,
					AccountID:         st.creds.AccountID,
					Mode:              st.mode,
					Credentials:       st.creds,
					Positions:         st.pos,
					OptionBP:          st.optionBP,
					HasAccountBP:      st.hasBP,
				},
			},
		})
		perAcctErrs := append(append([]string{}, outcome.ScanErrors...), warns...)
		_ = s.store.UpdateAccountScanRunOutcome(accID, outcome.Run.ID, placed, strings.Join(perAcctErrs, "; "))
		totalOrders += placed
		execWarnings = append(execWarnings, warns...)
	}

	finalRun := outcome.Run
	if len(execWarnings) > 0 {
		diag := outcome.Diagnostics
		diag.Warnings = append(diag.Warnings, execWarnings...)
		if diagBytes, mErr := json.Marshal(diag); mErr == nil {
			_ = s.store.SaveScanRunDiagnostics(outcome.Run.ID, string(diagBytes))
		}
	}
	if totalOrders > 0 || len(execWarnings) > 0 {
		allErrors := append(append([]string{}, outcome.ScanErrors...), execWarnings...)
		errMsg := strings.Join(allErrors, "; ")
		if err := s.store.FinishScanRun(outcome.Run.ID, outcome.Run.Status, outcome.Run.SignalCount, totalOrders, errMsg); err != nil {
			return store.ScanRunRecord{}, err
		}
		if updated, gErr := s.store.GetScanRun(outcome.Run.ID); gErr == nil && updated != nil {
			finalRun = *updated
		} else {
			finalRun.OrderCount = totalOrders
			finalRun.ErrorMsg = errMsg
		}
	}

	// Persist daily equity snapshots for live/sandbox auto accounts (zero extra API calls).
	now := time.Now()
	for accID, st := range accountStates {
		if st == nil || st.err != nil || st.mode == "replay" {
			continue
		}
		s.recordAccountEquitySnapshot(accID, st.bal, now)
	}

	s.publish(TopicSignals, "scan_completed", finalRun.ID, fmt.Sprintf("Scan completed (%d signals)", finalRun.SignalCount))
	if totalOrders > 0 {
		s.publish(TopicOrders, "created", finalRun.ID, fmt.Sprintf("Placed %d auto-executed order(s)", totalOrders))
		s.publish(TopicTradeGroups, "updated", finalRun.ID, "Updated trade groups from auto execution")
	}

	return finalRun, nil
}

// ListScanRunsInput filters persisted scan runs.
type ListScanRunsInput struct {
	BrokerAccountID *int64
	StrategyID      *int64
	Limit           int
}

// ListScanRuns returns the most recent scan runs.
func (s *Service) ListScanRuns(limit int) ([]store.ScanRunRecord, error) {
	return s.ListScanRunsFiltered(ListScanRunsInput{Limit: limit})
}

// ListScanRunsForAccount returns the most recent scan runs delivered to a specific broker account.
func (s *Service) ListScanRunsForAccount(brokerAccountID int64, limit int) ([]store.ScanRunRecord, error) {
	if brokerAccountID <= 0 {
		return nil, invalidInput("invalid broker_account_id")
	}
	return s.ListScanRunsFiltered(ListScanRunsInput{
		BrokerAccountID: &brokerAccountID,
		Limit:           limit,
	})
}

// ListScanRunsFiltered returns the most recent scan runs matching optional broker account and strategy filters.
func (s *Service) ListScanRunsFiltered(input ListScanRunsInput) ([]store.ScanRunRecord, error) {
	if input.BrokerAccountID != nil && *input.BrokerAccountID <= 0 {
		return nil, invalidInput("invalid broker_account_id")
	}
	if input.StrategyID != nil && *input.StrategyID <= 0 {
		return nil, invalidInput("invalid strategy_id")
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 30
	} else if limit > 100 {
		limit = 100
	}
	return s.store.ListScanRunsFiltered(store.ScanRunFilter{
		BrokerAccountID: input.BrokerAccountID,
		StrategyID:      input.StrategyID,
		Limit:           limit,
	})
}

// ListSignals returns signals for a specific scan run, across all runs (when AllRuns is true),
// or for the latest completed run when RunID is nil and AllRuns is false.
func (s *Service) ListSignals(input ListSignalsInput) (SignalsResult, error) {
	if input.BrokerAccountID != nil && *input.BrokerAccountID <= 0 {
		return SignalsResult{}, invalidInput("invalid broker_account_id")
	}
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
	case input.BrokerAccountID != nil:
		accRuns, rErr := s.store.ListScanRunsForAccount(*input.BrokerAccountID, 1)
		if rErr != nil {
			return SignalsResult{}, rErr
		}
		if len(accRuns) == 0 {
			return SignalsResult{
				Run:     nil,
				Signals: []store.SignalRecord{},
			}, nil
		}
		latest := accRuns[0]
		run = &latest
		id := latest.ID
		runID = &id
		if input.Limit > 0 {
			limit = min(input.Limit, 500)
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
		RunID:           runID,
		BrokerAccountID: input.BrokerAccountID,
		StrategyID:      input.StrategyID,
		Structure:       strings.TrimSpace(input.Structure),
		Symbol:          strings.TrimSpace(input.Symbol),
		OnlyAffordable:  input.OnlyAffordable,
		Limit:           limit,
		Offset:          offset,
	}

	// Dynamic per-account affordability filtering: when both broker_account_id and only_affordable
	// are specified, evaluate affordability against that account's live OptionBP via SQL pushdown
	// (collateral <= optionBP) rather than a stale signals.sufficient_bp baked at scan time.
	usedDynamicBP := false
	if input.OnlyAffordable && input.BrokerAccountID != nil {
		bpCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		portfolio, pErr := s.executor.GetAccountPortfolio(bpCtx, *input.BrokerAccountID)
		cancel()
		if pErr == nil {
			bal := portfolio.Balance
			optionBP := bal.OptionBP
			if bal.TotalEquity == 0 && bal.OptionBP == 0 && bal.TotalCash > 0 {
				optionBP = bal.TotalCash
			}
			sigFilter.OnlyAffordable = false
			sigFilter.MaxCollateral = &optionBP
			usedDynamicBP = true
		}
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
	if usedDynamicBP {
		for i := range signals {
			signals[i].SufficientBP = true
		}
	}

	return SignalsResult{
		Run:     run,
		Signals: signals,
		Total:   total,
	}, nil
}

// GetSignalPayoff computes the expiration payoff curve and breakevens for a persisted live signal.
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
	return buildSignalPayoff(sig), nil
}

// GetExperimentSignalPayoff computes the expiration payoff curve and breakevens for a persisted experiment signal.
func (s *Service) GetExperimentSignalPayoff(experimentID, signalID int64) (SignalPayoff, error) {
	if experimentID <= 0 {
		return SignalPayoff{}, invalidInput("invalid experiment id")
	}
	if signalID <= 0 {
		return SignalPayoff{}, invalidInput("invalid signal id")
	}
	sig, err := s.store.GetExperimentSignal(experimentID, signalID)
	if err != nil {
		return SignalPayoff{}, err
	}
	if sig == nil {
		return SignalPayoff{}, ErrNotFound
	}
	return buildSignalPayoff(sig), nil
}

func buildSignalPayoff(sig *store.SignalRecord) SignalPayoff {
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
	}
}

func usEasternLocation() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.FixedZone("EST", -5*3600)
	}
	return loc
}
