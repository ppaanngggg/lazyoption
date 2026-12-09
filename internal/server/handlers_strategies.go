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
	if strings.TrimSpace(body.Name) == "" {
		writeError(w, http.StatusBadRequest, "strategy name is required")
		return
	}
	if !isValidStructure(body.Structure) {
		writeError(w, http.StatusBadRequest, "unsupported strategy structure")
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
	if strings.TrimSpace(body.Name) == "" {
		writeError(w, http.StatusBadRequest, "strategy name is required")
		return
	}
	if !isValidStructure(body.Structure) {
		writeError(w, http.StatusBadRequest, "unsupported strategy structure")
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
