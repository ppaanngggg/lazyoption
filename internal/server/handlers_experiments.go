package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"lazyoption/internal/app"
	"lazyoption/internal/store"
)

func (s *Server) handleGetMarketDataStatus(w http.ResponseWriter, r *http.Request) {
	stats, err := s.svc.GetMarketDataStatus()
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleGetMarketDataInventory(w http.ResponseWriter, r *http.Request) {
	inv, err := s.svc.GetMarketDataInventory(r.URL.Query().Get("symbol"))
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

func (s *Server) handleSyncIndexCloses(w http.ResponseWriter, r *http.Request) {
	var req app.SyncIndexClosesInput
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}
	res, err := s.svc.SyncIndexCloses(r.Context(), req)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListMarketDataJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := s.svc.ListMarketDataJobs(50)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, jobs)
}

func (s *Server) handleCreateMarketDataJob(w http.ResponseWriter, r *http.Request) {
	var req app.CreateMarketDataJobInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Source == "" {
		req.Source = "manual"
	}
	job, err := s.svc.CreateMarketDataJob(req)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleCancelMarketDataJob(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid job id")
		return
	}
	job, err := s.svc.CancelMarketDataJob(id)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleDeleteMarketDataPartitions(w http.ResponseWriter, r *http.Request) {
	req := app.DeleteMarketDataInput{
		Symbol:   r.URL.Query().Get("symbol"),
		FromDate: r.URL.Query().Get("from_date"),
		ToDate:   r.URL.Query().Get("to_date"),
	}
	if r.Body != nil && r.ContentLength != 0 {
		var bodyReq app.DeleteMarketDataInput
		if err := json.NewDecoder(r.Body).Decode(&bodyReq); err == nil {
			if bodyReq.Symbol != "" {
				req.Symbol = bodyReq.Symbol
			}
			if bodyReq.FromDate != "" {
				req.FromDate = bodyReq.FromDate
			}
			if bodyReq.ToDate != "" {
				req.ToDate = bodyReq.ToDate
			}
		}
	}
	res, err := s.svc.DeleteMarketDataPartitions(req)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDownloadMarketData(w http.ResponseWriter, r *http.Request) {
	var req app.DownloadMarketDataInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	res, err := s.svc.DownloadMarketData(r.Context(), req)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleClearMarketData(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.ClearMarketData(); err != nil {
		writeAppError(w, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseQueryTags(r *http.Request) []string {
	q := r.URL.Query()
	var out []string
	for _, key := range []string{"tags", "tag"} {
		for _, raw := range q[key] {
			for _, part := range strings.Split(raw, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					out = append(out, trimmed)
				}
			}
		}
	}
	return out
}

func (s *Server) handleListExperiments(w http.ResponseWriter, r *http.Request) {
	limit := parseQueryInt(r, "limit")
	if limit <= 0 {
		limit = 100
	}
	offset := parseQueryInt(r, "offset")
	list, total, err := s.svc.QueryExperimentsPage(store.ExperimentListQuery{
		Search:    r.URL.Query().Get("q"),
		Symbol:    r.URL.Query().Get("symbol"),
		Status:    r.URL.Query().Get("status"),
		Tags:      parseQueryTags(r),
		MinTrades: parseQueryInt(r, "min_trades"),
		SortBy:    r.URL.Query().Get("sort_by"),
		SortDir:   r.URL.Query().Get("sort_dir"),
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleListExperimentTags(w http.ResponseWriter, r *http.Request) {
	tags, err := s.svc.ListExperimentTags()
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, tags)
}

func (s *Server) handleListExperimentSymbols(w http.ResponseWriter, r *http.Request) {
	symbols, err := s.svc.ListExperimentSymbols()
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, symbols)
}

func (s *Server) handleUpdateExperiment(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	var req app.UpdateExperimentInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	updated, err := s.svc.UpdateExperiment(id, req)
	if err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleBatchDeleteExperiments(w http.ResponseWriter, r *http.Request) {
	var req app.BatchDeleteExperimentsInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	res, err := s.svc.BatchDeleteExperiments(req.IDs)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleBatchUpdateExperimentTags(w http.ResponseWriter, r *http.Request) {
	var req app.BatchUpdateExperimentTagsInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	res, err := s.svc.BatchUpdateExperimentTags(req)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCreateExperiment(w http.ResponseWriter, r *http.Request) {
	var req app.CreateExperimentInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	created, err := s.svc.CreateExperiment(req)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusAccepted, created)
}

func (s *Server) handleCompareExperiments(w http.ResponseWriter, r *http.Request) {
	var req app.CompareExperimentsInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	res, err := s.svc.CompareExperiments(req)
	if err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGetExperiment(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	exp, err := s.svc.GetExperiment(id)
	if err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

func parseQueryInt(r *http.Request, key string) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return 0
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return v
}

func parseQueryInt64(r *http.Request, key string) int64 {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func parseQueryInt64Ptr(r *http.Request, key string) *int64 {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil
	}
	return &v
}

func parseQueryBool(r *http.Request, key string) bool {
	raw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get(key)))
	return raw == "1" || raw == "true" || raw == "yes"
}

func (s *Server) handleListExperimentOrders(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	q := app.ExperimentOrdersQuery{
		Status:     r.URL.Query().Get("status"),
		Symbol:     r.URL.Query().Get("symbol"),
		StrategyID: parseQueryInt64Ptr(r, "strategy_id"),
		SortDir:    r.URL.Query().Get("sort_dir"),
		Limit:      parseQueryInt(r, "limit"),
		Offset:     parseQueryInt(r, "offset"),
	}
	page, err := s.svc.ListExperimentOrders(id, q)
	if err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleListExperimentSignals(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	q := app.ExperimentSignalsQuery{
		Symbol:     r.URL.Query().Get("symbol"),
		Structure:  r.URL.Query().Get("structure"),
		StrategyID: parseQueryInt64Ptr(r, "strategy_id"),
		RunID:      parseQueryInt64Ptr(r, "run_id"),
		SortBy:     r.URL.Query().Get("sort_by"),
		SortDir:    r.URL.Query().Get("sort_dir"),
		Limit:      parseQueryInt(r, "limit"),
		Offset:     parseQueryInt(r, "offset"),
	}
	page, err := s.svc.ListExperimentSignals(id, q)
	if err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleListExperimentLedger(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	q := app.ExperimentLedgerQuery{
		EventType: r.URL.Query().Get("event_type"),
		Symbol:    r.URL.Query().Get("symbol"),
		SortDir:   r.URL.Query().Get("sort_dir"),
		Limit:     parseQueryInt(r, "limit"),
		Offset:    parseQueryInt(r, "offset"),
	}
	page, err := s.svc.ListExperimentLedger(id, q)
	if err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleGetExperimentTimeline(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	q := app.ExperimentTimelineQuery{
		Filter:             r.URL.Query().Get("filter"),
		FromDate:           r.URL.Query().Get("from_date"),
		ToDate:             r.URL.Query().Get("to_date"),
		StrategyID:         parseQueryInt64Ptr(r, "strategy_id"),
		SortBy:             r.URL.Query().Get("sort_by"),
		SortDir:            r.URL.Query().Get("sort_dir"),
		TradeGroupID:       parseQueryInt64(r, "trade_group_id"),
		Limit:              parseQueryInt(r, "limit"),
		Offset:             parseQueryInt(r, "offset"),
		IncludeChartTrades: parseQueryBool(r, "include_chart_trades"),
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("include_summary")); raw != "" {
		v := parseQueryBool(r, "include_summary")
		q.IncludeSummary = &v
	}
	tl, err := s.svc.GetExperimentTimeline(id, q)
	if err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	writeJSON(w, http.StatusOK, tl)
}

func (s *Server) handleGetExperimentSignalPayoff(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	signalID, err := parseIDParam(r, "signal_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid signal id")
		return
	}
	payoff, err := s.svc.GetExperimentSignalPayoff(id, signalID)
	if err != nil {
		writeAppError(w, err, "signal not found")
		return
	}
	writeJSON(w, http.StatusOK, payoff)
}

func (s *Server) handleGetExperimentTradeGroupTrack(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	groupID, err := parseIDParam(r, "groupId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid trade group id")
		return
	}
	var trackQuery app.TradeGroupTrackQuery
	trackQuery.MaxPoints = parseQueryInt(r, "max_points")
	if raw := strings.TrimSpace(r.URL.Query().Get("include_points")); raw != "" {
		v := parseQueryBool(r, "include_points")
		trackQuery.IncludePoints = &v
	}
	track, err := s.svc.GetExperimentTradeGroupTrack(id, groupID, trackQuery)
	if err != nil {
		writeAppError(w, err, "trade group not found")
		return
	}
	writeJSON(w, http.StatusOK, track)
}

func (s *Server) handleDeleteExperiment(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	if err := s.svc.DeleteExperiment(id); err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
