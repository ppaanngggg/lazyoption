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

	"lazyoption/internal/broker/tradier"
	"lazyoption/internal/engine"
	"lazyoption/internal/rates"
	"lazyoption/internal/scheduler"
	"lazyoption/internal/store"
	"lazyoption/web"
)

const Version = "0.1.0"

const (
	keyTradierEnv          = "tradier_env"
	keyTradierAccountID    = "tradier_account_id"
	keyTradierToken        = "tradier_token"
	keyScanScheduleEnabled = "scan_schedule_enabled"
	keyScanScheduleCron    = "scan_schedule_cron"
	keyRiskFreeRateMode    = "risk_free_rate_mode"
	keyRiskFreeRateManual  = "risk_free_rate_manual"
	keyTreasuryCurveJSON   = "treasury_curve_json"
)

const (
	defaultScanScheduleCron = "0 10 * * 1-5"
	globalScanJobKey        = "global_scan"
)

// Server serves the REST API and embedded React SPA.
type Server struct {
	store           *store.Store
	sched           *scheduler.Scheduler
	scanner         *Scanner
	router          chi.Router
	treasuryBaseURL string
}

// New constructs a configured HTTP server.
func New(st *store.Store, sched *scheduler.Scheduler) (*Server, error) {
	distFS, err := web.DistFS()
	if err != nil {
		return nil, err
	}

	s := &Server{
		store:           st,
		sched:           sched,
		scanner:         NewScanner(st),
		router:          chi.NewRouter(),
		treasuryBaseURL: rates.DefaultTreasuryXMLURL,
	}

	s.router.Use(middleware.RealIP)
	s.router.Use(middleware.Logger)
	s.router.Use(middleware.Recoverer)

	s.router.Route("/api", func(r chi.Router) {
		r.Get("/health", s.handleHealth)
		r.Get("/settings", s.handleGetSettings)
		r.Put("/settings", s.handlePutSettings)
		r.Post("/settings/rates/sync", s.handleSyncTreasuryRates)
		r.Get("/dashboard/summary", s.handleDashboardSummary)

		r.Get("/strategies", s.handleListStrategies)
		r.Post("/strategies", s.handleCreateStrategy)
		r.Put("/strategies/{id}", s.handleUpdateStrategy)
		r.Delete("/strategies/{id}", s.handleDeleteStrategy)
		r.Get("/strategies/performance", s.handleStrategyPerformance)

		// Backward-compatible aliases
		r.Get("/rules", s.handleListStrategies)
		r.Post("/rules", s.handleCreateStrategy)
		r.Put("/rules/{id}", s.handleUpdateStrategy)
		r.Delete("/rules/{id}", s.handleDeleteStrategy)

		r.Post("/scans/run", s.handleRunScan)
		r.Get("/scans/runs", s.handleListScanRuns)

		r.Get("/signals", s.handleListSignals)
		r.Get("/signals/{id}/payoff", s.handleSignalPayoff)
		r.Post("/signals/{id}/execute", s.handleExecuteSignal)

		r.Get("/orders", s.handleListOrders)
		r.Post("/orders/sync", s.handleSyncOrders)
		r.Delete("/orders/{id}", s.handleCancelOrder)
	})

	s.router.Handle("/*", spaHandler(distFS))

	if err := s.syncScheduleFromSettings(); err != nil {
		log.Printf("warning: failed to initialize scan schedule: %v", err)
	}

	return s, nil
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	return s.router
}

// SetBrokerFactory overrides the scanner's broker factory (intended for tests).
func (s *Server) SetBrokerFactory(fn BrokerFactory) {
	if s.scanner != nil {
		s.scanner.SetBrokerFactory(fn)
	}
}

// SetTreasuryBaseURL overrides the Treasury XML feed base URL (intended for tests).
func (s *Server) SetTreasuryBaseURL(url string) {
	s.treasuryBaseURL = url
	if s.scanner != nil {
		s.scanner.SetTreasuryBaseURL(url)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetAllSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read settings")
		return
	}

	tradierConfigured := settings[keyTradierToken] != "" && settings[keyTradierAccountID] != ""

	mode := "unconfigured"
	if tradierConfigured {
		if settings[keyTradierEnv] == "production" {
			mode = "live"
		} else {
			mode = "sandbox"
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":             "ok",
		"version":            Version,
		"tradier_configured": tradierConfigured,
		"mode":               mode,
	})
}

