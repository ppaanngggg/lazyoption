package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"lazyoption/internal/app"
)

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

	run, err := s.svc.RunScan(r.Context(), body.StrategyID)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleListScanRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.svc.ListScanRuns(30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list scan runs")
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

func (s *Server) handleListSignals(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	runIDParam := strings.TrimSpace(q.Get("run_id"))

	var (
		runID      *int64
		strategyID *int64
		allRuns    bool
		limit      int
	)
	if strings.EqualFold(runIDParam, "all") {
		allRuns = true
	} else if runIDParam != "" && !strings.EqualFold(runIDParam, "latest") {
		parsed, err := strconv.ParseInt(runIDParam, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid run_id")
			return
		}
		runID = &parsed
	}

	if stratParam := strings.TrimSpace(q.Get("strategy_id")); stratParam != "" {
		parsed, err := strconv.ParseInt(stratParam, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid strategy_id")
			return
		}
		strategyID = &parsed
	}

	if limitParam := strings.TrimSpace(q.Get("limit")); limitParam != "" {
		parsed, err := strconv.Atoi(limitParam)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		limit = parsed
	}

	res, err := s.svc.ListSignals(app.ListSignalsInput{
		RunID:          runID,
		StrategyID:     strategyID,
		AllRuns:        allRuns,
		Structure:      strings.TrimSpace(q.Get("structure")),
		Symbol:         strings.TrimSpace(q.Get("symbol")),
		OnlyAffordable: strings.EqualFold(q.Get("only_affordable"), "true") || q.Get("only_affordable") == "1",
		Limit:          limit,
	})
	if err != nil {
		writeAppError(w, err, "scan run not found")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSignalPayoff(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid signal id")
		return
	}

	payoff, err := s.svc.GetSignalPayoff(id)
	if err != nil {
		writeAppError(w, err, "signal not found")
		return
	}
	writeJSON(w, http.StatusOK, payoff)
}
