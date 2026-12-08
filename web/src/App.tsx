import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { EChartsOption } from 'echarts'
import {
  Activity,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  LayoutDashboard,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  RefreshCw,
  ScanSearch,
  Settings,
  Sun,
  X,
} from 'lucide-react'
import { EChart } from './components/EChart'
import { ExecutionsView } from './components/executions/ExecutionsView'
import { SignalsView } from './components/signals/SignalsView'
import { api, type UpdateSettingsPayload } from './lib/api'
import { getChartPalette, ThemeProvider, useTheme } from './lib/theme'

type Tab = 'dashboard' | 'signals' | 'executions'

interface NavLeaf {
  id: Tab
  label: string
  icon: typeof ScanSearch
}

interface NavGroup {
  id: string
  label: string
  children: NavLeaf[]
}

const NAV_TREE: NavGroup[] = [
  {
    id: 'trading',
    label: 'Trading',
    children: [
      { id: 'signals', label: 'Signals & Strategies', icon: ScanSearch },
      { id: 'executions', label: 'Executions & Orders', icon: Activity },
    ],
  },
  {
    id: 'portfolio',
    label: 'Portfolio',
    children: [{ id: 'dashboard', label: 'Overview', icon: LayoutDashboard }],
  },
]

const SIDEBAR_STORAGE_KEY = 'lazyoption-sidebar-open'

export default function App() {
  return (
    <ThemeProvider>
      <AppShell />
    </ThemeProvider>
  )
}