type settingsDTO struct {
	TradierEnv          string            `json:"tradier_env"`
	TradierAccountID    string            `json:"tradier_account_id"`
	TradierTokenSet     bool              `json:"tradier_token_set"`
	ScanScheduleEnabled bool              `json:"scan_schedule_enabled"`
	ScanScheduleCron    string            `json:"scan_schedule_cron"`
	RiskFreeRateMode    string            `json:"risk_free_rate_mode"`
	RiskFreeRateManual  float64           `json:"risk_free_rate_manual"`
	TreasuryCurve       *rates.YieldCurve `json:"treasury_curve"`
}

func (s *Server) settingsSnapshot() (settingsDTO, error) {
	all, err := s.store.GetAllSettings()
	if err != nil {
		return settingsDTO{}, err
	}
	env := all[keyTradierEnv]
	if env == "" {
		env = "sandbox"
	}
	cronSpec := strings.TrimSpace(all[keyScanScheduleCron])
	if cronSpec == "" {
		cronSpec = defaultScanScheduleCron
	}
	rateMode := strings.ToLower(strings.TrimSpace(all[keyRiskFreeRateMode]))
	if rateMode != "manual" {
		rateMode = "auto"
	}
	manualRate := engine.DefaultRiskFreeRate
	if raw := strings.TrimSpace(all[keyRiskFreeRateManual]); raw != "" {
		if parsed, err := strconv.ParseFloat(raw, 64); err == nil && parsed >= 0 && parsed <= 0.5 {
			manualRate = parsed
		}
	}
	var curvePtr *rates.YieldCurve
	if rawCurve := strings.TrimSpace(all[keyTreasuryCurveJSON]); rawCurve != "" {
		var c rates.YieldCurve
		if err := json.Unmarshal([]byte(rawCurve), &c); err == nil && len(c.Points) > 0 {
			curvePtr = &c
		}
	}
	return settingsDTO{
		TradierEnv:          env,
		TradierAccountID:    all[keyTradierAccountID],
		TradierTokenSet:     all[keyTradierToken] != "",
		ScanScheduleEnabled: strings.EqualFold(all[keyScanScheduleEnabled], "true"),
		ScanScheduleCron:    cronSpec,
		RiskFreeRateMode:    rateMode,
		RiskFreeRateManual:  manualRate,
		TreasuryCurve:       curvePtr,
	}, nil
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	dto, err := s.settingsSnapshot()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TradierEnv          string   `json:"tradier_env"`
		TradierAccountID    string   `json:"tradier_account_id"`
		TradierToken        string   `json:"tradier_token"`
		ScanScheduleEnabled bool     `json:"scan_schedule_enabled"`
		ScanScheduleCron    string   `json:"scan_schedule_cron"`
		RiskFreeRateMode    string   `json:"risk_free_rate_mode"`
		RiskFreeRateManual  *float64 `json:"risk_free_rate_manual"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	cronSpec := strings.TrimSpace(body.ScanScheduleCron)
	if cronSpec == "" {
		cronSpec = defaultScanScheduleCron
	}

	if err := s.syncSchedule(body.ScanScheduleEnabled, cronSpec); err != nil {
		writeError(w, http.StatusBadRequest, "invalid cron expression: "+err.Error())
		return
	}

	env := "sandbox"
	if strings.EqualFold(body.TradierEnv, "production") {
		env = "production"
	}

	schedEnabledStr := "false"
	if body.ScanScheduleEnabled {
		schedEnabledStr = "true"
	}

	updates := map[string]string{
		keyTradierEnv:          env,
		keyTradierAccountID:    strings.TrimSpace(body.TradierAccountID),
		keyScanScheduleEnabled: schedEnabledStr,
		keyScanScheduleCron:    cronSpec,
	}
	if mode := strings.ToLower(strings.TrimSpace(body.RiskFreeRateMode)); mode != "" {
		if mode != "auto" && mode != "manual" {
			writeError(w, http.StatusBadRequest, "risk_free_rate_mode must be 'auto' or 'manual'")
			return
		}
		updates[keyRiskFreeRateMode] = mode
	}
	if body.RiskFreeRateManual != nil {
		if *body.RiskFreeRateManual < 0 || *body.RiskFreeRateManual > 0.5 {
			writeError(w, http.StatusBadRequest, "risk_free_rate_manual must be between 0 and 0.5")
			return
		}
		updates[keyRiskFreeRateManual] = strconv.FormatFloat(*body.RiskFreeRateManual, 'f', 6, 64)
	}
	if tok := strings.TrimSpace(body.TradierToken); tok != "" {
		updates[keyTradierToken] = tok
	}

	for k, v := range updates {
		if err := s.store.SetSetting(k, v); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to save settings")
			return
		}
	}

	dto, err := s.settingsSnapshot()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to reload settings")
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleSyncTreasuryRates(w http.ResponseWriter, r *http.Request) {
	curve, err := rates.FetchLatestTreasuryCurve(r.Context(), nil, s.treasuryBaseURL, time.Now())
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed to sync US Treasury yield curve: "+err.Error())
		return
	}
	raw, err := json.Marshal(curve)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to serialize treasury curve")
		return
	}
	if err := s.store.SetSetting(keyTreasuryCurveJSON, string(raw)); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to cache treasury curve")
		return
	}
	writeJSON(w, http.StatusOK, curve)
}

func (s *Server) syncScheduleFromSettings() error {
	dto, err := s.settingsSnapshot()
	if err != nil {
		return err
	}
	return s.syncSchedule(dto.ScanScheduleEnabled, dto.ScanScheduleCron)
}

func (s *Server) syncSchedule(enabled bool, cronSpec string) error {
	if s.sched == nil {
		return nil
	}
	if !enabled {
		s.sched.RemoveFunc(globalScanJobKey)
		return nil
	}
	return s.sched.ReplaceFunc(globalScanJobKey, cronSpec, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if _, err := s.scanner.Scan(ctx, "scheduled", nil); err != nil {
			log.Printf("scheduled scan failed: %v", err)
		}
	})
}

type payoffPoint struct {
	Price float64 `json:"price"`
	PnL   float64 `json:"pnl"`
}

type sectorExposure struct {
	Sector     string  `json:"sector"`
	Allocation float64 `json:"allocation"`
}

func (s *Server) handleDashboardSummary(w http.ResponseWriter, r *http.Request) {
	all, err := s.store.GetAllSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}

	mode := "unconfigured"
	configured := false
	var (
		equity        *float64
		cashAvailable *float64
		openPositions *int
		netDelta      *float64
		dailyTheta    *float64
		fetchErr      string
	)

	token := strings.TrimSpace(all[keyTradierToken])
	accountID := strings.TrimSpace(all[keyTradierAccountID])
	if token != "" && accountID != "" {
		configured = true
		env := all[keyTradierEnv]
		if env == "" {
			env = "sandbox"
		}
		mode = env
		client := tradier.NewClient(env, token)
		bal, bErr := client.GetBalances(r.Context(), accountID)
		pos, pErr := client.GetPositions(r.Context(), accountID)
		if bErr == nil && pErr == nil {
			eq := bal.TotalEquity
			bp := bal.OptionBP
			if bp == 0 {
				bp = bal.TotalCash
			}
			posCount := len(pos)
			equity = &eq
			cashAvailable = &bp
			openPositions = &posCount
		} else {
			log.Printf("tradier fetch failed: balanceErr=%v positionsErr=%v", bErr, pErr)
			if bErr != nil {
				fetchErr = bErr.Error()
			} else if pErr != nil {
				fetchErr = pErr.Error()
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"mode":             mode,
		"configured":       configured,
		"equity":           equity,
		"cash_available":   cashAvailable,
		"open_positions":   openPositions,
		"net_delta":        netDelta,
		"daily_theta":      dailyTheta,
		"payoff_title":     "",
		"payoff_breakeven": nil,
		"payoff_series":    []payoffPoint{},
		"sector_exposure":  []sectorExposure{},
		"error":            fetchErr,
	})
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

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
