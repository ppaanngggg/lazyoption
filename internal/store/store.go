package store

import "errors"

// Settings keys persisted in the settings table.
const (
	KeyRiskFreeRateMode          = "risk_free_rate_mode"
	KeyRiskFreeRateManual        = "risk_free_rate_manual"
	KeyDatabentoAPIKey           = "databento_api_key"
	KeyMarketDataDatabentoAPIKey = "market_data.source.databento.api_key"
	KeyMarketDataAccountID       = "market_data_account_id"
)

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = errors.New("record not found")

// ErrConflict is returned when a unique constraint is violated (e.g. duplicate deployment).
var ErrConflict = errors.New("record already exists")

// ExperimentRunData holds all artifacts produced by an in-memory replay run
// so they can be persisted to SQLite in a single atomic transaction on completion.
type ExperimentRunData struct {
	Experiment   ExperimentRecord
	ScanRuns     []ScanRunRecord
	Signals      []SignalRecord
	TradeOrders  []TradeOrderRecord
	TradeGroups  []TradeGroupRecord
	Ledger       []LedgerEventRecord
	EquityPoints []EquityPointRecord
}

// ExecutionStore defines the narrow runtime subset of Store needed by Scanner,
// Executor, and replay.Runner. Implementations include *SQLiteStore (live) and
// *ReplayStore (pure in-memory backtesting with zero live DB access).
type ExecutionStore interface {
	// Strategies (read-only)
	ListStrategies() ([]StrategyRecord, error)
	GetStrategy(id int64) (*StrategyRecord, error)

	// Scan runs
	CreateScanRun(triggerType string, strategyID *int64, mode string) (ScanRunRecord, error)
	FinishScanRun(id int64, status string, signalCount int, orderCount int, errMsg string) error
	SaveScanRunDiagnostics(id int64, diagnosticsJSON string) error
	GetScanRun(id int64) (*ScanRunRecord, error)

	// Signals
	SaveScanSignals(runID int64, signals []SignalRecord) error
	ListSignals(f SignalFilter) ([]SignalRecord, error)
	GetSignalByID(id int64) (*SignalRecord, error)

	// Trade orders & performance
	CreateTradeOrder(o TradeOrderRecord) (TradeOrderRecord, error)
	GetTradeOrder(id int64) (*TradeOrderRecord, error)
	ListTradeOrders(f TradeOrderFilter) ([]TradeOrderRecord, error)
	UpdateTradeOrderStatus(id int64, status string, filledQuantity int, avgFillPrice float64, errMsg string) error
	UpdateTradeOrderSubmission(id int64, brokerOrderID string, status string, errMsg string) error
	UpdateTradeOrderReplacement(id int64, brokerOrderID string, newLimitPrice float64) error
	CountActiveOrdersForStrategy(strategyID int64, today string) (int, error)
	CountActiveOrdersForDeployment(deploymentID int64, today string) (int, error)
	CountActiveOrdersForDeploymentStrategy(deploymentID, strategyID int64, today string) (int, error)
	CountActiveOrdersForAccount(brokerAccountID *int64, today string) (int, error)
	CountOpeningOrdersBetween(brokerAccountID *int64, startUTC, endUTC string) (int, error)
	CountOpeningOrdersForDeploymentBetween(deploymentID int64, startUTC, endUTC string) (int, error)
	HasActiveOrderForContracts(strategyID int64, contractKey string, today string) (bool, error)
	HasActiveOrderForDeploymentContracts(deploymentID int64, contractKey string, today string) (bool, error)
	GetStrategyPerformance() ([]StrategyPerformance, error)

	// Trade groups (virtual sub-ledger)
	CreateTradeGroup(g TradeGroupRecord) (TradeGroupRecord, error)
	GetTradeGroup(id int64) (*TradeGroupRecord, error)
	GetTradeGroupByOpenOrderID(openOrderID int64) (*TradeGroupRecord, error)
	ListTradeGroups(f TradeGroupFilter) ([]TradeGroupRecord, error)
	UpdateTradeGroup(g TradeGroupRecord) (TradeGroupRecord, error)
	UpdateTradeGroupPeakProfit(id int64, peakProfitFrac float64) error
}

