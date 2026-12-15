package server

import (
	"net/http"
	"strconv"
	"strings"

	"lazyoption/internal/app"
)

func (s *Server) handleListScanRuns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 30
	if limitParam := strings.TrimSpace(q.Get("limit")); limitParam != "" {
		parsed, err := strconv.Atoi(limitParam)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		if parsed > 100 {
			parsed = 100
		}
		limit = parsed
	}
	if depParam := strings.TrimSpace(q.Get("deployment_id")); depParam != "" {
		depID, err := strconv.ParseInt(depParam, 10, 64)
		if err != nil || depID <= 0 {
			writeError(w, http.StatusBadRequest, "invalid deployment_id")
			return
		}
		runs, err := s.svc.ListScanRunsForDeployment(depID, limit)
		if err != nil {
			writeAppError(w, err, "failed to list scan runs")
			return
		}
		writeJSON(w, http.StatusOK, runs)
		return
	}
	runs, err := s.svc.ListScanRuns(limit)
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
		runID        *int64
		deploymentID *int64
		strategyID   *int64
		allRuns      bool
		limit        int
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

	if depParam := strings.TrimSpace(q.Get("deployment_id")); depParam != "" {
		parsed, err := strconv.ParseInt(depParam, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid deployment_id")
			return
		}
		deploymentID = &parsed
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
		DeploymentID:   deploymentID,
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
