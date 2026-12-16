import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Clock,
  Copy,
  FlaskConical,
  Loader2,
  Plus,
  Search,
  Tag,
  Trash2,
  X,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router'
import {
  api,
  type BatchUpdateExperimentTagsPayload,
  type Experiment,
  type ExperimentListSortBy,
} from '../../lib/api'
import { formatCurrency, getStrategyMeta, statusBadgeClass } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import {
  mergeSearchParams,
  parseAllowedInt,
  parseCsvParam,
  parseEnumParam,
  parsePositiveInt,
  saveListSearch,
} from '../../lib/routing'
import { formatSpecDTE } from '../signals/strategyUtils'
import { InfoTip } from '../ui/InfoTip'
import { Modal } from '../ui/Modal'
import { PaginationBar } from './ExperimentTables'
import { NewExperimentModal } from './NewExperimentModal'
import { TagInput } from './TagInput'

const STATUS_FILTERS = ['all', 'completed', 'running', 'queued', 'failed'] as const
type StatusFilter = (typeof STATUS_FILTERS)[number]
const SORT_DIRS = ['asc', 'desc'] as const
const PAGE_SIZE = 50
type BatchModalMode = null | 'add_tags' | 'remove_tags' | 'delete'

function formatDuration(ms: number): string {
  if (!ms || ms <= 0) return '—'
  if (ms < 1000) return `${ms}ms`
  return `${(ms / 1000).toFixed(1)}s`
}

const MIN_TRADES_OPTIONS = [0, 10, 30] as const

const SORT_OPTIONS: [ExperimentListSortBy, string][] = [
  ['created_at', 'Newest'],
  ['sharpe_ratio', 'Sharpe'],
  ['romc_pct', 'RoMC'],
  ['romad', 'RoMaD'],
  ['profit_factor', 'Profit Factor'],
  ['expectancy', 'Expectancy'],
  ['avg_ror_pct', 'Avg RoR'],
  ['realized_pl', 'Realized P&L'],
  ['max_drawdown_usd', 'Max DD ($)'],
  ['win_rate', 'Win Rate'],
  ['closed_trades', 'Trades'],
  ['total_return_pct', 'Account Return'],
]

const SORT_FIELDS: readonly ExperimentListSortBy[] = SORT_OPTIONS.map(([field]) => field)

function defaultSortDirFor(field: ExperimentListSortBy): 'asc' | 'desc' {
  return field === 'max_drawdown_usd' ? 'asc' : 'desc'
}

function sizingBadge(mode: string | undefined): string | null {
  switch (mode) {
    case 'fixed':
      return 'Fixed size'
    case 'risk_pct':
      return 'Risk %'
    case 'mixed':
      return 'Mixed sizing'
    default:
      return null
  }
}

function fmtUsd(v: number): string {
  return `${v >= 0 ? '+' : '-'}${formatCurrency(Math.abs(v))}`
}

function fmtSignedPct(v: number, digits = 1): string {
  return `${v >= 0 ? '+' : ''}${v.toFixed(digits)}%`
}

function SortHeader({
  label,
  field,
  sortBy,
  sortDir,
  onSort,
  align = 'left',
  children,
}: {
  label: string
  field: ExperimentListSortBy
  sortBy: ExperimentListSortBy
  sortDir: 'asc' | 'desc'
  onSort: (f: ExperimentListSortBy) => void
  align?: 'left' | 'right'
  children?: React.ReactNode
}) {
  const active = sortBy === field
  const Icon = !active ? ArrowUpDown : sortDir === 'asc' ? ArrowUp : ArrowDown
  return (
    <th
      className={`py-3 pr-4 font-medium ${align === 'right' ? 'text-right' : ''}`}
      aria-sort={active ? (sortDir === 'asc' ? 'ascending' : 'descending') : 'none'}
    >
      <span className={`inline-flex items-center gap-1 ${align === 'right' ? 'justify-end' : ''}`}>
        <button
          type="button"
          onClick={() => onSort(field)}
          className={`inline-flex items-center gap-1 hover:text-(--e-ink) transition-colors ${
            active ? 'text-(--e-ink)' : ''
          }`}
        >
          {label}
          <Icon className="w-3 h-3" />
        </button>
        {children}
      </span>
    </th>
  )
}

function summarizeStrategies(exp: Experiment): { symbols: string; detail: string } {
  const snaps = exp.strategies_snapshot ?? []
  if (snaps.length === 0) return { symbols: '—', detail: 'No strategies' }

  const symSet = new Set<string>()
  for (const st of snaps) {
    for (const sym of st.spec?.symbols ?? []) {
      if (sym) symSet.add(sym)
    }
  }
  const symbols = Array.from(symSet).join(', ') || 'No symbols'

  if (snaps.length === 1) {
    const st = snaps[0]
    const label = getStrategyMeta(st.structure).label
    const dte = formatSpecDTE(st.spec)
    return { symbols, detail: `${label} · ${dte}` }
  }
  return { symbols, detail: `${snaps.length} strategies` }
}

