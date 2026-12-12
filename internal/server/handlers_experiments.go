package server

import (
	"encoding/json"
	"net/http"

	"lazyoption/internal/app"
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
	inv, err := s.svc.GetMarketDataInventory()
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, inv)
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

func (s *Server) handleListExperiments(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListExperiments(100)
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, list)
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

func (s *Server) handleListExperimentOrders(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	orders, err := s.svc.ListExperimentOrders(id, 1000)
	if err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

func (s *Server) handleListExperimentSignals(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	res, err := s.svc.ListExperimentSignals(id)
	if err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListExperimentLedger(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	events, err := s.svc.ListExperimentLedger(id)
	if err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	writeJSON(w, http.StatusOK, events)
}

func (s *Server) handleGetExperimentTimeline(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	tl, err := s.svc.GetExperimentTimeline(id)
	if err != nil {
		writeAppError(w, err, "experiment not found")
		return
	}
	writeJSON(w, http.StatusOK, tl)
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
	track, err := s.svc.GetExperimentTradeGroupTrack(id, groupID)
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
