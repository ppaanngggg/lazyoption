import { useQuery } from '@tanstack/react-query'
import {
  Database,
  FlaskConical,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  ScanSearch,
  Settings,
  Sun,
  Wallet,
  X,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { BrowserRouter, Link, Navigate, NavLink, Route, Routes, useLocation } from 'react-router'
import { AccountsView } from './components/accounts/AccountsView'
import { ExperimentsView } from './components/experiments/ExperimentsView'
import { MarketDataView } from './components/marketdata/MarketDataView'
import { SettingsModal } from './components/settings/SettingsModal'
import { StrategiesView } from './components/signals/StrategiesView'
import { StrategyDetailView } from './components/signals/StrategyDetailView'
import { api } from './lib/api'
import { queryKeys } from './lib/queryKeys'
import { ThemeProvider, useTheme } from './lib/theme'
import { useRealtimeSync } from './lib/useRealtimeSync'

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
  { id: 'market-data', to: '/market-data', label: 'Market Data', icon: Database },
]

const SIDEBAR_STORAGE_KEY = 'lazyoption-sidebar-open'

export default function App() {
  return (
    <ThemeProvider>
      <BrowserRouter>
        <AppShell />
      </BrowserRouter>
    </ThemeProvider>
  )
}

function AppShell() {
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
  const { theme, toggleTheme } = useTheme()
  const { lastEvent, dismissEvent } = useRealtimeSync()

  const healthQuery = useQuery({
    queryKey: queryKeys.health,
    queryFn: api.getHealth,
  })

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
                    ? 'bg-(--e-row-active) text-(--e-ink) font-medium shadow-[inset_2px_0_0_var(--e-ink)]'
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
                  <span className="truncate">{item.label}</span>
                </>
              )}
            </NavLink>
          )
        })}
      </nav>

      {/* Sidebar Settings Action */}
      <div className="px-3 py-2.5 border-t border-(--e-hairline) shrink-0">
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
            aria-label="Close navigation"
            className="fixed inset-0 bg-black/55"
            onClick={() => setMobileDrawerOpen(false)}
          />
          <aside className="relative z-10 w-64 max-w-[80vw] h-full bg-(--e-surface) border-r border-(--e-hairline) flex flex-col">
            {renderSidebarContent(true)}
          </aside>
        </div>
      )}

      {/* Right Content Column */}
      <div className="flex-1 min-w-0 flex flex-col">
        {/* Compact Sticky Top Bar */}
        <header className="sticky top-0 z-30 h-14 bg-(--e-surface) border-b border-(--e-hairline) px-4 sm:px-6 flex items-center justify-between gap-4">
          <div className="flex items-center gap-3 min-w-0">
            {/* Mobile drawer toggle */}
            <button
              type="button"
              onClick={() => setMobileDrawerOpen(true)}
              className="lg:hidden p-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
              title="Open navigation"
            >
              <PanelLeftOpen className="w-4 h-4" />
            </button>

            {/* Desktop sidebar toggle (shown when collapsed, or always accessible) */}
            {!sidebarOpen && (
              <button
                type="button"
                onClick={() => setSidebarOpen(true)}
                className="hidden lg:inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                title="Expand sidebar"
              >
                <PanelLeftOpen className="w-4 h-4" />
                <span className="font-serif-editorial text-base text-(--e-ink)">LazyOption</span>
              </button>
            )}

            <div className="flex items-center gap-1.5 text-sm truncate">
              <span className="text-(--e-ink) font-medium truncate">{activeNav.label}</span>
            </div>
          </div>

          <div className="flex items-center gap-3 shrink-0">
            <button
              type="button"
              onClick={toggleTheme}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm font-medium text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
              title={
                theme === 'dark' ? 'Switch to Warm Paper (Light)' : 'Switch to Obsidian Ink (Dark)'
              }
            >
              {theme === 'dark' ? (
                <>
                  <Sun className="w-4 h-4 text-(--e-secondary)" />
                  <span>Light</span>
                </>
              ) : (
                <>
                  <Moon className="w-4 h-4 text-(--e-secondary)" />
                  <span>Dark</span>
                </>
              )}
            </button>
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
            <Route path="/experiments/:experimentId" element={<ExperimentsView />} />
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
          <span className="w-2 h-2 rounded-full bg-(--e-profit) shrink-0" />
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
