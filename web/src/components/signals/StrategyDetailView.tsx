import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FlaskConical, Link2, Pause, Pencil, Play, Plus, Trash2, Zap, ZapOff } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import {
  type AccountStrategy,
  type AccountStrategyMode,
  api,
  type LegSpec,
  type RankBy,
  type StrategyPayload,
} from '../../lib/api'
import {
  formatCurrency,
  formatETDateTime,
  formatPct,
  getStrategyMeta,
  RANK_BY_META,
} from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { parsePositiveInt } from '../../lib/routing'
import {
  formatExitChip,
  formatExitTitle,
  formatFilterChip,
  formatFilterTitle,
  WEEKDAYS,
} from '../../lib/strategyMeta'
import { AttachStrategyModal } from '../accounts/AttachStrategyModal'
import { ScanRunsPanel } from '../accounts/ScanRunsPanel'
import { NewExperimentModal } from '../experiments/NewExperimentModal'
import { ConfirmModal } from '../ui/ConfirmModal'
import { DetailTopBar } from '../ui/DetailTopBar'
import { InfoTip } from '../ui/InfoTip'
import { StatePanel } from '../ui/StatePanel'
import { StrategyDrawer } from './StrategyDrawer'
import { formatSpecSchedule, formatSpecSizing } from './strategyUtils'

const WEEKDAY_LABEL_BY_ID: Record<number, string> = Object.fromEntries(
  WEEKDAYS.map((w) => [w.id, w.label]),
)

function formatRankByLabel(rankBy?: RankBy): string {
  return RANK_BY_META[rankBy ?? 'risk_adjusted']?.label ?? RANK_BY_META.risk_adjusted.label
}

function formatDeltaRange(minDelta?: number, maxDelta?: number): string {
  const minD = minDelta ?? 0
  const maxD = maxDelta ?? 0
  if (minD > 0 && maxD > 0) {
    return Math.abs(minD - maxD) < 1e-6
      ? `Delta ${minD.toFixed(2)}`
      : `Delta ${minD.toFixed(2)} – ${maxD.toFixed(2)}`
  }
  if (maxD > 0) return `Delta ≤ ${maxD.toFixed(2)}`
  if (minD > 0) return `Delta ≥ ${minD.toFixed(2)}`
  return 'Delta'
}

function formatLegSelector(leg: LegSpec): string {
  const sel = leg.selector
  if (!sel) return '—'
  switch (sel.mode) {
    case 'delta':
      return formatDeltaRange(sel.min_delta, sel.max_delta)
    case 'atm':
      return 'At-the-Money (ATM)'
    case 'offset_from': {
      const offset = sel.strike_offset ?? 0
      const sign = offset >= 0 ? '+' : '-'
      const anchor = sel.anchor_leg_id || 'anchor'
      const tol = sel.max_tolerance ? ` (±$${sel.max_tolerance})` : ''
      return `${anchor} ${sign} $${Math.abs(offset)}${tol}`
    }
    case 'delta_from': {
      const anchor = sel.anchor_leg_id || 'anchor'
      return `${formatDeltaRange(sel.min_delta, sel.max_delta)} from ${anchor}`
    }
    default:
      return sel.mode
  }
}

function formatLegLiquidity(leg: LegSpec): string {
  const liq = leg.liquidity
  if (!liq) return 'Default'
  const parts: string[] = []
  if (liq.max_spread_pct && liq.max_spread_pct > 0) {
    parts.push(`Spread ≤ ${formatPct(liq.max_spread_pct)}`)
  }
  if (liq.max_spread_abs && liq.max_spread_abs > 0) {
    parts.push(`Spread ≤ ${formatCurrency(liq.max_spread_abs)}`)
  }
  if (liq.min_volume && liq.min_volume > 0) {
    parts.push(`Vol ≥ ${liq.min_volume}`)
  }
  return parts.length > 0 ? parts.join(' · ') : 'Default'
}

function bindingKey(binding: AccountStrategy): string {
  return `${binding.broker_account_id}-${binding.strategy_id}`
}

