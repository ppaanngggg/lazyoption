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
