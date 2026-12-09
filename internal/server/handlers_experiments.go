package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/broker/databento"
	"lazyoption/internal/broker/sim"
	"lazyoption/internal/replay"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func (s *Server) marketLakeDir() string {
	return filepath.Join(s.dataDir, "market")
}

func (s *Server) sqliteStore() (*store.SQLiteStore, error) {
	sq, ok := s.store.(*store.SQLiteStore)
	if !ok {
		return nil, fmt.Errorf("experiments require SQLiteStore")
	}
	return sq, nil
}

func (s *Server) handleGetMarketDataStatus(w http.ResponseWriter, r *http.Request) {
	lake, err := databento.OpenLake(s.marketLakeDir())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	stats, err := lake.Stats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

type downloadMarketDataRequest struct {
	APIKey   string   `json:"api_key"`
	Symbols  []string `json:"symbols"`
	FromDate string   `json:"from_date"`
	ToDate   string   `json:"to_date"`
	Force    bool     `json:"force"`
}

func (s *Server) handleDownloadMarketData(w http.ResponseWriter, r *http.Request) {
	var req downloadMarketDataRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(req.Symbols) == 0 {
		writeError(w, http.StatusBadRequest, "symbols is required")
		return
	}
	loc := nyLocation()
	fromDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.FromDate), loc)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid from_date (expected YYYY-MM-DD)")
		return
	}
	toDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.ToDate), loc)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid to_date (expected YYYY-MM-DD)")
		return
	}
	toEnd := time.Date(toDate.Year(), toDate.Month(), toDate.Day(), 23, 59, 59, 0, loc)

	lake, err := databento.OpenLake(s.marketLakeDir())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" {
		apiKey = strings.TrimSpace(os.Getenv("DATABENTO_API_KEY"))
	}

	dl := databento.NewDownloader(databento.DownloadConfig{
		APIKey:  apiKey,
		BaseURL: s.databentoBaseURL,
		Force:   req.Force,
	})
	summary, err := dl.EnsureRange(r.Context(), lake, req.Symbols, fromDate, toEnd)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	stats, err := lake.Stats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summary": summary,
		"status":  stats,
	})
}

func (s *Server) handleClearMarketData(w http.ResponseWriter, r *http.Request) {
	if err := os.RemoveAll(s.marketLakeDir()); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type experimentDetailDTO struct {
	store.ExperimentRecord
	EquityCurve    []sim.EquityPoint           `json:"equity_curve"`
	FinalPositions []broker.Position           `json:"final_positions"`
	Performance    []store.StrategyPerformance `json:"performance"`
}

func (s *Server) toExperimentDetailDTO(rec store.ExperimentRecord) experimentDetailDTO {
	dto := experimentDetailDTO{
		ExperimentRecord: rec,
		EquityCurve:      []sim.EquityPoint{},
		FinalPositions:   []broker.Position{},
		Performance:      []store.StrategyPerformance{},
	}

	if pts, err := s.store.ListExperimentEquityPoints(rec.ID); err == nil && len(pts) > 0 {
		dto.EquityCurve = make([]sim.EquityPoint, 0, len(pts))
		for _, pt := range pts {
			ts, _ := time.Parse(time.RFC3339, pt.Timestamp)
			dto.EquityCurve = append(dto.EquityCurve, sim.EquityPoint{
				Timestamp:    ts,
				TotalEquity:  pt.TotalEquity,
				TotalCash:    pt.TotalCash,
				OptionBP:     pt.OptionBP,
				UnrealizedPL: pt.UnrealizedPL,
				RealizedPL:   pt.RealizedPL,
			})
		}
	}

	if strings.TrimSpace(rec.FinalPositionsJSON) != "" {
		_ = json.Unmarshal([]byte(rec.FinalPositionsJSON), &dto.FinalPositions)
	}
	if strings.TrimSpace(rec.PerformanceJSON) != "" {
		_ = json.Unmarshal([]byte(rec.PerformanceJSON), &dto.Performance)
	}
	if dto.EquityCurve == nil {
		dto.EquityCurve = []sim.EquityPoint{}
	}
	if dto.FinalPositions == nil {
		dto.FinalPositions = []broker.Position{}
	}
	if dto.Performance == nil {
		dto.Performance = []store.StrategyPerformance{}
	}
	return dto
}

func (s *Server) handleListExperiments(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListExperiments(100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]experimentDetailDTO, 0, len(list))
	for _, rec := range list {
		out = append(out, s.toExperimentDetailDTO(rec))
	}
	writeJSON(w, http.StatusOK, out)
}

type createExperimentRequest struct {
	Name         string  `json:"name"`
	FromDate     string  `json:"from_date"`
	ToDate       string  `json:"to_date"`
	CronSpec     string  `json:"cron_spec"`
	InitialCash  float64 `json:"initial_cash"`
	Commission   float64 `json:"commission"`
	Slippage     float64 `json:"slippage"`
	FillModel    string  `json:"fill_model"`
	RiskFreeRate float64 `json:"risk_free_rate"`
	StepMode     string  `json:"step_mode"`
	StrategyIDs  []int64 `json:"strategy_ids"`
	APIKey       string  `json:"api_key"`
	AutoDownload bool    `json:"auto_download"`
}

