package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"lazyoption/internal/broker"
	"lazyoption/internal/engine"
	"lazyoption/internal/store"
)

func isValidStrategy(s string) bool {
	switch engine.StrategyType(s) {
	case engine.StrategyCSP,
		engine.StrategyCC,
		engine.StrategyBullPutSpread,
		engine.StrategyBearCallSpread,
		engine.StrategyIronCondor:
		return true
	default:
		return false
	}
}

func parseIDParam(r *http.Request, name string) (int64, error) {
	raw := chi.URLParam(r, name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid %s", name)
	}
	return id, nil
}

// --- Strategies CRUD ---

func (s *Server) handleListStrategies(w http.ResponseWriter, r *http.Request) {
	strategies, err := s.store.ListStrategies()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list strategies")
		return
	}
	writeJSON(w, http.StatusOK, strategies)
}

func (s *Server) handleCreateStrategy(w http.ResponseWriter, r *http.Request) {
	var body store.StrategyRecord
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeError(w, http.StatusBadRequest, "strategy name is required")
		return
	}
	if !isValidStrategy(body.Strategy) {
		writeError(w, http.StatusBadRequest, "unsupported strategy structure")
		return
	}

	created, err := s.store.CreateStrategy(body)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create strategy")
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateStrategy(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid strategy id")
		return
	}

	var body store.StrategyRecord
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeError(w, http.StatusBadRequest, "strategy name is required")
		return
	}
	if !isValidStrategy(body.Strategy) {
		writeError(w, http.StatusBadRequest, "unsupported strategy structure")
		return
	}
	body.ID = id

	updated, err := s.store.UpdateStrategy(body)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "strategy not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update strategy")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteStrategy(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid strategy id")
		return
	}
	if err := s.store.DeleteStrategy(id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete strategy")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleStrategyPerformance(w http.ResponseWriter, r *http.Request) {
	perf, err := s.store.GetStrategyPerformance()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load strategy performance")
		return
	}
	writeJSON(w, http.StatusOK, perf)
}

// --- Scans ---

