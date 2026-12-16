import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  GitCompareArrows,
  Layers,
  Plus,
  Trash2,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useLocation, useNavigate, useSearchParams } from 'react-router'
import { api, type PortfolioListItem, type PortfolioListSortBy } from '../../lib/api'
import { formatOptNum } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { mergeSearchParams, parseEnumParam, saveListSearch } from '../../lib/routing'
import { ConfirmModal } from '../ui/ConfirmModal'
import { BTN_PRIMARY_CLASS } from '../ui/formStyles'
import { InfoTip } from '../ui/InfoTip'
import { StatePanel } from '../ui/StatePanel'
import { NewPortfolioModal } from './NewPortfolioModal'
import { PortfolioComparePanel } from './PortfolioComparePanel'
import { alignmentLabel, allocationLabel, formatPctPoints, weightingLabel } from './portfolioLabels'

const MAX_COMPARE_PORTFOLIOS = 10

const PORTFOLIO_SORT_FIELDS: readonly PortfolioListSortBy[] = [
  'created_at',
  'sharpe_ratio',
  'total_return_pct',
  'annualized_return_pct',
  'max_drawdown_pct',
  'calmar_ratio',
  'romad',
  'alpha_pct',
  'beta',
]
const SORT_DIRS = ['asc', 'desc'] as const

function defaultPortfolioSortDir(field: PortfolioListSortBy): 'asc' | 'desc' {
  return field === 'max_drawdown_pct' ? 'asc' : 'desc'
}

function parseSelectedIds(raw: string | null): number[] {
  if (!raw) return []
  const seen = new Set<number>()
  const out: number[] = []
  for (const part of raw.split(',')) {
    const n = Number(part.trim())
    if (Number.isInteger(n) && n > 0 && !seen.has(n)) {
      seen.add(n)
      out.push(n)
      if (out.length >= MAX_COMPARE_PORTFOLIOS) break
    }
  }
  return out
}

