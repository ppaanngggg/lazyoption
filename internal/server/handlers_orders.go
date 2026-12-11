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

	created, err := s.svc.ExecuteSignal(r.Context(), id, executor.ExecuteOptions{
		Quantity:  body.Quantity,
		OrderType: body.OrderType,
		Duration:  body.Duration,
	})
	if err != nil {
		writeAppError(w, err, "signal not found")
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

	orders, err := s.svc.ListOrders(filter)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

func (s *Server) handleSyncOrders(w http.ResponseWriter, r *http.Request) {
	rawAcc := strings.TrimSpace(r.URL.Query().Get("broker_account_id"))
	var accID *int64
	if rawAcc != "" {
		parsed, err := strconv.ParseInt(rawAcc, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid broker_account_id")
			return
		}
		accID = &parsed
	}

	orders, err := s.svc.SyncOrders(r.Context(), accID)
	if err != nil {
		writeAppError(w, err, "broker account not found")
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

func (s *Server) handleCancelOrder(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid order id")
		return
	}

	updated, err := s.svc.CancelOrder(r.Context(), id)
	if err != nil {
		writeAppError(w, err, "order not found")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}