export function StrategyDetailView() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const { strategyId: strategyIdParam } = useParams<{ strategyId: string }>()
  const strategyId = parsePositiveInt(strategyIdParam)

  const [drawerOpen, setDrawerOpen] = useState(false)
  const [attachModalOpen, setAttachModalOpen] = useState(false)
  const [backtestModalOpen, setBacktestModalOpen] = useState(false)
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false)
  const [confirmDetach, setConfirmDetach] = useState<{
    binding: AccountStrategy
    accountName: string
  } | null>(null)
  const [confirmLiveAuto, setConfirmLiveAuto] = useState<{
    binding: AccountStrategy
    accountName: string
  } | null>(null)
  const [mutatingBindingKey, setMutatingBindingKey] = useState<string | null>(null)
  const [banner, setBanner] = useState<{ type: 'ok' | 'err'; text: string } | null>(null)

  const strategiesQuery = useQuery({
    queryKey: queryKeys.strategies,
    queryFn: api.getStrategies,
  })

  const accountStrategiesQuery = useQuery({
    queryKey: queryKeys.accountStrategies(null, strategyId),
    queryFn: () => api.getAccountStrategies({ strategy_id: strategyId }),
    enabled: strategyId !== null,
  })

  const accountsQuery = useQuery({
    queryKey: queryKeys.brokerAccounts,
    queryFn: api.getBrokerAccounts,
  })

  const scanRunsQuery = useQuery({
    queryKey: queryKeys.strategyScanRuns(strategyId ?? 0),
    queryFn: () => api.getScanRuns({ strategy_id: strategyId, limit: 30 }),
    enabled: strategyId !== null,
  })

  const strategies = strategiesQuery.data ?? []
  const strategy = useMemo(
    () => strategies.find((s) => s.id === strategyId) ?? null,
    [strategies, strategyId],
  )

  useEffect(() => {
    if (strategyIdParam !== undefined && strategyId === null) {
      navigate('/strategies', { replace: true })
      return
    }
    if (
      !strategiesQuery.isLoading &&
      !strategiesQuery.isError &&
      strategyId !== null &&
      !strategy
    ) {
      navigate('/strategies', { replace: true })
    }
  }, [
    strategyIdParam,
    strategyId,
    strategiesQuery.isLoading,
    strategiesQuery.isError,
    strategy,
    navigate,
  ])

  const accounts = accountsQuery.data ?? []
  const attachedAccounts = accountStrategiesQuery.data ?? []

  const saveStrategyMutation = useMutation({
    mutationFn: (payload: StrategyPayload) => {
      if (!strategy) throw new Error('Strategy not loaded')
      return api.updateStrategy(strategy.id, payload)
    },
    onSuccess: () => {
      setDrawerOpen(false)
      setBanner({ type: 'ok', text: 'Strategy parameters updated.' })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
    },
  })

  const updateBindingMutation = useMutation({
    mutationFn: ({
      binding,
      mode,
      enabled,
    }: {
      binding: AccountStrategy
      mode?: AccountStrategyMode
      enabled?: boolean
    }) =>
      api.upsertAccountStrategy(binding.broker_account_id, binding.strategy_id, {
        mode: mode ?? binding.mode,
        enabled: enabled ?? binding.enabled,
      }),
    onMutate: ({ binding }) => {
      setMutatingBindingKey(bindingKey(binding))
    },
    onSuccess: () => {
      setConfirmLiveAuto(null)
      queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
    },
    onError: (err) => {
      if (!confirmLiveAuto) {
        setBanner({
          type: 'err',
          text: (err as Error).message || 'Failed to update attached account.',
        })
      }
    },
    onSettled: () => {
      setMutatingBindingKey(null)
    },
  })

  const handleToggleBindingMode = (
    binding: AccountStrategy,
    nextMode: AccountStrategyMode,
    accName: string,
    accEnv: string,
  ) => {
    if (accEnv === 'production' && nextMode === 'auto') {
      updateBindingMutation.reset()
      setConfirmLiveAuto({ binding, accountName: accName })
      return
    }
    updateBindingMutation.mutate({ binding, mode: nextMode })
  }

  const detachMutation = useMutation({
    mutationFn: (binding: AccountStrategy) =>
      api.deleteAccountStrategy(binding.broker_account_id, binding.strategy_id),
    onMutate: (binding) => {
      setMutatingBindingKey(bindingKey(binding))
    },
    onSuccess: () => {
      setConfirmDetach(null)
      queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
    },
    onSettled: () => {
      setMutatingBindingKey(null)
    },
  })

  const deleteStrategyMutation = useMutation({
    mutationFn: (id: number) => api.deleteStrategy(id),
    onSuccess: () => {
      setConfirmDeleteOpen(false)
      queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
      queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
      queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
      navigate('/strategies', { replace: true })
    },
  })

  if (strategiesQuery.isError) {
    return (
      <div className="space-y-4">
        <DetailTopBar parentLabel="Strategies" parentTo="/strategies" currentLabel="Error" />
        <StatePanel
          kind="error"
          title="Failed to load strategy"
          error={strategiesQuery.error}
          onRetry={() => strategiesQuery.refetch()}
        />
      </div>
    )
  }

  if (strategiesQuery.isLoading || !strategy) {
    return <StatePanel kind="loading" message="Loading strategy…" />
  }

  const meta = getStrategyMeta(strategy.structure)
  const spec = strategy.spec
  const legs = spec?.legs ?? []
  const filters = spec?.filters ?? []
  const exits = spec?.exits ?? []
  const constraints = spec?.constraints ?? {}
  const weekdays = spec?.schedule?.weekdays ?? []
  const entryWindow = spec?.schedule?.entry_window

  return (
    <div className="space-y-6">
      {/* Top Breadcrumb + Action Bar */}
      <DetailTopBar
        parentLabel="Strategies"
        parentTo="/strategies"
        currentLabel={`#${strategy.id} · ${meta.shortLabel}`}
        actions={
          <>
            <button
              type="button"
              onClick={() => setBacktestModalOpen(true)}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink) transition-colors"
            >
              <FlaskConical className="w-3.5 h-3.5" />
              Create Backtest
            </button>
            <button
              type="button"
              onClick={() => setAttachModalOpen(true)}
              className="inline-flex items-center gap-1.5 px-3.5 py-1.5 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
            >
              <Link2 className="w-3.5 h-3.5" />
              Attach to Account
            </button>
            <button
              type="button"
              onClick={() => {
                saveStrategyMutation.reset()
                setDrawerOpen(true)
              }}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink) transition-colors"
            >
              <Pencil className="w-3.5 h-3.5" />
              Edit
            </button>
            <button
              type="button"
              onClick={() => {
                deleteStrategyMutation.reset()
                setConfirmDeleteOpen(true)
              }}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-(--e-secondary) hover:text-(--e-loss) hover:border-(--e-loss)/35 hover:bg-(--e-loss-fill) text-sm transition-colors"
              title="Delete strategy"
            >
              <Trash2 className="w-3.5 h-3.5" />
              Delete
            </button>
          </>
        }
      />

      {/* Title & Metadata */}
      <div className="min-w-0 space-y-1.5">
        <div className="flex flex-wrap items-center gap-2.5">
          <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
            {strategy.name}
          </h2>
          <span
            className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border ${meta.badgeClass}`}
          >
            {meta.label}
          </span>
          <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium border border-(--e-hairline) bg-(--e-subtle) text-(--e-secondary)">
            {attachedAccounts.filter((b) => b.enabled).length} running / {attachedAccounts.length}{' '}
            {attachedAccounts.length === 1 ? 'account' : 'accounts'}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-(--e-secondary)">
          <span className="font-mono-num text-(--e-ink)">
            {(spec?.symbols?.length ?? 0) > 0 ? spec.symbols.join(', ') : 'No symbols'}
          </span>
          <span className="text-(--e-muted)">·</span>
          <span className="font-mono-num text-xs text-(--e-muted)">
            Updated {formatETDateTime(strategy.updated_at || strategy.created_at)}
          </span>
        </div>
      </div>

      {/* Status Banner */}
      {banner && (
        <div
          className={`rounded-(--r-sm) border px-4 py-2.5 text-sm flex items-center justify-between ${
            banner.type === 'ok'
              ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
              : 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
          }`}
        >
          <span>{banner.text}</span>
          <button
            type="button"
            onClick={() => setBanner(null)}
            className="text-(--e-secondary) hover:text-(--e-ink) ml-4"
          >
            Dismiss
          </button>
        </div>
      )}

      {/* Strategy Specification Overview (Always Expanded) */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 py-3 border-b border-(--e-hairline) flex items-center justify-between gap-3">
          <h3 className="font-serif-editorial text-base text-(--e-ink)">Strategy Specification</h3>
          <button
            type="button"
            onClick={() => {
              saveStrategyMutation.reset()
              setDrawerOpen(true)
            }}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink) transition-colors"
          >
            <Pencil className="w-3.5 h-3.5" />
            Edit Parameters
          </button>
        </div>

        {/* Core Parameters 4-Column Summary Grid */}
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 border-b border-(--e-hairline)">
          {/* Schedule */}
          <div className="p-4 border-b lg:border-b-0 sm:border-r border-(--e-hairline) space-y-2">
            <p className="text-xs font-medium text-(--e-muted) uppercase tracking-wider">
              Schedule (ET)
            </p>
            <div className="space-y-1 text-sm">
              <div className="flex justify-between gap-2">
                <span className="text-(--e-muted)">Cadence</span>
                <span className="font-mono-num text-(--e-ink) text-right">
                  {formatSpecSchedule(spec)}
                </span>
              </div>
              {entryWindow?.start && entryWindow?.end && (
                <div className="flex justify-between gap-2">
                  <span className="text-(--e-muted)">Entry Window</span>
                  <span className="font-mono-num text-(--e-ink)">
                    {entryWindow.start} – {entryWindow.end}
                  </span>
                </div>
              )}
              <div className="flex justify-between gap-2">
                <span className="text-(--e-muted)">Weekdays</span>
                <span className="font-mono-num text-(--e-ink)">
                  {weekdays.length > 0 && weekdays.length < 5
                    ? weekdays.map((d) => WEEKDAY_LABEL_BY_ID[d] ?? String(d)).join(', ')
                    : 'Mon – Fri'}
                </span>
              </div>
              {spec?.schedule?.blackout_events && spec.schedule.blackout_events.length > 0 && (
                <div className="flex justify-between gap-2">
                  <span className="text-(--e-muted)">Blackout Events</span>
                  <span className="font-mono-num text-(--e-ink)">
                    {spec.schedule.blackout_events.join(', ')}
                  </span>
                </div>
              )}
            </div>
          </div>

          {/* Entry & Execution */}
          <div className="p-4 border-b lg:border-b-0 lg:border-r border-(--e-hairline) space-y-2">
            <p className="text-xs font-medium text-(--e-muted) uppercase tracking-wider">
              Entry &amp; Pricing
            </p>
            <div className="space-y-1 text-sm">
              <div className="flex justify-between gap-2">
                <span className="text-(--e-muted)">Order Type</span>
                <span className="font-mono-num text-(--e-ink) capitalize">
                  {spec?.entry?.order_type ?? 'limit'}
                </span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-(--e-muted)">Valuation Mode</span>
                <span className="font-mono-num text-(--e-ink) capitalize">
                  {spec?.entry?.valuation_mode ?? 'mid'}
                </span>
              </div>
              {spec?.entry?.order_type === 'limit' && (
                <div className="flex justify-between gap-2">
                  <span className="text-(--e-muted)">Limit Concession</span>
                  <span className="font-mono-num text-(--e-ink)">
                    {spec.entry.price_concession
                      ? `${Math.round(spec.entry.price_concession * 100)}% toward natural`
                      : '0% (mid)'}
                  </span>
                </div>
              )}
              <div className="flex justify-between gap-2">
                <span className="text-(--e-muted)">Cancel Timeout</span>
                <span className="font-mono-num text-(--e-ink)">
                  {spec?.entry?.cancel_after_min
                    ? `${spec.entry.cancel_after_min} min${spec.entry.fallback_to_market ? ' → Market' : ''}`
                    : 'Day'}
                </span>
              </div>
            </div>
          </div>

          {/* Sizing & Risk Cap */}
          <div className="p-4 border-b sm:border-b-0 sm:border-r border-(--e-hairline) space-y-2">
            <p className="text-xs font-medium text-(--e-muted) uppercase tracking-wider">
              Sizing &amp; Limits
            </p>
            <div className="space-y-1 text-sm">
              <div className="flex justify-between gap-2">
                <span className="text-(--e-muted)">Position Size</span>
                <span className="font-mono-num text-(--e-ink)">{formatSpecSizing(spec)}</span>
              </div>
              {spec?.sizing?.mode === 'risk_pct' && (
                <div className="flex justify-between gap-2">
                  <span className="text-(--e-muted)">Qty Bounds</span>
                  <span className="font-mono-num text-(--e-ink)">
                    {spec.sizing.min_qty ?? 1} – {spec.sizing.max_qty || '∞'}
                  </span>
                </div>
              )}
              <div className="flex justify-between gap-2">
                <span className="text-(--e-muted)">Max Open Positions</span>
                <span className="font-mono-num text-(--e-ink)">
                  {spec?.max_open_positions ? `${spec.max_open_positions}` : 'Unlimited'}
                </span>
              </div>
            </div>
          </div>

          {/* Candidate Policy & Ranking */}
          <div className="p-4 space-y-2">
            <p className="text-xs font-medium text-(--e-muted) uppercase tracking-wider">
              Selection Policy
            </p>
            <div className="space-y-1 text-sm">
              <div className="flex justify-between gap-2">
                <span className="text-(--e-muted)">Rank By</span>
                <span className="font-mono-num text-(--e-ink) text-right">
                  {formatRankByLabel(constraints.rank_by)}
                </span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-(--e-muted)">Min Yield / POP</span>
                <span className="font-mono-num text-(--e-ink)">
                  {constraints.min_annual_return ? formatPct(constraints.min_annual_return) : '0%'}
                  {' / '}
                  {constraints.min_pop ? formatPct(constraints.min_pop) : 'Any'}
                </span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-(--e-muted)">Credit / Width</span>
                <span className="font-mono-num text-(--e-ink)">
                  {constraints.min_net_credit
                    ? `≥ ${formatCurrency(constraints.min_net_credit)}`
                    : 'Any'}
                  {constraints.min_credit_to_width
                    ? ` · ≥ ${formatPct(constraints.min_credit_to_width)}`
                    : ''}
                  {constraints.max_net_debit
                    ? ` · Debit ≤ ${formatCurrency(constraints.max_net_debit)}`
                    : ''}
                </span>
              </div>
            </div>
          </div>
        </div>

        {/* Legs Breakdown Table */}
        <div className="border-b border-(--e-hairline)">
          <div className="px-4 py-2.5 bg-(--e-canvas)/50 border-b border-(--e-hairline) flex items-center justify-between">
            <span className="text-xs font-medium text-(--e-muted) uppercase tracking-wider">
              Option Legs ({legs.length})
            </span>
          </div>
          {legs.length === 0 ? (
            <div className="px-4 py-4 text-sm text-(--e-muted)">No legs configured.</div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm text-left border-collapse">
                <thead>
                  <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                    <th className="pl-4 pr-3 py-2 font-medium">Leg ID</th>
                    <th className="px-3 py-2 font-medium">Side</th>
                    <th className="px-3 py-2 font-medium">Option</th>
                    <th className="px-3 py-2 font-medium">Ratio</th>
                    <th className="px-3 py-2 font-medium">DTE Range</th>
                    <th className="px-3 py-2 font-medium">Strike Selection</th>
                    <th className="pl-3 pr-4 py-2 font-medium">Liquidity</th>
                  </tr>
                </thead>
                <tbody>
                  {legs.map((leg, idx) => {
                    const minDte = leg.dte?.min ?? 0
                    const maxDte = leg.dte?.max ?? 0
                    const dteLabel =
                      minDte === 0 && maxDte === 0
                        ? '0DTE'
                        : minDte === maxDte
                          ? `${minDte}d`
                          : `${minDte} – ${maxDte}d`
                    return (
                      <tr
                        key={leg.id || idx}
                        className="border-b last:border-b-0 border-(--e-hairline)"
                      >
                        <td className="pl-4 pr-3 py-2.5 font-mono-num text-xs text-(--e-secondary)">
                          {leg.id || `leg_${idx + 1}`}
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap">
                          <span
                            className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium uppercase border ${
                              leg.side === 'sell'
                                ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                                : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-secondary)'
                            }`}
                          >
                            {leg.side}
                          </span>
                        </td>
                        <td className="px-3 py-2.5 font-mono-num uppercase text-(--e-ink)">
                          {leg.right}
                        </td>
                        <td className="px-3 py-2.5 font-mono-num text-(--e-ink)">
                          {leg.qty_ratio || 1}x
                        </td>
                        <td className="px-3 py-2.5 font-mono-num text-(--e-ink) whitespace-nowrap">
                          {dteLabel}
                        </td>
                        <td className="px-3 py-2.5 font-mono-num text-(--e-ink) whitespace-nowrap">
                          {formatLegSelector(leg)}
                        </td>
                        <td className="pl-3 pr-4 py-2.5 font-mono-num text-xs text-(--e-secondary) whitespace-nowrap">
                          {formatLegLiquidity(leg)}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>

        {/* Entry Filters & Exit Rules (2-Column Breakdown) */}
        <div className="grid grid-cols-1 lg:grid-cols-2 divide-y lg:divide-y-0 lg:divide-x divide-(--e-hairline)">
          {/* Entry Filters */}
          <div className="p-4 space-y-2.5">
            <p className="text-xs font-medium text-(--e-muted) uppercase tracking-wider">
              Entry Filters ({filters.length})
            </p>
            {filters.length === 0 ? (
              <p className="text-sm text-(--e-muted)">
                No market filters — strategy scans every scheduled tick.
              </p>
            ) : (
              <div className="space-y-2">
                {filters.map((f) => {
                  const chip = formatFilterChip(f)
                  return (
                    <div
                      key={`${f.type}-${chip}`}
                      className="flex items-center justify-between gap-3 px-3 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas)"
                    >
                      <span className="text-sm text-(--e-ink)">{formatFilterTitle(f)}</span>
                      <span className="font-mono-num text-xs text-(--e-secondary)">{chip}</span>
                    </div>
                  )
                })}
              </div>
            )}
          </div>

          {/* Exit Rules */}
          <div className="p-4 space-y-2.5">
            <p className="text-xs font-medium text-(--e-muted) uppercase tracking-wider">
              Exit Rules ({exits.length})
            </p>
            {exits.length === 0 ? (
              <p className="text-sm text-(--e-muted)">
                Manual exit only — open positions are held until expiration or manual close.
              </p>
            ) : (
              <div className="space-y-2">
                {exits.map((ex) => {
                  const chip = formatExitChip(ex)
                  return (
                    <div
                      key={`${ex.name ?? ''}-${ex.trigger.type}-${chip}`}
                      className="flex items-center justify-between gap-3 px-3 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas)"
                    >
                      <div className="min-w-0">
                        <span className="text-sm text-(--e-ink)">{formatExitTitle(ex)}</span>
                        <span className="text-xs text-(--e-muted) ml-2 uppercase font-mono-num">
                          {ex.order_type || 'limit'}
                        </span>
                      </div>
                      <span className="font-mono-num text-xs text-(--e-secondary) shrink-0">
                        {chip}
                      </span>
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        </div>
      </div>

      {/* Attached Accounts Section */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 py-3 border-b border-(--e-hairline) flex items-center justify-between gap-3">
          <div className="flex items-center gap-1.5">
            <h3 className="font-serif-editorial text-base text-(--e-ink)">Attached Accounts</h3>
            <InfoTip term="account_strategy" />
            <span className="text-xs font-mono-num text-(--e-muted) ml-1">
              ({attachedAccounts.length})
            </span>
          </div>
          <button
            type="button"
            onClick={() => setAttachModalOpen(true)}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink) transition-colors"
          >
            <Plus className="w-3.5 h-3.5" />
            Attach to Account
          </button>
        </div>

        {accountStrategiesQuery.isLoading ? (
          <StatePanel kind="loading" compact message="Loading attached accounts…" />
        ) : accountStrategiesQuery.isError ? (
          <div className="p-4">
            <StatePanel
              kind="error"
              compact
              title="Failed to load attached accounts"
              error={accountStrategiesQuery.error}
              onRetry={() => accountStrategiesQuery.refetch()}
            />
          </div>
        ) : attachedAccounts.length === 0 ? (
          <div className="px-4 py-6 text-center text-sm text-(--e-muted)">
            Not attached to any account — attach this strategy in{' '}
            <span className="text-(--e-ink)">Signal Only</span> or{' '}
            <span className="text-(--e-ink)">Auto</span> mode to run it on schedule and monitor live
            signals, positions, and orders on the account page.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm border-collapse text-left">
              <thead>
                <tr className="border-b border-(--e-hairline) text-xs text-(--e-muted)">
                  <th className="pl-4 pr-3 py-2 font-medium">Account</th>
                  <th className="px-3 py-2 font-medium">Env</th>
                  <th className="px-3 py-2 font-medium">
                    <span className="inline-flex items-center gap-1">
                      Mode <InfoTip term="execution_mode" />
                    </span>
                  </th>
                  <th className="px-3 py-2 font-medium">Status</th>
                  <th className="px-3 py-2 font-medium">Attached</th>
                  <th className="pl-3 pr-4 py-2 font-medium text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {attachedAccounts.map((binding) => {
                  const rowKey = bindingKey(binding)
                  const isRowMutating = mutatingBindingKey === rowKey
                  const matchedAcc = accounts.find((a) => a.id === binding.broker_account_id)
                  const accName =
                    binding.broker_account_name ??
                    matchedAcc?.name ??
                    `Account #${binding.broker_account_id}`
                  const accEnv = binding.broker_account_env ?? matchedAcc?.env ?? 'sandbox'
                  const nextMode: AccountStrategyMode =
                    binding.mode === 'auto' ? 'signal_only' : 'auto'
                  return (
                    <tr
                      key={rowKey}
                      className="border-b last:border-b-0 border-(--e-hairline) hover:bg-(--e-row-active)"
                    >
                      <td className="pl-4 pr-3 py-2.5 whitespace-nowrap">
                        <Link
                          to={`/accounts/${binding.broker_account_id}`}
                          className="font-medium text-(--e-ink) hover:underline"
                        >
                          {accName}
                        </Link>
                      </td>
                      <td className="px-3 py-2.5 whitespace-nowrap">
                        <span
                          className={`inline-flex px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase ${
                            accEnv === 'production'
                              ? 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
                              : 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                          }`}
                        >
                          {accEnv === 'production' ? 'Live' : 'Sandbox'}
                        </span>
                      </td>
                      <td className="px-3 py-2.5 whitespace-nowrap">
                        <span
                          className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-mono-num font-medium border ${
                            binding.mode === 'auto'
                              ? 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
                              : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-secondary)'
                          }`}
                        >
                          {binding.mode === 'auto' ? 'Auto' : 'Signal Only'}
                        </span>
                      </td>
                      <td className="px-3 py-2.5 whitespace-nowrap">
                        <span
                          className={`inline-flex px-2 py-0.5 rounded-(--r-sm) text-xs font-medium border ${
                            binding.enabled
                              ? 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
                              : 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)'
                          }`}
                        >
                          {binding.enabled ? 'Running' : 'Paused'}
                        </span>
                      </td>
                      <td className="px-3 py-2.5 font-mono-num text-xs text-(--e-muted) whitespace-nowrap">
                        {formatETDateTime(binding.created_at)}
                      </td>
                      <td className="pl-3 pr-4 py-2.5 text-right whitespace-nowrap">
                        <div className="inline-flex items-center justify-end gap-1">
                          <button
                            type="button"
                            disabled={isRowMutating}
                            onClick={() =>
                              handleToggleBindingMode(binding, nextMode, accName, accEnv)
                            }
                            title={`Switch to ${nextMode === 'auto' ? 'Auto' : 'Signal Only'} mode`}
                            aria-label={`Switch ${accName} to ${nextMode === 'auto' ? 'Auto' : 'Signal Only'} mode`}
                            className={`p-1.5 rounded-(--r-sm) text-(--e-muted) disabled:opacity-50 transition-colors ${
                              nextMode === 'auto'
                                ? 'hover:text-(--e-caution) hover:bg-(--e-caution-fill)'
                                : 'hover:text-(--e-ink) hover:bg-(--e-subtle)'
                            }`}
                          >
                            {nextMode === 'auto' ? (
                              <Zap className="w-4 h-4" />
                            ) : (
                              <ZapOff className="w-4 h-4" />
                            )}
                          </button>
                          <button
                            type="button"
                            disabled={isRowMutating}
                            onClick={() =>
                              updateBindingMutation.mutate({ binding, enabled: !binding.enabled })
                            }
                            title={binding.enabled ? 'Pause strategy' : 'Resume strategy'}
                            aria-label={`${binding.enabled ? 'Pause' : 'Resume'} ${strategy.name} on ${accName}`}
                            className={`p-1.5 rounded-(--r-sm) text-(--e-muted) disabled:opacity-50 transition-colors ${
                              binding.enabled
                                ? 'hover:text-(--e-ink) hover:bg-(--e-subtle)'
                                : 'hover:text-(--e-profit) hover:bg-(--e-profit-fill)'
                            }`}
                          >
                            {binding.enabled ? (
                              <Pause className="w-4 h-4" />
                            ) : (
                              <Play className="w-4 h-4" />
                            )}
                          </button>
                          <button
                            type="button"
                            disabled={isRowMutating}
                            onClick={() => {
                              detachMutation.reset()
                              setConfirmDetach({ binding, accountName: accName })
                            }}
                            className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-loss) hover:bg-(--e-loss-fill) disabled:opacity-50 transition-colors"
                            title="Detach from account"
                            aria-label={`Detach from ${accName}`}
                          >
                            <Trash2 className="w-4 h-4" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Recent Scan Runs & Diagnostics */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) overflow-hidden">
        <div className="px-4 py-3 border-b border-(--e-hairline) flex items-center justify-between gap-3">
          <div className="flex items-center gap-1.5">
            <h3 className="font-serif-editorial text-base text-(--e-ink)">
              Recent Scan Runs &amp; Diagnostics
            </h3>
            <InfoTip term="scan_diagnostics" />
            <span className="text-xs font-mono-num text-(--e-muted) ml-1">
              ({(scanRunsQuery.data ?? []).length})
            </span>
          </div>
        </div>
        <ScanRunsPanel
          runs={scanRunsQuery.data ?? []}
          isLoading={scanRunsQuery.isLoading}
          isError={scanRunsQuery.isError}
          error={scanRunsQuery.error}
          onRetry={() => void scanRunsQuery.refetch()}
          showStrategyColumn={false}
          emptyMessage="No scheduled scan runs recorded for this strategy yet."
        />
      </div>

      {/* Edit Strategy Drawer */}
      <StrategyDrawer
        open={drawerOpen}
        strategy={strategy}
        isSaving={saveStrategyMutation.isPending}
        errorMessage={
          saveStrategyMutation.isError ? (saveStrategyMutation.error as Error).message : null
        }
        onClose={() => setDrawerOpen(false)}
        onSave={(payload) => saveStrategyMutation.mutate(payload)}
      />

      {attachModalOpen && (
        <AttachStrategyModal
          initialStrategyId={strategy.id}
          attachedAccountIds={attachedAccounts.map((b) => b.broker_account_id)}
          onAttached={(accountId) => navigate(`/accounts/${accountId}`)}
          onClose={() => setAttachModalOpen(false)}
        />
      )}

      {backtestModalOpen && (
        <NewExperimentModal
          initialStrategy={strategy}
          onCreated={(exp) => {
            setBacktestModalOpen(false)
            navigate(`/experiments/${exp.id}`)
          }}
          onClose={() => setBacktestModalOpen(false)}
        />
      )}

      {confirmDeleteOpen && (
        <ConfirmModal
          title="Delete Strategy"
          description={
            <>
              Delete strategy <span className="font-medium text-(--e-ink)">{strategy.name}</span>?
              It will be detached from all accounts, preserving historical signals, orders, and
              positions.
            </>
          }
          confirmLabel="Delete Strategy"
          tone="danger"
          isPending={deleteStrategyMutation.isPending}
          error={
            deleteStrategyMutation.isError ? (deleteStrategyMutation.error as Error).message : null
          }
          onConfirm={() => deleteStrategyMutation.mutate(strategy.id)}
          onClose={() => {
            deleteStrategyMutation.reset()
            setConfirmDeleteOpen(false)
          }}
        />
      )}

      {confirmLiveAuto && (
        <ConfirmModal
          title="Enable Live Auto Execution?"
          description={
            <>
              Switch <span className="font-medium text-(--e-ink)">{strategy.name}</span> on live
              account{' '}
              <span className="font-medium text-(--e-ink)">{confirmLiveAuto.accountName}</span> from{' '}
              <span className="font-mono-num">Signal Only</span> to{' '}
              <span className="font-mono-num text-(--e-caution)">Auto</span>? Qualifying signals
              will automatically submit real broker orders.
            </>
          }
          confirmLabel="Enable Auto"
          tone="caution"
          isPending={updateBindingMutation.isPending}
          error={
            updateBindingMutation.isError ? (updateBindingMutation.error as Error).message : null
          }
          onConfirm={() =>
            updateBindingMutation.mutate({ binding: confirmLiveAuto.binding, mode: 'auto' })
          }
          onClose={() => {
            updateBindingMutation.reset()
            setConfirmLiveAuto(null)
          }}
        />
      )}

      {confirmDetach && (
        <ConfirmModal
          title="Detach Account"
          description={
            <>
              Detach <span className="font-medium text-(--e-ink)">{strategy.name}</span> from{' '}
              <span className="font-medium text-(--e-ink)">{confirmDetach.accountName}</span>?
              Existing open positions and order history will not be affected.
            </>
          }
          confirmLabel="Detach"
          tone="danger"
          isPending={detachMutation.isPending}
          error={detachMutation.isError ? (detachMutation.error as Error).message : null}
          onConfirm={() => detachMutation.mutate(confirmDetach.binding)}
          onClose={() => {
            detachMutation.reset()
            setConfirmDetach(null)
          }}
        />
      )}
    </div>
  )
}
