package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"lazyoption/internal/app"
	"lazyoption/internal/store"
)

func (s *Server) handleListPortfolios(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	items, err := s.svc.QueryPortfolios(store.PortfolioListQuery{
		SortBy:  r.URL.Query().Get("sort_by"),
		SortDir: r.URL.Query().Get("sort_dir"),
		Limit:   limit,
	})
	if err != nil {
		writeAppError(w, err, "failed to list portfolios")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreatePortfolio(w http.ResponseWriter, r *http.Request) {
	var in app.CreatePortfolioInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	detail, err := s.svc.CreatePortfolio(in)
	if err != nil {
		writeAppError(w, err, "failed to create portfolio")
		return
	}
	writeJSON(w, http.StatusCreated, detail)
}

func (s *Server) handleGetPortfolio(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid portfolio id")
		return
	}
	benchmark := strings.TrimSpace(r.URL.Query().Get("benchmark"))
	detail, err := s.svc.GetPortfolio(id, benchmark)
	if err != nil {
		writeAppError(w, err, "failed to get portfolio")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleDeletePortfolio(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid portfolio id")
		return
	}
	if err := s.svc.DeletePortfolio(id); err != nil {
		writeAppError(w, err, "failed to delete portfolio")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted", "id": id})
}

func (s *Server) handleComparePortfolios(w http.ResponseWriter, r *http.Request) {
	var in app.ComparePortfoliosInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	res, err := s.svc.ComparePortfolios(in)
	if err != nil {
		writeAppError(w, err, "failed to compare portfolios")
		return
	}
	writeJSON(w, http.StatusOK, res)
}
