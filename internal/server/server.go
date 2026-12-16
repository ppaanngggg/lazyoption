package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"lazyoption/internal/app"
	"lazyoption/internal/broker"
	"lazyoption/internal/executor"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
	"lazyoption/web"
)

const Version = app.Version

// Server serves the REST API, optional MCP HTTP endpoint, and embedded React SPA.
type Server struct {
	svc          *app.Service
	router       chi.Router
	streamCtx    context.Context
	streamCancel context.CancelFunc
}

// New constructs a configured HTTP server backed by a new app.Service.
func New(st store.Store, cfg *settings.Manager) (*Server, error) {
	return NewWithService(app.New(st, cfg))
}

// NewWithService constructs a configured HTTP server backed by an existing app.Service.
func NewWithService(svc *app.Service) (*Server, error) {
	distFS, err := web.DistFS()
	if err != nil {
		return nil, err
	}

	streamCtx, streamCancel := context.WithCancel(context.Background())
	s := &Server{
		svc:          svc,
		router:       chi.NewRouter(),
		streamCtx:    streamCtx,
		streamCancel: streamCancel,
	}

	s.router.Use(middleware.RealIP)
	s.router.Use(middleware.Logger)
	s.router.Use(middleware.Recoverer)

	s.router.Route("/api", func(r chi.Router) {
		r.Get("/health", s.handleHealth)
		r.Get("/events", s.handleEvents)
		r.Get("/settings", s.handleGetSettings)
		r.Put("/settings", s.handlePutSettings)
		r.Post("/settings/rates/sync", s.handleSyncTreasuryRates)

		r.Get("/broker-accounts", s.handleListBrokerAccounts)
		r.Post("/broker-accounts", s.handleCreateBrokerAccount)
		r.Put("/broker-accounts/{id}", s.handleUpdateBrokerAccount)
		r.Delete("/broker-accounts/{id}", s.handleDeleteBrokerAccount)
		r.Get("/broker-accounts/{id}/portfolio", s.handleGetBrokerAccountPortfolio)
		r.Get("/broker-accounts/{id}/equity-snapshots", s.handleListBrokerAccountEquitySnapshots)
		r.Get("/broker-accounts/{id}/reconciliation", s.handleReconcileBrokerAccount)
		r.Get("/broker-accounts/{id}/broker-orders", s.handleListBrokerAccountOrders)
		r.Post("/broker-accounts/{id}/broker-orders/{brokerOrderId}/cancel", s.handleCancelBrokerAccountOrder)
		r.Post("/broker-accounts/{id}/trade-groups/claim", s.handleClaimBrokerPosition)
		r.Get("/broker-accounts/{id}/strategies", s.handleListBrokerAccountStrategies)
		r.Get("/broker-accounts/{id}/strategies/performance", s.handleBrokerAccountStrategyPerformance)
		r.Put("/broker-accounts/{id}/strategies/{strategyId}", s.handleUpsertAccountStrategy)
		r.Delete("/broker-accounts/{id}/strategies/{strategyId}", s.handleDeleteAccountStrategy)
		r.Get("/account-strategies", s.handleListAccountStrategies)
		r.Get("/reconciliation/summary", s.handleGetReconciliationSummary)

		r.Get("/trade-groups", s.handleListTradeGroups)
		r.Post("/trade-groups/{id}/close", s.handleCloseTradeGroup)
		r.Post("/trade-groups/{id}/mark", s.handleMarkTradeGroup)
		r.Delete("/trade-groups/{id}", s.handleDeleteTradeGroup)

		r.Get("/strategies", s.handleListStrategies)
		r.Get("/strategy-presets", s.handleListStrategyPresets)
		r.Post("/strategies", s.handleCreateStrategy)
		r.Put("/strategies/{id}", s.handleUpdateStrategy)
		r.Delete("/strategies/{id}", s.handleDeleteStrategy)
		r.Get("/strategies/performance", s.handleStrategyPerformance)

		r.Get("/scans/runs", s.handleListScanRuns)

		r.Get("/signals", s.handleListSignals)
		r.Get("/signals/{id}/payoff", s.handleSignalPayoff)

		r.Get("/orders", s.handleListOrders)
		r.Post("/orders/sync", s.handleSyncOrders)
		r.Post("/orders/{id}/cancel", s.handleCancelOrder)

		r.Get("/market-data/status", s.handleGetMarketDataStatus)
		r.Get("/market-data/inventory", s.handleGetMarketDataInventory)
		r.Get("/market-data/jobs", s.handleListMarketDataJobs)
		r.Post("/market-data/jobs", s.handleCreateMarketDataJob)
		r.Post("/market-data/jobs/{id}/cancel", s.handleCancelMarketDataJob)
		r.Delete("/market-data/partitions", s.handleDeleteMarketDataPartitions)
		r.Post("/market-data/download", s.handleDownloadMarketData)
		r.Delete("/market-data", s.handleClearMarketData)

		r.Get("/experiments", s.handleListExperiments)
		r.Get("/experiment-tags", s.handleListExperimentTags)
		r.Post("/experiments", s.handleCreateExperiment)
		r.Post("/experiments/compare", s.handleCompareExperiments)
		r.Post("/experiments/batch-delete", s.handleBatchDeleteExperiments)
		r.Post("/experiments/batch-tags", s.handleBatchUpdateExperimentTags)
		r.Get("/experiments/{id}", s.handleGetExperiment)
		r.Patch("/experiments/{id}", s.handleUpdateExperiment)
		r.Post("/experiments/{id}/deploy", s.handleDeployExperiment)
		r.Get("/experiments/{id}/orders", s.handleListExperimentOrders)
		r.Get("/experiments/{id}/signals", s.handleListExperimentSignals)
		r.Get("/experiments/{id}/signals/{signal_id}/payoff", s.handleGetExperimentSignalPayoff)
		r.Get("/experiments/{id}/ledger", s.handleListExperimentLedger)
		r.Get("/experiments/{id}/timeline", s.handleGetExperimentTimeline)
		r.Get("/experiments/{id}/trade-groups/{groupId}/track", s.handleGetExperimentTradeGroupTrack)
		r.Delete("/experiments/{id}", s.handleDeleteExperiment)

		r.Get("/portfolios", s.handleListPortfolios)
		r.Post("/portfolios", s.handleCreatePortfolio)
		r.Post("/portfolios/compare", s.handleComparePortfolios)
		r.Get("/portfolios/{id}", s.handleGetPortfolio)
		r.Delete("/portfolios/{id}", s.handleDeletePortfolio)
	})

	s.router.Handle("/*", spaHandler(distFS))

	return s, nil
}

