import { useQuery } from '@tanstack/react-query'
import {
  Database,
  FlaskConical,
  Layers,
  LogOut,
  PanelLeftClose,
  PanelLeftOpen,
  ScanSearch,
  Settings,
  Wallet,
  X,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { BrowserRouter, Link, Navigate, NavLink, Route, Routes, useLocation } from 'react-router'
import { AccountsView } from './components/accounts/AccountsView'
import { AuthGate, type AuthGateRenderProps } from './components/auth/AuthGate'
import { ExperimentDetailView } from './components/experiments/ExperimentDetailView'
import { ExperimentsView } from './components/experiments/ExperimentsView'
import { MarketDataView } from './components/marketdata/MarketDataView'
import { PortfolioDetailView } from './components/portfolios/PortfolioDetailView'
import { PortfoliosView } from './components/portfolios/PortfoliosView'
import { SettingsModal } from './components/settings/SettingsModal'
import { StrategiesView } from './components/signals/StrategiesView'
import { StrategyDetailView } from './components/signals/StrategyDetailView'
import { BACKDROP_CLASS } from './components/ui/formStyles'
import { MarketStatusBar } from './components/ui/MarketStatusBar'
import { useBodyScrollLock, useEscapeOverlay } from './components/ui/overlayStack'
import { api } from './lib/api'
import { queryKeys } from './lib/queryKeys'
import { ThemeProvider } from './lib/theme'
import { type RealtimeEventTone, useRealtimeSync } from './lib/useRealtimeSync'

interface NavItem {
  id: string
  to: string
  label: string
  icon: typeof ScanSearch
}

const NAV_ITEMS: NavItem[] = [
  { id: 'strategies', to: '/strategies', label: 'Strategies', icon: ScanSearch },
  { id: 'accounts', to: '/accounts', label: 'Accounts', icon: Wallet },
  { id: 'experiments', to: '/experiments', label: 'Experiments', icon: FlaskConical },
  { id: 'portfolios', to: '/portfolios', label: 'Portfolios', icon: Layers },
  { id: 'market-data', to: '/market-data', label: 'Market Data', icon: Database },
]

const SIDEBAR_STORAGE_KEY = 'lazyoption-sidebar-open'

const TOAST_DOT_CLASS: Record<RealtimeEventTone, string> = {
  profit: 'bg-(--e-profit)',
  caution: 'bg-(--e-caution)',
  loss: 'bg-(--e-loss)',
}

export default function App() {
  return (
    <ThemeProvider>
      <BrowserRouter>
        <AuthGate>{(authProps) => <AppShell {...authProps} />}</AuthGate>
      </BrowserRouter>
    </ThemeProvider>
  )
}

function AppShell({ authRequired, onLogout }: AuthGateRenderProps) {
  const location = useLocation()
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
  const { lastEvent, lastEventTone, dismissEvent } = useRealtimeSync()

  useBodyScrollLock(mobileDrawerOpen)
  useEscapeOverlay(mobileDrawerOpen, () => setMobileDrawerOpen(false))

  const healthQuery = useQuery({
    queryKey: queryKeys.health,
    queryFn: api.getHealth,
    refetchInterval: 60_000,
    staleTime: 30_000,
  })

  const reconciliationSummaryQuery = useQuery({
    queryKey: queryKeys.reconciliationSummary,
    queryFn: api.getReconciliationSummary,
    staleTime: 30_000,
    retry: false,
  })

  const totalDriftCount = reconciliationSummaryQuery.data?.total_drift_count ?? 0

  useEffect(() => {
    try {
      localStorage.setItem(SIDEBAR_STORAGE_KEY, String(sidebarOpen))
    } catch {
      // ignore storage errors
    }
  }, [sidebarOpen])

  const activeNav = useMemo(() => {
    const pathname = location.pathname
    const found = NAV_ITEMS.find((c) => pathname === c.to || pathname.startsWith(`${c.to}/`))
    return found ?? NAV_ITEMS[0]
  }, [location.pathname])

  useEffect(() => {
    document.title = `${activeNav.label} — LazyOption`
  }, [activeNav.label])

  const renderSidebarContent = (isMobile: boolean) => (
    <div className="flex flex-col h-full">
      {/* Sidebar Brand Header */}
      <div className="h-14 px-4 border-b border-(--e-hairline) flex items-center justify-between gap-2 shrink-0">
        <Link
          to="/strategies"
          onClick={() => {
            if (isMobile) setMobileDrawerOpen(false)
          }}
          className="flex items-center gap-2.5 select-none min-w-0 hover:opacity-85 transition-opacity"
        >
          <img
            src="/favicon.png"
            alt="LazyOption"
            className="w-6 h-6 rounded-(--r-sm) border border-(--e-hairline) shrink-0"
          />
          <span className="font-serif-editorial text-xl tracking-tight text-(--e-ink) leading-none truncate">
            LazyOption
          </span>
        </Link>

        {isMobile ? (
          <button
            type="button"
            onClick={() => setMobileDrawerOpen(false)}
            className="p-1 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
            title="Close navigation"
          >
            <X className="w-4 h-4" />
          </button>
        ) : (
          <button
            type="button"
            onClick={() => setSidebarOpen(false)}
            className="p-1 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
            title="Collapse sidebar"
          >
            <PanelLeftClose className="w-4 h-4" />
          </button>
        )}
      </div>

      {/* Navigation */}
      <nav className="flex-1 overflow-y-auto px-3 py-4 space-y-1">
        {NAV_ITEMS.map((item) => {
          const Icon = item.icon
          return (
            <NavLink
              key={item.id}
              to={item.to}
              onClick={() => {
                if (isMobile) setMobileDrawerOpen(false)
              }}
              className={({ isActive }) =>
                `w-full flex items-center gap-2.5 px-2.5 py-2 rounded-(--r-sm) text-sm text-left transition-colors ${
                  isActive
                    ? 'bg-(--e-row-active) text-(--e-ink) font-medium border-l-2 border-(--e-ink)'
                    : 'text-(--e-secondary) hover:text-(--e-ink) hover:bg-(--e-row-active)'
                }`
              }
            >
              {({ isActive }) => (
                <>
                  <Icon
                    className={`w-4 h-4 shrink-0 ${
                      isActive ? 'text-(--e-ink)' : 'text-(--e-muted)'
                    }`}
                  />
                  <span className="truncate flex-1">{item.label}</span>
                  {item.id === 'accounts' && totalDriftCount > 0 && (
                    <span
                      className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) font-mono-num text-xs text-(--e-caution) shrink-0"
                      title={`${totalDriftCount} reconciliation drift${totalDriftCount === 1 ? '' : 's'} detected`}
                    >
                      <span className="w-1.5 h-1.5 rounded-full bg-(--e-caution)" />
                      {totalDriftCount}
                    </span>
                  )}
                </>
              )}
            </NavLink>
          )
        })}
      </nav>

      {/* Sidebar Market Clock & Settings Action */}
      <div className="px-3 py-2.5 border-t border-(--e-hairline) shrink-0 space-y-2">
        <MarketStatusBar health={healthQuery.data} variant="sidebar" />
        <button
          type="button"
          onClick={() => {
            setSettingsOpen(true)
            if (isMobile) setMobileDrawerOpen(false)
          }}
          className="w-full flex items-center gap-2.5 px-2.5 py-2 rounded-(--r-sm) text-sm text-(--e-secondary) hover:text-(--e-ink) hover:bg-(--e-row-active) transition-colors"
        >
          <Settings className="w-4 h-4 text-(--e-muted) shrink-0" />
          <span>Settings</span>
        </button>
      </div>
    </div>
  )

  return (
    <div className="min-h-screen bg-(--e-canvas) text-(--e-ink) flex">
      {/* Desktop Collapsible Left Sidebar */}
      <aside
        className={`hidden lg:flex sticky top-0 h-screen shrink-0 bg-(--e-surface) flex-col transition-all duration-200 ${
          sidebarOpen ? 'w-64 border-r border-(--e-hairline)' : 'w-0 overflow-hidden border-r-0'
        }`}
      >
        {sidebarOpen && renderSidebarContent(false)}
      </aside>

      {/* Mobile Slide-Over Sidebar */}
      {mobileDrawerOpen && (
        <div className="fixed inset-0 z-50 lg:hidden flex">
          <button
            type="button"
            tabIndex={-1}
            aria-label="Close navigation"
            className={BACKDROP_CLASS}
            onClick={() => setMobileDrawerOpen(false)}
          />
          <aside className="relative z-10 w-64 max-w-[80vw] h-full bg-(--e-surface) border-r border-(--e-hairline) flex flex-col">
            {renderSidebarContent(true)}
          </aside>
        </div>
      )}

      {/* Right Content Column */}
      <div className="flex-1 min-w-0 flex flex-col">
        {/* In-flow minimalist top bar on mobile and whenever the desktop sidebar is collapsed */}
        <header
          className={`sticky top-0 z-30 h-12 px-4 sm:px-6 border-b border-(--e-hairline) bg-(--e-surface) flex items-center justify-between gap-3 shrink-0 ${
            sidebarOpen ? 'lg:hidden' : ''
          }`}
        >
          <div className="flex items-center gap-2.5 min-w-0">
            <button
              type="button"
              onClick={() => setMobileDrawerOpen(true)}
              className="lg:hidden p-1.5 rounded-(--r-sm) border border-(--e-hairline) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
              title="Open navigation"
              aria-label="Open navigation"
            >
              <PanelLeftOpen className="w-4 h-4" />
            </button>

            {!sidebarOpen && (
              <button
                type="button"
                onClick={() => setSidebarOpen(true)}
                className="hidden lg:inline-flex items-center gap-1.5 px-2 py-1 rounded-(--r-sm) border border-(--e-hairline) text-sm text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                title="Expand sidebar"
                aria-label="Expand sidebar"
              >
                <PanelLeftOpen className="w-4 h-4" />
              </button>
            )}

            <Link
              to="/strategies"
              className="flex items-center gap-2 select-none min-w-0 hover:opacity-85 transition-opacity"
            >
              <img
                src="/favicon.png"
                alt="LazyOption"
                className="w-5 h-5 rounded-(--r-sm) border border-(--e-hairline) shrink-0"
              />
              <span className="font-serif-editorial text-lg tracking-tight text-(--e-ink) leading-none truncate">
                LazyOption
              </span>
            </Link>

            <span className="text-(--e-hairline-strong) select-none">/</span>
            <span className="text-sm text-(--e-secondary) truncate">{activeNav.label}</span>
          </div>

          <div className="flex items-center gap-1 shrink-0">
            <button
              type="button"
              onClick={() => setSettingsOpen(true)}
              className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors shrink-0"
              title="Settings"
              aria-label="Settings"
            >
              <Settings className="w-4 h-4" />
            </button>
            {authRequired && (
              <button
                type="button"
                onClick={() => void onLogout()}
                className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors shrink-0"
                title="Sign out"
                aria-label="Sign out"
              >
                <LogOut className="w-4 h-4" />
              </button>
            )}
          </div>
        </header>

        {/* Main Workspace */}
        <main className="flex-1 w-full max-w-[1440px] mx-auto px-4 sm:px-8 py-6 sm:py-8">
          <Routes>
            <Route path="/" element={<Navigate to="/strategies" replace />} />
            <Route path="/strategies" element={<StrategiesView />} />
            <Route path="/strategies/:strategyId" element={<StrategyDetailView />} />
            <Route path="/signals" element={<Navigate to="/strategies" replace />} />
            <Route
              path="/accounts"
              element={<AccountsView onOpenSettings={() => setSettingsOpen(true)} />}
            />
            <Route
              path="/accounts/:accountId"
              element={<AccountsView onOpenSettings={() => setSettingsOpen(true)} />}
            />
            <Route path="/experiments" element={<ExperimentsView />} />
            <Route path="/experiments/:experimentId" element={<ExperimentDetailView />} />
            <Route path="/portfolios" element={<PortfoliosView />} />
            <Route path="/portfolios/:portfolioId" element={<PortfolioDetailView />} />
            <Route path="/market-data" element={<MarketDataView />} />
            <Route path="*" element={<Navigate to="/strategies" replace />} />
          </Routes>
        </main>
      </div>

      {settingsOpen && (
        <SettingsModal version={healthQuery.data?.version} onClose={() => setSettingsOpen(false)} />
      )}

      {lastEvent?.summary && (
        <div
          role="status"
          aria-live="polite"
          className="fixed bottom-4 right-4 z-50 max-w-sm rounded-(--r-sm) border border-(--e-hairline-strong) bg-(--e-surface) px-3.5 py-2.5 flex items-center gap-3 text-sm text-(--e-ink)"
        >
          <span className={`w-2 h-2 rounded-full shrink-0 ${TOAST_DOT_CLASS[lastEventTone]}`} />
          <span className="truncate">{lastEvent.summary}</span>
          <button
            type="button"
            onClick={dismissEvent}
            className="text-(--e-muted) hover:text-(--e-ink) shrink-0 transition-colors"
            title="Dismiss notification"
          >
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
      )}
    </div>
  )
}