func (s *Server) handleRunScan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		StrategyID *int64 `json:"strategy_id"`
		RuleID     *int64 `json:"rule_id"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
	}

	targetID := body.StrategyID
	if targetID == nil {
		targetID = body.RuleID
	}

	run, err := s.scanner.Scan(r.Context(), "manual", targetID)
	if err != nil {
		if errors.Is(err, ErrBrokerNotConfigured) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if targetID != nil && strings.Contains(err.Error(), "not found") {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "scan failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleListScanRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.store.ListScanRuns(30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list scan runs")
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

// --- Signals & Payoff ---

func (s *Server) handleListSignals(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	runIDParam := strings.TrimSpace(q.Get("run_id"))
	strategy := strings.TrimSpace(q.Get("strategy"))
	symbol := strings.TrimSpace(q.Get("symbol"))
	onlyAffordable := strings.EqualFold(q.Get("only_affordable"), "true") || q.Get("only_affordable") == "1"

	var (
		run   *store.ScanRunRecord
		runID *int64
		err   error
	)

	if runIDParam == "" || strings.EqualFold(runIDParam, "latest") {
		run, err = s.store.GetLatestCompletedScanRun()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load latest scan run")
			return
		}
		if run == nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"run":     nil,
				"signals": []store.SignalRecord{},
			})
			return
		}
		id := run.ID
		runID = &id
	} else {
		parsed, err := strconv.ParseInt(runIDParam, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid run_id")
			return
		}
		run, err = s.store.GetScanRun(parsed)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load scan run")
			return
		}
		if run == nil {
			writeError(w, http.StatusNotFound, "scan run not found")
			return
		}
		runID = &parsed
	}

	signals, err := s.store.ListSignals(store.SignalFilter{
		RunID:          runID,
		Strategy:       strategy,
		Symbol:         symbol,
		OnlyAffordable: onlyAffordable,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list signals")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"run":     run,
		"signals": signals,
	})
}

func (s *Server) handleSignalPayoff(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid signal id")
		return
	}

	sig, err := s.store.GetSignalByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load signal")
		return
	}
	if sig == nil {
		writeError(w, http.StatusNotFound, "signal not found")
		return
	}

	legs := make([]engine.Leg, 0, len(sig.Legs))
	for _, l := range sig.Legs {
		legs = append(legs, engine.Leg{
			Action:         l.Action,
			OptionType:     l.OptionType,
			Strike:         l.Strike,
			Expiration:     l.Expiration,
			ContractSymbol: l.ContractSymbol,
			Delta:          l.Delta,
			Theta:          l.Theta,
			IV:             l.IV,
			Bid:            l.Bid,
			Ask:            l.Ask,
			Mid:            l.Mid,
			OpenInterest:   int64(l.OpenInterest),
			Volume:         int64(l.Volume),
		})
	}

	pts := engine.BuildPayoffSeries(
		engine.StrategyType(sig.Strategy),
		legs,
		sig.UnderlyingPrice,
		sig.CostBasis,
		sig.NetCredit,
	)
	series := make([]payoffPoint, 0, len(pts))
	for _, p := range pts {
		series = append(series, payoffPoint{Price: p.Price, PnL: p.PL})
	}

	breakevens := sig.Breakevens
	if breakevens == nil {
		breakevens = []float64{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"signal_id":        sig.ID,
		"symbol":           sig.Symbol,
		"strategy":         sig.Strategy,
		"underlying_price": sig.UnderlyingPrice,
		"max_profit":       sig.MaxProfit,
		"max_loss":         sig.MaxLoss,
		"breakevens":       breakevens,
		"series":           series,
	})
}

// --- Orders & Manual Execution ---

func (s *Server) resolveBroker(settings map[string]string) (broker.Broker, string, error) {
	if s.scanner != nil && s.scanner.brokerFactory != nil {
		return s.scanner.brokerFactory(settings)
	}
	return selectBroker(settings)
}

func (s *Server) handleExecuteSignal(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid signal id")
		return
	}

	var body struct {
		Quantity  int    `json:"quantity"`
		OrderType string `json:"order_type"`
		Duration  string `json:"duration"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid JSON payload")
			return
		}
	}
	if body.Quantity < 1 {
		body.Quantity = 1
	}
	if body.OrderType == "" {
		body.OrderType = "limit"
	}
	if body.Duration == "" {
		body.Duration = "day"
	}

	sig, err := s.store.GetSignalByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load signal")
		return
	}
	if sig == nil {
		writeError(w, http.StatusNotFound, "signal not found")
		return
	}
	if len(sig.Legs) == 0 {
		writeError(w, http.StatusBadRequest, "signal has no option legs")
		return
	}

	settings, err := s.store.GetAllSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	client, mode, err := s.resolveBroker(settings)
	if err != nil {
		if errors.Is(err, ErrBrokerNotConfigured) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to initialize broker: "+err.Error())
		return
	}
	if mode != "sandbox" {
		writeError(w, http.StatusBadRequest, "order execution is only allowed in Tradier sandbox mode")
		return
	}

	var stratID int64
	var stratName string
	if sig.StrategyID != nil {
		stratID = *sig.StrategyID
		if strat, sErr := s.store.GetStrategy(stratID); sErr == nil && strat != nil {
			stratName = strat.Name
		}
	}

	req := buildOrderRequest(*sig, body.Quantity, body.OrderType, body.Duration, stratID)
	sigID := sig.ID
	runID := sig.RunID

	orderRec := store.TradeOrderRecord{
		StrategyID:    sig.StrategyID,
		StrategyName:  stratName,
		SignalID:      &sigID,
		RunID:         &runID,
		Mode:          mode,
		Symbol:        sig.Symbol,
		Structure:     sig.Strategy,
		Expiration:    sig.Expiration,
		Legs:          sig.Legs,
		ContractKey:   contractSignature(sig.Legs),
		Quantity:      body.Quantity,
		OrderType:     req.OrderType,
		Duration:      req.Duration,
		LimitPrice:    req.Price,
		Collateral:    sig.Collateral * float64(body.Quantity),
		MaxProfit:     sig.MaxProfit * float64(body.Quantity),
		MaxLoss:       sig.MaxLoss * float64(body.Quantity),
		TriggerSource: "manual",
	}

	resp, placeErr := client.PlaceOrder(r.Context(), settings[keyTradierAccountID], req)
	if placeErr != nil {
		orderRec.Status = "rejected"
		orderRec.ErrorMsg = placeErr.Error()
		_, _ = s.store.CreateTradeOrder(orderRec)
		writeError(w, http.StatusBadGateway, "broker rejected order: "+placeErr.Error())
		return
	}

	orderRec.BrokerOrderID = resp.ID
	orderRec.Status = "open"
	created, err := s.store.CreateTradeOrder(orderRec)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "order placed on broker but failed to save locally: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleListOrders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var filter store.TradeOrderFilter
	if rawStrat := strings.TrimSpace(q.Get("strategy_id")); rawStrat != "" {
		parsed, err := strconv.ParseInt(rawStrat, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "invalid strategy_id")
			return
		}
		filter.StrategyID = &parsed
	}
	filter.Status = strings.TrimSpace(q.Get("status"))

	orders, err := s.store.ListTradeOrders(filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list orders")
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

func (s *Server) handleSyncOrders(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetAllSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	client, _, err := s.resolveBroker(settings)
	if err != nil {
		if errors.Is(err, ErrBrokerNotConfigured) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to initialize broker: "+err.Error())
		return
	}

	if _, err := syncOrdersWithBroker(r.Context(), s.store, client, settings[keyTradierAccountID]); err != nil {
		writeError(w, http.StatusBadGateway, "failed to sync orders with Tradier: "+err.Error())
		return
	}

	orders, err := s.store.ListTradeOrders(store.TradeOrderFilter{})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list orders")
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

func (s *Server) handleCancelOrder(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid order id")
		return
	}

	ord, err := s.store.GetTradeOrder(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load order")
		return
	}
	if ord == nil {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if ord.BrokerOrderID == "" {
		writeError(w, http.StatusBadRequest, "order has no broker order id")
		return
	}

	settings, err := s.store.GetAllSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load settings")
		return
	}
	client, _, err := s.resolveBroker(settings)
	if err != nil {
		if errors.Is(err, ErrBrokerNotConfigured) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to initialize broker: "+err.Error())
		return
	}

	if err := client.CancelOrder(r.Context(), settings[keyTradierAccountID], ord.BrokerOrderID); err != nil {
		writeError(w, http.StatusBadGateway, "failed to cancel order on broker: "+err.Error())
		return
	}
	if err := s.store.UpdateTradeOrderStatus(ord.ID, "canceled", ord.AvgFillPrice, ""); err != nil {
		writeError(w, http.StatusInternalServerError, "canceled on broker but failed to update local status")
		return
	}

	updated, _ := s.store.GetTradeOrder(ord.ID)
	writeJSON(w, http.StatusOK, updated)
}
