package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"lazyoption/internal/app"
)

func (s *Server) handleListBrokerAccounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := s.svc.ListBrokerAccounts()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list broker accounts")
		return
	}
	writeJSON(w, http.StatusOK, accounts)
}

func (s *Server) handleCreateBrokerAccount(w http.ResponseWriter, r *http.Request) {
	var body app.BrokerAccountInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	created, err := s.svc.CreateBrokerAccount(body)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateBrokerAccount(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}

	var body app.BrokerAccountInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	updated, err := s.svc.UpdateBrokerAccount(id, body)
	if err != nil {
		writeAppError(w, err, "broker account not found")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteBrokerAccount(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}
	if err := s.svc.DeleteBrokerAccount(id); err != nil {
		writeAppError(w, err, "broker account not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetBrokerAccountPortfolio(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}

	portfolio, err := s.svc.GetBrokerAccountPortfolio(r.Context(), id)
	if err != nil {
		writeAppError(w, err, "broker account not found")
		return
	}
	writeJSON(w, http.StatusOK, portfolio)
}

func (s *Server) handleListBrokerAccountEquitySnapshots(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}
	q := r.URL.Query()
	limit := 365
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	snaps, err := s.svc.ListBrokerAccountEquitySnapshots(id, q.Get("from_date"), q.Get("to_date"), limit)
	if err != nil {
		writeAppError(w, err, "broker account not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"snapshots": snaps,
		"count":     len(snaps),
	})
}

func (s *Server) handleListBrokerAccountOrders(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}
	orders, err := s.svc.ListBrokerAccountOrders(r.Context(), id)
	if err != nil {
		writeAppError(w, err, "broker account not found")
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

func (s *Server) handleCancelBrokerAccountOrder(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}
	brokerOrderID := strings.TrimSpace(chi.URLParam(r, "brokerOrderId"))
	if brokerOrderID == "" {
		writeError(w, http.StatusBadRequest, "invalid broker_order_id")
		return
	}
	if err := s.svc.CancelBrokerAccountOrder(r.Context(), id, brokerOrderID); err != nil {
		writeAppError(w, err, "broker account not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "canceled",
		"broker_order_id": brokerOrderID,
	})
}

func (s *Server) handleGetReconciliationSummary(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.GetReconciliationSummary())
}
