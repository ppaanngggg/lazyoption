package server

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"lazyoption/internal/broker"
	"lazyoption/internal/executor"
	"lazyoption/internal/rates"
	"lazyoption/internal/scanner"
	"lazyoption/internal/scheduler"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
	"lazyoption/web"
)

const Version = "0.1.0"

// Server serves the REST API and embedded React SPA.
type Server struct {
	store            store.Store
	settings         *settings.Manager
	sched            *scheduler.Scheduler
	runtime          *scheduler.Runtime
	scanner          *scanner.Scanner
	executor         *executor.Executor
	supervisor       *executor.OrderSupervisor
	router           chi.Router
	treasuryBaseURL  string
	databentoBaseURL string
	dataDir          string
}

// New constructs a configured HTTP server.
func New(st store.Store, cfg *settings.Manager, sched *scheduler.Scheduler) (*Server, error) {
	distFS, err := web.DistFS()
	if err != nil {
		return nil, err
	}

	dataDir := "./data"
	if sq, ok := st.(*store.SQLiteStore); ok && strings.TrimSpace(sq.DataDir()) != "" {
		dataDir = sq.DataDir()
	}

	exec := executor.New(st, cfg)
	s := &Server{
		store:           st,
		settings:        cfg,
		sched:           sched,
		scanner:         scanner.New(st, cfg),
		executor:        exec,
		supervisor:      executor.NewOrderSupervisor(exec, 15*time.Second),
		router:          chi.NewRouter(),
		treasuryBaseURL: rates.DefaultTreasuryXMLURL,
		dataDir:         dataDir,
	}

	s.router.Use(middleware.RealIP)
	s.router.Use(middleware.Logger)
	s.router.Use(middleware.Recoverer)

	s.router.Route("/api", func(r chi.Router) {
		r.Get("/health", s.handleHealth)
		r.Get("/settings", s.handleGetSettings)
		r.Put("/settings", s.handlePutSettings)
		r.Post("/settings/rates/sync", s.handleSyncTreasuryRates)

		r.Get("/broker-accounts", s.handleListBrokerAccounts)
		r.Post("/broker-accounts", s.handleCreateBrokerAccount)
		r.Put("/broker-accounts/{id}", s.handleUpdateBrokerAccount)
		r.Delete("/broker-accounts/{id}", s.handleDeleteBrokerAccount)
		r.Post("/broker-accounts/{id}/default", s.handleSetDefaultBrokerAccount)
		r.Get("/broker-accounts/{id}/portfolio", s.handleGetBrokerAccountPortfolio)
		r.Get("/broker-accounts/{id}/reconciliation", s.handleReconcileBrokerAccount)
		r.Post("/broker-accounts/{id}/trade-groups/claim", s.handleClaimBrokerPosition)

		r.Get("/trade-groups", s.handleListTradeGroups)
		r.Post("/trade-groups/{id}/close", s.handleCloseTradeGroup)
		r.Post("/trade-groups/{id}/mark", s.handleMarkTradeGroup)
		r.Delete("/trade-groups/{id}", s.handleDeleteTradeGroup)

		r.Get("/strategies", s.handleListStrategies)
		r.Post("/strategies", s.handleCreateStrategy)
		r.Put("/strategies/{id}", s.handleUpdateStrategy)
		r.Delete("/strategies/{id}", s.handleDeleteStrategy)
		r.Get("/strategies/performance", s.handleStrategyPerformance)

		r.Post("/scans/run", s.handleRunScan)
		r.Get("/scans/runs", s.handleListScanRuns)

		r.Get("/signals", s.handleListSignals)
		r.Get("/signals/{id}/payoff", s.handleSignalPayoff)
		r.Post("/signals/{id}/execute", s.handleExecuteSignal)

		r.Get("/orders", s.handleListOrders)
		r.Post("/orders/sync", s.handleSyncOrders)
		r.Post("/orders/{id}/cancel", s.handleCancelOrder)

		r.Get("/market-data/status", s.handleGetMarketDataStatus)
		r.Post("/market-data/download", s.handleDownloadMarketData)
		r.Delete("/market-data", s.handleClearMarketData)

		r.Get("/experiments", s.handleListExperiments)
		r.Post("/experiments", s.handleCreateExperiment)
		r.Get("/experiments/{id}", s.handleGetExperiment)
		r.Get("/experiments/{id}/orders", s.handleListExperimentOrders)
		r.Get("/experiments/{id}/signals", s.handleListExperimentSignals)
		r.Get("/experiments/{id}/ledger", s.handleListExperimentLedger)
		r.Delete("/experiments/{id}", s.handleDeleteExperiment)
	})

	s.runtime = scheduler.NewRuntime(scheduler.RuntimeConfig{
		Store: st,
		OnStrategyScan: func(ctx context.Context, strategyID int64) {
			idCopy := strategyID
			if _, err := s.runScanAndExecute(ctx, "scheduled", &idCopy); err != nil {
				log.Printf("scheduled strategy #%d scan failed: %v", strategyID, err)
			}
			s.reconcileRuntime()
		},
		OnMonitorTradeGroup: func(ctx context.Context, groupID int64) bool {
			_, stillOpen, err := s.executor.SuperviseTradeGroup(ctx, groupID)
			if err != nil {
				log.Printf("trade group #%d exit monitor error: %v", groupID, err)
			}
			return stillOpen
		},
	})
	s.supervisor.SetExitRulesEnabled(false)
	s.supervisor.SetOnReconcile(s.reconcileRuntime)

	s.router.Handle("/*", spaHandler(distFS))

	return s, nil
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	return s.router
}

