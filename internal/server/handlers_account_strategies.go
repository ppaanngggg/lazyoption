package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"lazyoption/internal/app"
	"lazyoption/internal/store"
)

func (s *Server) handleListAccountStrategies(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var filter store.AccountStrategyFilter
	if rawAcc := strings.TrimSpace(q.Get("broker_account_id")); rawAcc != "" {
		parsed, err := strconv.ParseInt(rawAcc, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid broker_account_id")
			return
		}
		filter.BrokerAccountID = &parsed
	}
	if rawStrat := strings.TrimSpace(q.Get("strategy_id")); rawStrat != "" {
		parsed, err := strconv.ParseInt(rawStrat, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid strategy_id")
			return
		}
		filter.StrategyID = &parsed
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

	items, err := s.svc.ListAccountStrategies(filter)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleListBrokerAccountStrategies(w http.ResponseWriter, r *http.Request) {
	accID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}
	q := r.URL.Query()
	filter := store.AccountStrategyFilter{
		BrokerAccountID: &accID,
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
	items, err := s.svc.ListAccountStrategies(filter)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleUpsertAccountStrategy(w http.ResponseWriter, r *http.Request) {
	accID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}
	stratID, err := parseIDParam(r, "strategyId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid strategy id")
		return
	}
	var body app.UpsertAccountStrategyInput
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
	}
	saved, err := s.svc.UpsertAccountStrategy(accID, stratID, body)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteAccountStrategy(w http.ResponseWriter, r *http.Request) {
	accID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}
	stratID, err := parseIDParam(r, "strategyId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid strategy id")
		return
	}
	if err := s.svc.DeleteAccountStrategy(accID, stratID); err != nil {
		writeAppError(w, err, "account strategy binding not found")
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
	result, err := s.svc.DeployExperimentToAccount(id, body)
	if err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	writeJSON(w, http.StatusCreated, result)
}
