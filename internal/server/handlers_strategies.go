package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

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
	var brokerAccountID *int64
	if raw := strings.TrimSpace(r.URL.Query().Get("broker_account_id")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid broker_account_id")
			return
		}
		brokerAccountID = &parsed
	}
	perf, err := s.svc.GetStrategyPerformance(brokerAccountID)
	if err != nil {
		writeAppError(w, err, "failed to load strategy performance")
		return
	}
	writeJSON(w, http.StatusOK, perf)
}

func (s *Server) handleBrokerAccountStrategyPerformance(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}
	perf, err := s.svc.GetStrategyPerformance(&id)
	if err != nil {
		writeAppError(w, err, "failed to load account strategy performance")
		return
	}
	writeJSON(w, http.StatusOK, perf)
}