export function ExperimentsView() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const location = useLocation()
  const [searchParams, setSearchParams] = useSearchParams()
  const [newExpOpen, setNewExpOpen] = useState(false)
  const [cloneSource, setCloneSource] = useState<Experiment | null>(null)
  const [selectedIds, setSelectedIds] = useState<number[]>([])
  const [batchModal, setBatchModal] = useState<BatchModalMode>(null)
  const [batchTagsDraft, setBatchTagsDraft] = useState<string[]>([])

  const search = searchParams.get('q') ?? ''
  const statusFilter = parseEnumParam<StatusFilter>(
    searchParams.get('status'),
    STATUS_FILTERS,
    'all',
  )
  const tagsParam = searchParams.get('tags')
  const selectedTags = useMemo(() => parseCsvParam(tagsParam), [tagsParam])
  const sortBy = parseEnumParam<ExperimentListSortBy>(
    searchParams.get('sort'),
    SORT_FIELDS,
    'created_at',
  )
  const sortDir = parseEnumParam<'asc' | 'desc'>(
    searchParams.get('dir'),
    SORT_DIRS,
    defaultSortDirFor(sortBy),
  )
  const minTrades = parseAllowedInt(searchParams.get('min_trades'), MIN_TRADES_OPTIONS, 0)
  const page = parsePositiveInt(searchParams.get('page')) ?? 1
  const offset = (page - 1) * PAGE_SIZE

  useEffect(() => {
    saveListSearch('experiments', location.search)
  }, [location.search])

  const detailNavState = useMemo(
    () => ({ from: `${location.pathname}${location.search}` }),
    [location.pathname, location.search],
  )

  const updateSearchParams = (updates: Record<string, string | null | undefined>) => {
    setSearchParams((prev) => mergeSearchParams(prev, updates), { replace: true })
  }

  const setSearch = (value: string) => {
    updateSearchParams({ q: value.trim() === '' ? null : value, page: null })
  }

  const setStatusFilter = (value: StatusFilter) => {
    updateSearchParams({ status: value === 'all' ? null : value, page: null })
  }

  const setSelectedTags = (tags: string[]) => {
    const normalized = Array.from(new Set(tags.map((t) => t.trim().toLowerCase()).filter(Boolean)))
      .sort()
      .join(',')
    updateSearchParams({ tags: normalized || null, page: null })
  }

  const setSort = (field: ExperimentListSortBy, dir: 'asc' | 'desc') => {
    updateSearchParams({
      sort: field === 'created_at' ? null : field,
      dir: dir === defaultSortDirFor(field) ? null : dir,
      page: null,
    })
  }

  const setMinTrades = (value: (typeof MIN_TRADES_OPTIONS)[number]) => {
    updateSearchParams({ min_trades: value === 0 ? null : String(value), page: null })
  }

  const setPageOffset = (nextOffset: number) => {
    const nextPage = Math.floor(Math.max(0, nextOffset) / PAGE_SIZE) + 1
    updateSearchParams({ page: nextPage <= 1 ? null : String(nextPage) })
  }

  const resetFilters = () => {
    updateSearchParams({
      q: null,
      status: null,
      tags: null,
      min_trades: null,
      page: null,
    })
  }

  const listParams = {
    q: search.trim() || undefined,
    status: statusFilter !== 'all' ? statusFilter : undefined,
    sort_by: sortBy,
    sort_dir: sortDir,
    min_trades: minTrades > 0 ? minTrades : undefined,
    tags: selectedTags.length > 0 ? selectedTags : undefined,
    limit: PAGE_SIZE,
    offset,
  }
  const experimentsQuery = useQuery({
    queryKey: queryKeys.experimentsList(listParams),
    queryFn: () => api.getExperimentsPage(listParams),
    placeholderData: (prev) => prev,
  })
  const tagsQuery = useQuery({
    queryKey: queryKeys.experimentTags,
    queryFn: api.getExperimentTags,
  })

  const handleSort = (field: ExperimentListSortBy) => {
    if (field === sortBy) {
      setSort(field, sortDir === 'desc' ? 'asc' : 'desc')
    } else {
      setSort(field, defaultSortDirFor(field))
    }
  }

  const toggleTagFilter = (tag: string) => {
    if (selectedTags.includes(tag)) {
      setSelectedTags(selectedTags.filter((t) => t !== tag))
    } else {
      setSelectedTags([...selectedTags, tag])
    }
  }

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.deleteExperiment(id),
    onSuccess: (_data, deletedId) => {
      setSelectedIds((prev) => prev.filter((id) => id !== deletedId))
      queryClient.invalidateQueries({ queryKey: queryKeys.experiments })
      queryClient.invalidateQueries({ queryKey: queryKeys.experimentTags })
    },
  })

  const batchDeleteMutation = useMutation({
    mutationFn: (ids: number[]) => api.batchDeleteExperiments(ids),
    onSuccess: () => {
      setSelectedIds([])
      setBatchModal(null)
      queryClient.invalidateQueries({ queryKey: queryKeys.experiments })
      queryClient.invalidateQueries({ queryKey: queryKeys.experimentTags })
    },
  })

  const batchTagsMutation = useMutation({
    mutationFn: (payload: BatchUpdateExperimentTagsPayload) =>
      api.batchUpdateExperimentTags(payload),
    onSuccess: () => {
      setBatchTagsDraft([])
      setBatchModal(null)
      queryClient.invalidateQueries({ queryKey: queryKeys.experiments })
      queryClient.invalidateQueries({ queryKey: queryKeys.experimentTags })
    },
  })

  const experiments = experimentsQuery.data?.items ?? []
  const totalExperiments = experimentsQuery.data?.total ?? experiments.length
  const allTags = tagsQuery.data ?? []
  const runningCount = experiments.filter((e) => e.status === 'running').length
  const queuedCount = experiments.filter((e) => e.status === 'queued').length

  const selectedExperiments = useMemo(
    () =>
      selectedIds
        .map((id) => experiments.find((e) => e.id === id))
        .filter((e): e is Experiment => e !== undefined),
    [selectedIds, experiments],
  )
  const selectedIdSet = useMemo(
    () => new Set(selectedExperiments.map((e) => e.id)),
    [selectedExperiments],
  )
  const selectedActiveCount = useMemo(
    () => selectedExperiments.filter((e) => e.status === 'running' || e.status === 'queued').length,
    [selectedExperiments],
  )

  const selectedSharedTags = useMemo(() => {
    const counts = new Map<string, number>()
    for (const exp of selectedExperiments) {
      for (const tag of exp.tags ?? []) {
        counts.set(tag, (counts.get(tag) ?? 0) + 1)
      }
    }
    return Array.from(counts.entries())
      .map(([tag, count]) => ({ tag, count }))
      .sort((a, b) => b.count - a.count || a.tag.localeCompare(b.tag))
  }, [selectedExperiments])

  const visibleIds = useMemo(() => experiments.map((e) => e.id), [experiments])
  const selectedVisibleCount = useMemo(
    () => visibleIds.filter((id) => selectedIdSet.has(id)).length,
    [visibleIds, selectedIdSet],
  )
  const allVisibleSelected = visibleIds.length > 0 && selectedVisibleCount === visibleIds.length
  const someVisibleSelected = selectedVisibleCount > 0 && selectedVisibleCount < visibleIds.length

  const toggleSelect = (id: number) => {
    setSelectedIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
  }

  const toggleSelectAllVisible = () => {
    if (allVisibleSelected) {
      const visibleSet = new Set(visibleIds)
      setSelectedIds((prev) => prev.filter((id) => !visibleSet.has(id)))
    } else {
      setSelectedIds((prev) => {
        const next = new Set(prev)
        for (const id of visibleIds) next.add(id)
        return Array.from(next)
      })
    }
  }

  const hasActiveFilters =
    search.trim() !== '' || statusFilter !== 'all' || selectedTags.length > 0 || minTrades > 0
  const showControls =
    totalExperiments > 0 || experiments.length > 0 || hasActiveFilters || allTags.length > 0

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
            Experiments
          </h2>
          <p className="text-sm text-(--e-muted) mt-1 font-mono-num">
            {totalExperiments} {totalExperiments === 1 ? 'run' : 'runs'}
            {runningCount > 0 && ` · ${runningCount} running`}
            {queuedCount > 0 && ` · ${queuedCount} queued`}
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => {
              setCloneSource(null)
              setNewExpOpen(true)
            }}
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
          >
            <Plus className="w-4 h-4" />
            <span>New Experiment</span>
          </button>
        </div>
      </div>

      {/* Filter Bar */}
      {showControls && (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="relative flex-1 min-w-[220px] max-w-sm">
              <Search className="w-4 h-4 text-(--e-muted) absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                type="text"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Filter by name, tag, symbol, or strategy..."
                className="w-full pl-9 pr-8 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-sm text-(--e-ink) placeholder:text-(--e-muted) focus:outline-none focus:border-(--e-ink)"
              />
              {search !== '' && (
                <button
                  type="button"
                  onClick={() => setSearch('')}
                  aria-label="Clear search"
                  className="absolute right-2 top-1/2 -translate-y-1/2 p-1 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) transition-colors"
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              )}
            </div>

            <div className="inline-flex rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-0.5">
              {(
                [
                  ['all', 'All'],
                  ['completed', 'Completed'],
                  ['running', 'Running'],
                  ['queued', 'Queued'],
                  ['failed', 'Failed'],
                ] as [StatusFilter, string][]
              ).map(([val, label]) => (
                <button
                  key={val}
                  type="button"
                  onClick={() => setStatusFilter(val)}
                  className={`px-3 py-1.5 rounded-(--r-sm) text-sm transition-colors ${
                    statusFilter === val
                      ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                      : 'text-(--e-secondary) hover:text-(--e-ink)'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>

            <div className="flex flex-wrap items-center gap-3">
              <label className="inline-flex items-center gap-2 text-sm text-(--e-secondary)">
                <span>Sort</span>
                <select
                  value={sortBy}
                  onChange={(e) => {
                    const f = e.target.value as ExperimentListSortBy
                    setSort(f, defaultSortDirFor(f))
                  }}
                  className="px-2 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-sm text-(--e-ink) focus:outline-none focus:border-(--e-ink)"
                >
                  {SORT_OPTIONS.map(([val, label]) => (
                    <option key={val} value={val}>
                      {label}
                    </option>
                  ))}
                </select>
                <button
                  type="button"
                  onClick={() => setSort(sortBy, sortDir === 'desc' ? 'asc' : 'desc')}
                  className="px-2 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-sm text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                  aria-label="Toggle sort direction"
                >
                  {sortDir === 'desc' ? 'Desc' : 'Asc'}
                </button>
              </label>

              <div className="inline-flex items-center gap-2 text-sm text-(--e-secondary)">
                <span>Min trades</span>
                <div className="inline-flex rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-0.5">
                  {MIN_TRADES_OPTIONS.map((n) => (
                    <button
                      key={n}
                      type="button"
                      onClick={() => setMinTrades(n)}
                      className={`px-2.5 py-1 rounded-(--r-sm) text-sm transition-colors ${
                        minTrades === n
                          ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                          : 'text-(--e-secondary) hover:text-(--e-ink)'
                      }`}
                    >
                      {n === 0 ? 'All' : `≥${n}`}
                    </button>
                  ))}
                </div>
              </div>

              {hasActiveFilters && (
                <button
                  type="button"
                  onClick={resetFilters}
                  className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs text-(--e-muted) hover:text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                >
                  <X className="w-3 h-3" />
                  <span>Reset</span>
                </button>
              )}
            </div>
          </div>

          {/* Tag Filter Bar (AND semantics) */}
          {(allTags.length > 0 || selectedTags.length > 0) && (
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="inline-flex items-center gap-1 text-xs text-(--e-muted) mr-1">
                <Tag className="w-3.5 h-3.5" />
                <span>Tags (AND)</span>
                <InfoTip term="experiment_tags" />
              </span>
              {allTags.map((item) => {
                const active = selectedTags.includes(item.tag)
                return (
                  <button
                    key={item.tag}
                    type="button"
                    onClick={() => toggleTagFilter(item.tag)}
                    className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) border text-xs font-mono-num transition-colors ${
                      active
                        ? 'bg-(--e-btn-bg) text-(--e-btn-text) border-(--e-btn-bg) font-medium'
                        : 'border-(--e-hairline) bg-(--e-surface) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong)'
                    }`}
                  >
                    <span>{item.tag}</span>
                    <span className={active ? 'opacity-75' : 'text-(--e-muted)'}>{item.count}</span>
                  </button>
                )
              })}
              {selectedTags
                .filter((t) => !allTags.some((item) => item.tag === t))
                .map((tag) => (
                  <button
                    key={tag}
                    type="button"
                    onClick={() => toggleTagFilter(tag)}
                    className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border bg-(--e-btn-bg) text-(--e-btn-text) border-(--e-btn-bg) text-xs font-mono-num font-medium"
                  >
                    <span>{tag}</span>
                    <X className="w-3 h-3" />
                  </button>
                ))}
              {selectedTags.length > 0 && (
                <button
                  type="button"
                  onClick={() => setSelectedTags([])}
                  className="inline-flex items-center gap-1 px-2 py-1 rounded-(--r-sm) text-xs text-(--e-muted) hover:text-(--e-ink) transition-colors"
                >
                  <X className="w-3 h-3" />
                  <span>Clear tags</span>
                </button>
              )}
            </div>
          )}
        </div>
      )}

      {/* Contextual Batch Action Bar */}
      {selectedExperiments.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5 rounded-(--r-md) border border-(--e-hairline-strong) bg-(--e-surface)">
          <div className="flex items-center gap-2 text-sm text-(--e-ink)">
            <span className="font-mono-num font-medium">{selectedExperiments.length} selected</span>
            {selectedActiveCount > 0 && (
              <span className="text-xs text-(--e-muted)">({selectedActiveCount} active)</span>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => {
                setBatchTagsDraft([])
                batchTagsMutation.reset()
                setBatchModal('add_tags')
              }}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-sm text-(--e-ink) transition-colors"
            >
              <Tag className="w-3.5 h-3.5 text-(--e-secondary)" />
              <span>Add Tags</span>
            </button>
            <button
              type="button"
              disabled={selectedSharedTags.length === 0}
              onClick={() => {
                setBatchTagsDraft([])
                batchTagsMutation.reset()
                setBatchModal('remove_tags')
              }}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-sm text-(--e-ink) disabled:opacity-40 transition-colors"
            >
              <Tag className="w-3.5 h-3.5 text-(--e-secondary)" />
              <span>Remove Tags</span>
            </button>
            <button
              type="button"
              onClick={() => {
                batchDeleteMutation.reset()
                setBatchModal('delete')
              }}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-loss)/45 bg-(--e-loss-fill) text-sm text-(--e-loss) hover:border-(--e-loss) transition-colors"
            >
              <Trash2 className="w-3.5 h-3.5" />
              <span>Delete ({selectedExperiments.length})</span>
            </button>
            <button
              type="button"
              onClick={() => setSelectedIds([])}
              className="px-2.5 py-1.5 rounded-(--r-sm) text-sm text-(--e-muted) hover:text-(--e-ink) transition-colors"
            >
              Clear
            </button>
          </div>
        </div>
      )}

      {/* Full-Width Experiment Table */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        {experimentsQuery.isLoading ? (
          <div className="p-10 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
            <Loader2 className="w-4 h-4 animate-spin" />
            <span>Loading experiments...</span>
          </div>
        ) : experimentsQuery.isError ? (
          <div className="p-6 text-sm text-(--e-loss)">
            Failed to load experiments: {(experimentsQuery.error as Error).message}
          </div>
        ) : totalExperiments === 0 && !hasActiveFilters ? (
          <div className="p-12 text-center space-y-3">
            <FlaskConical className="w-7 h-7 text-(--e-muted) mx-auto" />
            <div className="text-base font-medium text-(--e-ink)">No experiments yet</div>
            <p className="text-sm text-(--e-muted) max-w-md mx-auto">
              Run a historical replay to evaluate strategy rules, equity curves, and intraday
              executions.
            </p>
            <div className="pt-1">
              <button
                type="button"
                onClick={() => {
                  setCloneSource(null)
                  setNewExpOpen(true)
                }}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
              >
                <Plus className="w-4 h-4" />
                <span>New Experiment</span>
              </button>
            </div>
          </div>
        ) : experiments.length === 0 ? (
          <div className="p-10 text-center space-y-2.5">
            <div className="text-sm text-(--e-muted)">
              {offset > 0
                ? 'No experiments on this page.'
                : 'No experiments match your current filter.'}
            </div>
            {offset > 0 ? (
              <button
                type="button"
                onClick={() => setPageOffset(0)}
                className="px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
              >
                Back to first page
              </button>
            ) : (
              hasActiveFilters && (
                <button
                  type="button"
                  onClick={resetFilters}
                  className="px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-ink) hover:border-(--e-hairline-strong) transition-colors"
                >
                  Reset filters
                </button>
              )
            )}
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm border-collapse">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                  <th className="py-3 pl-4 pr-2 font-medium w-8">
                    <input
                      type="checkbox"
                      checked={allVisibleSelected}
                      ref={(el) => {
                        if (el) el.indeterminate = someVisibleSelected
                      }}
                      onChange={toggleSelectAllVisible}
                      aria-label="Select all visible experiments"
                      className="w-4 h-4 accent-(--e-ink) cursor-pointer"
                    />
                  </th>
                  <SortHeader
                    label="Experiment"
                    field="created_at"
                    sortBy={sortBy}
                    sortDir={sortDir}
                    onSort={handleSort}
                  />
                  <th className="py-3 pr-4 font-medium">Strategy &amp; Period</th>
                  <SortHeader
                    label="Net P&L / RoMC"
                    field="romc_pct"
                    sortBy={sortBy}
                    sortDir={sortDir}
                    onSort={handleSort}
                    align="right"
                  >
                    <InfoTip term="romc" />
                  </SortHeader>
                  <SortHeader
                    label="Sharpe / RoMaD"
                    field="sharpe_ratio"
                    sortBy={sortBy}
                    sortDir={sortDir}
                    onSort={handleSort}
                    align="right"
                  >
                    <InfoTip term="romad" />
                  </SortHeader>
                  <SortHeader
                    label="Profit Factor"
                    field="profit_factor"
                    sortBy={sortBy}
                    sortDir={sortDir}
                    onSort={handleSort}
                    align="right"
                  >
                    <InfoTip term="profit_factor" />
                  </SortHeader>
                  <SortHeader
                    label="Max DD"
                    field="max_drawdown_usd"
                    sortBy={sortBy}
                    sortDir={sortDir}
                    onSort={handleSort}
                    align="right"
                  >
                    <InfoTip term="max_drawdown" />
                  </SortHeader>
                  <SortHeader
                    label="Expectancy"
                    field="expectancy"
                    sortBy={sortBy}
                    sortDir={sortDir}
                    onSort={handleSort}
                    align="right"
                  >
                    <InfoTip term="avg_ror" />
                  </SortHeader>
                  <th className="py-3 pr-4 font-medium">Status</th>
                  <th className="py-3 pl-2 pr-5 font-medium text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-(--e-hairline)">
                {experiments.map((exp) => {
                  const plPos = exp.realized_pl >= 0
                  const stratSummary = summarizeStrategies(exp)
                  const done = exp.status === 'completed'
                  const ext = Boolean(exp.has_extended_metrics)
                  const hasMargin = ext && (exp.peak_collateral ?? 0) > 0
                  const isRiskPct = exp.sizing_mode === 'risk_pct'
                  const badge = sizingBadge(exp.sizing_mode)
                  const allWins = (exp.losses ?? 0) === 0 && (exp.wins ?? 0) > 0
                  const expTags = exp.tags ?? []
                  return (
                    <tr
                      key={exp.id}
                      onClick={() => navigate(`/experiments/${exp.id}`, { state: detailNavState })}
                      className="cursor-pointer hover:bg-(--e-row-active) transition-colors"
                    >
                      <td className="py-3.5 pl-4 pr-2 w-8">
                        <input
                          type="checkbox"
                          checked={selectedIdSet.has(exp.id)}
                          onClick={(e) => e.stopPropagation()}
                          onChange={() => toggleSelect(exp.id)}
                          aria-label={`Select experiment ${exp.id}`}
                          className="w-4 h-4 accent-(--e-ink) cursor-pointer"
                        />
                      </td>
                      <td className="py-3.5 pl-2 pr-4 min-w-[220px]">
                        <Link
                          to={`/experiments/${exp.id}`}
                          state={detailNavState}
                          onClick={(e) => e.stopPropagation()}
                          className="font-medium text-(--e-ink) hover:underline block truncate max-w-xs"
                        >
                          {exp.name}
                        </Link>
                        <div className="font-mono-num text-xs text-(--e-muted) mt-0.5">
                          #{exp.id} · {exp.created_at}
                        </div>
                        {expTags.length > 0 && (
                          <div className="flex flex-wrap items-center gap-1 mt-1.5">
                            {expTags.map((tag) => {
                              const active = selectedTags.includes(tag)
                              return (
                                <button
                                  key={tag}
                                  type="button"
                                  onClick={(e) => {
                                    e.stopPropagation()
                                    toggleTagFilter(tag)
                                  }}
                                  className={`px-1.5 py-0 rounded-(--r-sm) border text-xs font-mono-num transition-colors ${
                                    active
                                      ? 'bg-(--e-btn-bg) text-(--e-btn-text) border-(--e-btn-bg)'
                                      : 'border-(--e-hairline) bg-(--e-canvas) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong)'
                                  }`}
                                  title={
                                    active ? `Remove tag filter "${tag}"` : `Filter by tag "${tag}"`
                                  }
                                >
                                  {tag}
                                </button>
                              )
                            })}
                          </div>
                        )}
                      </td>

                      <td className="py-3.5 pr-4 whitespace-nowrap">
                        <div className="font-mono-num text-(--e-ink) flex items-center gap-2">
                          <span>{stratSummary.symbols}</span>
                          {badge && (
                            <span className="px-1.5 rounded-(--r-sm) border border-(--e-hairline) text-xs text-(--e-secondary)">
                              {badge}
                            </span>
                          )}
                        </div>
                        <div className="text-xs text-(--e-muted) mt-0.5">{stratSummary.detail}</div>
                        <div className="font-mono-num text-xs text-(--e-muted) mt-0.5">
                          {exp.from_date} → {exp.to_date}
                        </div>
                      </td>

                      <td className="py-3.5 pr-4 font-mono-num text-right whitespace-nowrap">
                        {done ? (
                          <>
                            <div className={plPos ? 'text-(--e-profit)' : 'text-(--e-loss)'}>
                              {fmtUsd(exp.realized_pl)}
                            </div>
                            <div className="text-xs text-(--e-muted) mt-0.5">
                              {hasMargin && !isRiskPct
                                ? `RoMC ${fmtSignedPct(exp.romc_pct ?? 0, 0)} · Peak ${formatCurrency(exp.peak_collateral ?? 0)}`
                                : `Acct ${fmtSignedPct(exp.total_return_pct, 2)}`}
                            </div>
                          </>
                        ) : (
                          <span className="text-(--e-muted)">—</span>
                        )}
                      </td>

                      <td className="py-3.5 pr-4 font-mono-num text-right whitespace-nowrap">
                        {done && ext ? (
                          <>
                            <div className="text-(--e-ink)">
                              {(exp.sharpe_ratio ?? 0).toFixed(2)}
                            </div>
                            <div className="text-xs text-(--e-muted) mt-0.5">
                              RoMaD {(exp.romad ?? 0).toFixed(1)}x
                            </div>
                          </>
                        ) : (
                          <span className="text-(--e-muted)">—</span>
                        )}
                      </td>

                      <td className="py-3.5 pr-4 font-mono-num text-right whitespace-nowrap">
                        {done && ext ? (
                          <>
                            <div className="text-(--e-ink)">
                              {allWins ? '∞' : (exp.profit_factor ?? 0).toFixed(2)}
                            </div>
                            <div className="text-xs text-(--e-muted) mt-0.5">
                              {((exp.win_rate ?? 0) * 100).toFixed(1)}% · {exp.closed_trades ?? 0}{' '}
                              trades
                            </div>
                          </>
                        ) : done ? (
                          <div className="text-xs text-(--e-muted)">{exp.orders_filled} fills</div>
                        ) : (
                          <span className="text-(--e-muted)">—</span>
                        )}
                      </td>

                      <td className="py-3.5 pr-4 font-mono-num text-right whitespace-nowrap">
                        {done && ext ? (
                          <>
                            <div className="text-(--e-loss)">
                              -{formatCurrency(exp.max_drawdown_usd ?? 0)}
                            </div>
                            <div className="text-xs text-(--e-muted) mt-0.5">
                              {hasMargin && !isRiskPct
                                ? `-${(exp.max_dd_margin_pct ?? 0).toFixed(1)}% margin`
                                : `-${exp.max_drawdown_pct.toFixed(2)}% acct`}
                            </div>
                          </>
                        ) : done ? (
                          <span className="text-(--e-secondary)">
                            -{exp.max_drawdown_pct.toFixed(2)}%
                          </span>
                        ) : (
                          <span className="text-(--e-muted)">—</span>
                        )}
                      </td>

                      <td className="py-3.5 pr-4 font-mono-num text-right whitespace-nowrap">
                        {done && ext ? (
                          <>
                            <div
                              className={
                                (exp.expectancy ?? 0) >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
                              }
                            >
                              {fmtUsd(exp.expectancy ?? 0)} / trade
                            </div>
                            <div className="text-xs text-(--e-muted) mt-0.5">
                              RoR {fmtSignedPct(exp.avg_ror_pct ?? 0, 1)}
                            </div>
                          </>
                        ) : (
                          <span className="text-(--e-muted)">—</span>
                        )}
                      </td>

                      <td className="py-3.5 pr-4 whitespace-nowrap">
                        <div className="flex flex-col gap-1.5 min-w-[132px]">
                          <span
                            className={`inline-flex items-center gap-1 self-start px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${statusBadgeClass(
                              exp.status,
                            )}`}
                          >
                            {exp.status === 'running' && (
                              <Loader2 className="w-3 h-3 animate-spin" />
                            )}
                            {exp.status === 'queued' && <Clock className="w-3 h-3" />}
                            {exp.status}
                          </span>
                          {exp.status === 'running' && (
                            <div className="space-y-1">
                              <div
                                className="h-1.5 w-full rounded-(--r-sm) border border-(--e-hairline) bg-(--e-subtle) overflow-hidden"
                                role="progressbar"
                                aria-valuenow={Math.round(exp.progress_pct ?? 0)}
                                aria-valuemin={0}
                                aria-valuemax={100}
                              >
                                <div
                                  className="h-full bg-(--e-ink) transition-[width] duration-300"
                                  style={{
                                    width: `${Math.min(100, Math.max(0, exp.progress_pct ?? 0))}%`,
                                  }}
                                />
                              </div>
                              <div className="font-mono-num text-xs text-(--e-muted)">
                                {exp.total_days && exp.total_days > 0
                                  ? `${Math.round(exp.progress_pct ?? 0)}% · ${exp.completed_days ?? 0}/${exp.total_days}d`
                                  : 'Starting…'}
                              </div>
                            </div>
                          )}
                          {done && (
                            <div className="font-mono-num text-xs text-(--e-muted)">
                              {formatDuration(exp.elapsed_ms)}
                            </div>
                          )}
                        </div>
                      </td>

                      <td className="py-3.5 pl-2 pr-5 text-right whitespace-nowrap">
                        <div className="inline-flex items-center gap-1">
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation()
                              setCloneSource(exp)
                              setNewExpOpen(true)
                            }}
                            className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                            title="Clone & re-run"
                          >
                            <Copy className="w-3.5 h-3.5" />
                          </button>
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation()
                              deleteMutation.mutate(exp.id)
                            }}
                            className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) transition-colors"
                            title="Delete experiment"
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
            {(totalExperiments > PAGE_SIZE || offset > 0) && (
              <div className="px-4 pb-3">
                <PaginationBar
                  total={totalExperiments}
                  limit={PAGE_SIZE}
                  offset={offset}
                  hasMore={offset + experiments.length < totalExperiments}
                  itemLabel="experiments"
                  onOffsetChange={setPageOffset}
                />
              </div>
            )}
          </div>
        )}
      </div>

      {/* Batch Add Tags Modal */}
      {batchModal === 'add_tags' && (
        <Modal
          title="Add Tags to Selected Experiments"
          subtitle={`Applies to ${selectedExperiments.length} selected ${selectedExperiments.length === 1 ? 'experiment' : 'experiments'}. Existing tags on each experiment are kept.`}
          maxWidthClass="max-w-lg"
          onClose={() => setBatchModal(null)}
        >
          <div className="p-6 space-y-5">
            <TagInput
              tags={batchTagsDraft}
              onChange={setBatchTagsDraft}
              suggestions={allTags}
              placeholder="Enter tags to add (Enter or comma)..."
            />
            {batchTagsMutation.isError && (
              <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2 text-sm text-(--e-loss)">
                {(batchTagsMutation.error as Error).message}
              </div>
            )}
            <div className="flex items-center justify-end gap-2 pt-2 border-t border-(--e-hairline)">
              <button
                type="button"
                onClick={() => setBatchModal(null)}
                className="px-3.5 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-secondary) hover:text-(--e-ink)"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={batchTagsMutation.isPending || batchTagsDraft.length === 0}
                onClick={() =>
                  batchTagsMutation.mutate({
                    ids: selectedExperiments.map((e) => e.id),
                    add_tags: batchTagsDraft,
                  })
                }
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium disabled:opacity-50"
              >
                {batchTagsMutation.isPending && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                <span>Add Tags</span>
              </button>
            </div>
          </div>
        </Modal>
      )}

      {/* Batch Remove Tags Modal */}
      {batchModal === 'remove_tags' && (
        <Modal
          title="Remove Tags from Selected Experiments"
          subtitle={`Select one or more tags to remove across ${selectedExperiments.length} selected ${selectedExperiments.length === 1 ? 'experiment' : 'experiments'}.`}
          maxWidthClass="max-w-lg"
          onClose={() => setBatchModal(null)}
        >
          <div className="p-6 space-y-5">
            {selectedSharedTags.length > 0 && (
              <div className="space-y-2">
                <div className="text-xs text-(--e-muted)">
                  Tags present on selected experiments (click to mark for removal):
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {selectedSharedTags.map((item) => {
                    const marked = batchTagsDraft.includes(item.tag)
                    return (
                      <button
                        key={item.tag}
                        type="button"
                        onClick={() =>
                          setBatchTagsDraft((prev) =>
                            prev.includes(item.tag)
                              ? prev.filter((t) => t !== item.tag)
                              : [...prev, item.tag].sort(),
                          )
                        }
                        className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) border text-xs font-mono-num transition-colors ${
                          marked
                            ? 'border-(--e-loss)/50 bg-(--e-loss-fill) text-(--e-loss) font-medium'
                            : 'border-(--e-hairline) bg-(--e-canvas) text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong)'
                        }`}
                      >
                        <span>{item.tag}</span>
                        <span className="opacity-75">
                          {item.count}/{selectedExperiments.length}
                        </span>
                      </button>
                    )
                  })}
                </div>
              </div>
            )}

            <TagInput
              tags={batchTagsDraft}
              onChange={setBatchTagsDraft}
              placeholder="Or type tags to remove..."
            />

            {batchTagsMutation.isError && (
              <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2 text-sm text-(--e-loss)">
                {(batchTagsMutation.error as Error).message}
              </div>
            )}
            <div className="flex items-center justify-end gap-2 pt-2 border-t border-(--e-hairline)">
              <button
                type="button"
                onClick={() => setBatchModal(null)}
                className="px-3.5 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-secondary) hover:text-(--e-ink)"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={batchTagsMutation.isPending || batchTagsDraft.length === 0}
                onClick={() =>
                  batchTagsMutation.mutate({
                    ids: selectedExperiments.map((e) => e.id),
                    remove_tags: batchTagsDraft,
                  })
                }
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium disabled:opacity-50"
              >
                {batchTagsMutation.isPending && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                <span>Remove Tags</span>
              </button>
            </div>
          </div>
        </Modal>
      )}

      {/* Batch Delete Confirmation Modal */}
      {batchModal === 'delete' && (
        <Modal
          title={`Delete ${selectedExperiments.length} ${selectedExperiments.length === 1 ? 'Experiment' : 'Experiments'}?`}
          subtitle="This permanently deletes the selected experiments and their simulated orders, signals, ledger, and equity curves. Saved portfolios are snapshotted and unaffected."
          maxWidthClass="max-w-lg"
          onClose={() => setBatchModal(null)}
        >
          <div className="p-6 space-y-4">
            {selectedActiveCount > 0 && (
              <div className="rounded-(--r-sm) border border-(--e-caution)/40 bg-(--e-caution-fill) px-3.5 py-2.5 text-sm text-(--e-caution)">
                {selectedActiveCount} selected{' '}
                {selectedActiveCount === 1 ? 'experiment is' : 'experiments are'} currently running
                or queued and will be canceled before deletion.
              </div>
            )}

            <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) divide-y divide-(--e-hairline) text-sm">
              {selectedExperiments.slice(0, 5).map((exp) => (
                <div
                  key={exp.id}
                  className="flex items-center justify-between gap-2 px-3 py-2 min-w-0"
                >
                  <span className="truncate text-(--e-ink)">
                    <span className="font-mono-num text-(--e-muted) mr-1.5">#{exp.id}</span>
                    {exp.name}
                  </span>
                  <span className="font-mono-num text-xs uppercase text-(--e-muted) shrink-0">
                    {exp.status}
                  </span>
                </div>
              ))}
              {selectedExperiments.length > 5 && (
                <div className="px-3 py-2 text-xs text-(--e-muted) font-mono-num">
                  +{selectedExperiments.length - 5} more experiments
                </div>
              )}
            </div>

            {batchDeleteMutation.isError && (
              <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2 text-sm text-(--e-loss)">
                {(batchDeleteMutation.error as Error).message}
              </div>
            )}

            <div className="flex items-center justify-end gap-2 pt-2 border-t border-(--e-hairline)">
              <button
                type="button"
                onClick={() => setBatchModal(null)}
                className="px-3.5 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-secondary) hover:text-(--e-ink)"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={batchDeleteMutation.isPending}
                onClick={() => batchDeleteMutation.mutate(selectedExperiments.map((e) => e.id))}
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) border border-(--e-loss) bg-(--e-loss-fill) text-(--e-loss) text-sm font-medium hover:opacity-90 disabled:opacity-50"
              >
                {batchDeleteMutation.isPending && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                <span>Delete {selectedExperiments.length}</span>
              </button>
            </div>
          </div>
        </Modal>
      )}

      {newExpOpen && (
        <NewExperimentModal
          initialExperiment={cloneSource}
          onCreated={(exp) => navigate(`/experiments/${exp.id}`)}
          onClose={() => setNewExpOpen(false)}
        />
      )}
    </div>
  )
}