function AppShell() {
  const [activeTab, setActiveTab] = useState<Tab>('signals')
  const [settingsOpen, setSettingsOpen] = useState<boolean>(false)
  const [sidebarOpen, setSidebarOpen] = useState<boolean>(() => {
    try {
      const saved = localStorage.getItem(SIDEBAR_STORAGE_KEY)
      return saved === null ? true : saved === 'true'
    } catch {
      return true
    }
  })
  const [mobileDrawerOpen, setMobileDrawerOpen] = useState<boolean>(false)
  const [expandedGroups, setExpandedGroups] = useState<Record<string, boolean>>({
    trading: true,
    portfolio: true,
  })
  const { theme, toggleTheme } = useTheme()

  const healthQuery = useQuery({
    queryKey: ['health'],
    queryFn: api.getHealth,
  })

  useEffect(() => {
    try {
      localStorage.setItem(SIDEBAR_STORAGE_KEY, String(sidebarOpen))
    } catch {
      // ignore storage errors
    }
  }, [sidebarOpen])

  useEffect(() => {
    if (!settingsOpen) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setSettingsOpen(false)
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [settingsOpen])

  const toggleGroup = (groupId: string) => {
    setExpandedGroups((prev) => ({ ...prev, [groupId]: !prev[groupId] }))
  }

  const activeBreadcrumb = useMemo(() => {
    for (const group of NAV_TREE) {
      const found = group.children.find((c) => c.id === activeTab)
      if (found) {
        return { group: group.label, item: found.label }
      }
    }
    return { group: 'Trading', item: 'Signals & Strategies' }
  }, [activeTab])

  const tradierStatusText = healthQuery.data?.tradier_configured
    ? `Tradier (${healthQuery.data.mode})`
    : 'Not Configured'

  const renderSidebarContent = (isMobile: boolean) => (
    <div className="flex flex-col h-full">
      {/* Sidebar Brand Header */}
      <div className="h-12 px-4 border-b border-[var(--e-hairline)] flex items-center justify-between gap-2 shrink-0">
        <div className="flex items-center gap-2.5 select-none min-w-0">
          <img
            src="/favicon.png"
            alt="LazyOption"
            className="w-5 h-5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] shrink-0"
          />
          <span className="font-serif-editorial text-lg tracking-tight text-[var(--e-ink)] leading-none truncate">
            LazyOption
          </span>
        </div>

        {isMobile ? (
          <button
            type="button"
            onClick={() => setMobileDrawerOpen(false)}
            className="p-1 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-ink)] hover:bg-[var(--e-subtle)] transition-colors"
            title="Close navigation"
          >
            <X className="w-4 h-4" />
          </button>
        ) : (
          <button
            type="button"
            onClick={() => setSidebarOpen(false)}
            className="p-1 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-ink)] hover:bg-[var(--e-subtle)] transition-colors"
            title="Collapse sidebar"
          >
            <PanelLeftClose className="w-4 h-4" />
          </button>
        )}
      </div>

      {/* Tree Navigation */}
      <nav className="flex-1 overflow-y-auto px-3 py-4 space-y-4">
        {NAV_TREE.map((group) => {
          const expanded = expandedGroups[group.id] ?? true
          return (
            <div key={group.id} className="space-y-1">
              <button
                type="button"
                onClick={() => toggleGroup(group.id)}
                className="w-full flex items-center gap-1.5 px-1.5 py-1 rounded-[var(--r-sm)] text-[11px] font-medium uppercase tracking-wider text-[var(--e-muted)] hover:text-[var(--e-ink)] transition-colors"
              >
                {expanded ? (
                  <ChevronDown className="w-3.5 h-3.5 shrink-0" />
                ) : (
                  <ChevronRight className="w-3.5 h-3.5 shrink-0" />
                )}
                <span>{group.label}</span>
              </button>

              {expanded && (
                <div className="ml-3 pl-2.5 border-l border-[var(--e-hairline)] space-y-0.5">
                  {group.children.map((item) => {
                    const active = activeTab === item.id
                    const Icon = item.icon
                    return (
                      <button
                        key={item.id}
                        type="button"
                        onClick={() => {
                          setActiveTab(item.id)
                          if (isMobile) setMobileDrawerOpen(false)
                        }}
                        className={`w-full flex items-center gap-2.5 px-2.5 py-1.5 rounded-[var(--r-sm)] text-xs text-left transition-colors ${
                          active
                            ? 'bg-[var(--e-row-active)] text-[var(--e-ink)] font-medium shadow-[inset_2px_0_0_var(--e-ink)]'
                            : 'text-[var(--e-secondary)] hover:text-[var(--e-ink)] hover:bg-[var(--e-row-active)]'
                        }`}
                      >
                        <Icon
                          className={`w-3.5 h-3.5 shrink-0 ${
                            active ? 'text-[var(--e-ink)]' : 'text-[var(--e-muted)]'
                          }`}
                        />
                        <span className="truncate">{item.label}</span>
                      </button>
                    )
                  })}
                </div>
              )}
            </div>
          )
        })}
      </nav>

      {/* Sidebar System Action + Footer */}
      <div className="px-3 py-2 border-t border-[var(--e-hairline)] shrink-0">
        <button
          type="button"
          onClick={() => {
            setSettingsOpen(true)
            if (isMobile) setMobileDrawerOpen(false)
          }}
          className="w-full flex items-center gap-2.5 px-2.5 py-2 rounded-[var(--r-sm)] text-xs text-[var(--e-secondary)] hover:text-[var(--e-ink)] hover:bg-[var(--e-row-active)] transition-colors"
        >
          <Settings className="w-3.5 h-3.5 text-[var(--e-muted)] shrink-0" />
          <span>System Settings</span>
        </button>
      </div>

      <div className="px-4 py-3 border-t border-[var(--e-hairline)] flex items-center justify-between gap-2 text-[11px] text-[var(--e-muted)] shrink-0">
        <span className="inline-flex items-center gap-1.5 truncate">
          <span
            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
              healthQuery.data?.tradier_configured
                ? 'bg-[var(--e-profit)]'
                : 'bg-[var(--e-caution)]'
            }`}
          />
          <span className="truncate">{tradierStatusText}</span>
        </span>
        {healthQuery.data?.version && (
          <span className="font-mono-num shrink-0">v{healthQuery.data.version}</span>
        )}
      </div>
    </div>
  )

  return (
    <div className="min-h-screen bg-[var(--e-canvas)] text-[var(--e-ink)] flex">
      {/* Desktop Collapsible Left Sidebar */}
      <aside
        className={`hidden lg:flex sticky top-0 h-screen shrink-0 bg-[var(--e-surface)] flex-col transition-all duration-200 ${
          sidebarOpen
            ? 'w-60 border-r border-[var(--e-hairline)]'
            : 'w-0 overflow-hidden border-r-0'
        }`}
      >
        {sidebarOpen && renderSidebarContent(false)}
      </aside>

      {/* Mobile Slide-Over Sidebar */}
      {mobileDrawerOpen && (
        <div className="fixed inset-0 z-50 lg:hidden flex">
          <div
            className="fixed inset-0 bg-black/55"
            onClick={() => setMobileDrawerOpen(false)}
          />
          <aside className="relative z-10 w-64 max-w-[80vw] h-full bg-[var(--e-surface)] border-r border-[var(--e-hairline)] flex flex-col">
            {renderSidebarContent(true)}
          </aside>
        </div>
      )}

      {/* Right Content Column */}
      <div className="flex-1 min-w-0 flex flex-col">
        {/* Compact Sticky Top Bar */}
        <header className="sticky top-0 z-30 h-12 bg-[var(--e-surface)] border-b border-[var(--e-hairline)] px-4 sm:px-6 flex items-center justify-between gap-4">
          <div className="flex items-center gap-3 min-w-0">
            {/* Mobile drawer toggle */}
            <button
              type="button"
              onClick={() => setMobileDrawerOpen(true)}
              className="lg:hidden p-1.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] text-[var(--e-secondary)] hover:text-[var(--e-ink)] hover:border-[var(--e-hairline-strong)] transition-colors"
              title="Open navigation"
            >
              <PanelLeftOpen className="w-4 h-4" />
            </button>

            {/* Desktop sidebar toggle (shown when collapsed, or always accessible) */}
            {!sidebarOpen && (
              <button
                type="button"
                onClick={() => setSidebarOpen(true)}
                className="hidden lg:inline-flex items-center gap-1.5 px-2 py-1 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] text-xs text-[var(--e-secondary)] hover:text-[var(--e-ink)] hover:border-[var(--e-hairline-strong)] transition-colors"
                title="Expand sidebar"
              >
                <PanelLeftOpen className="w-3.5 h-3.5" />
                <span className="font-serif-editorial text-sm text-[var(--e-ink)]">LazyOption</span>
              </button>
            )}

            <div className="flex items-center gap-1.5 text-xs text-[var(--e-muted)] truncate">
              <span>{activeBreadcrumb.group}</span>
              <span>/</span>
              <span className="text-[var(--e-ink)] font-medium truncate">
                {activeBreadcrumb.item}
              </span>
            </div>
          </div>

          <div className="flex items-center gap-3 shrink-0">
            <div className="hidden sm:flex items-center gap-2 text-xs text-[var(--e-secondary)]">
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  healthQuery.data?.tradier_configured
                    ? 'bg-[var(--e-profit)]'
                    : 'bg-[var(--e-caution)]'
                }`}
              />
              <span>{tradierStatusText}</span>
            </div>

            <button
              type="button"
              onClick={toggleTheme}
              className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] text-xs font-medium text-[var(--e-ink)] hover:border-[var(--e-hairline-strong)] transition-colors"
              title={
                theme === 'dark' ? 'Switch to Warm Paper (Light)' : 'Switch to Obsidian Ink (Dark)'
              }
            >
              {theme === 'dark' ? (
                <>
                  <Sun className="w-3.5 h-3.5 text-[var(--e-secondary)]" />
                  <span>Light</span>
                </>
              ) : (
                <>
                  <Moon className="w-3.5 h-3.5 text-[var(--e-secondary)]" />
                  <span>Dark</span>
                </>
              )}
            </button>
          </div>
        </header>

        {/* Main Workspace */}
        <main className="flex-1 w-full max-w-[1440px] mx-auto px-4 sm:px-8 py-6 sm:py-8">
          {activeTab === 'dashboard' && <DashboardView />}
          {activeTab === 'signals' && <SignalsView />}
          {activeTab === 'executions' && <ExecutionsView />}
        </main>
      </div>

      {settingsOpen && <SettingsModal onClose={() => setSettingsOpen(false)} />}
    </div>
  )
}

