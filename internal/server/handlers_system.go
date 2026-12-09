package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"lazyoption/internal/rates"
	"lazyoption/internal/settings"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	cfg := s.settings.Get()
	accounts, _ := s.store.ListBrokerAccounts()

	var defaultSummary map[string]any
	tradierConfigured := cfg.TradierConfigured()
	mode := cfg.ModeLabel()

	if len(accounts) > 0 {
		def := accounts[0]
		for _, a := range accounts {
			if a.IsDefault {
				def = a
				break
			}
		}
		tradierConfigured = true
		if strings.EqualFold(def.Env, "production") {
			mode = "live"
		} else {
			mode = "sandbox"
		}
		defaultSummary = map[string]any{
			"id":       def.ID,
			"name":     def.Name,
			"provider": def.Provider,
			"env":      def.Env,
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":                 "ok",
		"version":                Version,
		"tradier_configured":     tradierConfigured,
		"mode":                   mode,
		"broker_accounts_count":  len(accounts),
		"default_broker_account": defaultSummary,
		"databento_configured":   cfg.ResolveDatabentoAPIKey("") != "",
	})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.settings.Get().Public())
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var body settings.UpdateInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	cronSpec := strings.TrimSpace(body.ScanScheduleCron)
	if cronSpec == "" {
		cronSpec = settings.DefaultScanScheduleCron
	}
	if err := s.syncSchedule(body.ScanScheduleEnabled, cronSpec); err != nil {
		writeError(w, http.StatusBadRequest, "invalid cron expression: "+err.Error())
		return
	}

	updated, err := s.settings.Update(body)
	if err != nil {
		if errors.Is(err, settings.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to save settings")
		return
	}

	writeJSON(w, http.StatusOK, updated.Public())
}

func (s *Server) handleSyncTreasuryRates(w http.ResponseWriter, r *http.Request) {
	curves, err := rates.FetchRecentTreasuryCurves(r.Context(), nil, s.treasuryBaseURL, time.Now())
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed to sync US Treasury yield curve: "+err.Error())
		return
	}
	if err := s.settings.SaveTreasuryCurves(curves); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to cache treasury curve")
		return
	}
	writeJSON(w, http.StatusOK, curves[0])
}
