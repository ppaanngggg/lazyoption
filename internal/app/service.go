package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"lazyoption/internal/broker"
	"lazyoption/internal/executor"
	"lazyoption/internal/marketdata"
	"lazyoption/internal/marketdata/parquet"
	databentosrc "lazyoption/internal/marketdata/sources/databento"
	"lazyoption/internal/rates"
	"lazyoption/internal/replay"
	"lazyoption/internal/scanner"
	"lazyoption/internal/scheduler"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

const Version = "0.1.0"

var (
	// ErrInvalidInput is returned when caller-supplied arguments fail domain validation.
	ErrInvalidInput = errors.New("invalid input")
	// ErrNotFound aliases store.ErrNotFound for uniform domain error handling.
	ErrNotFound = store.ErrNotFound
	// ErrConflict aliases store.ErrConflict for duplicate resource errors.
	ErrConflict = store.ErrConflict
	// ErrUpstream is returned when an external service (e.g., Treasury XML feed) fails.
	ErrUpstream = errors.New("upstream error")
)

// Service is the transport-agnostic application service shared by both the HTTP REST
// server (internal/server) and the MCP server (internal/mcp).
type Service struct {
	store            store.Store
	settings         *settings.Manager
	runtime          *scheduler.Runtime
	scanner          *scanner.Scanner
	executor         *executor.Executor
	supervisor       *executor.OrderSupervisor
	events           *EventBus
	mdManager        *MarketDataManager
	cacheStore       marketdata.CacheStore
	sourceFactory    marketdata.SourceFactory
	treasuryBaseURL  string
	databentoBaseURL string
	dataDir          string

	expMu       sync.Mutex
	expSem      chan struct{}
	expCancels  map[int64]context.CancelFunc
	expProgress map[int64]replay.Progress

	driftMu        sync.RWMutex
	driftByAccount map[int64]AccountDriftStatus

	timelineMu         sync.RWMutex
	timelineCache      map[int64]*cachedExperimentTimeline
	timelineCacheOrder []int64
	timelineInflight   map[int64]*timelineFlight
}

// New constructs a configured Service.
func New(st store.Store, cfg *settings.Manager) *Service {
	dataDir := "./data"
	if sq, ok := st.(*store.SQLiteStore); ok && strings.TrimSpace(sq.DataDir()) != "" {
		dataDir = sq.DataDir()
	}

	exec := executor.New(st, cfg)
	svc := &Service{
		store:           st,
		settings:        cfg,
		scanner:         scanner.New(st, cfg),
		executor:        exec,
		supervisor:      executor.NewOrderSupervisor(exec, 15*time.Second),
		events:          NewEventBus(),
		treasuryBaseURL: rates.DefaultTreasuryXMLURL,
		dataDir:         dataDir,
		expSem:          make(chan struct{}, DefaultMaxConcurrentExperiments),
		expCancels:      make(map[int64]context.CancelFunc),
		expProgress:     make(map[int64]replay.Progress),
		driftByAccount:  make(map[int64]AccountDriftStatus),
	}

	svc.mdManager = newMarketDataManager(svc)
	svc.runtime = scheduler.NewRuntime(scheduler.RuntimeConfig{
		Store: st,
		OnStrategyScan: func(ctx context.Context, strategyID int64) {
			if _, err := svc.runScheduledStrategy(ctx, strategyID); err != nil {
				log.Printf("scheduled strategy #%d scan failed: %v", strategyID, err)
			}
			// Reconcile asynchronously to avoid self-deadlock if this strategy worker is being stopped/restarted.
			go svc.ReconcileRuntime()
		},
		OnMonitorTradeGroup: func(ctx context.Context, groupID int64) bool {
			res, stillOpen, err := svc.executor.SuperviseTradeGroup(ctx, groupID)
			if err != nil {
				log.Printf("trade group #%d exit monitor error: %v", groupID, err)
			}
			if res.DriftBlocked > 0 {
				var accID int64
				if tg, gErr := st.GetTradeGroup(groupID); gErr == nil && tg != nil && tg.BrokerAccountID != nil {
					accID = *tg.BrokerAccountID
				}
				svc.publish(TopicReconciliation, "drift", accID, fmt.Sprintf("Blocked auto-close for trade group #%d due to broker position drift", groupID))
				go svc.ReconcileActiveAccounts(context.Background())
			}
			if res.ExitsTriggered > 0 {
				svc.publish(TopicTradeGroups, "exit_triggered", groupID, fmt.Sprintf("Auto-exit triggered for trade group #%d", groupID))
				svc.publish(TopicOrders, "created", groupID, fmt.Sprintf("Auto-exit order placed for trade group #%d", groupID))
			} else if !stillOpen {
				svc.publish(TopicTradeGroups, "updated", groupID, fmt.Sprintf("Trade group #%d closed or settled", groupID))
			}
			return stillOpen
		},
		OnEODSnapshot: func(ctx context.Context) {
			svc.captureEODEquitySnapshots(ctx)
		},
		OnEODSettlement: func(ctx context.Context) {
			svc.SettleExpiredPositions(ctx)
		},
		OnReconcileDrift: func(ctx context.Context) {
			svc.ReconcileActiveAccounts(ctx)
		},
	})
	svc.supervisor.SetExitRulesEnabled(false)
	svc.supervisor.SetOnReconcile(svc.ReconcileRuntime)
	svc.supervisor.SetOnStepResult(func(res executor.SuperviseResult) {
		if res.Updated > 0 || res.Canceled > 0 {
			svc.publish(TopicOrders, "synced", 0, fmt.Sprintf("Order supervisor updated %d order(s), canceled %d", res.Updated, res.Canceled))
			svc.publish(TopicTradeGroups, "updated", 0, "Trade groups updated from order supervision")
			go svc.ReconcileActiveAccounts(context.Background())
		}
	})

	return svc
}