func (s *Server) handleCreateExperiment(w http.ResponseWriter, r *http.Request) {
	var req createExperimentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	loc := nyLocation()
	fromDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.FromDate), loc)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid from_date (expected YYYY-MM-DD)")
		return
	}
	toDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.ToDate), loc)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid to_date (expected YYYY-MM-DD)")
		return
	}
	if toDate.Before(fromDate) {
		writeError(w, http.StatusBadRequest, "to_date must be >= from_date")
		return
	}
	toEnd := time.Date(toDate.Year(), toDate.Month(), toDate.Day(), 23, 59, 59, 0, loc)

	allStrats, err := s.store.ListStrategies()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	selectedSet := make(map[int64]bool, len(req.StrategyIDs))
	for _, id := range req.StrategyIDs {
		selectedSet[id] = true
	}
	var snapshots []store.StrategyRecord
	var resolvedIDs []int64
	symSet := make(map[string]struct{})
	for _, st := range allStrats {
		if len(req.StrategyIDs) > 0 {
			if !selectedSet[st.ID] {
				continue
			}
		} else if !st.Enabled {
			continue
		}
		st.Enabled = true
		snapshots = append(snapshots, st)
		resolvedIDs = append(resolvedIDs, st.ID)
		for _, sym := range st.Symbols {
			if clean := strings.ToUpper(strings.TrimSpace(sym)); clean != "" {
				symSet[clean] = struct{}{}
			}
		}
	}
	if len(snapshots) == 0 {
		writeError(w, http.StatusBadRequest, "no enabled or selected strategies to replay")
		return
	}

	lake, err := databento.OpenLake(s.marketLakeDir())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	stats, err := lake.Stats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" {
		apiKey = strings.TrimSpace(os.Getenv("DATABENTO_API_KEY"))
	}
	if !stats.Exists && !(req.AutoDownload && apiKey != "") {
		writeError(w, http.StatusBadRequest, "no offline market data available; download Databento data first or enable auto-download with an API key")
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fmt.Sprintf("Replay %s → %s", req.FromDate, req.ToDate)
	}
	cronSpec := strings.TrimSpace(req.CronSpec)
	if cronSpec == "" {
		cronSpec = s.settings.Get().ScanScheduleCron
	}
	if cronSpec == "" {
		cronSpec = settings.DefaultScanScheduleCron
	}
	if req.InitialCash <= 0 {
		req.InitialCash = 100000
	}
	if req.Commission < 0 {
		req.Commission = 0.65
	}
	if req.Slippage < 0 {
		req.Slippage = 0.01
	}
	if req.FillModel != "natural" {
		req.FillModel = "mid"
	}
	if req.RiskFreeRate <= 0 {
		req.RiskFreeRate = settings.DefaultRiskFreeRate
	}
	if req.StepMode != "every_bar" {
		req.StepMode = "auto"
	}

	created, err := s.store.CreateExperiment(store.ExperimentRecord{
		Name:               name,
		Status:             "running",
		FromDate:           strings.TrimSpace(req.FromDate),
		ToDate:             strings.TrimSpace(req.ToDate),
		CronSpec:           cronSpec,
		InitialCash:        req.InitialCash,
		Commission:         req.Commission,
		Slippage:           req.Slippage,
		FillModel:          req.FillModel,
		RiskFreeRate:       req.RiskFreeRate,
		StepMode:           req.StepMode,
		StrategyIDs:        resolvedIDs,
		StrategiesSnapshot: snapshots,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	symbols := make([]string, 0, len(symSet))
	for sym := range symSet {
		symbols = append(symbols, sym)
	}

	go s.executeExperimentAsync(created, fromDate, toEnd, symbols, apiKey, req.AutoDownload)

	writeJSON(w, http.StatusAccepted, s.toExperimentDetailDTO(created))
}

func (s *Server) executeExperimentAsync(
	rec store.ExperimentRecord,
	fromDate, toEnd time.Time,
	symbols []string,
	apiKey string,
	autoDownload bool,
) {
	ctx := context.Background()
	fail := func(err error) {
		rec.Status = "failed"
		rec.ErrorMsg = err.Error()
		_ = s.store.UpdateExperiment(rec)
	}

	sq, err := s.sqliteStore()
	if err != nil {
		fail(err)
		return
	}

	lake, err := databento.OpenLake(s.marketLakeDir())
	if err != nil {
		fail(err)
		return
	}

	if autoDownload && apiKey != "" && len(symbols) > 0 {
		dl := databento.NewDownloader(databento.DownloadConfig{
			APIKey:  apiKey,
			BaseURL: s.databentoBaseURL,
		})
		if _, err := dl.EnsureRange(ctx, lake, symbols, fromDate, toEnd); err != nil {
			fail(fmt.Errorf("download market data: %w", err))
			return
		}
	}

	clock := sim.NewClock(fromDate)
	scopedStore := sq.ForExperiment(rec.ID, clock.Now, rec.StrategiesSnapshot)
	expCfgMgr, err := settings.NewManager(scopedStore)
	if err != nil {
		fail(fmt.Errorf("init experiment settings: %w", err))
		return
	}

	provider := databento.NewProvider(lake, clock)
	runner := replay.New(scopedStore, expCfgMgr, clock, provider, replay.Config{
		From:                  fromDate,
		To:                    toEnd,
		CronSpec:              rec.CronSpec,
		InitialCash:           rec.InitialCash,
		CommissionPerContract: rec.Commission,
		SlippagePerShare:      rec.Slippage,
		FillModel:             rec.FillModel,
		RiskFreeRate:          rec.RiskFreeRate,
		StepMode:              rec.StepMode,
	})

	res, err := runner.Run(ctx)
	if err != nil {
		fail(err)
		return
	}

	ledgerRows := make([]store.LedgerEventRecord, 0, len(res.Ledger))
	for _, ev := range res.Ledger {
		ledgerRows = append(ledgerRows, store.LedgerEventRecord{
			ExperimentID:    rec.ID,
			Timestamp:       ev.Timestamp.UTC().Format("2006-01-02 15:04:05"),
			EventType:       ev.EventType,
			Symbol:          ev.Symbol,
			ContractSymbol:  ev.ContractSymbol,
			UnderlyingPrice: ev.UnderlyingPrice,
			Quantity:        ev.Quantity,
			CashDelta:       ev.CashDelta,
			RealizedPLDelta: ev.RealizedPLDelta,
			CashAfter:       ev.CashAfter,
			Note:            ev.Note,
		})
	}
	if err := s.store.SaveExperimentLedger(rec.ID, ledgerRows); err != nil {
		fail(fmt.Errorf("save experiment ledger: %w", err))
		return
	}

	eqRows := make([]store.EquityPointRecord, 0, len(res.EquityCurve))
	for _, pt := range res.EquityCurve {
		eqRows = append(eqRows, store.EquityPointRecord{
			ExperimentID: rec.ID,
			Timestamp:    pt.Timestamp.Format(time.RFC3339),
			TotalEquity:  pt.TotalEquity,
			TotalCash:    pt.TotalCash,
			OptionBP:     pt.OptionBP,
			UnrealizedPL: pt.UnrealizedPL,
			RealizedPL:   pt.RealizedPL,
		})
	}
	if err := s.store.SaveExperimentEquityPoints(rec.ID, eqRows); err != nil {
		fail(fmt.Errorf("save experiment equity points: %w", err))
		return
	}

	perf, err := scopedStore.GetStrategyPerformance()
	if err != nil || perf == nil {
		perf = []store.StrategyPerformance{}
	}

	posBytes, _ := json.Marshal(res.FinalPositions)
	perfBytes, _ := json.Marshal(perf)

	rec.Status = "completed"
	rec.ElapsedMs = res.ElapsedMs
	rec.ScanRuns = res.ScanRuns
	rec.TotalSignals = res.TotalSignals
	rec.OrdersPlaced = res.OrdersPlaced
	rec.OrdersFilled = res.OrdersFilled
	rec.OrdersExpired = res.OrdersExpired
	rec.Assignments = res.Assignments
	rec.Expirations = res.Expirations
	rec.InitialEquity = res.InitialEquity
	rec.FinalEquity = res.FinalEquity
	rec.TotalReturnPct = res.TotalReturnPct
	rec.AnnualizedReturnPct = res.AnnualizedReturnPct
	rec.MaxDrawdownPct = res.MaxDrawdownPct
	rec.RealizedPL = res.RealizedPL
	rec.UnrealizedPL = res.UnrealizedPL
	rec.TotalCommissions = res.TotalCommissions
	rec.FinalPositionsJSON = string(posBytes)
	rec.PerformanceJSON = string(perfBytes)

	_ = s.store.UpdateExperiment(rec)
}

func (s *Server) handleGetExperiment(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "experiment not found")
		return
	}
	writeJSON(w, http.StatusOK, s.toExperimentDetailDTO(*rec))
}

func (s *Server) handleListExperimentOrders(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "experiment not found")
		return
	}
	sq, err := s.sqliteStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	scoped := sq.ForExperiment(id, nil, rec.StrategiesSnapshot)
	orders, err := scoped.ListTradeOrders(store.TradeOrderFilter{Limit: 1000})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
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
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "experiment not found")
		return
	}
	sq, err := s.sqliteStore()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	scoped := sq.ForExperiment(id, nil, rec.StrategiesSnapshot)
	runs, err := scoped.ListScanRuns(500)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	signals, err := scoped.ListSignals(store.SignalFilter{})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runs":    runs,
		"signals": signals,
	})
}

func (s *Server) handleListExperimentLedger(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid experiment id")
		return
	}
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "experiment not found")
		return
	}
	events, err := s.store.ListExperimentLedger(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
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
	rec, err := s.store.GetExperiment(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "experiment not found")
		return
	}
	if err := s.store.DeleteExperiment(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func nyLocation() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.FixedZone("EST", -5*3600)
	}
	return loc
}
