import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, Loader2, Pencil, Rocket, Tag, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { api, type UpdateExperimentPayload } from '../../lib/api'
import { formatCurrency, statusBadgeClass } from '../../lib/format'
import type { GlossaryKey } from '../../lib/glossary'
import { queryKeys } from '../../lib/queryKeys'
import {
  mergeSearchParams,
  parseEnumParam,
  parsePositiveInt,
  resolveParentListTo,
} from '../../lib/routing'
import { AttachStrategyModal } from '../accounts/AttachStrategyModal'
import { DetailTopBar } from '../ui/DetailTopBar'
import { InfoTip } from '../ui/InfoTip'
import { EquityDrawdownChart } from './EquityDrawdownChart'
import { ExperimentOverviewCharts, formatHoldMinutes } from './ExperimentOverviewCharts'
import {
  ExperimentConfigSnapshot,
  ExperimentLedgerTable,
  ExperimentOrdersTable,
  ExperimentSignalsTable,
} from './ExperimentTables'
import { ExperimentTimeline, type TimelineFilter, type TimelineSortBy } from './ExperimentTimeline'
import { NewExperimentModal } from './NewExperimentModal'
import { TagInput } from './TagInput'

const DETAIL_TABS = ['timeline', 'orders', 'ledger', 'signals'] as const
type DetailTab = (typeof DETAIL_TABS)[number]
const PAGE_SIZE = 50

