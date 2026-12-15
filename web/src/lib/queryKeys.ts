export const queryKeys = {
  health: ['health'] as const,
  settings: ['settings'] as const,
  brokerAccounts: ['broker-accounts'] as const,
  accountPortfolio: (accountId: number) => ['account-portfolio', accountId] as const,
  accountReconciliation: (accountId: number) => ['account-reconciliation', accountId] as const,
  tradeGroups: (accountId: number | null, strategyId: number | null, status: string) =>
    ['trade-groups', accountId, strategyId, status] as const,
  deploymentTradeGroups: (deploymentId: number | null, status = 'all') =>
    ['trade-groups', 'deployment', deploymentId, status] as const,
  tradeGroupsAll: ['trade-groups'] as const,
  strategies: ['strategies'] as const,
  strategyPresets: ['strategy-presets'] as const,
  strategyPerformance: ['strategy-performance'] as const,
  deployments: (strategyId?: number | null, accountId?: number | null) =>
    ['deployments', strategyId ?? null, accountId ?? null] as const,
  deploymentsAll: ['deployments'] as const,
  scanRuns: ['scan-runs'] as const,
  deploymentScanRuns: (deploymentId: number | null) =>
    ['scan-runs', 'deployment', deploymentId] as const,
  signals: (
    runId: string,
    structure: string,
    onlyAffordable: boolean,
    strategyId: number | null = null,
  ) => ['signals', runId, structure, onlyAffordable, strategyId] as const,
  deploymentSignals: (deploymentId: number | null, runId: string, onlyAffordable: boolean) =>
    ['signals', 'deployment', deploymentId, runId, onlyAffordable] as const,
  signalsAll: ['signals'] as const,
  signalPayoff: (id: number) => ['signal-payoff', id] as const,
  orders: (accountId: number | null, strategyId: number | null, status?: string) =>
    ['orders', accountId, strategyId, status ?? ''] as const,
  deploymentOrders: (deploymentId: number | null, status = '') =>
    ['orders', 'deployment', deploymentId, status] as const,
  ordersAll: ['orders'] as const,
  marketDataStatus: ['market-data-status'] as const,
  marketDataInventory: ['market-data-inventory'] as const,
  marketDataJobs: ['market-data-jobs'] as const,
  experiments: ['experiments'] as const,
  experiment: (id: number) => ['experiment', id] as const,
  experimentOrders: (
    id: number | undefined,
    status: string | undefined,
    params?: Record<string, unknown>,
  ) => ['experiment-orders', id, status, params ?? {}] as const,
  experimentSignals: (
    id: number | undefined,
    status: string | undefined,
    params?: Record<string, unknown>,
  ) => ['experiment-signals', id, status, params ?? {}] as const,
  experimentLedger: (
    id: number | undefined,
    status: string | undefined,
    params?: Record<string, unknown>,
  ) => ['experiment-ledger', id, status, params ?? {}] as const,
  experimentTimeline: (
    id: number | undefined,
    status: string | undefined,
    params?: Record<string, unknown>,
  ) => ['experiment-timeline', id, status, params ?? {}] as const,
  experimentTradeTrack: (expId: number, groupId: number) =>
    ['experiment-trade-track', expId, groupId] as const,
}
