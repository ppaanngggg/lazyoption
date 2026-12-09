export const queryKeys = {
  health: ['health'] as const,
  settings: ['settings'] as const,
  brokerAccounts: ['broker-accounts'] as const,
  strategies: ['strategies'] as const,
  strategyPerformance: ['strategy-performance'] as const,
  scanRuns: ['scan-runs'] as const,
  signals: (runId: string, structure: string, onlyAffordable: boolean) =>
    ['signals', runId, structure, onlyAffordable] as const,
  signalsAll: ['signals'] as const,
  signalPayoff: (id: number) => ['signal-payoff', id] as const,
  orders: (strategyId: number | null) => ['orders', strategyId] as const,
  ordersAll: ['orders'] as const,
  marketDataStatus: ['market-data-status'] as const,
  experiments: ['experiments'] as const,
  experimentOrders: (id: number | undefined, status: string | undefined) =>
    ['experiment-orders', id, status] as const,
  experimentSignals: (id: number | undefined, status: string | undefined) =>
    ['experiment-signals', id, status] as const,
  experimentLedger: (id: number | undefined, status: string | undefined) =>
    ['experiment-ledger', id, status] as const,
}
