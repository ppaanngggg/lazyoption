package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"lazyoption/internal/executor"
	"lazyoption/internal/store"
)

func (s *Server) handleListTradeGroups(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var filter store.TradeGroupFilter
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
	if rawDep := strings.TrimSpace(q.Get("deployment_id")); rawDep != "" {
		parsed, err := strconv.ParseInt(rawDep, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid deployment_id")
			return
		}
		filter.DeploymentID = &parsed
	}
	filter.Status = strings.TrimSpace(q.Get("status"))

	groups, err := s.svc.ListTradeGroups(filter)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, groups)
}

func (s *Server) handleCloseTradeGroup(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid trade group id")
		return
	}

	var opts executor.CloseTradeGroupOptions
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&opts); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
	}

	ord, err := s.svc.CloseTradeGroup(r.Context(), id, opts)
	if err != nil {
		writeAppError(w, err, "trade group not found")
		return
	}
	writeJSON(w, http.StatusCreated, ord)
}

func (s *Server) handleMarkTradeGroup(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid trade group id")
		return
	}

	var input executor.MarkTradeGroupInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	updated, err := s.svc.MarkTradeGroup(id, input)
	if err != nil {
		writeAppError(w, err, "trade group not found")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteTradeGroup(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid trade group id")
		return
	}

	if err := s.svc.DeleteTradeGroup(id); err != nil {
		writeAppError(w, err, "trade group not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleReconcileBrokerAccount(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}

	rec, err := s.svc.ReconcileBrokerAccount(r.Context(), id)
	if err != nil {
		writeAppError(w, err, "broker account not found")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleClaimBrokerPosition(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}

	var input executor.ClaimPositionInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	created, err := s.svc.ClaimBrokerPosition(id, input)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusCreated, created)
}
