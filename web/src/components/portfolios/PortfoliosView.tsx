import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  GitCompareArrows,
  Layers,
  Loader2,
  Plus,
  Trash2,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useLocation, useNavigate, useSearchParams } from 'react-router'
import { api, type PortfolioListSortBy } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { mergeSearchParams, parseEnumParam, saveListSearch } from '../../lib/routing'
import { InfoTip } from '../ui/InfoTip'
import { NewPortfolioModal } from './NewPortfolioModal'
import { PortfolioComparePanel } from './PortfolioComparePanel'

function fmtOptNum(v: number | null | undefined, digits = 2): string {
  if (v === null || v === undefined || !Number.isFinite(v)) return '—'
  return v.toFixed(digits)
}

function allocationLabel(mode: string | undefined): string {
  switch (mode) {
    case 'margin_normalized':
      return 'Margin-Normalized'
    case 'lot_multipliers':
      return 'Lot Multipliers'
    default:
      return 'Account Equity'
  }
}

function fmtSignedPct(v: number | null | undefined): string {
  if (v === null || v === undefined || !Number.isFinite(v)) return '—'
  return `${v >= 0 ? '+' : ''}${v.toFixed(2)}%`
}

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

export function PortfoliosView() {
  const navigate = useNavigate()
  const location = useLocation()
  const [searchParams, setSearchParams] = useSearchParams()
  const queryClient = useQueryClient()

  const [selectedIds, setSelectedIds] = useState<number[]>([])
  const [comparing, setComparing] = useState(false)
  const [createOpen, setCreateOpen] = useState(false)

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
      setSelectedIds((prev) => prev.filter((x) => x !== id))
      queryClient.invalidateQueries({ queryKey: queryKeys.portfolios })
    },
  })

  const portfolios = portfoliosQuery.data ?? []

  const selectedPortfolios = useMemo(
    () => portfolios.filter((p) => selectedIds.includes(p.id)),
    [portfolios, selectedIds],
  )

  const toggleSelect = (id: number) => {
    setSelectedIds((prev) => {
      if (prev.includes(id)) return prev.filter((x) => x !== id)
      if (prev.length >= 10) return prev
      return [...prev, id]
    })
  }

  if (comparing && selectedPortfolios.length >= 2) {
    return (
      <PortfolioComparePanel
        portfolios={selectedPortfolios}
        onBack={() => setComparing(false)}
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
          {selectedIds.length >= 2 && (
            <button
              type="button"
              onClick={() => setComparing(true)}
              className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) border border-(--e-ink) bg-(--e-row-active) text-sm font-medium text-(--e-ink) transition-colors"
            >
              <GitCompareArrows className="w-4 h-4" />
              Compare Selected ({selectedIds.length})
            </button>
          )}
          <button
            type="button"
            onClick={() => setCreateOpen(true)}
            className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
          >
            <Plus className="w-4 h-4" />
            New Portfolio
          </button>
        </div>
      </div>

      {/* List */}
      {portfoliosQuery.isLoading ? (
        <div className="py-16 flex items-center justify-center gap-2 text-sm text-(--e-muted)">
          <Loader2 className="w-4 h-4 animate-spin" /> Loading portfolios…
        </div>
      ) : portfolios.length === 0 ? (
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-10 text-center space-y-3">
          <Layers className="w-7 h-7 text-(--e-muted) mx-auto" />
          <div className="text-base font-medium text-(--e-ink)">No saved portfolios yet</div>
          <p className="text-sm text-(--e-secondary) max-w-md mx-auto">
            Combine 2 to 10 completed backtest experiments into an immutable portfolio record to
            evaluate Beta/Alpha, risk contribution, and compare portfolio allocations side-by-side.
          </p>
          <button
            type="button"
            onClick={() => setCreateOpen(true)}
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium"
          >
            <Plus className="w-4 h-4" />
            Create First Portfolio
          </button>
        </div>
      ) : (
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
                        onClick={(e) => e.stopPropagation()}
                        onChange={() => toggleSelect(p.id)}
                        aria-label={`Select portfolio ${p.name}`}
                        className="rounded-(--r-sm) accent-(--e-ink)"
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
                          {p.weighting_mode} · {p.date_alignment}
                        </span>
                        {p.constituents.slice(0, 3).map((c) => (
                          <span
                            key={c.experiment_id}
                            className="px-1.5 py-0.2 rounded-(--r-sm) border border-(--e-hairline) font-mono-num text-(--e-secondary)"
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
                      {fmtSignedPct(s.total_return_pct)}
                    </td>
                    <td className="px-3 py-3 text-right font-mono-num text-(--e-ink)">
                      {fmtSignedPct(s.annualized_return_pct)}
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
                      {bm?.available ? fmtOptNum(bm.beta, 2) : '—'}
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
                      {bm?.available ? fmtSignedPct(bm.alpha_pct) : '—'}
                    </td>
                    <td className="px-3 py-3 text-right">
                      <button
                        type="button"
                        disabled={deleteMutation.isPending}
                        onClick={(e) => {
                          e.stopPropagation()
                          if (window.confirm(`Delete saved portfolio #${p.id} (${p.name})?`)) {
                            deleteMutation.mutate(p.id)
                          }
                        }}
                        title="Delete portfolio"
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