export function ExperimentDetailView() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const location = useLocation()
  const parentTo = resolveParentListTo('/experiments', location.state, 'experiments')
  const { experimentId: experimentIdParam } = useParams<{ experimentId: string }>()
  const expId = parsePositiveInt(experimentIdParam)
  const [searchParams, setSearchParams] = useSearchParams()
  const detailTab = parseEnumParam<DetailTab>(searchParams.get('tab'), DETAIL_TABS, 'timeline')
  const [basisOverride, setBasisOverride] = useState<'margin' | 'account' | null>(null)
  const [cloneOpen, setCloneOpen] = useState(false)
  const [deployOpen, setDeployOpen] = useState(false)
  const [focusedTradeGroupId, setFocusedTradeGroupId] = useState<number | null>(null)
  const [editingName, setEditingName] = useState(false)
  const [nameDraft, setNameDraft] = useState('')
  const [editingTags, setEditingTags] = useState(false)
  const [tagsDraft, setTagsDraft] = useState<string[]>([])

  // Backend filter/sort/pagination state per tab (50 rows/page)
  const [timelineFilter, setTimelineFilter] = useState<TimelineFilter>('all')
  const [timelineSortBy, setTimelineSortBy] = useState<TimelineSortBy>('time')
  const [timelineSortDir, setTimelineSortDir] = useState<'asc' | 'desc'>('asc')
  const [timelineOffset, setTimelineOffset] = useState(0)

  const [ordersStatus, setOrdersStatus] = useState('all')
  const [ordersSortDir, setOrdersSortDir] = useState<'asc' | 'desc'>('desc')
  const [ordersOffset, setOrdersOffset] = useState(0)

  const [signalsSortBy, setSignalsSortBy] = useState<'time' | 'annual_return' | 'net_credit'>(
    'time',
  )
  const [signalsSortDir, setSignalsSortDir] = useState<'asc' | 'desc'>('desc')
  const [signalsOffset, setSignalsOffset] = useState(0)

  const [ledgerEventType, setLedgerEventType] = useState('all')
  const [ledgerSortDir, setLedgerSortDir] = useState<'asc' | 'desc'>('asc')
  const [ledgerOffset, setLedgerOffset] = useState(0)

  const setDetailTab = (tab: DetailTab) => {
    setSearchParams((prev) => mergeSearchParams(prev, { tab: tab === 'timeline' ? null : tab }), {
      replace: true,
      state: location.state,
    })
  }

  const expQuery = useQuery({
    queryKey: queryKeys.experiment(expId ?? 0),
    queryFn: () => api.getExperiment(expId as number),
    enabled: expId !== null,
  })
  const allTagsQuery = useQuery({
    queryKey: queryKeys.experimentTags,
    queryFn: api.getExperimentTags,
    enabled: editingTags,
  })

  const experiment = expQuery.data ?? null
  const expCompleted = Boolean(expId && experiment?.status === 'completed')

  // Static overview query (KPI summary + Trade-by-Trade P&L + Exit Attribution charts).
  // Decoupled from table pagination/filtering so overview charts never reload or flicker.
  const overviewParams = {
    limit: 1,
    offset: 0,
    include_chart_trades: true,
  }
  const overviewQuery = useQuery({
    queryKey: queryKeys.experimentTimeline(expId ?? undefined, experiment?.status, overviewParams),
    queryFn: () => api.getExperimentTimeline(expId as number, overviewParams),
    enabled: expCompleted,
    staleTime: Number.POSITIVE_INFINITY,
  })

  const timelineParams = {
    filter: focusedTradeGroupId ? undefined : timelineFilter,
    sort_by: timelineSortBy,
    sort_dir: timelineSortDir,
    trade_group_id: focusedTradeGroupId ?? undefined,
    limit: PAGE_SIZE,
    offset: focusedTradeGroupId ? 0 : timelineOffset,
    include_summary: false,
    include_chart_trades: false,
  }
  const timelineQuery = useQuery({
    queryKey: queryKeys.experimentTimeline(expId ?? undefined, experiment?.status, timelineParams),
    queryFn: () => api.getExperimentTimeline(expId as number, timelineParams),
    enabled: expCompleted && detailTab === 'timeline',
    placeholderData: (prev) => prev,
    staleTime: Number.POSITIVE_INFINITY,
  })

  const ordersParams = {
    status: ordersStatus,
    sort_dir: ordersSortDir,
    limit: PAGE_SIZE,
    offset: ordersOffset,
  }
  const expOrdersQuery = useQuery({
    queryKey: queryKeys.experimentOrders(expId ?? undefined, experiment?.status, ordersParams),
    queryFn: () => api.getExperimentOrders(expId as number, ordersParams),
    enabled: expCompleted && detailTab === 'orders',
    placeholderData: (prev) => prev,
    staleTime: Number.POSITIVE_INFINITY,
  })

  const signalsParams = {
    sort_by: signalsSortBy,
    sort_dir: signalsSortDir,
    limit: PAGE_SIZE,
    offset: signalsOffset,
  }
  const expSignalsQuery = useQuery({
    queryKey: queryKeys.experimentSignals(expId ?? undefined, experiment?.status, signalsParams),
    queryFn: () => api.getExperimentSignals(expId as number, signalsParams),
    enabled: expCompleted && detailTab === 'signals',
    placeholderData: (prev) => prev,
    staleTime: Number.POSITIVE_INFINITY,
  })

  const ledgerParams = {
    event_type: ledgerEventType,
    sort_dir: ledgerSortDir,
    limit: PAGE_SIZE,
    offset: ledgerOffset,
  }
  const expLedgerQuery = useQuery({
    queryKey: queryKeys.experimentLedger(expId ?? undefined, experiment?.status, ledgerParams),
    queryFn: () => api.getExperimentLedger(expId as number, ledgerParams),
    enabled: expCompleted && detailTab === 'ledger',
    placeholderData: (prev) => prev,
    staleTime: Number.POSITIVE_INFINITY,
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.deleteExperiment(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.experiments })
      queryClient.invalidateQueries({ queryKey: queryKeys.experimentTags })
      navigate(parentTo, { replace: true })
    },
  })

  const updateMetaMutation = useMutation({
    mutationFn: ({ id, payload }: { id: number; payload: UpdateExperimentPayload }) =>
      api.updateExperiment(id, payload),
    onSuccess: (updated) => {
      queryClient.setQueryData(queryKeys.experiment(updated.id), updated)
      queryClient.invalidateQueries({ queryKey: queryKeys.experiments })
      queryClient.invalidateQueries({ queryKey: queryKeys.experimentTags })
      setEditingName(false)
      setEditingTags(false)
    },
  })

  if (expId === null) {
    return (
      <div className="space-y-4">
        <DetailTopBar parentLabel="Experiments" parentTo={parentTo} currentLabel="Invalid" />
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-8 text-center text-sm text-(--e-muted)">
          Invalid experiment ID.
        </div>
      </div>
    )
  }

  if (expQuery.isLoading) {
    return (
      <div className="space-y-4">
        <DetailTopBar parentLabel="Experiments" parentTo={parentTo} currentLabel={`#${expId}`} />
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-10 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
          <Loader2 className="w-4 h-4 animate-spin" />
          <span>Loading experiment...</span>
        </div>
      </div>
    )
  }

  if (expQuery.isError || !experiment) {
    return (
      <div className="space-y-4">
        <DetailTopBar parentLabel="Experiments" parentTo={parentTo} currentLabel={`#${expId}`} />
        <div className="rounded-(--r-md) border border-(--e-loss)/35 bg-(--e-loss-fill) p-6 text-sm text-(--e-loss)">
          {expQuery.isError
            ? `Failed to load experiment: ${(expQuery.error as Error).message}`
            : 'Experiment not found.'}
        </div>
      </div>
    )
  }

  const overview = overviewQuery.data
  const timeline = timelineQuery.data
  const summary = overview?.summary
  const hasMargin =
    Boolean(experiment.has_extended_metrics) && (experiment.peak_collateral ?? 0) > 0
  const basis: 'margin' | 'account' =
    basisOverride === 'margin' && hasMargin
      ? 'margin'
      : basisOverride === 'account'
        ? 'account'
        : hasMargin && experiment.sizing_mode !== 'risk_pct'
          ? 'margin'
          : 'account'

  const handleSelectTradeFromChart = (tradeGroupId: number) => {
    if (detailTab !== 'timeline') {
      setDetailTab('timeline')
    }
    setFocusedTradeGroupId(tradeGroupId)
  }

  return (
    <div className="space-y-6">
      {/* Top Breadcrumb + Action Bar */}
      <DetailTopBar
        parentLabel="Experiments"
        parentTo={parentTo}
        currentLabel={`#${experiment.id}`}
        actions={
          <>
            {(experiment.strategies_snapshot?.length ?? 0) > 0 && (
              <button
                type="button"
                onClick={() => setDeployOpen(true)}
                className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) hover:opacity-90 text-sm font-medium transition-opacity"
              >
                <Rocket className="w-3.5 h-3.5" />
                <span>Deploy to Account</span>
              </button>
            )}

            <button
              type="button"
              onClick={() => setCloneOpen(true)}
              className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-sm text-(--e-ink) transition-colors"
            >
              <Copy className="w-3.5 h-3.5 text-(--e-secondary)" />
              <span>Clone &amp; Re-run</span>
            </button>

            <button
              type="button"
              disabled={deleteMutation.isPending}
              onClick={() => deleteMutation.mutate(experiment.id)}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-loss)/50 hover:text-(--e-loss) text-sm text-(--e-secondary) disabled:opacity-50 transition-colors"
              title="Delete experiment"
            >
              <Trash2 className="w-3.5 h-3.5" />
              <span>Delete</span>
            </button>
          </>
        }
      />

      {/* Title & Metadata */}
      <div className="min-w-0 space-y-2">
        <div className="flex flex-wrap items-center gap-2.5">
          {editingName ? (
            <form
              onSubmit={(e) => {
                e.preventDefault()
                const trimmed = nameDraft.trim()
                if (!trimmed) return
                updateMetaMutation.mutate({ id: experiment.id, payload: { name: trimmed } })
              }}
              className="flex flex-wrap items-center gap-2 flex-1 min-w-[260px] max-w-xl"
            >
              <input
                type="text"
                value={nameDraft}
                onChange={(e) => setNameDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Escape') {
                    setEditingName(false)
                    updateMetaMutation.reset()
                  }
                }}
                aria-label="Experiment name"
                className="flex-1 min-w-[200px] px-3 py-1.5 rounded-(--r-sm) border border-(--e-ink) bg-(--e-surface) text-base text-(--e-ink) focus:outline-none"
              />
              <button
                type="submit"
                disabled={updateMetaMutation.isPending || !nameDraft.trim()}
                className="inline-flex items-center gap-1 px-3 py-1.5 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium disabled:opacity-50"
              >
                <Check className="w-3.5 h-3.5" />
                <span>Save</span>
              </button>
              <button
                type="button"
                onClick={() => {
                  setEditingName(false)
                  updateMetaMutation.reset()
                }}
                className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-sm text-(--e-secondary) hover:text-(--e-ink)"
              >
                <X className="w-3.5 h-3.5" />
                <span>Cancel</span>
              </button>
            </form>
          ) : (
            <>
              <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
                {experiment.name}
              </h2>
              <button
                type="button"
                onClick={() => {
                  setNameDraft(experiment.name)
                  setEditingName(true)
                  updateMetaMutation.reset()
                }}
                className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
                title="Rename experiment"
                aria-label="Rename experiment"
              >
                <Pencil className="w-3.5 h-3.5" />
              </button>
            </>
          )}
          <span
            className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${statusBadgeClass(
              experiment.status,
            )}`}
          >
            {experiment.status === 'running' && <Loader2 className="w-3 h-3 animate-spin" />}
            {experiment.status}
          </span>
        </div>

        <div className="font-mono-num text-xs text-(--e-muted)">
          {experiment.from_date} → {experiment.to_date} · {experiment.elapsed_ms} ms · Created{' '}
          {experiment.created_at}
        </div>

        {/* Mutable Tags */}
        <div className="pt-0.5">
          {editingTags ? (
            <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-3 space-y-2.5 max-w-2xl">
              <div className="flex items-center justify-between gap-2 text-xs text-(--e-secondary)">
                <span className="inline-flex items-center gap-1.5 font-medium">
                  <Tag className="w-3.5 h-3.5" />
                  <span>Edit Experiment Tags</span>
                  <InfoTip term="experiment_tags" />
                </span>
                <span className="text-(--e-muted)">Config and results remain immutable</span>
              </div>
              <TagInput
                tags={tagsDraft}
                onChange={setTagsDraft}
                suggestions={allTagsQuery.data ?? []}
              />
              <div className="flex items-center justify-end gap-2">
                <button
                  type="button"
                  onClick={() => {
                    setEditingTags(false)
                    updateMetaMutation.reset()
                  }}
                  className="px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-secondary) hover:text-(--e-ink)"
                >
                  Cancel
                </button>
                <button
                  type="button"
                  disabled={updateMetaMutation.isPending}
                  onClick={() =>
                    updateMetaMutation.mutate({ id: experiment.id, payload: { tags: tagsDraft } })
                  }
                  className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium disabled:opacity-50"
                >
                  {updateMetaMutation.isPending && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                  <span>Save Tags</span>
                </button>
              </div>
            </div>
          ) : (
            <div className="flex flex-wrap items-center gap-1.5">
              <Tag className="w-3.5 h-3.5 text-(--e-muted)" />
              {(experiment.tags ?? []).length === 0 ? (
                <span className="text-xs text-(--e-muted)">No tags</span>
              ) : (
                (experiment.tags ?? []).map((tag) => (
                  <span
                    key={tag}
                    className="px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-xs font-mono-num text-(--e-secondary)"
                  >
                    {tag}
                  </span>
                ))
              )}
              <button
                type="button"
                onClick={() => {
                  setTagsDraft([...(experiment.tags ?? [])])
                  setEditingTags(true)
                  updateMetaMutation.reset()
                }}
                className="inline-flex items-center gap-1 px-2 py-0.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-xs text-(--e-secondary) hover:text-(--e-ink) transition-colors"
              >
                <Pencil className="w-3 h-3" />
                <span>{(experiment.tags ?? []).length === 0 ? 'Add tags' : 'Edit tags'}</span>
              </button>
            </div>
          )}
        </div>

        {updateMetaMutation.isError && (
          <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2 text-sm text-(--e-loss)">
            {(updateMetaMutation.error as Error).message}
          </div>
        )}

        {experiment.status === 'failed' && experiment.error_msg && (
          <div className="mt-3 rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3.5 py-2.5 text-sm text-(--e-loss)">
            {experiment.error_msg}
          </div>
        )}
      </div>

      {/* Always-Visible Setup & Clickable Frozen Strategies */}
      <ExperimentConfigSnapshot exp={experiment} />

      {experiment.status === 'queued' && (
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-8 text-center text-sm text-(--e-secondary) flex items-center justify-center gap-2.5">
          <span>
            Replay is queued (up to 4 experiments run concurrently). It will start automatically
            when a slot opens.
          </span>
        </div>
      )}

      {experiment.status === 'running' && (
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-6 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
            <div className="flex items-center gap-2 text-(--e-ink)">
              <Loader2 className="w-4 h-4 animate-spin text-(--e-ink)" />
              <span>Replay is running. Results will appear automatically when completed.</span>
            </div>
            <div className="font-mono-num text-xs text-(--e-muted)">
              {experiment.total_days && experiment.total_days > 0
                ? `${Math.round(experiment.progress_pct ?? 0)}% · ${experiment.completed_days ?? 0}/${experiment.total_days} days${
                    experiment.current_date ? ` · ${experiment.current_date}` : ''
                  }`
                : 'Initializing replay…'}
            </div>
          </div>
          <div
            className="h-2 w-full rounded-(--r-sm) border border-(--e-hairline) bg-(--e-subtle) overflow-hidden"
            role="progressbar"
            aria-valuenow={Math.round(experiment.progress_pct ?? 0)}
            aria-valuemin={0}
            aria-valuemax={100}
          >
            <div
              className="h-full bg-(--e-ink) transition-[width] duration-300"
              style={{
                width: `${Math.min(100, Math.max(0, experiment.progress_pct ?? 0))}%`,
              }}
            />
          </div>
        </div>
      )}

      {experiment.status === 'completed' && (
        <>
          {/* Capital basis toggle */}
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="inline-flex items-center gap-2 text-sm text-(--e-secondary)">
              <span>Metric basis</span>
              <InfoTip term="peak_margin" />
              <div className="inline-flex rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-0.5">
                {(
                  [
                    ['margin', 'Margin'],
                    ['account', 'Account'],
                  ] as const
                ).map(([val, label]) => {
                  const disabled = val === 'margin' && !hasMargin
                  return (
                    <button
                      key={val}
                      type="button"
                      disabled={disabled}
                      title={
                        disabled
                          ? 'Peak Margin is only recorded for experiments run after this feature; re-run to enable.'
                          : undefined
                      }
                      onClick={() => setBasisOverride(val)}
                      className={`px-3 py-1 rounded-(--r-sm) text-sm transition-colors disabled:opacity-40 ${
                        basis === val
                          ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                          : 'text-(--e-secondary) hover:text-(--e-ink)'
                      }`}
                    >
                      {label}
                    </button>
                  )
                })}
              </div>
            </div>
            {basis === 'margin' && (
              <span className="font-mono-num text-xs text-(--e-muted)">
                Peak Margin {formatCurrency(experiment.peak_collateral ?? 0)} · Required Capital{' '}
                {formatCurrency(experiment.required_capital ?? 0)}
              </span>
            )}
          </div>

          {basis === 'margin' ? (
            <>
              <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-6 gap-3">
                <KpiCard
                  label="RoMC"
                  term="romc"
                  value={`${(experiment.romc_pct ?? 0) >= 0 ? '+' : ''}${(experiment.romc_pct ?? 0).toFixed(1)}%`}
                  sub={`Ann. ${(experiment.ann_romc_pct ?? 0).toFixed(1)}% · Peak ${formatCurrency(experiment.peak_collateral ?? 0)}`}
                  tone={(experiment.romc_pct ?? 0) >= 0 ? 'profit' : 'loss'}
                />
                <KpiCard
                  label="Realized P&L"
                  term="realized_pl"
                  value={`${experiment.realized_pl >= 0 ? '+' : ''}${formatCurrency(experiment.realized_pl)}`}
                  sub={`Fees ${formatCurrency(experiment.total_commissions)} · RoRC ${(experiment.rorc_pct ?? 0).toFixed(1)}%`}
                  tone={experiment.realized_pl >= 0 ? 'profit' : 'loss'}
                />
                <KpiCard
                  label="Max Drawdown"
                  term="romad"
                  value={`-${formatCurrency(experiment.max_drawdown_usd ?? 0)}`}
                  sub={`-${(experiment.max_dd_margin_pct ?? 0).toFixed(1)}% margin · RoMaD ${(experiment.romad ?? 0).toFixed(1)}x`}
                  tone={(experiment.max_drawdown_usd ?? 0) > 0 ? 'loss' : 'neutral'}
                />
                <KpiCard
                  label="Win Rate"
                  term="win_rate"
                  value={`${((experiment.win_rate ?? 0) * 100).toFixed(1)}%`}
                  sub={`${experiment.wins ?? 0}W / ${experiment.losses ?? 0}L · ${experiment.closed_trades ?? 0} closed`}
                  tone={(experiment.win_rate ?? 0) >= 0.5 ? 'profit' : 'neutral'}
                />
                <KpiCard
                  label="Profit Factor"
                  term="profit_factor"
                  value={
                    (experiment.losses ?? 0) === 0 && (experiment.wins ?? 0) > 0
                      ? '∞'
                      : (experiment.profit_factor ?? 0).toFixed(2)
                  }
                  sub={
                    summary
                      ? `Avg +$${summary.avg_win.toFixed(0)} / -$${Math.abs(summary.avg_loss).toFixed(0)}`
                      : '—'
                  }
                  tone={(experiment.profit_factor ?? 0) >= 1 ? 'profit' : 'neutral'}
                />
                <KpiCard
                  label="Expectancy"
                  term="avg_ror"
                  value={`${(experiment.expectancy ?? 0) >= 0 ? '+' : ''}${formatCurrency(experiment.expectancy ?? 0)}`}
                  sub={`Avg RoR ${(experiment.avg_ror_pct ?? 0) >= 0 ? '+' : ''}${(experiment.avg_ror_pct ?? 0).toFixed(1)}% / trade`}
                  tone={
                    (experiment.expectancy ?? 0) > 0
                      ? 'profit'
                      : (experiment.expectancy ?? 0) < 0
                        ? 'loss'
                        : 'neutral'
                  }
                />
              </div>

              {summary && (
                <div className="grid grid-cols-2 md:grid-cols-5 gap-3">
                  <KpiCard
                    label="Sharpe Ratio"
                    term="sharpe_sortino"
                    value={(summary.sharpe_ratio ?? 0).toFixed(2)}
                    sub={`Sortino ${(summary.sortino_ratio ?? 0).toFixed(2)}`}
                    tone={
                      (summary.sharpe_ratio ?? 0) >= 1
                        ? 'profit'
                        : (summary.sharpe_ratio ?? 0) < 0
                          ? 'loss'
                          : 'neutral'
                    }
                  />
                  <KpiCard
                    label="Beta vs SPY"
                    term="beta"
                    value={
                      summary.margin_benchmark?.available && summary.margin_benchmark.beta != null
                        ? summary.margin_benchmark.beta.toFixed(2)
                        : 'N/A'
                    }
                    sub={
                      summary.margin_benchmark?.available
                        ? `Alpha ${(summary.margin_benchmark.alpha_pct ?? 0) >= 0 ? '+' : ''}${(summary.margin_benchmark.alpha_pct ?? 0).toFixed(1)}% · Corr ${(summary.margin_benchmark.correlation ?? 0).toFixed(2)}`
                        : 'No local SPY bars'
                    }
                  />
                  <KpiCard
                    label="Calmar Ratio"
                    term="calmar_ratio"
                    value={(summary.calmar_ratio ?? 0).toFixed(2)}
                    sub="Ann. Return / Max DD"
                  />
                  <KpiCard
                    label="Max Loss Streak"
                    term="loss_streak_dd"
                    value={`${summary.max_consecutive_losses ?? 0} trades`}
                    sub={`Longest DD ${summary.longest_drawdown_days ?? 0}d`}
                    tone={(summary.max_consecutive_losses ?? 0) >= 5 ? 'loss' : 'neutral'}
                  />
                  <KpiCard
                    label="Tail Risk (CVaR 95%)"
                    term="tail_risk"
                    value={formatCurrency(summary.cvar_95 ?? 0)}
                    sub={`Worst day ${formatCurrency(summary.worst_day_pl ?? 0)}`}
                    tone={(summary.cvar_95 ?? 0) < 0 ? 'loss' : 'neutral'}
                  />
                </div>
              )}
            </>
          ) : (
            <>
              {/* 6 KPI Summary Cards (Equity + Trade-Level Analytics) */}
              <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-6 gap-3">
                <KpiCard
                  label="Total Return"
                  term="total_return"
                  value={`${experiment.total_return_pct >= 0 ? '+' : ''}${experiment.total_return_pct.toFixed(2)}%`}
                  sub={`Final ${formatCurrency(experiment.final_equity)}`}
                  tone={experiment.total_return_pct >= 0 ? 'profit' : 'loss'}
                />
                <KpiCard
                  label="Realized P&L"
                  term="realized_pl"
                  value={`${experiment.realized_pl >= 0 ? '+' : ''}${formatCurrency(experiment.realized_pl)}`}
                  sub={`Fees ${formatCurrency(experiment.total_commissions)}`}
                  tone={experiment.realized_pl >= 0 ? 'profit' : 'loss'}
                />
                <KpiCard
                  label="Max Drawdown"
                  term="max_drawdown"
                  value={`-${experiment.max_drawdown_pct.toFixed(2)}%`}
                  sub={`Ann. ${experiment.annualized_return_pct.toFixed(2)}%`}
                  tone={experiment.max_drawdown_pct > 0 ? 'loss' : 'neutral'}
                />
                <KpiCard
                  label="Win Rate"
                  term="win_rate"
                  value={summary ? `${(summary.win_rate * 100).toFixed(1)}%` : '—'}
                  sub={
                    summary
                      ? `${summary.wins}W / ${summary.losses}L · ${summary.closed_trades} closed`
                      : `${experiment.orders_filled} fills`
                  }
                  tone={summary && summary.win_rate >= 0.5 ? 'profit' : 'neutral'}
                />
                <KpiCard
                  label="Profit Factor"
                  term="profit_factor"
                  value={
                    summary
                      ? summary.losses === 0 && summary.wins > 0
                        ? '∞'
                        : summary.profit_factor.toFixed(2)
                      : '—'
                  }
                  sub={
                    summary
                      ? `Avg +$${summary.avg_win.toFixed(0)} / -$${Math.abs(summary.avg_loss).toFixed(0)}`
                      : '—'
                  }
                  tone={
                    summary
                      ? summary.profit_factor >= 1
                        ? 'profit'
                        : summary.closed_trades > 0
                          ? 'loss'
                          : 'neutral'
                      : 'neutral'
                  }
                />
                <KpiCard
                  label="Execution & Hold"
                  term="execution_hold"
                  value={
                    summary
                      ? `${summary.filled_entries} / ${summary.filled_entries + summary.missed_entries} filled`
                      : `${experiment.orders_filled} fills`
                  }
                  sub={
                    summary
                      ? `Avg hold ${formatHoldMinutes(summary.avg_hold_minutes)} · ${experiment.scan_runs} scans`
                      : `${experiment.total_signals} signals`
                  }
                />
              </div>

              {/* Institutional Risk-Adjusted & Tail-Risk KPI Strip */}
              {summary && (
                <div className="grid grid-cols-2 md:grid-cols-6 gap-3">
                  <KpiCard
                    label="Sharpe Ratio"
                    term="sharpe_sortino"
                    value={(summary.sharpe_ratio ?? 0).toFixed(2)}
                    sub={`Sortino ${(summary.sortino_ratio ?? 0).toFixed(2)}`}
                    tone={
                      (summary.sharpe_ratio ?? 0) >= 1
                        ? 'profit'
                        : (summary.sharpe_ratio ?? 0) < 0
                          ? 'loss'
                          : 'neutral'
                    }
                  />
                  <KpiCard
                    label="Calmar Ratio"
                    term="calmar_ratio"
                    value={(summary.calmar_ratio ?? 0).toFixed(2)}
                    sub="Ann. Return / Max DD"
                    tone={
                      (summary.calmar_ratio ?? 0) >= 2
                        ? 'profit'
                        : (summary.calmar_ratio ?? 0) < 0
                          ? 'loss'
                          : 'neutral'
                    }
                  />
                  <KpiCard
                    label="Expectancy"
                    term="expectancy"
                    value={`${(summary.expectancy ?? 0) >= 0 ? '+' : ''}${formatCurrency(summary.expectancy ?? 0)}`}
                    sub="Avg P&L per closed trade"
                    tone={
                      (summary.expectancy ?? 0) > 0
                        ? 'profit'
                        : (summary.expectancy ?? 0) < 0
                          ? 'loss'
                          : 'neutral'
                    }
                  />
                  <KpiCard
                    label="Max Loss Streak"
                    term="loss_streak_dd"
                    value={`${summary.max_consecutive_losses ?? 0} trades`}
                    sub={`Longest DD ${summary.longest_drawdown_days ?? 0}d`}
                    tone={(summary.max_consecutive_losses ?? 0) >= 5 ? 'loss' : 'neutral'}
                  />
                  <KpiCard
                    label="Tail Risk (CVaR 95%)"
                    term="tail_risk"
                    value={formatCurrency(summary.cvar_95 ?? 0)}
                    sub={`Worst day ${formatCurrency(summary.worst_day_pl ?? 0)}`}
                    tone={(summary.cvar_95 ?? 0) < 0 ? 'loss' : 'neutral'}
                  />
                  <KpiCard
                    label={`Beta (${summary.benchmark?.symbol || 'SPY'})`}
                    term="beta"
                    value={
                      summary.benchmark?.available && summary.benchmark.beta != null
                        ? summary.benchmark.beta.toFixed(2)
                        : 'N/A'
                    }
                    sub={
                      summary.benchmark?.available && summary.benchmark.alpha_pct != null
                        ? `Alpha ${summary.benchmark.alpha_pct >= 0 ? '+' : ''}${summary.benchmark.alpha_pct.toFixed(1)}% · Down β ${summary.benchmark.downside_beta != null ? summary.benchmark.downside_beta.toFixed(2) : '—'}`
                        : `No local ${summary.benchmark?.symbol || 'SPY'} bars`
                    }
                    tone={
                      summary.benchmark?.available && summary.benchmark.alpha_pct != null
                        ? summary.benchmark.alpha_pct >= 0
                          ? 'profit'
                          : 'loss'
                        : 'neutral'
                    }
                  />
                </div>
              )}
            </>
          )}

          {/* Primary Chart: Equity Curve + Underwater Drawdown */}
          <EquityDrawdownChart
            points={experiment.equity_curve}
            initialEquity={experiment.initial_equity}
            basis={basis}
            peakCollateral={experiment.peak_collateral}
          />

          {/* Secondary Charts: Trade-by-Trade P&L + Exit Attribution */}
          {overview && (
            <ExperimentOverviewCharts
              trades={overview.chart_trades ?? []}
              exitBreakdown={overview.summary.exit_breakdown}
              onSelectTrade={handleSelectTradeFromChart}
            />
          )}
        </>
      )}

      {/* Detailed Records Tabs */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 border-b border-(--e-hairline) flex items-center gap-5 overflow-x-auto">
          {(
            [
              ['timeline', 'Lifecycle Timeline', overview?.total_all ?? timeline?.total_all],
              ['orders', 'Raw Orders', experiment.orders_placed],
              ['ledger', 'Raw Ledger', expLedgerQuery.data?.total],
              ['signals', 'Raw Signals', experiment.total_signals],
            ] as [DetailTab, string, number | undefined][]
          ).map(([tabId, label, count]) => {
            const active = detailTab === tabId
            return (
              <button
                key={tabId}
                type="button"
                onClick={() => setDetailTab(tabId)}
                className={`py-3 text-sm border-b-2 whitespace-nowrap inline-flex items-center gap-1.5 transition-colors ${
                  active
                    ? 'border-(--e-ink) text-(--e-ink) font-medium'
                    : 'border-transparent text-(--e-muted) hover:text-(--e-ink)'
                }`}
              >
                <span>{label}</span>
                {count !== undefined && (
                  <span className="font-mono-num text-xs text-(--e-muted)">({count})</span>
                )}
              </button>
            )
          })}
        </div>

        <div className="p-4 overflow-x-auto min-h-[420px]">
          {detailTab === 'timeline' &&
            (timelineQuery.isLoading && !timeline ? (
              <div className="py-8 text-center text-sm text-(--e-muted) flex items-center justify-center gap-2">
                <Loader2 className="w-4 h-4 animate-spin" />
                <span>Building lifecycle timeline...</span>
              </div>
            ) : timelineQuery.isError && !timeline ? (
              <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3.5 py-2.5 flex items-center justify-between gap-3 text-sm text-(--e-loss)">
                <span>Failed to load timeline: {(timelineQuery.error as Error).message}</span>
                <button
                  type="button"
                  onClick={() => void timelineQuery.refetch()}
                  className="shrink-0 px-2.5 py-1 rounded-(--r-sm) border border-(--e-loss)/40 text-xs font-medium"
                >
                  Retry
                </button>
              </div>
            ) : (
              <div
                className={
                  timelineQuery.isPlaceholderData
                    ? 'opacity-60 transition-opacity'
                    : 'transition-opacity'
                }
              >
                <ExperimentTimeline
                  experimentId={experiment.id}
                  entries={timeline?.items ?? []}
                  total={timeline?.total ?? 0}
                  totalAll={timeline?.total_all ?? overview?.total_all ?? 0}
                  limit={timeline?.limit ?? PAGE_SIZE}
                  offset={timeline?.offset ?? 0}
                  hasMore={timeline?.has_more ?? false}
                  pinRiskRuns={summary?.pin_risk_runs ?? timeline?.summary.pin_risk_runs ?? 0}
                  filter={timelineFilter}
                  sortBy={timelineSortBy}
                  sortDir={timelineSortDir}
                  focusedTradeGroupId={focusedTradeGroupId}
                  onFilterChange={(next) => {
                    setTimelineFilter(next)
                    setTimelineOffset(0)
                  }}
                  onSortByChange={(next) => {
                    setTimelineSortBy(next)
                    setTimelineSortDir(next === 'time' ? 'asc' : 'desc')
                    setTimelineOffset(0)
                  }}
                  onSortDirChange={(next) => {
                    setTimelineSortDir(next)
                    setTimelineOffset(0)
                  }}
                  onOffsetChange={setTimelineOffset}
                  onClearFocus={() => setFocusedTradeGroupId(null)}
                />
              </div>
            ))}
          {detailTab === 'orders' && (
            <div
              className={
                expOrdersQuery.isPlaceholderData
                  ? 'opacity-60 transition-opacity'
                  : 'transition-opacity'
              }
            >
              <ExperimentOrdersTable
                loading={expOrdersQuery.isLoading && !expOrdersQuery.data}
                error={expOrdersQuery.isError ? expOrdersQuery.error : undefined}
                onRetry={() => void expOrdersQuery.refetch()}
                orders={expOrdersQuery.data?.items ?? []}
                total={expOrdersQuery.data?.total ?? 0}
                limit={expOrdersQuery.data?.limit ?? PAGE_SIZE}
                offset={expOrdersQuery.data?.offset ?? 0}
                hasMore={expOrdersQuery.data?.has_more ?? false}
                statusFilter={ordersStatus}
                sortDir={ordersSortDir}
                onStatusFilterChange={(next) => {
                  setOrdersStatus(next)
                  setOrdersOffset(0)
                }}
                onSortDirChange={(next) => {
                  setOrdersSortDir(next)
                  setOrdersOffset(0)
                }}
                onOffsetChange={setOrdersOffset}
              />
            </div>
          )}
          {detailTab === 'ledger' && (
            <div
              className={
                expLedgerQuery.isPlaceholderData
                  ? 'opacity-60 transition-opacity'
                  : 'transition-opacity'
              }
            >
              <ExperimentLedgerTable
                loading={expLedgerQuery.isLoading && !expLedgerQuery.data}
                error={expLedgerQuery.isError ? expLedgerQuery.error : undefined}
                onRetry={() => void expLedgerQuery.refetch()}
                events={expLedgerQuery.data?.items ?? []}
                total={expLedgerQuery.data?.total ?? 0}
                limit={expLedgerQuery.data?.limit ?? PAGE_SIZE}
                offset={expLedgerQuery.data?.offset ?? 0}
                hasMore={expLedgerQuery.data?.has_more ?? false}
                eventTypeFilter={ledgerEventType}
                sortDir={ledgerSortDir}
                onEventTypeFilterChange={(next) => {
                  setLedgerEventType(next)
                  setLedgerOffset(0)
                }}
                onSortDirChange={(next) => {
                  setLedgerSortDir(next)
                  setLedgerOffset(0)
                }}
                onOffsetChange={setLedgerOffset}
              />
            </div>
          )}
          {detailTab === 'signals' && (
            <div
              className={
                expSignalsQuery.isPlaceholderData
                  ? 'opacity-60 transition-opacity'
                  : 'transition-opacity'
              }
            >
              <ExperimentSignalsTable
                loading={expSignalsQuery.isLoading && !expSignalsQuery.data}
                error={expSignalsQuery.isError ? expSignalsQuery.error : undefined}
                onRetry={() => void expSignalsQuery.refetch()}
                signals={expSignalsQuery.data?.items ?? []}
                total={expSignalsQuery.data?.total ?? 0}
                limit={expSignalsQuery.data?.limit ?? PAGE_SIZE}
                offset={expSignalsQuery.data?.offset ?? 0}
                hasMore={expSignalsQuery.data?.has_more ?? false}
                sortBy={signalsSortBy}
                sortDir={signalsSortDir}
                onSortByChange={(next) => {
                  setSignalsSortBy(next)
                  setSignalsOffset(0)
                }}
                onSortDirChange={(next) => {
                  setSignalsSortDir(next)
                  setSignalsOffset(0)
                }}
                onOffsetChange={setSignalsOffset}
              />
            </div>
          )}
        </div>
      </div>

      {cloneOpen && (
        <NewExperimentModal
          initialExperiment={experiment}
          onCreated={(created) => navigate(`/experiments/${created.id}`)}
          onClose={() => setCloneOpen(false)}
        />
      )}

      {deployOpen && (
        <AttachStrategyModal
          sourceExperiment={experiment}
          onAttached={(accountId) => navigate(`/accounts/${accountId}`)}
          onClose={() => setDeployOpen(false)}
        />
      )}
    </div>
  )
}

function KpiCard({
  label,
  term,
  value,
  sub,
  tone = 'neutral',
}: {
  label: string
  term?: GlossaryKey
  value: string
  sub: string
  tone?: 'neutral' | 'profit' | 'loss'
}) {
  const valueClass =
    tone === 'profit' ? 'text-(--e-profit)' : tone === 'loss' ? 'text-(--e-loss)' : 'text-(--e-ink)'

  return (
    <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) px-4 py-3.5">
      <div className="flex items-center gap-1 text-xs text-(--e-muted)">
        <span>{label}</span>
        {term && <InfoTip term={term} />}
      </div>
      <div className={`font-mono-num text-lg font-medium mt-1 ${valueClass}`}>{value}</div>
      <div className="font-mono-num text-xs text-(--e-secondary) mt-0.5 truncate">{sub}</div>
    </div>
  )
}
