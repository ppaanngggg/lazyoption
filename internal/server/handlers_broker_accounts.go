package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"lazyoption/internal/broker"
	"lazyoption/internal/executor"
	"lazyoption/internal/store"
)

type brokerAccountRequest struct {
	Name          string `json:"name"`
	Provider      string `json:"provider"`
	Env           string `json:"env"`
	AccountID     string `json:"account_id"`
	Token         string `json:"token"`
	IsDefault     bool   `json:"is_default"`
	QuoteDelayMin *int   `json:"quote_delay_min"`
}

func resolveBrokerQuoteDelay(env string, explicit *int) int {
	if explicit != nil {
		if *explicit < 0 {
			return 0
		}
		return *explicit
	}
	if strings.EqualFold(env, "production") {
		return 0
	}
	return 15
}

func validateBrokerAccountPayload(req *brokerAccountRequest, requireToken bool) string {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return "account name is required"
	}
	req.Provider = strings.ToLower(strings.TrimSpace(req.Provider))
	if req.Provider == "" {
		req.Provider = "tradier"
	}
	if req.Provider != "tradier" && req.Provider != "alpaca" {
		return "unsupported broker provider (supported: 'tradier', 'alpaca')"
	}
	req.Env = strings.ToLower(strings.TrimSpace(req.Env))
	if req.Env == "" {
		req.Env = "sandbox"
	}
	if req.Env != "sandbox" && req.Env != "production" {
		return "env must be 'sandbox' or 'production'"
	}
	req.AccountID = strings.TrimSpace(req.AccountID)
	if req.AccountID == "" {
		return "account_id is required"
	}
	req.Token = strings.TrimSpace(req.Token)
	if requireToken && req.Token == "" {
		return "token is required"
	}
	return ""
}

func (s *Server) handleListBrokerAccounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := s.store.ListBrokerAccounts()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list broker accounts")
		return
	}
	writeJSON(w, http.StatusOK, accounts)
}

func (s *Server) handleCreateBrokerAccount(w http.ResponseWriter, r *http.Request) {
	var body brokerAccountRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if msg := validateBrokerAccountPayload(&body, true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	created, err := s.store.CreateBrokerAccount(store.BrokerAccountRecord{
		Name:          body.Name,
		Provider:      body.Provider,
		Env:           body.Env,
		AccountID:     body.AccountID,
		Token:         body.Token,
		IsDefault:     body.IsDefault,
		QuoteDelayMin: resolveBrokerQuoteDelay(body.Env, body.QuoteDelayMin),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create broker account")
		return
	}
	s.reconcileRuntime()
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateBrokerAccount(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}

	var body brokerAccountRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if msg := validateBrokerAccountPayload(&body, false); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	updated, err := s.store.UpdateBrokerAccount(store.BrokerAccountRecord{
		ID:            id,
		Name:          body.Name,
		Provider:      body.Provider,
		Env:           body.Env,
		AccountID:     body.AccountID,
		Token:         body.Token,
		IsDefault:     body.IsDefault,
		QuoteDelayMin: resolveBrokerQuoteDelay(body.Env, body.QuoteDelayMin),
	})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "broker account not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update broker account")
		return
	}
	s.reconcileRuntime()
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteBrokerAccount(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}
	err = s.store.DeleteBrokerAccount(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "broker account not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete broker account")
		return
	}
	s.reconcileRuntime()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetDefaultBrokerAccount(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}
	err = s.store.SetDefaultBrokerAccount(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "broker account not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to set default broker account")
		return
	}
	accounts, err := s.store.ListBrokerAccounts()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list broker accounts")
		return
	}
	writeJSON(w, http.StatusOK, accounts)
}

func (s *Server) handleGetBrokerAccountPortfolio(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid broker account id")
		return
	}

	portfolio, err := s.executor.GetAccountPortfolio(r.Context(), id)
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
	writeJSON(w, http.StatusOK, portfolio)
}
