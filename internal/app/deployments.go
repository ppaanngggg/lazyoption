package app

import (
	"fmt"
	"strings"

	"lazyoption/internal/store"
)

// CreateDeploymentInput holds fields for creating a new strategy deployment.
type CreateDeploymentInput struct {
	StrategyID      int64  `json:"strategy_id"`
	Mode            string `json:"mode"` // "signal_only" | "auto"
	BrokerAccountID *int64 `json:"broker_account_id"`
	Enabled         *bool  `json:"enabled"`
}

// UpdateDeploymentInput holds fields for updating an existing strategy deployment.
type UpdateDeploymentInput struct {
	Enabled         *bool   `json:"enabled,omitempty"`
	Mode            *string `json:"mode,omitempty"`
	BrokerAccountID *int64  `json:"broker_account_id,omitempty"`
}

// ListDeployments returns strategy deployments matching the filter.
func (s *Service) ListDeployments(filter store.DeploymentFilter) ([]store.DeploymentRecord, error) {
	if filter.StrategyID != nil && *filter.StrategyID <= 0 {
		return nil, invalidInput("invalid strategy_id")
	}
	if filter.BrokerAccountID != nil && *filter.BrokerAccountID <= 0 {
		return nil, invalidInput("invalid broker_account_id")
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

// CreateDeployment validates and persists a new strategy deployment, then reconciles runtime workers.
func (s *Service) CreateDeployment(in CreateDeploymentInput) (store.DeploymentRecord, error) {
	if in.StrategyID <= 0 {
		return store.DeploymentRecord{}, invalidInput("strategy_id is required")
	}
	strat, err := s.store.GetStrategy(in.StrategyID)
	if err != nil {
		return store.DeploymentRecord{}, err
	}
	if strat == nil {
		return store.DeploymentRecord{}, invalidInput("strategy not found")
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

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	created, err := s.store.CreateDeployment(store.DeploymentRecord{
		StrategyID:      in.StrategyID,
		Mode:            mode,
		BrokerAccountID: accIDPtr,
		Enabled:         enabled,
	})
	if err != nil {
		return store.DeploymentRecord{}, err
	}
	s.ReconcileRuntime()
	s.publish(TopicDeployments, "created", created.ID, fmt.Sprintf("Created %s deployment for strategy %s", created.Mode, strat.Name))
	return created, nil
}

// UpdateDeployment updates an existing deployment's enabled state, mode, or broker account binding.
func (s *Service) UpdateDeployment(id int64, in UpdateDeploymentInput) (store.DeploymentRecord, error) {
	existing, err := s.GetDeployment(id)
	if err != nil {
		return store.DeploymentRecord{}, err
	}

	next := existing
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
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
