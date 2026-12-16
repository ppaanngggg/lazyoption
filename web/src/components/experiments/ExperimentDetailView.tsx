import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, Loader2, Pencil, Rocket, Tag, Trash2, X } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import {
  api,
  type Experiment,
  type ExperimentTimeline as ExperimentTimelineData,
  type UpdateExperimentPayload,
} from '../../lib/api'
import {
  formatCurrency,
  formatDuration,
  formatETDateTime,
  formatSignedCurrency,
  statusBadgeClass,
} from '../../lib/format'
import type { GlossaryKey } from '../../lib/glossary'
import { queryKeys } from '../../lib/queryKeys'
import {
  mergeSearchParams,
  parseEnumParam,
  parsePositiveInt,
  resolveParentListTo,
} from '../../lib/routing'
import { formatHoldMinutes } from '../../lib/strategyMeta'
import { AttachStrategyModal } from '../accounts/AttachStrategyModal'
import { ConfirmModal } from '../ui/ConfirmModal'
import { DetailTopBar } from '../ui/DetailTopBar'
import { InfoTip } from '../ui/InfoTip'
import { KpiCard, type KpiTone } from '../ui/KpiCard'
import { SegmentedControl, type SegmentedOption } from '../ui/SegmentedControl'
import { StatePanel } from '../ui/StatePanel'
import { EquityDrawdownChart } from './EquityDrawdownChart'
import { ExperimentOverviewCharts } from './ExperimentOverviewCharts'
import {
  ExperimentConfigSnapshot,
  ExperimentLedgerTable,
  ExperimentOrdersTable,
  ExperimentSignalsTable,
} from './ExperimentTables'
import { ExperimentTimeline } from './ExperimentTimeline'
import { NewExperimentModal } from './NewExperimentModal'
import { mergeDraftTags, TagInput } from './TagInput'

const DETAIL_TABS = ['timeline', 'orders', 'ledger', 'signals'] as const
type DetailTab = (typeof DETAIL_TABS)[number]

interface KpiCardConfig {
  key: string
  label: string
  tipTerm?: GlossaryKey
  value: string
  subValue: string
  tone?: KpiTone
}

function signedPct(val: number, decimals = 1): string {
  return `${val >= 0 ? '+' : ''}${val.toFixed(decimals)}%`
}

