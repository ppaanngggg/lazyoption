package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

// CreateDeploymentInput holds fields for creating a new (single- or multi-strategy) deployment.
type CreateDeploymentInput struct {
	Name               string                    `json:"name,omitempty"`
	StrategyIDs        []int64                   `json:"strategy_ids"`
	Mode               string                    `json:"mode"` // "signal_only" | "auto"
	BrokerAccountID    *int64                    `json:"broker_account_id"`
	RiskPolicy         *engine.PortfolioRiskSpec `json:"risk_policy,omitempty"`
	SourceExperimentID *int64                    `json:"source_experiment_id,omitempty"`
	Enabled            *bool                     `json:"enabled"`
}

// UpdateDeploymentInput holds fields for updating an existing strategy deployment.
type UpdateDeploymentInput struct {
	Name            *string                   `json:"name,omitempty"`
	StrategyIDs     *[]int64                  `json:"strategy_ids,omitempty"`
	Enabled         *bool                     `json:"enabled,omitempty"`
	Mode            *string                   `json:"mode,omitempty"`
	BrokerAccountID *int64                    `json:"broker_account_id,omitempty"`
	RiskPolicy      *engine.PortfolioRiskSpec `json:"risk_policy,omitempty"`
}

// DeployExperimentInput holds options for one-click deploying an Experiment's strategies as a Deployment.
type DeployExperimentInput struct {
	Name            string                    `json:"name,omitempty"`
	Mode            string                    `json:"mode"` // "signal_only" | "auto"
	BrokerAccountID *int64                    `json:"broker_account_id"`
	RiskPolicy      *engine.PortfolioRiskSpec `json:"risk_policy,omitempty"`
	Enabled         *bool                     `json:"enabled"`
}

// DeployExperimentResult reports the created Deployment along with which strategies were newly saved vs reused.
type DeployExperimentResult struct {
	Deployment        store.DeploymentRecord `json:"deployment"`
	CreatedStrategies []store.StrategyRecord `json:"created_strategies"`
	ReusedStrategyIDs []int64                `json:"reused_strategy_ids"`
}

// ListDeployments returns strategy deployments matching the filter.
func (s *Service) ListDeployments(filter store.DeploymentFilter) ([]store.DeploymentRecord, error) {
	if filter.StrategyID != nil && *filter.StrategyID <= 0 {
		return nil, invalidInput("invalid strategy_id")
	}
	if filter.BrokerAccountID != nil && *filter.BrokerAccountID <= 0 {
		return nil, invalidInput("invalid broker_account_id")
	}
	if filter.SourceExperimentID != nil && *filter.SourceExperimentID <= 0 {
		return nil, invalidInput("invalid source_experiment_id")
	}
	mode := strings.ToLower(strings.TrimSpace(filter.Mode))
	if mode != "" && mode != store.DeploymentModeSignalOnly && mode != store.DeploymentModeAuto {
		return nil, invalidInput("mode must be 'signal_only' or 'auto'")
	}
	filter.Mode = mode
	return s.store.ListDeployments(filter)
}

// GetDeployment returns a single deployment by ID.
func (s *Service) GetDeployment(id int64) (store.DeploymentRecord, error) {
	if id <= 0 {
		return store.DeploymentRecord{}, invalidInput("invalid deployment id")
	}
	dep, err := s.store.GetDeployment(id)
	if err != nil {
		return store.DeploymentRecord{}, err
	}
	if dep == nil {
		return store.DeploymentRecord{}, ErrNotFound
	}
	return *dep, nil
}

func validatePortfolioRisk(rp engine.PortfolioRiskSpec) error {
	if rp.MaxOpenPositions < 0 {
		return invalidInput("risk_policy.max_open_positions must be >= 0")
	}
	if rp.MaxTradesPerDay < 0 {
		return invalidInput("risk_policy.max_trades_per_day must be >= 0")
	}
	return nil
}

func (s *Service) resolveDeploymentStrategies(rawIDs []int64) ([]int64, []store.StrategyRecord, error) {
	if len(rawIDs) == 0 {
		return nil, nil, invalidInput("at least one strategy_id is required in strategy_ids")
	}
	seen := make(map[int64]bool, len(rawIDs))
	ids := make([]int64, 0, len(rawIDs))
	strats := make([]store.StrategyRecord, 0, len(rawIDs))
	for _, sid := range rawIDs {
		if sid <= 0 {
			return nil, nil, invalidInput("strategy_ids must contain positive integers")
		}
		if seen[sid] {
			continue
		}
		st, err := s.store.GetStrategy(sid)
		if err != nil {
			return nil, nil, err
		}
		if st == nil {
			return nil, nil, invalidInput(fmt.Sprintf("strategy %d not found", sid))
		}
		seen[sid] = true
		ids = append(ids, sid)
		strats = append(strats, *st)
	}
	if len(ids) == 0 {
		return nil, nil, invalidInput("at least one strategy_id is required in strategy_ids")
	}
	return ids, strats, nil
}

