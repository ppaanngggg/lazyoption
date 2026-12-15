package app

import (
	"fmt"
	"strings"

	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

// StrategyPatch holds optional fields for partially updating an existing strategy template.
type StrategyPatch struct {
	Name            *string              `json:"name,omitempty" jsonschema:"Strategy display name"`
	AutoCCPositions *bool                `json:"auto_cc_positions,omitempty" jsonschema:"Automatically include held stock positions for covered calls"`
	Spec            *engine.StrategySpec `json:"spec,omitempty" jsonschema:"Full StrategySpec replacing the existing spec"`
}

func validateStrategySpecInputs(body store.StrategyRecord) string {
	if strings.TrimSpace(body.Name) == "" {
		return "strategy name is required"
	}
	if err := engine.ValidateSpec(body.Spec); err != nil {
		return err.Error()
	}
	return ""
}

func validateStrategyInputs(body store.StrategyRecord) string {
	return validateStrategySpecInputs(body)
}

// ListStrategyPresets returns built-in StrategySpec preset templates.
func (s *Service) ListStrategyPresets() []engine.PresetInfo {
	return engine.ListPresets()
}

// ListStrategies returns all persisted strategies.
func (s *Service) ListStrategies() ([]store.StrategyRecord, error) {
	return s.store.ListStrategies()
}

// GetStrategy returns a single strategy by ID.
func (s *Service) GetStrategy(id int64) (store.StrategyRecord, error) {
	if id <= 0 {
		return store.StrategyRecord{}, invalidInput("invalid strategy id")
	}
	st, err := s.store.GetStrategy(id)
	if err != nil {
		return store.StrategyRecord{}, err
	}
	if st == nil {
		return store.StrategyRecord{}, ErrNotFound
	}
	return *st, nil
}

// CreateStrategy validates and persists a new strategy template.
func (s *Service) CreateStrategy(body store.StrategyRecord) (store.StrategyRecord, error) {
	if msg := validateStrategyInputs(body); msg != "" {
		return store.StrategyRecord{}, invalidInput(msg)
	}
	created, err := s.store.CreateStrategy(body)
	if err != nil {
		return store.StrategyRecord{}, err
	}
	s.ReconcileRuntime()
	s.publish(TopicStrategies, "created", created.ID, fmt.Sprintf("Created strategy: %s", created.Name))
	return created, nil
}

// UpdateStrategy validates and replaces an existing strategy template.
func (s *Service) UpdateStrategy(id int64, body store.StrategyRecord) (store.StrategyRecord, error) {
	if id <= 0 {
		return store.StrategyRecord{}, invalidInput("invalid strategy id")
	}
	if msg := validateStrategyInputs(body); msg != "" {
		return store.StrategyRecord{}, invalidInput(msg)
	}
	body.ID = id
	updated, err := s.store.UpdateStrategy(body)
	if err != nil {
		return store.StrategyRecord{}, err
	}
	s.ReconcileRuntime()
	s.publish(TopicStrategies, "updated", updated.ID, fmt.Sprintf("Updated strategy: %s", updated.Name))
	return updated, nil
}

// PatchStrategy merges non-nil fields from patch onto an existing strategy and updates it.
func (s *Service) PatchStrategy(id int64, patch StrategyPatch) (store.StrategyRecord, error) {
	existing, err := s.GetStrategy(id)
	if err != nil {
		return store.StrategyRecord{}, err
	}

	if patch.Name != nil {
		existing.Name = *patch.Name
	}
	if patch.AutoCCPositions != nil {
		existing.AutoCCPositions = *patch.AutoCCPositions
	}
	if patch.Spec != nil {
		existing.Spec = *patch.Spec
	}

	return s.UpdateStrategy(id, existing)
}

// DeleteStrategy removes a strategy by ID and cascade-deletes its deployments.
func (s *Service) DeleteStrategy(id int64) error {
	if id <= 0 {
		return invalidInput("invalid strategy id")
	}
	if err := s.store.DeleteStrategy(id); err != nil {
		return err
	}
	s.ReconcileRuntime()
	s.publish(TopicStrategies, "deleted", id, fmt.Sprintf("Deleted strategy #%d", id))
	s.publish(TopicDeployments, "deleted", id, fmt.Sprintf("Cascade-deleted deployments for strategy #%d", id))
	return nil
}

// GetStrategyPerformance returns aggregated execution metrics per strategy.
func (s *Service) GetStrategyPerformance() ([]store.StrategyPerformance, error) {
	return s.store.GetStrategyPerformance()
}
