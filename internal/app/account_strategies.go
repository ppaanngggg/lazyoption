package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"lazyoption/internal/store"
)

// UpsertAccountStrategyInput holds fields for attaching or updating a strategy binding on a broker account.
type UpsertAccountStrategyInput struct {
	Mode     string `json:"mode,omitempty"` // "signal_only" (default) | "auto"
	Enabled  *bool  `json:"enabled,omitempty"`
	Position *int   `json:"position,omitempty"`
}

// DeployExperimentInput holds options for one-click deploying an Experiment's strategies to a BrokerAccount.
type DeployExperimentInput struct {
	BrokerAccountID int64  `json:"broker_account_id"`
	Mode            string `json:"mode,omitempty"` // "signal_only" (default) | "auto"
	Enabled         *bool  `json:"enabled,omitempty"`
	ApplyRiskPolicy bool   `json:"apply_risk_policy,omitempty"`
}

// DeployExperimentResult reports the attached account-strategy bindings along with which strategies were newly saved vs reused.
type DeployExperimentResult struct {
	BrokerAccountID   int64                         `json:"broker_account_id"`
	AccountStrategies []store.AccountStrategyRecord `json:"account_strategies"`
	CreatedStrategies []store.StrategyRecord        `json:"created_strategies"`
	ReusedStrategyIDs []int64                       `json:"reused_strategy_ids"`
	RiskPolicyApplied bool                          `json:"risk_policy_applied"`
}

// ListAccountStrategies returns account-strategy bindings matching the filter.
func (s *Service) ListAccountStrategies(filter store.AccountStrategyFilter) ([]store.AccountStrategyRecord, error) {
	if filter.BrokerAccountID != nil && *filter.BrokerAccountID <= 0 {
		return nil, invalidInput("invalid broker_account_id")
	}
	if filter.StrategyID != nil && *filter.StrategyID <= 0 {
		return nil, invalidInput("invalid strategy_id")
	}
	mode := strings.ToLower(strings.TrimSpace(filter.Mode))
	if mode != "" && mode != store.AccountStrategyModeSignalOnly && mode != store.AccountStrategyModeAuto {
		return nil, invalidInput("mode must be 'signal_only' or 'auto'")
	}
	filter.Mode = mode
	return s.store.ListAccountStrategies(filter)
}

// GetAccountStrategy returns a single account-strategy binding.
func (s *Service) GetAccountStrategy(brokerAccountID, strategyID int64) (store.AccountStrategyRecord, error) {
	if brokerAccountID <= 0 {
		return store.AccountStrategyRecord{}, invalidInput("invalid broker_account_id")
	}
	if strategyID <= 0 {
		return store.AccountStrategyRecord{}, invalidInput("invalid strategy_id")
	}
	rec, err := s.store.GetAccountStrategy(brokerAccountID, strategyID)
	if err != nil {
		return store.AccountStrategyRecord{}, err
	}
	if rec == nil {
		return store.AccountStrategyRecord{}, ErrNotFound
	}
	return *rec, nil
}

// UpsertAccountStrategy attaches a strategy to a broker account or updates its mode/enabled/position, then reconciles runtime workers.
func (s *Service) UpsertAccountStrategy(brokerAccountID, strategyID int64, in UpsertAccountStrategyInput) (store.AccountStrategyRecord, error) {
	if brokerAccountID <= 0 {
		return store.AccountStrategyRecord{}, invalidInput("invalid broker_account_id")
	}
	if strategyID <= 0 {
		return store.AccountStrategyRecord{}, invalidInput("invalid strategy_id")
	}

	acc, err := s.store.GetBrokerAccount(brokerAccountID)
	if err != nil {
		return store.AccountStrategyRecord{}, err
	}
	if acc == nil {
		return store.AccountStrategyRecord{}, invalidInput("broker account not found")
	}

	strat, err := s.store.GetStrategy(strategyID)
	if err != nil {
		return store.AccountStrategyRecord{}, err
	}
	if strat == nil {
		return store.AccountStrategyRecord{}, invalidInput("strategy not found")
	}

	existing, err := s.store.GetAccountStrategy(brokerAccountID, strategyID)
	if err != nil {
		return store.AccountStrategyRecord{}, err
	}

	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		if existing != nil {
			mode = existing.Mode
		} else {
			mode = store.AccountStrategyModeSignalOnly
		}
	}
	if mode != store.AccountStrategyModeSignalOnly && mode != store.AccountStrategyModeAuto {
		return store.AccountStrategyRecord{}, invalidInput("mode must be 'signal_only' or 'auto'")
	}

	enabled := true
	if existing != nil {
		enabled = existing.Enabled
	}
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	position := 0
	if existing != nil {
		position = existing.Position
	}
	if in.Position != nil {
		if *in.Position < 0 {
			return store.AccountStrategyRecord{}, invalidInput("position must be >= 0")
		}
		position = *in.Position
	}

	saved, err := s.store.UpsertAccountStrategy(store.AccountStrategyRecord{
		BrokerAccountID: brokerAccountID,
		StrategyID:      strategyID,
		Mode:            mode,
		Enabled:         enabled,
		Position:        position,
	})
	if err != nil {
		return store.AccountStrategyRecord{}, err
	}
	s.ReconcileRuntime()
	action := "created"
	if existing != nil {
		action = "updated"
	}
	s.publish(TopicAccountStrategies, action, brokerAccountID, fmt.Sprintf("Bound strategy #%d (%s) to account #%d (%s)", strategyID, strat.Name, brokerAccountID, mode))
	return saved, nil
}