func defaultDeploymentName(strats []store.StrategyRecord) string {
	switch len(strats) {
	case 0:
		return "Deployment"
	case 1:
		return strats[0].Name
	case 2:
		return fmt.Sprintf("%s + %s", strats[0].Name, strats[1].Name)
	default:
		return fmt.Sprintf("%s + %d more", strats[0].Name, len(strats)-1)
	}
}

// CreateDeployment validates and persists a new strategy deployment, then reconciles runtime workers.
func (s *Service) CreateDeployment(in CreateDeploymentInput) (store.DeploymentRecord, error) {
	ids, strats, err := s.resolveDeploymentStrategies(in.StrategyIDs)
	if err != nil {
		return store.DeploymentRecord{}, err
	}

	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode != store.DeploymentModeSignalOnly && mode != store.DeploymentModeAuto {
		return store.DeploymentRecord{}, invalidInput("mode must be 'signal_only' or 'auto'")
	}

	var accIDPtr *int64
	if mode == store.DeploymentModeSignalOnly {
		if in.BrokerAccountID != nil {
			return store.DeploymentRecord{}, invalidInput("broker_account_id must be null for signal_only deployments")
		}
	} else {
		if in.BrokerAccountID == nil || *in.BrokerAccountID <= 0 {
			return store.DeploymentRecord{}, invalidInput("broker_account_id is required for auto deployments")
		}
		acc, err := s.store.GetBrokerAccount(*in.BrokerAccountID)
		if err != nil {
			return store.DeploymentRecord{}, err
		}
		if acc == nil {
			return store.DeploymentRecord{}, invalidInput("broker account not found")
		}
		v := *in.BrokerAccountID
		accIDPtr = &v
	}

	var riskPolicy engine.PortfolioRiskSpec
	if in.RiskPolicy != nil {
		if err := validatePortfolioRisk(*in.RiskPolicy); err != nil {
			return store.DeploymentRecord{}, err
		}
		riskPolicy = *in.RiskPolicy
	}

	var srcExpPtr *int64
	if in.SourceExperimentID != nil {
		if *in.SourceExperimentID <= 0 {
			return store.DeploymentRecord{}, invalidInput("invalid source_experiment_id")
		}
		v := *in.SourceExperimentID
		srcExpPtr = &v
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = defaultDeploymentName(strats)
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	created, err := s.store.CreateDeployment(store.DeploymentRecord{
		Name:               name,
		StrategyIDs:        ids,
		Mode:               mode,
		BrokerAccountID:    accIDPtr,
		RiskPolicy:         riskPolicy,
		SourceExperimentID: srcExpPtr,
		Enabled:            enabled,
	})
	if err != nil {
		return store.DeploymentRecord{}, err
	}
	s.ReconcileRuntime()
	s.publish(TopicDeployments, "created", created.ID, fmt.Sprintf("Created %s deployment %s", created.Mode, created.Name))
	return created, nil
}

// UpdateDeployment updates an existing deployment's name, strategies, enabled state, mode, broker account binding, or risk policy.
func (s *Service) UpdateDeployment(id int64, in UpdateDeploymentInput) (store.DeploymentRecord, error) {
	existing, err := s.GetDeployment(id)
	if err != nil {
		return store.DeploymentRecord{}, err
	}

	next := existing
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return store.DeploymentRecord{}, invalidInput("name cannot be empty")
		}
		next.Name = trimmed
	}
	if in.StrategyIDs != nil {
		ids, _, err := s.resolveDeploymentStrategies(*in.StrategyIDs)
		if err != nil {
			return store.DeploymentRecord{}, err
		}
		next.StrategyIDs = ids
	}
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}
	if next.Enabled && len(next.StrategyIDs) == 0 {
		return store.DeploymentRecord{}, invalidInput("cannot enable a deployment with no strategies; attach at least one strategy first")
	}
	if in.Mode != nil {
		mode := strings.ToLower(strings.TrimSpace(*in.Mode))
		if mode != store.DeploymentModeSignalOnly && mode != store.DeploymentModeAuto {
			return store.DeploymentRecord{}, invalidInput("mode must be 'signal_only' or 'auto'")
		}
		next.Mode = mode
		if mode == store.DeploymentModeSignalOnly {
			next.BrokerAccountID = nil
		}
	}
	if in.BrokerAccountID != nil {
		v := *in.BrokerAccountID
		next.BrokerAccountID = &v
	}
	if in.RiskPolicy != nil {
		if err := validatePortfolioRisk(*in.RiskPolicy); err != nil {
			return store.DeploymentRecord{}, err
		}
		next.RiskPolicy = *in.RiskPolicy
	}

	if next.Mode == store.DeploymentModeSignalOnly {
		if next.BrokerAccountID != nil {
			return store.DeploymentRecord{}, invalidInput("broker_account_id must be null for signal_only deployments")
		}
	} else {
		if next.BrokerAccountID == nil || *next.BrokerAccountID <= 0 {
			return store.DeploymentRecord{}, invalidInput("broker_account_id is required for auto deployments")
		}
		acc, err := s.store.GetBrokerAccount(*next.BrokerAccountID)
		if err != nil {
			return store.DeploymentRecord{}, err
		}
		if acc == nil {
			return store.DeploymentRecord{}, invalidInput("broker account not found")
		}
	}

	updated, err := s.store.UpdateDeployment(next)
	if err != nil {
		return store.DeploymentRecord{}, err
	}
	s.ReconcileRuntime()
	s.publish(TopicDeployments, "updated", updated.ID, fmt.Sprintf("Updated deployment #%d", updated.ID))
	return updated, nil
}