// Store defines the persistence interface for LazyOption (SQLite, PostgreSQL, etc.).
type Store interface {
	ExecutionStore
	Close() error

	// Settings
	GetSetting(key string) (string, error)
	SetSetting(key, value string) error
	GetAllSettings() (map[string]string, error)

	// Broker Accounts
	ListBrokerAccounts() ([]BrokerAccountRecord, error)
	GetBrokerAccount(id int64) (*BrokerAccountRecord, error)
	CreateBrokerAccount(a BrokerAccountRecord) (BrokerAccountRecord, error)
	UpdateBrokerAccount(a BrokerAccountRecord) (BrokerAccountRecord, error)
	DeleteBrokerAccount(id int64) error

	// Deployments (strategy runtime bindings: signal_only or account-bound auto)
	ListDeployments(f DeploymentFilter) ([]DeploymentRecord, error)
	GetDeployment(id int64) (*DeploymentRecord, error)
	CreateDeployment(d DeploymentRecord) (DeploymentRecord, error)
	UpdateDeployment(d DeploymentRecord) (DeploymentRecord, error)
	DeleteDeployment(id int64) error

	// Strategies (mutations)
	CreateStrategy(r StrategyRecord) (StrategyRecord, error)
	UpdateStrategy(r StrategyRecord) (StrategyRecord, error)
	DeleteStrategy(id int64) error

	// Scan runs (listing & deployment delivery tracking)
	ListScanRuns(limit int) ([]ScanRunRecord, error)
	ListScanRunsForDeployment(deploymentID int64, limit int) ([]ScanRunRecord, error)
	RecordDeploymentScanRuns(runID int64, strategyName string, deploymentIDs []int64) error
	GetLatestCompletedScanRun() (*ScanRunRecord, error)

	// Signals (counts)
	CountSignals(f SignalFilter) (int, error)

	// Trade orders (counts)
	CountTradeOrders(f TradeOrderFilter) (int, error)

	// Trade groups (counts & delete)
	CountTradeGroups(f TradeGroupFilter) (int, error)
	DeleteTradeGroup(id int64) error

	// Account equity snapshots (live/sandbox daily equity history)
	UpsertAccountEquitySnapshot(s AccountEquitySnapshotRecord) error
	ListAccountEquitySnapshots(brokerAccountID int64, fromDate, toDate string, limit int) ([]AccountEquitySnapshotRecord, error)

	// Experiments
	CreateExperiment(e ExperimentRecord) (ExperimentRecord, error)
	UpdateExperiment(e ExperimentRecord) error
	GetExperiment(id int64) (*ExperimentRecord, error)
	ListExperiments(limit int) ([]ExperimentRecord, error)
	ListExperimentsPage(limit, offset int) ([]ExperimentRecord, error)
	CountExperiments() (int, error)
	DeleteExperiment(id int64) error
	FailInterruptedExperiments() (int64, error)
	PersistExperimentRun(experimentID int64, data ExperimentRunData) error

	// Experiment Ledger & Equity Curve
	SaveExperimentLedger(experimentID int64, events []LedgerEventRecord) error
	ListExperimentLedger(experimentID int64) ([]LedgerEventRecord, error)
	QueryExperimentLedger(experimentID int64, f LedgerEventFilter) ([]LedgerEventRecord, int, error)
	SaveExperimentEquityPoints(experimentID int64, points []EquityPointRecord) error
	ListExperimentEquityPoints(experimentID int64) ([]EquityPointRecord, error)
	CountExperimentEquityPoints(experimentIDs []int64) (map[int64]int, error)

	// Treasury yield curves (daily historical snapshots)
	SaveTreasuryCurves(curves []TreasuryCurveRecord) error
	GetLatestTreasuryCurve() (*TreasuryCurveRecord, error)
	GetTreasuryCurveOnOrBefore(asOf string) (*TreasuryCurveRecord, error)
	ListTreasuryCurves(fromDate, toDate string, limit int) ([]TreasuryCurveRecord, error)

	// Market data download jobs
	CreateMarketDataJob(j MarketDataJobRecord) (MarketDataJobRecord, error)
	UpdateMarketDataJob(j MarketDataJobRecord) error
	GetMarketDataJob(id int64) (*MarketDataJobRecord, error)
	ListMarketDataJobs(limit int) ([]MarketDataJobRecord, error)
	DeleteMarketDataJob(id int64) error
	CancelInterruptedMarketDataJobs() (int64, error)
}
