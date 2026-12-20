package server

import (
	"encoding/json"
	"net/http"

	"lazyoption/internal/settings"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.Health())
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.GetSettings())
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var body settings.UpdateInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	updated, err := s.svc.UpdateSettings(body)
	if err != nil {
		writeAppError(w, err, "")
		return
	}

	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleSyncTreasuryRates(w http.ResponseWriter, r *http.Request) {
	curve, err := s.svc.SyncTreasuryRates(r.Context())
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, curve)
}

func (s *Server) handleSyncEventCalendar(w http.ResponseWriter, r *http.Request) {
	status, err := s.svc.SyncEventCalendar(r.Context())
	if err != nil {
		writeAppError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, status)
}
