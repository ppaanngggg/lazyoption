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

func (s *Server) handleExecuteSignal(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid signal id")
		return
	}

	var body struct {
		Quantity  int    `json:"quantity"`
		OrderType string `json:"order_type"`
		Duration  string `json:"duration"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
	}

	created, err := s.executor.ExecuteSignal(r.Context(), id, executor.ExecuteOptions{
		Quantity:  body.Quantity,
		OrderType: body.OrderType,
		Duration:  body.Duration,
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "signal not found")
		case errors.Is(err, executor.ErrNoLegs),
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
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleListOrders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var filter store.TradeOrderFilter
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

	orders, err := s.store.ListTradeOrders(filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list orders")
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

func (s *Server) handleSyncOrders(w http.ResponseWriter, r *http.Request) {
	rawAcc := strings.TrimSpace(r.URL.Query().Get("broker_account_id"))
	var (
		orders []store.TradeOrderRecord
		err    error
	)
	if rawAcc != "" {
		parsed, parseErr := strconv.ParseInt(rawAcc, 10, 64)
		if parseErr != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid broker_account_id")
			return
		}
		orders, err = s.executor.SyncAccountOrders(r.Context(), parsed)
	} else {
		orders, err = s.executor.SyncOrders(r.Context())
	}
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
	s.reconcileRuntime()
	writeJSON(w, http.StatusOK, orders)
}

func (s *Server) handleCancelOrder(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid order id")
		return
	}

	updated, err := s.executor.CancelOrder(r.Context(), id)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "order not found")
		case errors.Is(err, executor.ErrNoBrokerOrderID),
			errors.Is(err, broker.ErrNotConfigured):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, executor.ErrBrokerRejected):
			writeError(w, http.StatusBadGateway, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, updated)
}
