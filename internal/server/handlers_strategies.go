package server

import (
	"encoding/json"
	"net/http"

	"lazyoption/internal/store"
)

func (s *Server) handleListStrategyPresets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.ListStrategyPresets())
}

func (s *Server) handleListStrategies(w http.ResponseWriter, r *http.Request) {
	strategies, err := s.svc.ListStrategies()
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

	created, err := s.svc.CreateStrategy(body)
	if err != nil {
		writeAppError(w, err, "")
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

	updated, err := s.svc.UpdateStrategy(id, body)
	if err != nil {
		writeAppError(w, err, "strategy not found")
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
	if err := s.svc.DeleteStrategy(id); err != nil {
		writeAppError(w, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleStrategyPerformance(w http.ResponseWriter, r *http.Request) {
	perf, err := s.svc.GetStrategyPerformance()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load strategy performance")
		return
	}
	writeJSON(w, http.StatusOK, perf)
}
