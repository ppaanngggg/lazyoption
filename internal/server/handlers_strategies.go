package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

func isValidStructure(s string) bool {
	switch engine.StrategyType(s) {
	case engine.StrategyCSP,
		engine.StrategyCC,
		engine.StrategyBullPutSpread,
		engine.StrategyBearCallSpread,
		engine.StrategyIronCondor:
		return true
	default:
		return false
	}
}

func isValidORBFilter(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "none", "breakout_up", "breakout_down", "inside_range":
		return true
	default:
		return false
	}
}

func validateStrategyInputs(body store.StrategyRecord) string {
	if strings.TrimSpace(body.Name) == "" {
		return "strategy name is required"
	}
	if !isValidStructure(body.Structure) {
		return "unsupported strategy structure"
	}
	if strings.TrimSpace(body.ExitTimeET) != "" {
		if _, _, ok := store.ParseClockHHMM(body.ExitTimeET); !ok {
			return "invalid exit_time_et (expected HH:MM in 24h ET, e.g. 15:45)"
		}
	}
	if !isValidORBFilter(body.ORBFilter) {
		return "invalid orb_filter (expected none, breakout_up, breakout_down, or inside_range)"
	}
	switch strings.ToLower(strings.TrimSpace(body.ScheduleMode)) {
	case "", "manual", "interval", "fixed_times":
	default:
		return "invalid schedule_mode (expected manual, interval, or fixed_times)"
	}
	for _, raw := range body.ScheduleFixedTimes {
		if _, _, ok := store.ParseClockHHMM(raw); !ok {
			return "invalid schedule_fixed_times entry (expected HH:MM in 24h ET, e.g. 10:00)"
		}
	}
	return ""
}

func (s *Server) handleListStrategies(w http.ResponseWriter, r *http.Request) {
	strategies, err := s.store.ListStrategies()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list strategies")
		return
	}
	writeJSON(w, http.StatusOK, strategies)
}

func (s *Server) handleCreateStrategy(w http.ResponseWriter, r *http.Request) {
	var body store.StrategyRecord
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if msg := validateStrategyInputs(body); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if body.BrokerAccountID != nil {
		acc, err := s.store.GetBrokerAccount(*body.BrokerAccountID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to validate broker account")
			return
		}
		if acc == nil {
			writeError(w, http.StatusBadRequest, "selected broker account not found")
			return
		}
	}

	created, err := s.store.CreateStrategy(body)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create strategy")
		return
	}
	s.reconcileRuntime()
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateStrategy(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid strategy id")
		return
	}

	var body store.StrategyRecord
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if msg := validateStrategyInputs(body); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if body.BrokerAccountID != nil {
		acc, err := s.store.GetBrokerAccount(*body.BrokerAccountID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to validate broker account")
			return
		}
		if acc == nil {
			writeError(w, http.StatusBadRequest, "selected broker account not found")
			return
		}
	}
	body.ID = id

	updated, err := s.store.UpdateStrategy(body)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "strategy not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update strategy")
		return
	}
	s.reconcileRuntime()
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteStrategy(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid strategy id")
		return
	}
	if err := s.store.DeleteStrategy(id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete strategy")
		return
	}
	s.reconcileRuntime()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleStrategyPerformance(w http.ResponseWriter, r *http.Request) {
	perf, err := s.store.GetStrategyPerformance()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load strategy performance")
		return
	}
	writeJSON(w, http.StatusOK, perf)
}