// StartSupervisor starts the background order supervisor and per-strategy/per-group runtimes.
func (s *Service) StartSupervisor(ctx context.Context) {
	if s.mdManager != nil {
		s.mdManager.RecoverOnStartup()
	}
	s.recoverInterruptedExperiments()
	if s.runtime != nil {
		s.runtime.Start(ctx)
	}
	if s.supervisor != nil {
		s.supervisor.Start(ctx)
	}
}

// StopSupervisor stops the per-strategy/per-group runtimes and background order supervisor.
func (s *Service) StopSupervisor() {
	s.cancelAllExperiments()
	s.recoverInterruptedExperiments()
	if s.runtime != nil {
		s.runtime.Stop()
	}
	if s.supervisor != nil {
		s.supervisor.Stop()
	}
}

// SubscribeEvents subscribes to real-time domain state-change events.
func (s *Service) SubscribeEvents() (<-chan Event, func()) {
	return s.events.Subscribe(32)
}

// CloseEvents closes the domain event bus so active SSE subscribers disconnect cleanly.
func (s *Service) CloseEvents() {
	if s.events != nil {
		s.events.Close()
	}
}

func (s *Service) publish(topic, action string, resourceID int64, summary string) {
	s.publishData(topic, action, resourceID, summary, nil)
}

func (s *Service) publishData(topic, action string, resourceID int64, summary string, data any) {
	if s.events == nil {
		return
	}
	s.events.Publish(Event{
		Topic:      topic,
		Action:     action,
		ResourceID: resourceID,
		Summary:    summary,
		Data:       data,
	})
}

// ReconcileRuntime synchronizes the background scheduler/monitor loops with persisted state.
func (s *Service) ReconcileRuntime() {
	if s.runtime != nil {
		s.runtime.Reconcile()
	}
}

// SetBrokerFactory overrides both market data and trading broker factories (intended for tests).
func (s *Service) SetBrokerFactory(fn broker.BrokerFactory) {
	if s.scanner != nil {
		s.scanner.SetBrokerFactory(fn)
	}
	if s.executor != nil {
		s.executor.SetBrokerFactory(fn)
	}
}

// SetMarketDataFactory overrides the scanner and executor market data provider factory.
func (s *Service) SetMarketDataFactory(fn broker.MarketDataFactory) {
	if s.scanner != nil {
		s.scanner.SetMarketDataFactory(fn)
	}
	if s.executor != nil {
		s.executor.SetMarketDataFactory(fn)
	}
}

// SetTradingBrokerFactory overrides the trading broker factory for both scanner and executor.
func (s *Service) SetTradingBrokerFactory(fn broker.TradingBrokerFactory) {
	if s.scanner != nil {
		s.scanner.SetTradingBrokerFactory(fn)
	}
	if s.executor != nil {
		s.executor.SetTradingBrokerFactory(fn)
	}
}

// SetTreasuryBaseURL overrides the Treasury XML feed base URL (intended for tests).
func (s *Service) SetTreasuryBaseURL(url string) {
	s.treasuryBaseURL = url
	if s.scanner != nil {
		s.scanner.SetTreasuryBaseURL(url)
	}
}

// SetDataDir overrides the root data directory used for market data and experiment isolation.
func (s *Service) SetDataDir(dir string) {
	if strings.TrimSpace(dir) != "" {
		s.dataDir = dir
	}
}

// SetDatabentoBaseURL overrides the Databento HTTP API base URL (intended for tests).
func (s *Service) SetDatabentoBaseURL(url string) {
	s.databentoBaseURL = url
}

// SetMarketDataCacheStore overrides the historical market data CacheStore implementation.
func (s *Service) SetMarketDataCacheStore(cs marketdata.CacheStore) {
	s.cacheStore = cs
}

// SetHistoricalSourceFactory overrides how upstream historical data sources are constructed.
func (s *Service) SetHistoricalSourceFactory(fn marketdata.SourceFactory) {
	s.sourceFactory = fn
}

func (s *Service) openCacheStore() (marketdata.CacheStore, error) {
	if s.cacheStore != nil {
		return s.cacheStore, nil
	}
	return parquet.Open(s.marketLakeDir())
}

func (s *Service) resolveHistoricalSource(provider, apiKey string) (marketdata.HistoricalSource, error) {
	cfg := marketdata.SourceConfig{
		Provider: strings.ToLower(strings.TrimSpace(provider)),
		APIKey:   apiKey,
		BaseURL:  s.databentoBaseURL,
	}
	if s.sourceFactory != nil {
		return s.sourceFactory(cfg)
	}
	switch cfg.Provider {
	case "", "databento":
		return databentosrc.New(databentosrc.Config{
			APIKey:  cfg.APIKey,
			BaseURL: cfg.BaseURL,
		}), nil
	default:
		return nil, invalidInput(fmt.Sprintf("unsupported historical market data source %q", provider))
	}
}

func (s *Service) marketLakeDir() string {
	return filepath.Join(s.dataDir, "market")
}

func (s *Service) sqliteStore() (*store.SQLiteStore, error) {
	sq, ok := s.store.(*store.SQLiteStore)
	if !ok {
		return nil, fmt.Errorf("experiments require SQLiteStore")
	}
	return sq, nil
}

func invalidInput(msg string) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, msg)
}

func nyLocation() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.FixedZone("EST", -5*3600)
	}
	return loc
}
