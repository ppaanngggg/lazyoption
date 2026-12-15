package server

import (
	"net/http"
	"strconv"
	"strings"

	"lazyoption/internal/store"
)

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
	if rawDep := strings.TrimSpace(q.Get("deployment_id")); rawDep != "" {
		parsed, err := strconv.ParseInt(rawDep, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid deployment_id")
			return
		}
		filter.DeploymentID = &parsed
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