export function PortfoliosView() {
  const navigate = useNavigate()
  const location = useLocation()
  const [searchParams, setSearchParams] = useSearchParams()
  const queryClient = useQueryClient()

  const [createOpen, setCreateOpen] = useState(false)
  const [confirmDeleteTarget, setConfirmDeleteTarget] = useState<PortfolioListItem | null>(null)

  const selectedIds = useMemo(() => parseSelectedIds(searchParams.get('selected')), [searchParams])
  const comparing = searchParams.get('compare') === '1'

  const sortBy = parseEnumParam<PortfolioListSortBy>(
    searchParams.get('sort'),
    PORTFOLIO_SORT_FIELDS,
    'created_at',
  )
  const sortDir = parseEnumParam<'asc' | 'desc'>(
    searchParams.get('dir'),
    SORT_DIRS,
    defaultPortfolioSortDir(sortBy),
  )

  useEffect(() => {
    saveListSearch('portfolios', location.search)
  }, [location.search])

  const detailNavState = useMemo(
    () => ({ from: `${location.pathname}${location.search}` }),
    [location.pathname, location.search],
  )

  const listParams = { sort_by: sortBy, sort_dir: sortDir, limit: 100 }
  const portfoliosQuery = useQuery({
    queryKey: queryKeys.portfoliosList(listParams),
    queryFn: () => api.listPortfolios(listParams),
    placeholderData: (prev) => prev,
  })

  const updateSelectionParams = (nextIds: number[], nextComparing?: boolean) => {
    const clamped = nextIds.slice(0, MAX_COMPARE_PORTFOLIOS)
    const effectiveComparing = nextComparing ?? comparing
    setSearchParams(
      (prev) =>
        mergeSearchParams(prev, {
          selected: clamped.length > 0 ? clamped.join(',') : null,
          compare: effectiveComparing && clamped.length >= 2 ? '1' : null,
        }),
      { replace: true },
    )
  }

  const handleSort = (field: PortfolioListSortBy) => {
    const nextDir =
      field === sortBy ? (sortDir === 'desc' ? 'asc' : 'desc') : defaultPortfolioSortDir(field)
    setSearchParams(
      (prev) =>
        mergeSearchParams(prev, {
          sort: field === 'created_at' ? null : field,
          dir: nextDir === defaultPortfolioSortDir(field) ? null : nextDir,
        }),
      { replace: true },
    )
  }

  const sortTh = (
    label: string,
    field: PortfolioListSortBy,
    align: 'left' | 'right' = 'right',
    extra?: React.ReactNode,
  ) => {
    const active = sortBy === field
    const Icon = !active ? ArrowUpDown : sortDir === 'asc' ? ArrowUp : ArrowDown
    return (
      <th
        className={`px-3 py-2.5 font-medium ${align === 'right' ? 'text-right' : 'text-left'}`}
        aria-sort={active ? (sortDir === 'asc' ? 'ascending' : 'descending') : 'none'}
      >
        <span
          className={`inline-flex items-center gap-1 ${align === 'right' ? 'justify-end' : ''}`}
        >
          <button
            type="button"
            onClick={() => handleSort(field)}
            className={`inline-flex items-center gap-1 hover:text-(--e-ink) transition-colors ${
              active ? 'text-(--e-ink)' : ''
            }`}
          >
            {label}
            <Icon className="w-3 h-3" />
          </button>
          {extra}
        </span>
      </th>
    )
  }

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.deletePortfolio(id),
    onSuccess: (_data, id) => {
      setConfirmDeleteTarget(null)
      if (selectedIds.includes(id)) {
        updateSelectionParams(selectedIds.filter((x) => x !== id))
      }
      queryClient.invalidateQueries({ queryKey: queryKeys.portfolios })
    },
  })

  const portfolios = portfoliosQuery.data ?? []

  const selectedPortfolios = useMemo(
    () => portfolios.filter((p) => selectedIds.includes(p.id)),
    [portfolios, selectedIds],
  )

  const atCap = selectedIds.length >= MAX_COMPARE_PORTFOLIOS

  const toggleSelect = (id: number) => {
    if (selectedIds.includes(id)) {
      updateSelectionParams(selectedIds.filter((x) => x !== id))
      return
    }
    if (selectedIds.length >= MAX_COMPARE_PORTFOLIOS) return
    updateSelectionParams([...selectedIds, id])
  }

  if (comparing && selectedPortfolios.length >= 2) {
    return (
      <PortfolioComparePanel
        portfolios={selectedPortfolios}
        onBack={() => updateSelectionParams(selectedIds, false)}
        onOpenPortfolio={(id) => navigate(`/portfolios/${id}`, { state: detailNavState })}
      />
    )
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-end justify-between gap-4 border-b border-(--e-hairline) pb-4">
        <div>
          <h1 className="font-serif-editorial text-2xl sm:text-3xl text-(--e-ink)">Portfolios</h1>
          <p className="text-sm text-(--e-secondary) mt-1">
            Immutable saved strategy combinations with benchmark Beta, Alpha, risk contribution, and
            portfolio-to-portfolio comparison.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {selectedIds.length > 0 && (
            <span className="text-xs font-mono-num text-(--e-muted) px-1">
              {selectedIds.length} / {MAX_COMPARE_PORTFOLIOS} selected
              {atCap ? ' (max)' : ''}
            </span>
          )}
          {selectedIds.length >= 2 && (
            <button
              type="button"
              onClick={() => updateSelectionParams(selectedIds, true)}
              className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) border border-(--e-ink) bg-(--e-row-active) text-sm font-medium text-(--e-ink) transition-colors"
            >
              <GitCompareArrows className="w-4 h-4" />
              Compare Selected ({selectedIds.length})
            </button>
          )}
          <button type="button" onClick={() => setCreateOpen(true)} className={BTN_PRIMARY_CLASS}>
            <Plus className="w-4 h-4" />
            New Portfolio
          </button>
        </div>
      </div>

      {portfoliosQuery.isError && (
        <StatePanel
          kind="error"
          title="Failed to load portfolios"
          error={portfoliosQuery.error}
          onRetry={() => portfoliosQuery.refetch()}
        />
      )}

      {/* List */}
      {portfoliosQuery.isLoading ? (
        <StatePanel kind="loading" message="Loading portfolios…" />
      ) : portfolios.length === 0 && !portfoliosQuery.isError ? (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-10 text-center space-y-3">
          <Layers className="w-7 h-7 text-(--e-muted) mx-auto" />
          <div className="text-base font-medium text-(--e-ink)">No saved portfolios yet</div>
          <p className="text-sm text-(--e-secondary) max-w-md mx-auto">
            Combine 2 to 10 completed backtest experiments into an immutable portfolio record to
            evaluate Beta/Alpha, risk contribution, and compare portfolio allocations side-by-side.
          </p>
          <button type="button" onClick={() => setCreateOpen(true)} className={BTN_PRIMARY_CLASS}>
            <Plus className="w-4 h-4" />
            Create First Portfolio
          </button>
        </div>
      ) : portfolios.length > 0 ? (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) overflow-x-auto">
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                <th className="w-10 px-3 py-2.5 text-center">
                  <span className="sr-only">Select</span>
                </th>
                {sortTh('Portfolio', 'created_at', 'left')}
                <th className="text-left px-3 py-2.5 font-medium">Window</th>
                {sortTh('Return', 'total_return_pct')}
                {sortTh('CAGR', 'annualized_return_pct')}
                {sortTh('Max DD', 'max_drawdown_pct')}
                {sortTh('Sharpe / RoMaD', 'sharpe_ratio', 'right', <InfoTip term="romad" />)}
                {sortTh('Beta', 'beta', 'right', <InfoTip term="beta" />)}
                {sortTh('Alpha', 'alpha_pct', 'right', <InfoTip term="alpha" />)}
                <th className="w-12 px-3 py-2.5 text-right">
                  <span className="sr-only">Actions</span>
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-(--e-hairline)">
              {portfolios.map((p) => {
                const checked = selectedIds.includes(p.id)
                const checkDisabled = !checked && atCap
                const s = p.summary
                const bm = s.benchmark
                return (
                  <tr
                    key={p.id}
                    onClick={() => navigate(`/portfolios/${p.id}`, { state: detailNavState })}
                    className={`cursor-pointer transition-colors ${
                      checked ? 'bg-(--e-row-active)' : 'hover:bg-(--e-row-active)'
                    }`}
                  >
                    <td className="px-3 py-3 text-center">
                      <input
                        type="checkbox"
                        checked={checked}
                        disabled={checkDisabled}
                        onClick={(e) => e.stopPropagation()}
                        onChange={() => toggleSelect(p.id)}
                        title={
                          checkDisabled
                            ? `Maximum of ${MAX_COMPARE_PORTFOLIOS} portfolios can be compared`
                            : undefined
                        }
                        aria-label={`Select portfolio ${p.name}`}
                        className="rounded-(--r-sm) accent-(--e-ink) disabled:opacity-40 disabled:cursor-not-allowed"
                      />
                    </td>
                    <td className="px-3 py-3">
                      <div className="font-medium text-(--e-ink)">
                        <span className="font-mono-num text-(--e-muted) mr-1">#{p.id}</span>
                        {p.name}
                      </div>
                      <div className="text-xs text-(--e-muted) mt-0.5 flex flex-wrap items-center gap-1.5">
                        <span className="font-mono-num">
                          {p.constituent_count} runs · {allocationLabel(p.allocation_mode)} ·{' '}
                          {weightingLabel(p.weighting_mode)} · {alignmentLabel(p.date_alignment)}
                        </span>
                        {p.constituents.slice(0, 3).map((c) => (
                          <span
                            key={c.experiment_id}
                            className="px-1.5 py-0.5 rounded-(--r-sm) border border-(--e-hairline) font-mono-num text-(--e-secondary)"
                          >
                            #{c.experiment_id} {(c.weight * 100).toFixed(0)}%
                          </span>
                        ))}
                        {p.constituents.length > 3 && (
                          <span className="font-mono-num">+{p.constituents.length - 3}</span>
                        )}
                      </div>
                    </td>
                    <td className="px-3 py-3 font-mono-num text-xs text-(--e-secondary) whitespace-nowrap">
                      <div>
                        {p.from_date} → {p.to_date}
                      </div>
                      <div className="text-(--e-muted)">
                        {s.trading_days}d · vs {p.benchmark_symbol}
                      </div>
                    </td>
                    <td
                      className={`px-3 py-3 text-right font-mono-num ${
                        s.total_return_pct >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'
                      }`}
                    >
                      {formatPctPoints(s.total_return_pct)}
                    </td>
                    <td className="px-3 py-3 text-right font-mono-num text-(--e-ink)">
                      {formatPctPoints(s.annualized_return_pct)}
                    </td>
                    <td className="px-3 py-3 text-right font-mono-num text-(--e-loss)">
                      −{s.max_drawdown_pct.toFixed(2)}%
                    </td>
                    <td className="px-3 py-3 text-right font-mono-num text-(--e-ink)">
                      <div>{s.sharpe_ratio.toFixed(2)}</div>
                      <div className="text-xs text-(--e-muted)">
                        RoMaD {(s.romad ?? 0).toFixed(1)}x
                      </div>
                    </td>
                    <td className="px-3 py-3 text-right font-mono-num text-(--e-ink)">
                      {bm?.available ? formatOptNum(bm.beta, 2) : '—'}
                    </td>
                    <td
                      className={`px-3 py-3 text-right font-mono-num ${
                        bm?.available && (bm.alpha_pct ?? 0) >= 0
                          ? 'text-(--e-profit)'
                          : bm?.available
                            ? 'text-(--e-loss)'
                            : 'text-(--e-muted)'
                      }`}
                    >
                      {bm?.available ? formatPctPoints(bm.alpha_pct) : '—'}
                    </td>
                    <td className="px-3 py-3 text-right">
                      <button
                        type="button"
                        disabled={deleteMutation.isPending}
                        onClick={(e) => {
                          e.stopPropagation()
                          deleteMutation.reset()
                          setConfirmDeleteTarget(p)
                        }}
                        title="Delete portfolio"
                        aria-label={`Delete portfolio ${p.name}`}
                        className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) transition-colors"
                      >
                        <Trash2 className="w-4 h-4" />
                      </button>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      ) : null}

      {confirmDeleteTarget && (
        <ConfirmModal
          title="Delete Saved Portfolio"
          description={
            <>
              Permanently delete saved portfolio{' '}
              <span className="font-mono-num text-(--e-ink)">#{confirmDeleteTarget.id}</span> (
              <span className="text-(--e-ink) font-medium">{confirmDeleteTarget.name}</span>)? The
              underlying backtest experiments will not be affected.
            </>
          }
          confirmLabel="Delete Portfolio"
          tone="danger"
          isPending={deleteMutation.isPending}
          error={
            deleteMutation.error instanceof Error
              ? deleteMutation.error.message
              : deleteMutation.error
                ? String(deleteMutation.error)
                : null
          }
          onConfirm={() => deleteMutation.mutate(confirmDeleteTarget.id)}
          onClose={() => {
            deleteMutation.reset()
            setConfirmDeleteTarget(null)
          }}
        />
      )}

      {createOpen && (
        <NewPortfolioModal
          onClose={() => setCreateOpen(false)}
          onCreated={(created) => {
            setCreateOpen(false)
            navigate(`/portfolios/${created.id}`)
          }}
        />
      )}
    </div>
  )
}