function DashboardView() {
  const { theme } = useTheme()
  const palette = useMemo(() => getChartPalette(theme), [theme])

  const { data, isLoading, isFetching, refetch } = useQuery({
    queryKey: ['dashboard-summary'],
    queryFn: api.getDashboardSummary,
  })

  const payoffOption = useMemo<EChartsOption>(() => {
    const points = data?.payoff_series ?? []
    return {
      backgroundColor: 'transparent',
      tooltip: {
        trigger: 'axis',
        backgroundColor: palette.surface,
        borderColor: palette.hairline,
        textStyle: { color: palette.ink, fontSize: 12 },
        formatter: (params: unknown) => {
          const arr = Array.isArray(params) ? params : [params]
          const first = arr[0] as { data?: [number, number] } | undefined
          if (!first?.data) return ''
          const [price, pnl] = first.data
          return `Underlying: <b>$${price.toFixed(2)}</b><br/>Expiration P&L: <b>${pnl >= 0 ? '+' : ''}$${pnl.toFixed(0)}</b>`
        },
      },
      visualMap: {
        show: false,
        dimension: 1,
        pieces: [
          { gte: 0, color: palette.profit },
          { lt: 0, color: palette.loss },
        ],
      },
      grid: { left: 54, right: 20, top: 24, bottom: 32 },
      xAxis: {
        type: 'value',
        scale: true,
        axisLabel: { color: palette.muted, formatter: '${value}', fontSize: 11 },
        axisLine: { lineStyle: { color: palette.hairline } },
        splitLine: { lineStyle: { color: palette.hairline } },
      },
      yAxis: {
        type: 'value',
        axisLabel: { color: palette.muted, formatter: '${value}', fontSize: 11 },
        splitLine: { lineStyle: { color: palette.hairline } },
      },
      series: [
        {
          name: 'P&L',
          type: 'line',
          smooth: false,
          symbol: 'none',
          lineStyle: { width: 2 },
          areaStyle: { opacity: 0.12 },
          markLine: {
            silent: true,
            symbol: 'none',
            lineStyle: { color: palette.muted, type: 'dashed', width: 1 },
            data: [{ yAxis: 0 }],
          },
          data: points.map((p) => [p.price, p.pnl]),
        },
      ],
    }
  }, [data, palette])

  const sectors = data?.sector_exposure ?? []

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-[var(--e-ink)]">
            Portfolio Overview
          </h2>
          <p className="text-xs text-[var(--e-secondary)] mt-1">
            {!data?.configured
              ? 'No broker configured. Connect your Tradier account in Settings to load live data.'
              : `Connected to Tradier (${data.mode})`}
          </p>
        </div>

        <button
          type="button"
          onClick={() => refetch()}
          disabled={isFetching}
          className="inline-flex items-center gap-2 px-3 py-1.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-surface)] hover:border-[var(--e-hairline-strong)] text-xs font-medium text-[var(--e-ink)] disabled:opacity-50 transition-colors"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${isFetching ? 'animate-spin' : ''}`} />
          Refresh
        </button>
      </div>

      {data?.error && (
        <div className="rounded-[var(--r-md)] border border-[var(--e-loss)] bg-[var(--e-loss-fill)] px-4 py-2.5 text-xs text-[var(--e-loss)]">
          Failed to fetch Tradier account data: {data.error}
        </div>
      )}

      {/* 4-Column Architectural KPI Ledger */}
      <div className="grid grid-cols-2 lg:grid-cols-4 border border-[var(--e-hairline)] rounded-[var(--r-md)] bg-[var(--e-surface)]">
        <LedgerCell
          label="Account Equity"
          value={
            isLoading
              ? '...'
              : data?.equity != null
                ? `$${data.equity.toLocaleString()}`
                : '—'
          }
          sub={data?.configured ? `Tradier (${data.mode})` : 'Not connected'}
          index={0}
        />
        <LedgerCell
          label="Available Cash"
          value={
            isLoading
              ? '...'
              : data?.cash_available != null
                ? `$${data.cash_available.toLocaleString()}`
                : '—'
          }
          sub={data?.configured ? 'Option Buying Power' : 'Not connected'}
          index={1}
        />
        <LedgerCell
          label="Net Portfolio Delta"
          value={
            isLoading
              ? '...'
              : data?.net_delta != null
                ? data.net_delta.toFixed(1)
                : '—'
          }
          sub={
            data?.open_positions != null
              ? `${data.open_positions} Open Positions`
              : 'Not connected'
          }
          index={2}
        />
        <LedgerCell
          label="Daily Theta"
          value={
            isLoading
              ? '...'
              : data?.daily_theta != null
                ? `+$${data.daily_theta.toFixed(2)}/day`
                : '—'
          }
          sub={data?.daily_theta != null ? 'Time Decay Income' : 'Not calculated'}
          profit={data?.daily_theta != null}
          index={3}
        />
      </div>

      {/* Charts & Breakdown */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-5">
        <div className="lg:col-span-7 rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] p-5 space-y-3">
          <div className="flex items-baseline justify-between gap-2 pb-3 border-b border-[var(--e-hairline)]">
            <div>
              <h3 className="font-serif-editorial text-base text-[var(--e-ink)]">
                {data?.payoff_title || 'Portfolio Payoff Curve'}
              </h3>
              <p className="text-xs text-[var(--e-muted)] mt-0.5 font-mono-num">
                Breakeven: {data?.payoff_breakeven != null ? `$${data.payoff_breakeven.toFixed(2)}` : '—'}
              </p>
            </div>
          </div>
          {(data?.payoff_series?.length ?? 0) === 0 ? (
            <div className="rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] h-[290px] flex items-center justify-center px-4 text-center">
              <p className="text-xs text-[var(--e-muted)]">No portfolio payoff data available.</p>
            </div>
          ) : (
            <div className="rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] p-2">
              <EChart option={payoffOption} height={290} />
            </div>
          )}
        </div>

        <div className="lg:col-span-5 rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] p-5 flex flex-col justify-between space-y-4">
          <div className="space-y-4">
            <div className="pb-3 border-b border-[var(--e-hairline)]">
              <h3 className="font-serif-editorial text-base text-[var(--e-ink)]">
                Sector Concentration
              </h3>
              <p className="text-xs text-[var(--e-muted)] mt-0.5">
                Allocation breakdown across open positions.
              </p>
            </div>

            {sectors.length === 0 ? (
              <p className="text-xs text-[var(--e-muted)] py-6">
                No sector exposure data available.
              </p>
            ) : (
              <div className="space-y-3.5 pt-1">
                {sectors.map((sec) => (
                  <div key={sec.sector} className="space-y-1.5">
                    <div className="flex items-center justify-between text-xs">
                      <span className="text-[var(--e-ink)]">{sec.sector}</span>
                      <span className="font-mono-num font-medium text-[var(--e-secondary)]">
                        {sec.allocation}%
                      </span>
                    </div>
                    <div className="w-full h-1.5 rounded-[2px] bg-[var(--e-subtle)] overflow-hidden">
                      <div
                        className="h-full bg-[var(--e-ink)] opacity-75"
                        style={{ width: `${Math.min(100, Math.max(0, sec.allocation))}%` }}
                      />
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>

          <div className="pt-3 border-t border-[var(--e-hairline)] text-xs text-[var(--e-muted)]">
            Concentration above 35% in a single sector increases correlated gap exposure.
          </div>
        </div>
      </div>
    </div>
  )
}

function LedgerCell({
  label,
  value,
  sub,
  profit,
  index,
}: {
  label: string
  value: string
  sub: string
  profit?: boolean
  index: number
}) {
  const borderClasses = [
    index > 0 ? 'lg:border-l' : '',
    index >= 2 ? 'border-t lg:border-t-0' : '',
    index % 2 === 1 ? 'border-l' : '',
  ]
    .filter(Boolean)
    .join(' ')

  return (
    <div className={`p-4 border-[var(--e-hairline)] ${borderClasses}`}>
      <p className="text-xs font-medium text-[var(--e-muted)]">{label}</p>
      <p
        className={`font-mono-num text-xl font-semibold mt-1 ${
          profit ? 'text-[var(--e-profit)]' : 'text-[var(--e-ink)]'
        }`}
      >
        {value}
      </p>
      <p className="text-xs text-[var(--e-secondary)] mt-0.5">{sub}</p>
    </div>
  )
}

function SettingsModal({ onClose }: { onClose: () => void }) {
  const queryClient = useQueryClient()
  const settingsQuery = useQuery({
    queryKey: ['settings'],
    queryFn: api.getSettings,
  })

  const [tradierEnv, setTradierEnv] = useState<'sandbox' | 'production'>('sandbox')
  const [tradierAccountId, setTradierAccountId] = useState('')
  const [tradierToken, setTradierToken] = useState('')
  const [scanScheduleEnabled, setScanScheduleEnabled] = useState(false)
  const [scanScheduleCron, setScanScheduleCron] = useState('0 10 * * 1-5')
  const [riskFreeRateMode, setRiskFreeRateMode] = useState<'auto' | 'manual'>('auto')
  const [riskFreeRatePct, setRiskFreeRatePct] = useState('4.50')
  const [savedNotice, setSavedNotice] = useState(false)

  useEffect(() => {
    if (!settingsQuery.data) return
    setTradierEnv(settingsQuery.data.tradier_env || 'sandbox')
    setTradierAccountId(settingsQuery.data.tradier_account_id || '')
    setScanScheduleEnabled(Boolean(settingsQuery.data.scan_schedule_enabled))
    setScanScheduleCron(settingsQuery.data.scan_schedule_cron || '0 10 * * 1-5')
    setRiskFreeRateMode(settingsQuery.data.risk_free_rate_mode || 'auto')
    const pct = ((settingsQuery.data.risk_free_rate_manual ?? 0.045) * 100).toFixed(2)
    setRiskFreeRatePct(pct)
  }, [settingsQuery.data])

  const mutation = useMutation({
    mutationFn: (payload: UpdateSettingsPayload) => api.updateSettings(payload),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['settings'] })
      queryClient.invalidateQueries({ queryKey: ['health'] })
      queryClient.invalidateQueries({ queryKey: ['dashboard-summary'] })
      setTradierToken('')
      setSavedNotice(true)
      setTimeout(() => setSavedNotice(false), 3000)
    },
  })

  const syncRatesMutation = useMutation({
    mutationFn: api.syncTreasuryRates,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['settings'] })
    },
  })

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    const parsedPct = parseFloat(riskFreeRatePct)
    const manualDecimal = Number.isFinite(parsedPct) ? Math.max(0, Math.min(50, parsedPct)) / 100 : 0.045
    mutation.mutate({
      tradier_env: tradierEnv,
      tradier_account_id: tradierAccountId.trim(),
      tradier_token: tradierToken.trim() || undefined,
      scan_schedule_enabled: scanScheduleEnabled,
      scan_schedule_cron: scanScheduleCron.trim() || '0 10 * * 1-5',
      risk_free_rate_mode: riskFreeRateMode,
      risk_free_rate_manual: manualDecimal,
    })
  }

  const inputClass =
    'mt-1.5 w-full rounded-[var(--r-sm)] bg-[var(--e-canvas)] border border-[var(--e-hairline)] px-3 py-2 text-xs text-[var(--e-ink)] placeholder:text-[var(--e-muted)] focus:outline-none focus:border-[var(--e-hairline-strong)]'

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/55"
      onClick={onClose}
    >
      <div
        className="w-full max-w-2xl max-h-[88vh] flex flex-col rounded-[var(--r-md)] border border-[var(--e-hairline)] bg-[var(--e-surface)] overflow-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Modal Header */}
        <div className="px-6 py-4 border-b border-[var(--e-hairline)] flex items-start justify-between gap-4 shrink-0">
          <div>
            <h2 className="font-serif-editorial text-xl font-normal tracking-tight text-[var(--e-ink)]">
              Settings (BYOK)
            </h2>
            <p className="text-xs text-[var(--e-secondary)] mt-1">
              All credentials are stored locally in your SQLite database. Leave secret fields blank
              to keep existing saved tokens.
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-[var(--r-sm)] text-[var(--e-muted)] hover:text-[var(--e-ink)] hover:bg-[var(--e-subtle)] transition-colors shrink-0"
            title="Close settings"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <form
          onSubmit={handleSubmit}
          className="flex-1 overflow-y-auto p-6 space-y-6"
        >
        <div className="space-y-4">
          <h3 className="font-serif-editorial text-base text-[var(--e-ink)]">
            Tradier Broker API
          </h3>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Environment</span>
              <select
                value={tradierEnv}
                onChange={(e) => setTradierEnv(e.target.value as 'sandbox' | 'production')}
                className={inputClass}
              >
                <option value="sandbox">Sandbox (Paper Trading)</option>
                <option value="production">Production (Live)</option>
              </select>
            </label>

            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Account ID</span>
              <input
                type="text"
                value={tradierAccountId}
                onChange={(e) => setTradierAccountId(e.target.value)}
                placeholder="e.g. VA00000000"
                className={`${inputClass} font-mono-num`}
              />
            </label>
          </div>

          <label className="block text-xs">
            <span className="text-[var(--e-secondary)] font-medium">
              Tradier Access Token{' '}
              {settingsQuery.data?.tradier_token_set && (
                <span className="text-[var(--e-profit)] ml-1">(Saved)</span>
              )}
            </span>
            <input
              type="password"
              value={tradierToken}
              onChange={(e) => setTradierToken(e.target.value)}
              placeholder={
                settingsQuery.data?.tradier_token_set
                  ? '•••••••• (enter new token to replace)'
                  : 'Paste Tradier Sandbox Bearer Token'
              }
              className={`${inputClass} font-mono-num`}
            />
          </label>
        </div>

        <hr className="border-[var(--e-hairline)]" />

        <div className="space-y-4">
          <div className="flex items-center justify-between gap-2">
            <div>
              <h3 className="font-serif-editorial text-base text-[var(--e-ink)]">
                Risk-Free Rate (Black-Scholes)
              </h3>
              <p className="text-xs text-[var(--e-muted)] mt-0.5">
                Used by the local Black-Scholes IV &amp; Greeks calculator.
              </p>
            </div>
            {riskFreeRateMode === 'auto' && (
              <button
                type="button"
                onClick={() => syncRatesMutation.mutate()}
                disabled={syncRatesMutation.isPending}
                className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] hover:border-[var(--e-hairline-strong)] text-xs font-medium text-[var(--e-ink)] disabled:opacity-50 transition-colors"
              >
                <RefreshCw
                  className={`w-3 h-3 ${syncRatesMutation.isPending ? 'animate-spin' : ''}`}
                />
                {syncRatesMutation.isPending ? 'Syncing...' : 'Sync Now'}
              </button>
            )}
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">Rate Source</span>
              <select
                value={riskFreeRateMode}
                onChange={(e) => setRiskFreeRateMode(e.target.value as 'auto' | 'manual')}
                className={inputClass}
              >
                <option value="auto">Auto — US Treasury Curve (DTE Interpolated)</option>
                <option value="manual">Manual Override</option>
              </select>
            </label>

            <label className="block text-xs">
              <span className="text-[var(--e-secondary)] font-medium">
                {riskFreeRateMode === 'auto' ? 'Fallback Rate (%)' : 'Manual Rate (%)'}
              </span>
              <input
                type="number"
                step="0.01"
                min="0"
                max="50"
                value={riskFreeRatePct}
                onChange={(e) => setRiskFreeRatePct(e.target.value)}
                className={`${inputClass} font-mono-num`}
              />
            </label>
          </div>

          {riskFreeRateMode === 'auto' && (
            <div className="rounded-[var(--r-sm)] border border-[var(--e-hairline)] bg-[var(--e-canvas)] px-3 py-2.5 text-xs space-y-1.5">
              {settingsQuery.data?.treasury_curve ? (
                <>
                  <div className="flex items-center justify-between text-[var(--e-secondary)]">
                    <span>Cached US Treasury Par Yield Curve</span>
                    <span className="font-mono-num text-[var(--e-muted)]">
                      As of {settingsQuery.data.treasury_curve.as_of}
                    </span>
                  </div>
                  <div className="flex flex-wrap gap-x-4 gap-y-1 font-mono-num text-[var(--e-ink)]">
                    {settingsQuery.data.treasury_curve.points
                      .filter((p) => [30, 90, 180, 365].includes(p.days))
                      .map((p) => (
                        <span key={p.days}>
                          <span className="text-[var(--e-muted)]">
                            {p.days === 365 ? '1Y' : `${Math.round(p.days / 30)}M`}:
                          </span>{' '}
                          {(p.rate * 100).toFixed(2)}%
                        </span>
                      ))}
                  </div>
                </>
              ) : (
                <p className="text-[var(--e-muted)]">
                  No cached Treasury curve yet. It will auto-sync on the next scan or click Sync Now.
                </p>
              )}
              {syncRatesMutation.isError && (
                <p className="text-[var(--e-loss)]">
                  {(syncRatesMutation.error as Error).message}
                </p>
              )}
            </div>
          )}
        </div>

        <hr className="border-[var(--e-hairline)]" />

        <div className="space-y-4">
          <h3 className="font-serif-editorial text-base text-[var(--e-ink)]">
            Scheduled Scan (US Eastern)
          </h3>

          <label className="flex items-start gap-3 cursor-pointer">
            <input
              type="checkbox"
              checked={scanScheduleEnabled}
              onChange={(e) => setScanScheduleEnabled(e.target.checked)}
              className="mt-0.5 accent-[var(--e-ink)]"
            />
            <div>
              <span className="text-xs font-medium text-[var(--e-ink)]">
                Enable Automated Signal Scans
              </span>
              <p className="text-xs text-[var(--e-muted)] mt-0.5">
                Automatically run all enabled strategies on schedule in America/New_York timezone.
              </p>
            </div>
          </label>

          <label className="block text-xs">
            <span className="text-[var(--e-secondary)] font-medium">
              Cron Expression (US Eastern)
            </span>
            <input
              type="text"
              value={scanScheduleCron}
              onChange={(e) => setScanScheduleCron(e.target.value)}
              placeholder="0 10 * * 1-5"
              className={`${inputClass} font-mono-num`}
            />
            <span className="text-xs text-[var(--e-muted)] mt-1 block">
              Default: <code className="font-mono-num text-[var(--e-secondary)]">0 10 * * 1-5</code>{' '}
              (10:00 AM ET, Monday–Friday)
            </span>
          </label>
        </div>

        <div className="flex items-center justify-between pt-2 border-t border-[var(--e-hairline)]">
          <div className="text-xs">
            {savedNotice && (
              <span className="inline-flex items-center gap-1.5 text-[var(--e-profit)]">
                <CheckCircle2 className="w-4 h-4" />
                Settings saved
              </span>
            )}
            {mutation.isError && (
              <span className="text-[var(--e-loss)]">{(mutation.error as Error).message}</span>
            )}
          </div>

          <button
            type="submit"
            disabled={mutation.isPending}
            className="px-4 py-2 rounded-[var(--r-sm)] bg-[var(--e-btn-bg)] text-[var(--e-btn-text)] text-xs font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
          >
            {mutation.isPending ? 'Saving...' : 'Save Settings'}
          </button>
        </div>
      </form>
      </div>
    </div>
  )
}