function buildKpiCards(
  experiment: Experiment,
  summary: ExperimentTimelineData['summary'] | undefined,
  basis: 'margin' | 'account',
): { primary: KpiCardConfig[]; secondary: KpiCardConfig[] } {
  const winRate = basis === 'margin' ? (experiment.win_rate ?? 0) : (summary?.win_rate ?? 0)
  const wins = basis === 'margin' ? (experiment.wins ?? 0) : (summary?.wins ?? 0)
  const losses = basis === 'margin' ? (experiment.losses ?? 0) : (summary?.losses ?? 0)
  const closedTrades =
    basis === 'margin' ? (experiment.closed_trades ?? 0) : (summary?.closed_trades ?? 0)
  const profitFactor =
    basis === 'margin' ? (experiment.profit_factor ?? null) : (summary?.profit_factor ?? null)
  const profitFactorInfinite =
    basis === 'margin'
      ? Boolean(experiment.profit_factor_infinite)
      : Boolean(summary?.profit_factor_infinite)
  const profitFactorDisplay = profitFactorInfinite
    ? '∞'
    : profitFactor != null
      ? profitFactor.toFixed(2)
      : '—'
  const profitFactorTone: KpiCardConfig['tone'] =
    profitFactorInfinite || (profitFactor != null && profitFactor >= 1)
      ? 'profit'
      : profitFactor != null
        ? 'loss'
        : 'default'

  const primary: KpiCardConfig[] =
    basis === 'margin'
      ? [
          {
            key: 'romc',
            label: 'RoMC',
            tipTerm: 'romc',
            value: signedPct(experiment.romc_pct ?? 0, 1),
            subValue: `Ann. ${(experiment.ann_romc_pct ?? 0).toFixed(1)}% · Peak ${formatCurrency(experiment.peak_collateral ?? 0)}`,
            tone: (experiment.romc_pct ?? 0) >= 0 ? 'profit' : 'loss',
          },
          {
            key: 'realized_pl',
            label: 'Realized P&L',
            tipTerm: 'realized_pl',
            value: formatSignedCurrency(experiment.realized_pl),
            subValue: `Fees ${formatCurrency(experiment.total_commissions)} · RoRC ${(experiment.rorc_pct ?? 0).toFixed(1)}%`,
            tone: experiment.realized_pl >= 0 ? 'profit' : 'loss',
          },
          {
            key: 'max_dd',
            label: 'Max Drawdown',
            tipTerm: 'romad',
            value: `-${formatCurrency(experiment.max_drawdown_usd ?? 0)}`,
            subValue: `-${(experiment.max_dd_margin_pct ?? 0).toFixed(1)}% margin · RoMaD ${(experiment.romad ?? 0).toFixed(1)}x`,
            tone: (experiment.max_drawdown_usd ?? 0) > 0 ? 'loss' : 'default',
          },
          {
            key: 'win_rate',
            label: 'Win Rate',
            tipTerm: 'win_rate',
            value: `${(winRate * 100).toFixed(1)}%`,
            subValue: `${wins}W / ${losses}L · ${closedTrades} closed`,
            tone: winRate >= 0.5 ? 'profit' : 'default',
          },
          {
            key: 'profit_factor',
            label: 'Profit Factor',
            tipTerm: 'profit_factor',
            value: profitFactorDisplay,
            subValue: summary
              ? `Avg +$${summary.avg_win.toFixed(0)} / -$${Math.abs(summary.avg_loss).toFixed(0)}`
              : '—',
            tone: profitFactorTone,
          },
          {
            key: 'expectancy',
            label: 'Expectancy',
            tipTerm: 'avg_ror',
            value: formatSignedCurrency(experiment.expectancy ?? 0),
            subValue: `Avg RoR ${signedPct(experiment.avg_ror_pct ?? 0, 1)} / trade`,
            tone:
              (experiment.expectancy ?? 0) > 0
                ? 'profit'
                : (experiment.expectancy ?? 0) < 0
                  ? 'loss'
                  : 'default',
          },
        ]
      : [
          {
            key: 'total_return',
            label: 'Total Return',
            tipTerm: 'total_return',
            value: signedPct(experiment.total_return_pct, 2),
            subValue: `Final ${formatCurrency(experiment.final_equity)}`,
            tone: experiment.total_return_pct >= 0 ? 'profit' : 'loss',
          },
          {
            key: 'realized_pl',
            label: 'Realized P&L',
            tipTerm: 'realized_pl',
            value: formatSignedCurrency(experiment.realized_pl),
            subValue: `Fees ${formatCurrency(experiment.total_commissions)}`,
            tone: experiment.realized_pl >= 0 ? 'profit' : 'loss',
          },
          {
            key: 'max_dd',
            label: 'Max Drawdown',
            tipTerm: 'max_drawdown',
            value: `-${experiment.max_drawdown_pct.toFixed(2)}%`,
            subValue: `Ann. ${experiment.annualized_return_pct.toFixed(2)}%`,
            tone: experiment.max_drawdown_pct > 0 ? 'loss' : 'default',
          },
          {
            key: 'win_rate',
            label: 'Win Rate',
            tipTerm: 'win_rate',
            value: summary ? `${(winRate * 100).toFixed(1)}%` : '—',
            subValue: summary
              ? `${wins}W / ${losses}L · ${closedTrades} closed`
              : `${experiment.orders_filled} fills`,
            tone: summary && winRate >= 0.5 ? 'profit' : 'default',
          },
          {
            key: 'profit_factor',
            label: 'Profit Factor',
            tipTerm: 'profit_factor',
            value: summary ? profitFactorDisplay : '—',
            subValue: summary
              ? `Avg +$${summary.avg_win.toFixed(0)} / -$${Math.abs(summary.avg_loss).toFixed(0)}`
              : '—',
            tone: summary ? profitFactorTone : 'default',
          },
          {
            key: 'execution_hold',
            label: 'Execution & Hold',
            tipTerm: 'execution_hold',
            value: summary
              ? `${summary.filled_entries} / ${summary.filled_entries + summary.missed_entries} filled`
              : `${experiment.orders_filled} fills`,
            subValue: summary
              ? `Avg hold ${formatHoldMinutes(summary.avg_hold_minutes)} · ${experiment.scan_runs} scans`
              : `${experiment.total_signals} signals`,
          },
        ]

  if (!summary) {
    return { primary, secondary: [] }
  }

  const sharpe = summary.sharpe_ratio ?? 0
  const calmar = summary.calmar_ratio ?? 0
  const expectancy = summary.expectancy ?? 0
  const maxLossStreak = summary.max_consecutive_losses ?? 0
  const cvar95 = summary.cvar_95 ?? 0

  const sharpeCard: KpiCardConfig = {
    key: 'sharpe',
    label: 'Sharpe Ratio',
    tipTerm: 'sharpe_sortino',
    value: sharpe.toFixed(2),
    subValue: `Sortino ${(summary.sortino_ratio ?? 0).toFixed(2)}`,
    tone: sharpe >= 1 ? 'profit' : sharpe < 0 ? 'loss' : 'default',
  }
  const calmarCard: KpiCardConfig = {
    key: 'calmar',
    label: 'Calmar Ratio',
    tipTerm: 'calmar_ratio',
    value: calmar.toFixed(2),
    subValue: 'Ann. Return / Max DD',
    tone: calmar >= 2 ? 'profit' : calmar < 0 ? 'loss' : 'default',
  }
  const lossStreakCard: KpiCardConfig = {
    key: 'loss_streak',
    label: 'Max Loss Streak',
    tipTerm: 'loss_streak_dd',
    value: `${maxLossStreak} trades`,
    subValue: `Longest DD ${summary.longest_drawdown_days ?? 0}d`,
    tone: maxLossStreak >= 5 ? 'loss' : 'default',
  }
  const tailRiskCard: KpiCardConfig = {
    key: 'tail_risk',
    label: 'Tail Risk (CVaR 95%)',
    tipTerm: 'tail_risk',
    value: formatCurrency(cvar95),
    subValue: `Worst day ${formatCurrency(summary.worst_day_pl ?? 0)}`,
    tone: cvar95 < 0 ? 'loss' : 'default',
  }

  if (basis === 'margin') {
    const mb = summary.margin_benchmark
    const betaCard: KpiCardConfig = {
      key: 'beta_margin',
      label: 'Beta vs SPY',
      tipTerm: 'beta',
      value: mb?.available && mb.beta != null ? mb.beta.toFixed(2) : 'N/A',
      subValue: mb?.available
        ? `Alpha ${signedPct(mb.alpha_pct ?? 0, 1)} · Corr ${(mb.correlation ?? 0).toFixed(2)}`
        : 'No local SPY bars',
      tone:
        mb?.available && mb.alpha_pct != null ? (mb.alpha_pct >= 0 ? 'profit' : 'loss') : 'default',
    }
    return {
      primary,
      secondary: [sharpeCard, betaCard, calmarCard, lossStreakCard, tailRiskCard],
    }
  }

  const bm = summary.benchmark
  const bmSym = bm?.symbol || 'SPY'
  const secondary: KpiCardConfig[] = [
    sharpeCard,
    calmarCard,
    {
      key: 'expectancy_acct',
      label: 'Expectancy',
      tipTerm: 'expectancy',
      value: formatSignedCurrency(expectancy),
      subValue: 'Avg P&L per closed trade',
      tone: expectancy > 0 ? 'profit' : expectancy < 0 ? 'loss' : 'default',
    },
    lossStreakCard,
    tailRiskCard,
    {
      key: 'beta_acct',
      label: `Beta (${bmSym})`,
      tipTerm: 'beta',
      value: bm?.available && bm.beta != null ? bm.beta.toFixed(2) : 'N/A',
      subValue:
        bm?.available && bm.alpha_pct != null
          ? `Alpha ${signedPct(bm.alpha_pct, 1)} · Down β ${bm.downside_beta != null ? bm.downside_beta.toFixed(2) : '—'}`
          : `No local ${bmSym} bars`,
      tone:
        bm?.available && bm.alpha_pct != null ? (bm.alpha_pct >= 0 ? 'profit' : 'loss') : 'default',
    },
  ]

  return { primary, secondary }
}

