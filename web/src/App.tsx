import { useQuery } from '@tanstack/react-query'
import {
  ChevronDown,
  ChevronRight,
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
import { AccountsView } from './components/accounts/AccountsView'
import { ExperimentsView } from './components/experiments/ExperimentsView'
import { SettingsModal } from './components/settings/SettingsModal'
import { SignalsView } from './components/signals/SignalsView'
import { api } from './lib/api'
import { queryKeys } from './lib/queryKeys'
import { ThemeProvider, useTheme } from './lib/theme'

type Tab = 'signals' | 'accounts' | 'experiments'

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
      { id: 'accounts', label: 'Accounts & Orders', icon: Wallet },
    ],
  },
  {
    id: 'research',
    label: 'Research',
    children: [{ id: 'experiments', label: 'Experiments & Replay', icon: FlaskConical }],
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
  const [selectedAccountId, setSelectedAccountId] = useState<number | null>(null)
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
    research: true,
  })
  const { theme, toggleTheme } = useTheme()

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

  const brokerStatusText = useMemo(() => {
    const h = healthQuery.data
    if (!h) return 'Not Configured'
    if (h.default_broker_account) {
      const count = h.broker_accounts_count ?? 1
      return count > 1
        ? `${h.default_broker_account.name} (+${count - 1})`
        : h.default_broker_account.name
    }
    if (h.tradier_configured) {
      return `Tradier (${h.mode})`
    }
    return 'Not Configured'
  }, [healthQuery.data])

  const renderSidebarContent = (isMobile: boolean) => (
    <div className="flex flex-col h-full">
      {/* Sidebar Brand Header */}
      <div className="h-12 px-4 border-b border-(--e-hairline) flex items-center justify-between gap-2 shrink-0">
        <div className="flex items-center gap-2.5 select-none min-w-0">
          <img
            src="/favicon.png"
            alt="LazyOption"
            className="w-5 h-5 rounded-(--r-sm) border border-(--e-hairline) shrink-0"
          />
          <span className="font-serif-editorial text-lg tracking-tight text-(--e-ink) leading-none truncate">
            LazyOption
          </span>
        </div>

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

      {/* Tree Navigation */}
      <nav className="flex-1 overflow-y-auto px-3 py-4 space-y-4">
        {NAV_TREE.map((group) => {
          const expanded = expandedGroups[group.id] ?? true
          return (
            <div key={group.id} className="space-y-1">
              <button
                type="button"
                onClick={() => toggleGroup(group.id)}
                className="w-full flex items-center gap-1.5 px-1.5 py-1 rounded-(--r-sm) text-[11px] font-medium uppercase tracking-wider text-(--e-muted) hover:text-(--e-ink) transition-colors"
              >
                {expanded ? (
                  <ChevronDown className="w-3.5 h-3.5 shrink-0" />
                ) : (
                  <ChevronRight className="w-3.5 h-3.5 shrink-0" />
                )}
                <span>{group.label}</span>
              </button>

              {expanded && (
                <div className="ml-3 pl-2.5 border-l border-(--e-hairline) space-y-0.5">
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
                        className={`w-full flex items-center gap-2.5 px-2.5 py-1.5 rounded-(--r-sm) text-xs text-left transition-colors ${
                          active
                            ? 'bg-(--e-row-active) text-(--e-ink) font-medium shadow-[inset_2px_0_0_var(--e-ink)]'
                            : 'text-(--e-secondary) hover:text-(--e-ink) hover:bg-(--e-row-active)'
                        }`}
                      >
                        <Icon
                          className={`w-3.5 h-3.5 shrink-0 ${
                            active ? 'text-(--e-ink)' : 'text-(--e-muted)'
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
      <div className="px-3 py-2 border-t border-(--e-hairline) shrink-0">
        <button
          type="button"
          onClick={() => {
            setSettingsOpen(true)
            if (isMobile) setMobileDrawerOpen(false)
          }}
          className="w-full flex items-center gap-2.5 px-2.5 py-2 rounded-(--r-sm) text-xs text-(--e-secondary) hover:text-(--e-ink) hover:bg-(--e-row-active) transition-colors"
        >
          <Settings className="w-3.5 h-3.5 text-(--e-muted) shrink-0" />
          <span>System Settings</span>
        </button>
      </div>

      <div className="px-4 py-3 border-t border-(--e-hairline) flex items-center justify-between gap-2 text-[11px] text-(--e-muted) shrink-0">
        <button
          type="button"
          onClick={() => {
            setSettingsOpen(true)
            if (isMobile) setMobileDrawerOpen(false)
          }}
          className="inline-flex items-center gap-1.5 truncate hover:text-(--e-ink) transition-colors text-left"
          title="Configure broker accounts"
        >
          <span
            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
              healthQuery.data?.tradier_configured ? 'bg-(--e-profit)' : 'bg-(--e-caution)'
            }`}
          />
          <span className="truncate">{brokerStatusText}</span>
        </button>
        {healthQuery.data?.version && (
          <span className="font-mono-num shrink-0">v{healthQuery.data.version}</span>
        )}
      </div>
    </div>
  )

  return (
    <div className="min-h-screen bg-(--e-canvas) text-(--e-ink) flex">
      {/* Desktop Collapsible Left Sidebar */}
      <aside
        className={`hidden lg:flex sticky top-0 h-screen shrink-0 bg-(--e-surface) flex-col transition-all duration-200 ${
          sidebarOpen ? 'w-60 border-r border-(--e-hairline)' : 'w-0 overflow-hidden border-r-0'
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
        <header className="sticky top-0 z-30 h-12 bg-(--e-surface) border-b border-(--e-hairline) px-4 sm:px-6 flex items-center justify-between gap-4">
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
                className="hidden lg:inline-flex items-center gap-1.5 px-2 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                title="Expand sidebar"
              >
                <PanelLeftOpen className="w-3.5 h-3.5" />
                <span className="font-serif-editorial text-sm text-(--e-ink)">LazyOption</span>
              </button>
            )}

            <div className="flex items-center gap-1.5 text-xs text-(--e-muted) truncate">
              <span>{activeBreadcrumb.group}</span>
              <span>/</span>
              <span className="text-(--e-ink) font-medium truncate">{activeBreadcrumb.item}</span>
            </div>
          </div>

          <div className="flex items-center gap-3 shrink-0">
            <button
              type="button"
              onClick={() => setSettingsOpen(true)}
              className="hidden sm:inline-flex items-center gap-2 text-xs text-(--e-secondary) hover:text-(--e-ink) transition-colors"
              title="Configure broker accounts"
            >
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  healthQuery.data?.tradier_configured ? 'bg-(--e-profit)' : 'bg-(--e-caution)'
                }`}
              />
              <span>{brokerStatusText}</span>
            </button>

            <button
              type="button"
              onClick={toggleTheme}
              className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-xs font-medium text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
              title={
                theme === 'dark' ? 'Switch to Warm Paper (Light)' : 'Switch to Obsidian Ink (Dark)'
              }
            >
              {theme === 'dark' ? (
                <>
                  <Sun className="w-3.5 h-3.5 text-(--e-secondary)" />
                  <span>Light</span>
                </>
              ) : (
                <>
                  <Moon className="w-3.5 h-3.5 text-(--e-secondary)" />
                  <span>Dark</span>
                </>
              )}
            </button>
          </div>
        </header>

        {/* Main Workspace */}
        <main className="flex-1 w-full max-w-[1440px] mx-auto px-4 sm:px-8 py-6 sm:py-8">
          {activeTab === 'signals' && (
            <SignalsView
              onInspectAccount={(accountId) => {
                setSelectedAccountId(accountId)
                setActiveTab('accounts')
              }}
            />
          )}
          {activeTab === 'accounts' && (
            <AccountsView
              selectedAccountId={selectedAccountId}
              onSelectAccount={setSelectedAccountId}
              onOpenSettings={() => setSettingsOpen(true)}
            />
          )}
          {activeTab === 'experiments' && <ExperimentsView />}
        </main>
      </div>

      {settingsOpen && <SettingsModal onClose={() => setSettingsOpen(false)} />}
    </div>
  )
}