// DeleteAccountStrategy detaches a strategy from a broker account and reconciles runtime workers.
func (s *Service) DeleteAccountStrategy(brokerAccountID, strategyID int64) error {
	if brokerAccountID <= 0 {
		return invalidInput("invalid broker_account_id")
	}
	if strategyID <= 0 {
		return invalidInput("invalid strategy_id")
	}
	if err := s.store.DeleteAccountStrategy(brokerAccountID, strategyID); err != nil {
		return err
	}
	s.ReconcileRuntime()
	s.publish(TopicAccountStrategies, "deleted", brokerAccountID, fmt.Sprintf("Detached strategy #%d from account #%d", strategyID, brokerAccountID))
	return nil
}

func strategiesMatchSpec(a, b store.StrategyRecord) bool {
	if !strings.EqualFold(strings.TrimSpace(a.Structure), strings.TrimSpace(b.Structure)) {
		return false
	}
	ab, errA := json.Marshal(a.Spec)
	bb, errB := json.Marshal(b.Spec)
	if errA != nil || errB != nil {
		return false
	}
	return bytes.Equal(ab, bb)
}

// DeployExperimentToAccount promotes an Experiment's frozen strategies directly onto a BrokerAccount in one call.
// Any snapshot strategy that matches an existing saved Strategy (by ID, structure, and spec) is reused;
// backtest-only or diverged snapshots are automatically saved as new Strategies first.
func (s *Service) DeployExperimentToAccount(experimentID int64, in DeployExperimentInput) (DeployExperimentResult, error) {
	if experimentID <= 0 {
		return DeployExperimentResult{}, invalidInput("invalid experiment id")
	}
	exp, err := s.store.GetExperiment(experimentID)
	if err != nil {
		return DeployExperimentResult{}, err
	}
	if exp == nil {
		return DeployExperimentResult{}, ErrNotFound
	}
	if len(exp.StrategiesSnapshot) == 0 {
		return DeployExperimentResult{}, invalidInput("experiment has no frozen strategies to deploy")
	}

	if in.BrokerAccountID <= 0 {
		return DeployExperimentResult{}, invalidInput("broker_account_id is required")
	}
	acc, err := s.store.GetBrokerAccount(in.BrokerAccountID)
	if err != nil {
		return DeployExperimentResult{}, err
	}
	if acc == nil {
		return DeployExperimentResult{}, invalidInput("broker account not found")
	}

	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = store.AccountStrategyModeSignalOnly
	}
	if mode != store.AccountStrategyModeSignalOnly && mode != store.AccountStrategyModeAuto {
		return DeployExperimentResult{}, invalidInput("mode must be 'signal_only' or 'auto'")
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	strategyIDs := make([]int64, 0, len(exp.StrategiesSnapshot))
	createdStrategies := []store.StrategyRecord{}
	reusedStrategyIDs := []int64{}

	for i, snap := range exp.StrategiesSnapshot {
		reused := false
		if snap.ID > 0 {
			existing, gErr := s.store.GetStrategy(snap.ID)
			if gErr != nil {
				return DeployExperimentResult{}, gErr
			}
			if existing != nil && strategiesMatchSpec(*existing, snap) {
				strategyIDs = append(strategyIDs, existing.ID)
				reusedStrategyIDs = append(reusedStrategyIDs, existing.ID)
				reused = true
			}
		}
		if !reused {
			stratName := strings.TrimSpace(snap.Name)
			if stratName == "" {
				stratName = fmt.Sprintf("%s #%d", strings.TrimSpace(exp.Name), i+1)
			}
			created, cErr := s.CreateStrategy(store.StrategyRecord{
				Name:      stratName,
				Structure: snap.Structure,
				Spec:      snap.Spec,
			})
			if cErr != nil {
				return DeployExperimentResult{}, fmt.Errorf("save snapshot strategy %q: %w", stratName, cErr)
			}
			strategyIDs = append(strategyIDs, created.ID)
			createdStrategies = append(createdStrategies, created)
		}
	}

	bindings := make([]store.AccountStrategyRecord, 0, len(strategyIDs))
	for i, sid := range strategyIDs {
		saved, uErr := s.store.UpsertAccountStrategy(store.AccountStrategyRecord{
			BrokerAccountID: acc.ID,
			StrategyID:      sid,
			Mode:            mode,
			Enabled:         enabled,
			Position:        i,
		})
		if uErr != nil {
			return DeployExperimentResult{}, uErr
		}
		bindings = append(bindings, saved)
	}

	riskApplied := false
	if in.ApplyRiskPolicy {
		acc.RiskPolicy = exp.RiskPolicy
		if _, uErr := s.store.UpdateBrokerAccount(*acc); uErr != nil {
			return DeployExperimentResult{}, uErr
		}
		riskApplied = true
		s.publish(TopicBrokerAccounts, "updated", acc.ID, fmt.Sprintf("Applied experiment #%d risk policy to account #%d", exp.ID, acc.ID))
	}

	s.ReconcileRuntime()
	s.publish(TopicAccountStrategies, "updated", acc.ID, fmt.Sprintf("Deployed %d strategy(ies) from experiment #%d to account #%d (%s)", len(bindings), exp.ID, acc.ID, mode))

	return DeployExperimentResult{
		BrokerAccountID:   acc.ID,
		AccountStrategies: bindings,
		CreatedStrategies: createdStrategies,
		ReusedStrategyIDs: reusedStrategyIDs,
		RiskPolicyApplied: riskApplied,
	}, nil
}