export function ExperimentDetailView() {
  const location = useLocation()
  const parentTo = resolveParentListTo('/experiments', location.state, 'experiments')
  const { experimentId: experimentIdParam } = useParams<{ experimentId: string }>()
  const expId = parsePositiveInt(experimentIdParam)

  if (expId === null) {
    return (
      <div className="space-y-4">
        <DetailTopBar parentLabel="Experiments" parentTo={parentTo} currentLabel="Invalid" />
        <StatePanel kind="empty" title="Invalid experiment ID." />
      </div>
    )
  }

  // Keying by expId guarantees all local UI state (basisOverride, focusedTradeGroupId,
  // inline rename/tag editors, delete confirmation, and tab state) resets cleanly when
  // navigating between experiments (e.g. via Clone & Re-run).
  return <ExperimentDetailContent key={expId} expId={expId} parentTo={parentTo} />
}

function ExperimentDetailContent({ expId, parentTo }: { expId: number; parentTo: string }) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const location = useLocation()
  const [searchParams, setSearchParams] = useSearchParams()
  const detailTab = parseEnumParam<DetailTab>(searchParams.get('tab'), DETAIL_TABS, 'timeline')

  const [basisOverride, setBasisOverride] = useState<'margin' | 'account' | null>(null)
  const [cloneOpen, setCloneOpen] = useState(false)
  const [deployOpen, setDeployOpen] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [focusedTradeGroupId, setFocusedTradeGroupId] = useState<number | null>(null)
  const [ledgerTotal, setLedgerTotal] = useState<number | undefined>(undefined)

  const [editingName, setEditingName] = useState(false)
  const [nameDraft, setNameDraft] = useState('')
  const nameInputRef = useRef<HTMLInputElement>(null)

  const [editingTags, setEditingTags] = useState(false)
  const [tagsDraft, setTagsDraft] = useState<string[]>([])
  const [tagDraftText, setTagDraftText] = useState('')
  const [tagError, setTagError] = useState<string | null>(null)

  useEffect(() => {
    if (editingName) {
      nameInputRef.current?.focus()
      nameInputRef.current?.select()
    }
  }, [editingName])

  const setDetailTab = (tab: DetailTab) => {
    setSearchParams((prev) => mergeSearchParams(prev, { tab: tab === 'timeline' ? null : tab }), {
      replace: true,
      state: location.state,
    })
  }

  const expQuery = useQuery({
    queryKey: queryKeys.experiment(expId),
    queryFn: () => api.getExperiment(expId),
  })
  const allTagsQuery = useQuery({
    queryKey: queryKeys.experimentTags,
    queryFn: api.getExperimentTags,
    enabled: editingTags,
  })

  const experiment = expQuery.data ?? null
  const expCompleted = experiment?.status === 'completed'

  // Static overview query (KPI summary + Trade-by-Trade P&L + Exit Attribution charts).
  // Decoupled from table pagination/filtering so overview charts never reload or flicker.
  const overviewParams = {
    limit: 1,
    offset: 0,
    include_chart_trades: true,
  }
  const overviewQuery = useQuery({
    queryKey: queryKeys.experimentTimeline(expId, experiment?.status, overviewParams),
    queryFn: () => api.getExperimentTimeline(expId, overviewParams),
    enabled: expCompleted,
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
      setTagDraftText('')
      setTagError(null)
    },
  })

  const overview = overviewQuery.data
  const summary = overview?.summary

  const hasMargin = (experiment?.peak_collateral ?? 0) > 0
  const basis: 'margin' | 'account' =
    basisOverride === 'margin' && hasMargin
      ? 'margin'
      : basisOverride === 'account'
        ? 'account'
        : hasMargin && experiment?.sizing_mode !== 'risk_pct'
          ? 'margin'
          : 'account'

  const basisOptions = useMemo<SegmentedOption<'margin' | 'account'>[]>(
    () => [
      { value: 'margin', label: 'Margin', disabled: !hasMargin },
      { value: 'account', label: 'Account' },
    ],
    [hasMargin],
  )

  const kpiCards = useMemo(
    () => (experiment ? buildKpiCards(experiment, summary, basis) : { primary: [], secondary: [] }),
    [experiment, summary, basis],
  )

  if (expQuery.isLoading) {
    return (
      <div className="space-y-4">
        <DetailTopBar parentLabel="Experiments" parentTo={parentTo} currentLabel={`#${expId}`} />
        <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface)">
          <StatePanel kind="loading" message="Loading experiment…" />
        </div>
      </div>
    )
  }

  if (expQuery.isError || !experiment) {
    return (
      <div className="space-y-4">
        <DetailTopBar parentLabel="Experiments" parentTo={parentTo} currentLabel={`#${expId}`} />
        {expQuery.isError ? (
          <StatePanel
            kind="error"
            title="Failed to load experiment"
            error={expQuery.error}
            onRetry={() => void expQuery.refetch()}
          />
        ) : (
          <StatePanel kind="empty" title="Experiment not found." />
        )}
      </div>
    )
  }

  const handleSelectTradeFromChart = (tradeGroupId: number) => {
    if (detailTab !== 'timeline') {
      setDetailTab('timeline')
    }
    setFocusedTradeGroupId(tradeGroupId)
  }

  const handleSaveTags = () => {
    const merged = mergeDraftTags(tagsDraft, tagDraftText)
    if (merged.error) {
      setTagError(merged.error)
      return
    }
    setTagError(null)
    if (tagDraftText.trim()) {
      setTagsDraft(merged.tags)
      setTagDraftText('')
    }
    updateMetaMutation.mutate({ id: experiment.id, payload: { tags: merged.tags } })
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
              onClick={() => {
                deleteMutation.reset()
                setDeleteOpen(true)
              }}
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
                ref={nameInputRef}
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
          {experiment.from_date} → {experiment.to_date}
          {experiment.elapsed_ms > 0 && ` · ${formatDuration(experiment.elapsed_ms)}`} · Created{' '}
          {formatETDateTime(experiment.created_at)}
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
                draft={tagDraftText}
                onDraftChange={(next) => {
                  setTagDraftText(next)
                  if (tagError) setTagError(null)
                }}
                suggestions={allTagsQuery.data ?? []}
              />
              {tagError && <div className="text-xs text-(--e-loss)">{tagError}</div>}
              <div className="flex items-center justify-end gap-2">
                <button
                  type="button"
                  onClick={() => {
                    setEditingTags(false)
                    setTagDraftText('')
                    setTagError(null)
                    updateMetaMutation.reset()
                  }}
                  className="px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) text-sm text-(--e-secondary) hover:text-(--e-ink)"
                >
                  Cancel
                </button>
                <button
                  type="button"
                  disabled={updateMetaMutation.isPending}
                  onClick={handleSaveTags}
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
                  setTagDraftText('')
                  setTagError(null)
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
              <SegmentedControl
                value={basis}
                options={basisOptions}
                onChange={setBasisOverride}
                size="sm"
                ariaLabel="Metric basis"
              />
            </div>
            {basis === 'margin' && (
              <span className="font-mono-num text-xs text-(--e-muted)">
                Peak Margin {formatCurrency(experiment.peak_collateral ?? 0)} · Required Capital{' '}
                {formatCurrency(experiment.required_capital ?? 0)}
              </span>
            )}
          </div>

          {/* Unified Data-Driven KPI Grids */}
          <div className="grid grid-cols-2 md:grid-cols-3 xl:grid-cols-6 gap-3">
            {kpiCards.primary.map((card) => (
              <KpiCard
                key={card.key}
                label={card.label}
                tipTerm={card.tipTerm}
                value={card.value}
                subValue={card.subValue}
                tone={card.tone}
              />
            ))}
          </div>

          {kpiCards.secondary.length > 0 && (
            <div
              className={`grid grid-cols-2 gap-3 ${
                kpiCards.secondary.length === 5 ? 'md:grid-cols-5' : 'md:grid-cols-3 xl:grid-cols-6'
              }`}
            >
              {kpiCards.secondary.map((card) => (
                <KpiCard
                  key={card.key}
                  label={card.label}
                  tipTerm={card.tipTerm}
                  value={card.value}
                  subValue={card.subValue}
                  tone={card.tone}
                />
              ))}
            </div>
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
              ['timeline', 'Lifecycle Timeline', overview?.total_all],
              ['orders', 'Raw Orders', experiment.orders_placed],
              ['ledger', 'Raw Ledger', ledgerTotal],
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
          {detailTab === 'timeline' && (
            <ExperimentTimeline
              experimentId={experiment.id}
              experimentStatus={experiment.status}
              totalAllHint={overview?.total_all}
              pinRiskRunsHint={summary?.pin_risk_runs}
              focusedTradeGroupId={focusedTradeGroupId}
              onClearFocus={() => setFocusedTradeGroupId(null)}
            />
          )}
          {detailTab === 'orders' && (
            <ExperimentOrdersTable
              experimentId={experiment.id}
              experimentStatus={experiment.status}
            />
          )}
          {detailTab === 'ledger' && (
            <ExperimentLedgerTable
              experimentId={experiment.id}
              experimentStatus={experiment.status}
              onTotalLoaded={setLedgerTotal}
            />
          )}
          {detailTab === 'signals' && (
            <ExperimentSignalsTable
              experimentId={experiment.id}
              experimentStatus={experiment.status}
            />
          )}
        </div>
      </div>

      {/* Delete Confirmation Modal */}
      {deleteOpen && (
        <ConfirmModal
          title={`Delete Experiment #${experiment.id}?`}
          tone="danger"
          confirmLabel="Delete Experiment"
          isPending={deleteMutation.isPending}
          error={deleteMutation.isError ? (deleteMutation.error as Error).message : null}
          onConfirm={() => deleteMutation.mutate(experiment.id)}
          onClose={() => setDeleteOpen(false)}
          description={
            <div className="space-y-3">
              <p>
                Permanently delete <strong className="text-(--e-ink)">{experiment.name}</strong> and
                its simulated orders, signals, ledger, and equity curve. Saved portfolios are
                snapshotted and unaffected.
              </p>
              {(experiment.status === 'running' || experiment.status === 'queued') && (
                <div className="rounded-(--r-sm) border border-(--e-caution)/40 bg-(--e-caution-fill) px-3 py-2 text-sm text-(--e-caution)">
                  This experiment is currently {experiment.status} and will be canceled before
                  deletion.
                </div>
              )}
            </div>
          }
        />
      )}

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
