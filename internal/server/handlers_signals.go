package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

func isValidStrategy(s string) bool {
	switch engine.StrategyType(s) {
	case engine.StrategyCSP,
		engine.StrategyCC,
		engine.StrategyBullPutSpread,
		engine.StrategyBearCallSpread,
		engine.StrategyIronCondor:
		return true
	default:
		return false
	}
}

func parseIDParam(r *http.Request, name string) (int64, error) {
	raw := chi.URLParam(r, name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid %s", name)
	}
	return id, nil
}

// --- Rules CRUD ---

func (s *Server) handleListRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.store.ListRules()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list rules")
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func (s *Server) handleCreateRule(w http.ResponseWriter, r *http.Request) {
	var body store.RuleRecord
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeError(w, http.StatusBadRequest, "rule name is required")
		return
	}
	if !isValidStrategy(body.Strategy) {
		writeError(w, http.StatusBadRequest, "unsupported strategy")
		return
	}

	created, err := s.store.CreateRule(body)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create rule")
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateRule(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid rule id")
		return
	}

	var body store.RuleRecord
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeError(w, http.StatusBadRequest, "rule name is required")
		return
	}
	if !isValidStrategy(body.Strategy) {
		writeError(w, http.StatusBadRequest, "unsupported strategy")
		return
	}
	body.ID = id

	updated, err := s.store.UpdateRule(body)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "rule not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update rule")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteRule(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid rule id")
		return
	}
	if err := s.store.DeleteRule(id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete rule")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Scans ---

func (s *Server) handleRunScan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RuleID *int64 `json:"rule_id"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
	}

	run, err := s.scanner.Scan(r.Context(), "manual", body.RuleID)
	if err != nil {
		if errors.Is(err, ErrBrokerNotConfigured) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if body.RuleID != nil && strings.Contains(err.Error(), "not found") {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "scan failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleListScanRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.store.ListScanRuns(30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list scan runs")
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

// --- Signals & Payoff ---

func (s *Server) handleListSignals(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	runIDParam := strings.TrimSpace(q.Get("run_id"))
	strategy := strings.TrimSpace(q.Get("strategy"))
	symbol := strings.TrimSpace(q.Get("symbol"))
	onlyAffordable := strings.EqualFold(q.Get("only_affordable"), "true") || q.Get("only_affordable") == "1"

	var (
		run   *store.ScanRunRecord
		runID *int64
		err   error
	)

	if runIDParam == "" || strings.EqualFold(runIDParam, "latest") {
		run, err = s.store.GetLatestCompletedScanRun()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load latest scan run")
			return
		}
		if run == nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"run":     nil,
				"signals": []store.SignalRecord{},
			})
			return
		}
		id := run.ID
		runID = &id
	} else {
		parsed, err := strconv.ParseInt(runIDParam, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid run_id")
			return
		}
		run, err = s.store.GetScanRun(parsed)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load scan run")
			return
		}
		if run == nil {
			writeError(w, http.StatusNotFound, "scan run not found")
			return
		}
		runID = &parsed
	}

	signals, err := s.store.ListSignals(store.SignalFilter{
		RunID:          runID,
		Strategy:       strategy,
		Symbol:         symbol,
		OnlyAffordable: onlyAffordable,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list signals")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"run":     run,
		"signals": signals,
	})
}

func (s *Server) handleSignalPayoff(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid signal id")
		return
	}

	sig, err := s.store.GetSignalByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load signal")
		return
	}
	if sig == nil {
		writeError(w, http.StatusNotFound, "signal not found")
		return
	}

	legs := make([]engine.Leg, 0, len(sig.Legs))
	for _, l := range sig.Legs {
		legs = append(legs, engine.Leg{
			Action:         l.Action,
			OptionType:     l.OptionType,
			Strike:         l.Strike,
			Expiration:     l.Expiration,
			ContractSymbol: l.ContractSymbol,
			Delta:          l.Delta,
			Theta:          l.Theta,
			IV:             l.IV,
			Bid:            l.Bid,
			Ask:            l.Ask,
			Mid:            l.Mid,
			OpenInterest:   int64(l.OpenInterest),
			Volume:         int64(l.Volume),
		})
	}

	pts := engine.BuildPayoffSeries(
		engine.StrategyType(sig.Strategy),
		legs,
		sig.UnderlyingPrice,
		sig.CostBasis,
		sig.NetCredit,
	)
	series := make([]payoffPoint, 0, len(pts))
	for _, p := range pts {
		series = append(series, payoffPoint{Price: p.Price, PnL: p.PL})
	}

	breakevens := sig.Breakevens
	if breakevens == nil {
		breakevens = []float64{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"signal_id":        sig.ID,
		"symbol":           sig.Symbol,
		"strategy":         sig.Strategy,
		"underlying_price": sig.UnderlyingPrice,
		"max_profit":       sig.MaxProfit,
		"max_loss":         sig.MaxLoss,
		"breakevens":       breakevens,
		"series":           series,
	})
}
