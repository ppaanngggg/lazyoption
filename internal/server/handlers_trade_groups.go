package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"lazyoption/internal/broker"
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
	filter.Status = strings.TrimSpace(q.Get("status"))

	groups, err := s.store.ListTradeGroups(filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list trade groups")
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

	ord, err := s.executor.CloseTradeGroup(r.Context(), id, opts)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "trade group not found")
		case errors.Is(err, executor.ErrInvalidTradeGroupOp),
			errors.Is(err, executor.ErrNoLegs),
			errors.Is(err, executor.ErrSandboxOnly),
			errors.Is(err, broker.ErrNotConfigured):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, executor.ErrBrokerRejected):
			writeError(w, http.StatusBadGateway, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.reconcileRuntime()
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

	updated, err := s.executor.MarkTradeGroup(id, input)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "trade group not found")
		case errors.Is(err, executor.ErrInvalidTradeGroupOp):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.reconcileRuntime()
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteTradeGroup(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid trade group id")
		return
	}

	err = s.store.DeleteTradeGroup(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "trade group not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete trade group")
		return
	}
	s.reconcileRuntime()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleReconcileBrokerAccount(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}

	rec, err := s.executor.ReconcileAccount(r.Context(), id)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "broker account not found")
		case errors.Is(err, broker.ErrNotConfigured):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, executor.ErrBrokerRejected):
			writeError(w, http.StatusBadGateway, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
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

	created, err := s.executor.ClaimBrokerPosition(id, input)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, executor.ErrInvalidTradeGroupOp),
			errors.Is(err, executor.ErrNoLegs):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.reconcileRuntime()
	writeJSON(w, http.StatusCreated, created)
}
