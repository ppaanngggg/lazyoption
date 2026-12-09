package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

type payoffPoint struct {
	Price float64 `json:"price"`
	PnL   float64 `json:"pnl"`
}

func (s *Server) handleRunScan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		StrategyID *int64 `json:"strategy_id"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
	}

	run, err := s.runScanAndExecute(r.Context(), "manual", body.StrategyID)
	if err != nil {
		if errors.Is(err, broker.ErrNotConfigured) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, store.ErrNotFound) {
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

func (s *Server) handleListSignals(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	runIDParam := strings.TrimSpace(q.Get("run_id"))
	structure := strings.TrimSpace(q.Get("structure"))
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
		Structure:      structure,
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
		engine.StrategyType(sig.Structure),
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
		"structure":        sig.Structure,
		"underlying_price": sig.UnderlyingPrice,
		"max_profit":       sig.MaxProfit,
		"max_loss":         sig.MaxLoss,
		"breakevens":       breakevens,
		"series":           series,
	})
}
