package store

import "errors"

// Settings keys persisted in the settings table.
const (
	KeyTradierEnv          = "tradier_env"
	KeyTradierAccountID    = "tradier_account_id"
	KeyTradierToken        = "tradier_token"
	KeyScanScheduleEnabled = "scan_schedule_enabled"
	KeyScanScheduleCron    = "scan_schedule_cron"
	KeyRiskFreeRateMode    = "risk_free_rate_mode"
	KeyRiskFreeRateManual  = "risk_free_rate_manual"
	KeyTreasuryCurveJSON   = "treasury_curve_json"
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
	UpdateTradeOrderStatus(id int64, status string, avgFillPrice float64, errMsg string) error
	CountActiveOrdersForStrategy(strategyID int64, today string) (int, error)
	HasActiveOrderForContracts(strategyID int64, contractKey string, today string) (bool, error)
	GetStrategyPerformance() ([]StrategyPerformance, error)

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
}