// MountMCP registers an HTTP handler at /mcp (before the SPA catch-all).
// Callers may mount an MCP Streamable HTTP handler via this method.
func (s *Server) MountMCP(h http.Handler) {
	if h == nil {
		return
	}
	s.router.Handle("/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			stop := context.AfterFunc(s.streamCtx, cancel)
			defer stop()
			r = r.WithContext(ctx)
		}
		h.ServeHTTP(w, r)
	}))
}

// CloseStreams terminates long-lived streaming handlers (SSE /api/events and
// MCP GET streams) so http.Server.Shutdown can complete promptly without
// aborting normal in-flight REST requests.
func (s *Server) CloseStreams() {
	if s.streamCancel != nil {
		s.streamCancel()
	}
	if s.svc != nil {
		s.svc.CloseEvents()
	}
}

// Service returns the underlying shared application service.
func (s *Server) Service() *app.Service {
	return s.svc
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	return s.router
}

// StartSupervisor starts the background order supervisor and per-strategy/per-group runtimes.
func (s *Server) StartSupervisor(ctx context.Context) {
	s.svc.StartSupervisor(ctx)
}

// StopSupervisor stops the per-strategy/per-group runtimes and background order supervisor.
func (s *Server) StopSupervisor() {
	s.svc.StopSupervisor()
}

// SetBrokerFactory overrides both market data and trading broker factories (intended for tests).
func (s *Server) SetBrokerFactory(fn broker.BrokerFactory) {
	s.svc.SetBrokerFactory(fn)
}

// SetMarketDataFactory overrides the scanner and executor market data provider factory.
func (s *Server) SetMarketDataFactory(fn broker.MarketDataFactory) {
	s.svc.SetMarketDataFactory(fn)
}

// SetTradingBrokerFactory overrides the trading broker factory for both scanner and executor.
func (s *Server) SetTradingBrokerFactory(fn broker.TradingBrokerFactory) {
	s.svc.SetTradingBrokerFactory(fn)
}

// SetTreasuryBaseURL overrides the Treasury XML feed base URL (intended for tests).
func (s *Server) SetTreasuryBaseURL(url string) {
	s.svc.SetTreasuryBaseURL(url)
}

// SetDataDir overrides the root data directory used for market data and experiment isolation.
func (s *Server) SetDataDir(dir string) {
	s.svc.SetDataDir(dir)
}

// SetDatabentoBaseURL overrides the Databento HTTP API base URL (intended for tests).
func (s *Server) SetDatabentoBaseURL(url string) {
	s.svc.SetDatabentoBaseURL(url)
}

func spaHandler(distFS fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(distFS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "" || clean == "." {
			serveIndex(w, distFS)
			return
		}

		if info, err := fs.Stat(distFS, clean); err == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}

		serveIndex(w, distFS)
	})
}

func serveIndex(w http.ResponseWriter, distFS fs.FS) {
	f, err := distFS.Open("index.html")
	if err != nil {
		http.Error(w, "index.html not found", http.StatusNotFound)
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.Copy(w, f)
}

func parseIDParam(r *http.Request, name string) (int64, error) {
	raw := chi.URLParam(r, name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, err
	}
	return id, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeAppError(w http.ResponseWriter, err error, notFoundMsg string) {
	switch {
	case errors.Is(err, app.ErrNotFound):
		if notFoundMsg != "" {
			writeError(w, http.StatusNotFound, notFoundMsg)
		} else {
			writeError(w, http.StatusNotFound, err.Error())
		}
	case errors.Is(err, app.ErrConflict):
		writeError(w, http.StatusConflict, cleanErrMsg(err))
	case errors.Is(err, app.ErrInvalidInput),
		errors.Is(err, settings.ErrInvalidInput),
		errors.Is(err, broker.ErrNotConfigured),
		errors.Is(err, executor.ErrNoLegs),
		errors.Is(err, executor.ErrNoBrokerOrderID),
		errors.Is(err, executor.ErrNoBrokerAccount),
		errors.Is(err, executor.ErrInvalidTradeGroupOp):
		writeError(w, http.StatusBadRequest, cleanErrMsg(err))
	case errors.Is(err, app.ErrUpstream),
		errors.Is(err, executor.ErrBrokerRejected):
		writeError(w, http.StatusBadGateway, cleanErrMsg(err))
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func cleanErrMsg(err error) string {
	msg := err.Error()
	msg = strings.TrimPrefix(msg, app.ErrInvalidInput.Error()+": ")
	msg = strings.TrimPrefix(msg, app.ErrUpstream.Error()+": ")
	return msg
}
