package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"lazyoption/internal/app"
	"lazyoption/internal/store"
)

func (s *Server) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var filter store.DeploymentFilter
	if rawStrat := strings.TrimSpace(q.Get("strategy_id")); rawStrat != "" {
		parsed, err := strconv.ParseInt(rawStrat, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid strategy_id")
			return
		}
		filter.StrategyID = &parsed
	}
	if rawAcc := strings.TrimSpace(q.Get("broker_account_id")); rawAcc != "" {
		parsed, err := strconv.ParseInt(rawAcc, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid broker_account_id")
			return
		}
		filter.BrokerAccountID = &parsed
	}
	if rawExp := strings.TrimSpace(q.Get("source_experiment_id")); rawExp != "" {
		parsed, err := strconv.ParseInt(rawExp, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid source_experiment_id")
			return
		}
		filter.SourceExperimentID = &parsed
	}
	if rawMode := strings.TrimSpace(q.Get("mode")); rawMode != "" {
		filter.Mode = rawMode
	}
	if rawEnabled := strings.TrimSpace(q.Get("enabled")); rawEnabled != "" {
		b, err := strconv.ParseBool(rawEnabled)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid enabled flag")
			return
		}
		filter.Enabled = &b
	}

	items, err := s.svc.ListDeployments(filter)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateDeployment(w http.ResponseWriter, r *http.Request) {
	var body app.CreateDeploymentInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	created, err := s.svc.CreateDeployment(body)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateDeployment(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid deployment id")
		return
	}
	var body app.UpdateDeploymentInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	updated, err := s.svc.UpdateDeployment(id, body)
	if err != nil {
		writeAppError(w, err, "deployment not found")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteDeployment(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid deployment id")
		return
	}
	if err := s.svc.DeleteDeployment(id); err != nil {
		writeAppError(w, err, "deployment not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeployExperiment(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	var body app.DeployExperimentInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	result, err := s.svc.DeployExperiment(id, body)
	if err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	writeJSON(w, http.StatusCreated, result)
}
