package store

import "errors"

// Settings keys persisted in the settings table.
const (
	KeyTradierEnv         = "tradier_env"
	KeyTradierAccountID   = "tradier_account_id"
	KeyTradierToken       = "tradier_token"
	KeyRiskFreeRateMode          = "risk_free_rate_mode"
	KeyRiskFreeRateManual        = "risk_free_rate_manual"
	KeyDatabentoAPIKey           = "databento_api_key"
	KeyMarketDataDatabentoAPIKey = "market_data.source.databento.api_key"
)

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = errors.New("record not found")

// Store defines the persistence interface for LazyOption (SQLite, PostgreSQL, etc.).
type Store interface {
	Close() error

	// Settings
	GetSetting(key string) (string, error)
	SetSetting(key, value string) error
	GetAllSettings() (map[string]string, error)

	// Broker Accounts
	ListBrokerAccounts() ([]BrokerAccountRecord, error)
	GetBrokerAccount(id int64) (*BrokerAccountRecord, error)
	GetDefaultBrokerAccount() (*BrokerAccountRecord, error)
	CreateBrokerAccount(a BrokerAccountRecord) (BrokerAccountRecord, error)
	UpdateBrokerAccount(a BrokerAccountRecord) (BrokerAccountRecord, error)
	DeleteBrokerAccount(id int64) error
	SetDefaultBrokerAccount(id int64) error

	// Strategies
	ListStrategies() ([]StrategyRecord, error)
	GetStrategy(id int64) (*StrategyRecord, error)
	CreateStrategy(r StrategyRecord) (StrategyRecord, error)
	UpdateStrategy(r StrategyRecord) (StrategyRecord, error)
	DeleteStrategy(id int64) error

	// Scan runs
	CreateScanRun(triggerType string, strategyID *int64, mode string) (ScanRunRecord, error)
	FinishScanRun(id int64, status string, signalCount int, orderCount int, errMsg string) error
	ListScanRuns(limit int) ([]ScanRunRecord, error)
	GetLatestCompletedScanRun() (*ScanRunRecord, error)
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
	UpdateTradeOrderReprice(id int64, brokerOrderID string, newLimitPrice float64, repriceCount int, repricedAt string) error
	CountActiveOrdersForStrategy(strategyID int64, today string) (int, error)
	HasActiveOrderForContracts(strategyID int64, contractKey string, today string) (bool, error)
	GetStrategyPerformance() ([]StrategyPerformance, error)

	// Trade groups (virtual sub-ledger)
	CreateTradeGroup(g TradeGroupRecord) (TradeGroupRecord, error)
	GetTradeGroup(id int64) (*TradeGroupRecord, error)
	GetTradeGroupByOpenOrderID(openOrderID int64) (*TradeGroupRecord, error)
	ListTradeGroups(f TradeGroupFilter) ([]TradeGroupRecord, error)
	UpdateTradeGroup(g TradeGroupRecord) (TradeGroupRecord, error)
	DeleteTradeGroup(id int64) error

	// Experiments
	CreateExperiment(e ExperimentRecord) (ExperimentRecord, error)
	UpdateExperiment(e ExperimentRecord) error
	GetExperiment(id int64) (*ExperimentRecord, error)
	ListExperiments(limit int) ([]ExperimentRecord, error)
	DeleteExperiment(id int64) error

	// Experiment Ledger & Equity Curve
	SaveExperimentLedger(experimentID int64, events []LedgerEventRecord) error
	ListExperimentLedger(experimentID int64) ([]LedgerEventRecord, error)
	SaveExperimentEquityPoints(experimentID int64, points []EquityPointRecord) error
	ListExperimentEquityPoints(experimentID int64) ([]EquityPointRecord, error)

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