// DeleteDeployment removes a deployment and reconciles runtime workers.
func (s *Service) DeleteDeployment(id int64) error {
	if id <= 0 {
		return invalidInput("invalid deployment id")
	}
	if err := s.store.DeleteDeployment(id); err != nil {
		return err
	}
	s.ReconcileRuntime()
	s.publish(TopicDeployments, "deleted", id, fmt.Sprintf("Deleted deployment #%d", id))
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

// DeployExperiment promotes an Experiment's frozen strategies into a live/paper Deployment in one call.
// Any snapshot strategy that matches an existing saved Strategy (by ID, structure, and spec) is reused;
// backtest-only or diverged snapshots are automatically saved as new Strategies first.
func (s *Service) DeployExperiment(experimentID int64, in DeployExperimentInput) (DeployExperimentResult, error) {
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

	// Validate deployment-level inputs up front before persisting any new strategies.
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode != store.DeploymentModeSignalOnly && mode != store.DeploymentModeAuto {
		return DeployExperimentResult{}, invalidInput("mode must be 'signal_only' or 'auto'")
	}
	if mode == store.DeploymentModeSignalOnly {
		if in.BrokerAccountID != nil {
			return DeployExperimentResult{}, invalidInput("broker_account_id must be null for signal_only deployments")
		}
	} else {
		if in.BrokerAccountID == nil || *in.BrokerAccountID <= 0 {
			return DeployExperimentResult{}, invalidInput("broker_account_id is required for auto deployments")
		}
		acc, err := s.store.GetBrokerAccount(*in.BrokerAccountID)
		if err != nil {
			return DeployExperimentResult{}, err
		}
		if acc == nil {
			return DeployExperimentResult{}, invalidInput("broker account not found")
		}
	}
	riskPolicy := exp.RiskPolicy
	if in.RiskPolicy != nil {
		if err := validatePortfolioRisk(*in.RiskPolicy); err != nil {
			return DeployExperimentResult{}, err
		}
		riskPolicy = *in.RiskPolicy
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

	depName := strings.TrimSpace(in.Name)
	if depName == "" {
		depName = strings.TrimSpace(exp.Name)
	}
	srcExpID := exp.ID
	dep, err := s.CreateDeployment(CreateDeploymentInput{
		Name:               depName,
		StrategyIDs:        strategyIDs,
		Mode:               mode,
		BrokerAccountID:    in.BrokerAccountID,
		RiskPolicy:         &riskPolicy,
		SourceExperimentID: &srcExpID,
		Enabled:            in.Enabled,
	})
	if err != nil {
		return DeployExperimentResult{}, err
	}
	return DeployExperimentResult{
		Deployment:        dep,
		CreatedStrategies: createdStrategies,
		ReusedStrategyIDs: reusedStrategyIDs,
	}, nil
}