// StartSupervisor starts the background order supervisor and per-strategy/per-group runtimes.
func (s *Server) StartSupervisor(ctx context.Context) {
	if s.runtime != nil {
		s.runtime.Start(ctx)
	}
	if s.supervisor != nil {
		s.supervisor.Start(ctx)
	}
}

// StopSupervisor stops the per-strategy/per-group runtimes and background order supervisor.
func (s *Server) StopSupervisor() {
	if s.runtime != nil {
		s.runtime.Stop()
	}
	if s.supervisor != nil {
		s.supervisor.Stop()
	}
}

func (s *Server) reconcileRuntime() {
	if s.runtime != nil {
		s.runtime.Reconcile()
	}
}

// SetBrokerFactory overrides both market data and trading broker factories (intended for tests).
func (s *Server) SetBrokerFactory(fn broker.BrokerFactory) {
	if s.scanner != nil {
		s.scanner.SetBrokerFactory(fn)
	}
	if s.executor != nil {
		s.executor.SetBrokerFactory(fn)
	}
}

// SetMarketDataFactory overrides the scanner and executor market data provider factory.
func (s *Server) SetMarketDataFactory(fn broker.MarketDataFactory) {
	if s.scanner != nil {
		s.scanner.SetMarketDataFactory(fn)
	}
	if s.executor != nil {
		s.executor.SetMarketDataFactory(fn)
	}
}

// SetTradingBrokerFactory overrides the trading broker factory for both scanner and executor.
func (s *Server) SetTradingBrokerFactory(fn broker.TradingBrokerFactory) {
	if s.scanner != nil {
		s.scanner.SetTradingBrokerFactory(fn)
	}
	if s.executor != nil {
		s.executor.SetTradingBrokerFactory(fn)
	}
}

// SetTreasuryBaseURL overrides the Treasury XML feed base URL (intended for tests).
func (s *Server) SetTreasuryBaseURL(url string) {
	s.treasuryBaseURL = url
	if s.scanner != nil {
		s.scanner.SetTreasuryBaseURL(url)
	}
}

// SetDataDir overrides the root data directory used for market data and experiment isolation.
func (s *Server) SetDataDir(dir string) {
	if strings.TrimSpace(dir) != "" {
		s.dataDir = dir
	}
}

// SetDatabentoBaseURL overrides the Databento HTTP API base URL (intended for tests).
func (s *Server) SetDatabentoBaseURL(url string) {
	s.databentoBaseURL = url
}

func (s *Server) runScanAndExecute(ctx context.Context, triggerType string, strategyID *int64) (store.ScanRunRecord, error) {
	outcome, err := s.scanner.Scan(ctx, triggerType, strategyID)
	if err != nil {
		return store.ScanRunRecord{}, err
	}

	execAccounts := make(map[int64]executor.AccountContext, len(outcome.StrategyAccounts))
	for stratID, acc := range outcome.StrategyAccounts {
		execAccounts[stratID] = executor.AccountContext{
			BrokerAccountID:   acc.BrokerAccountID,
			BrokerAccountName: acc.BrokerAccountName,
			AccountID:         acc.AccountID,
			Mode:              acc.Mode,
			Credentials:       acc.Credentials,
			Positions:         acc.Positions,
			OptionBP:          acc.OptionBP,
			HasAccountBP:      acc.HasAccountBP,
		}
	}

	orderCount, execWarnings := s.executor.ExecuteAuto(ctx, executor.AutoExecuteInput{
		RunID:            outcome.Run.ID,
		Mode:             outcome.Mode,
		AccountID:        outcome.AccountID,
		Strategies:       outcome.Strategies,
		Positions:        outcome.Positions,
		OptionBP:         outcome.OptionBP,
		HasAccountBP:     outcome.HasAccountBP,
		StrategyAccounts: execAccounts,
	})

	if orderCount > 0 || len(execWarnings) > 0 {
		allErrors := append(append([]string{}, outcome.ScanErrors...), execWarnings...)
		errMsg := strings.Join(allErrors, "; ")
		if err := s.store.FinishScanRun(outcome.Run.ID, outcome.Run.Status, outcome.Run.SignalCount, orderCount, errMsg); err != nil {
			return store.ScanRunRecord{}, err
		}
		if updated, gErr := s.store.GetScanRun(outcome.Run.ID); gErr == nil && updated != nil {
			return *updated, nil
		}
		outcome.Run.OrderCount = orderCount
		outcome.Run.ErrorMsg = errMsg
	}

	return outcome.Run, nil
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
