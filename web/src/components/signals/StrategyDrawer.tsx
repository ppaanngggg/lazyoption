import { useQuery } from '@tanstack/react-query'
import { Code2, SlidersHorizontal, X } from 'lucide-react'
import { type ReactNode, useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import {
  api,
  type ExitRuleSpec,
  type FilterSpec,
  type LegSpec,
  type Strategy,
  type StrategyPayload,
  type StrategyPreset,
  type StrategySpec,
} from '../../lib/api'
import { getStrategyMeta } from '../../lib/format'
import { queryKeys } from '../../lib/queryKeys'
import { ConfirmModal } from '../ui/ConfirmModal'
import { BACKDROP_CLASS, INPUT_CLASS } from '../ui/formStyles'
import { useBodyScrollLock, useEscapeOverlay } from '../ui/overlayStack'
import { ConstraintsSection } from './drawer/ConstraintsSection'
import {
  cloneSpec,
  findIndexSymbol,
  fromDraft,
  nextUid,
  normalizeAndValidateJsonSpec,
  parseSymbols,
  type StrategyDraft,
  toDraft,
  validateStrategyForm,
} from './drawer/drawerTypes'
import { EntrySizingSection } from './drawer/EntrySizingSection'
import { ExitsSection } from './drawer/ExitsSection'
import { FiltersSection } from './drawer/FiltersSection'
import { LegsSection } from './drawer/LegsSection'
import { ScheduleSection } from './drawer/ScheduleSection'
import { createDefaultStrategySpec } from './strategyUtils'

interface StrategyDrawerProps {
  open: boolean
  strategy: Strategy | null
  mode?: 'global' | 'backtest'
  readOnly?: boolean
  footerLeft?: ReactNode
  isSaving?: boolean
  errorMessage?: string | null
  onClose: () => void
  onSave?: (payload: StrategyPayload) => void
}

function serializeSnapshot(name: string, spec: StrategySpec): string {
  return JSON.stringify({ name: name.trim(), spec })
}

export function StrategyDrawer({
  open,
  strategy,
  mode = 'global',
  readOnly = false,
  footerLeft,
  isSaving = false,
  errorMessage,
  onClose,
  onSave,
}: StrategyDrawerProps) {
  const isBacktest = mode === 'backtest'
  const titleId = useId()
  const errorBannerRef = useRef<HTMLDivElement>(null)

  const [name, setName] = useState('')
  const [draft, setDraft] = useState<StrategyDraft>(() => toDraft(createDefaultStrategySpec()))
  const [symbolsText, setSymbolsText] = useState('SPY')
  const [fixedTimesText, setFixedTimesText] = useState('10:00')
  const [selectedPreset, setSelectedPreset] = useState<string>('')
  const [editorMode, setEditorMode] = useState<'visual' | 'json'>('visual')
  const [jsonText, setJsonText] = useState('')
  const [localError, setLocalError] = useState<string | null>(null)
  const [initialSnapshot, setInitialSnapshot] = useState('')
  const [confirmDiscardOpen, setConfirmDiscardOpen] = useState(false)
  const [pendingPreset, setPendingPreset] = useState<StrategyPreset | null>(null)

  const prevOpenRef = useRef(false)
  const prevStrategyIdRef = useRef<number | null>(null)

  const presetsQuery = useQuery({
    queryKey: queryKeys.strategyPresets,
    queryFn: api.getStrategyPresets,
    enabled: open && !readOnly,
  })

  const presets = presetsQuery.data ?? []

  // Only initialize/reset drawer form state when opening (false -> true) or when
  // strategy?.id actually changes — never reset on background refetch of the same strategy.
  useEffect(() => {
    const strategyId = strategy?.id ?? null
    const justOpened = open && !prevOpenRef.current
    const switchedStrategy = open && prevOpenRef.current && strategyId !== prevStrategyIdRef.current

    prevOpenRef.current = open
    prevStrategyIdRef.current = strategyId

    if (!open) {
      setConfirmDiscardOpen(false)
      setPendingPreset(null)
      return
    }
    if (!justOpened && !switchedStrategy) return

    setLocalError(null)
    setEditorMode('visual')
    setConfirmDiscardOpen(false)
    setPendingPreset(null)

    if (strategy) {
      const nextDraft = toDraft(strategy.spec ?? createDefaultStrategySpec())
      const nextSymbolsText = nextDraft.symbols.join(', ')
      const nextFixedTimesText = (nextDraft.schedule.fixed_times ?? []).join(', ')
      const canonicalSpec = fromDraft(nextDraft, nextSymbolsText, nextFixedTimesText)

      setName(strategy.name)
      setDraft(nextDraft)
      setSymbolsText(nextSymbolsText)
      setFixedTimesText(nextFixedTimesText)
      setSelectedPreset(strategy.structure || '')
      setJsonText(JSON.stringify(canonicalSpec, null, 2))
      setInitialSnapshot(serializeSnapshot(strategy.name, canonicalSpec))
    } else {
      const defaultSpec = createDefaultStrategySpec()
      const nextDraft = toDraft(defaultSpec)
      const nextSymbolsText = nextDraft.symbols.join(', ')
      const nextFixedTimesText = (nextDraft.schedule.fixed_times ?? []).join(', ')
      const canonicalSpec = fromDraft(nextDraft, nextSymbolsText, nextFixedTimesText)

      setName('')
      setDraft(nextDraft)
      setSymbolsText(nextSymbolsText)
      setFixedTimesText(nextFixedTimesText)
      setSelectedPreset('bull_put_spread')
      setJsonText(JSON.stringify(canonicalSpec, null, 2))
      setInitialSnapshot(serializeSnapshot('', canonicalSpec))
    }
  }, [open, strategy])

  const isDirty = useMemo(() => {
    if (!open || readOnly || !initialSnapshot) return false
    if (editorMode === 'json') {
      try {
        const parsed = JSON.parse(jsonText) as StrategySpec
        return serializeSnapshot(name, parsed) !== initialSnapshot
      } catch {
        return true
      }
    }
    const currentSpec = fromDraft(draft, symbolsText, fixedTimesText)
    return serializeSnapshot(name, currentSpec) !== initialSnapshot
  }, [
    open,
    readOnly,
    initialSnapshot,
    editorMode,
    jsonText,
    name,
    draft,
    symbolsText,
    fixedTimesText,
  ])

  const handleRequestClose = useCallback(() => {
    if (isSaving) return false
    if (!readOnly && isDirty) {
      setConfirmDiscardOpen(true)
      return false
    }
    onClose()
    return true
  }, [isSaving, readOnly, isDirty, onClose])

  useEscapeOverlay(open, handleRequestClose)
  useBodyScrollLock(open)

  const activeError = localError || errorMessage

  useEffect(() => {
    if (activeError && errorBannerRef.current) {
      errorBannerRef.current.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
    }
  }, [activeError])

  if (!open) return null

  const applyPresetImmediately = (preset: StrategyPreset) => {
    const next = cloneSpec(preset.default_spec)
    const curSymbols = parseSymbols(symbolsText)
    if (curSymbols.length > 0) {
      next.symbols = curSymbols
    }
    const nextDraft = toDraft(next)
    const nextSymbolsText = nextDraft.symbols.join(', ')
    const nextFixedTimesText = (nextDraft.schedule.fixed_times ?? []).join(', ')
    const canonicalSpec = fromDraft(nextDraft, nextSymbolsText, nextFixedTimesText)

    setDraft(nextDraft)
    setSymbolsText(nextSymbolsText)
    setFixedTimesText(nextFixedTimesText)
    setSelectedPreset(preset.name)
    setJsonText(JSON.stringify(canonicalSpec, null, 2))
    setLocalError(null)
  }

  const handleSelectPreset = (preset: StrategyPreset) => {
    if (strategy !== null || isDirty) {
      setPendingPreset(preset)
      return
    }
    applyPresetImmediately(preset)
  }

  const switchEditorMode = (nextMode: 'visual' | 'json') => {
    if (nextMode === editorMode) return
    if (nextMode === 'json') {
      const synced = fromDraft(draft, symbolsText, fixedTimesText)
      setJsonText(JSON.stringify(synced, null, 2))
      setLocalError(null)
      setEditorMode('json')
    } else {
      let parsedRaw: unknown
      try {
        parsedRaw = JSON.parse(jsonText)
      } catch (err) {
        setLocalError(err instanceof Error ? `Invalid JSON: ${err.message}` : 'Invalid JSON')
        return
      }
      const normalized = normalizeAndValidateJsonSpec(parsedRaw)
      if ('error' in normalized) {
        setLocalError(`Invalid Strategy Spec: ${normalized.error}`)
        return
      }
      const nextDraft = toDraft(normalized.spec)
      setDraft(nextDraft)
      setSymbolsText(nextDraft.symbols.join(', '))
      setFixedTimesText((nextDraft.schedule.fixed_times ?? []).join(', '))
      setLocalError(null)
      setEditorMode('visual')
    }
  }

  // Leg handlers (with stable uid keys, rename cascade, and dangling anchor cleanup)
  const addLeg = () => {
    setDraft((prev) => {
      const existingIds = new Set(prev.legs.map((l) => l.leg.id))
      let num = prev.legs.length + 1
      while (existingIds.has(`leg_${num}`)) num += 1
      return {
        ...prev,
        legs: [
          ...prev.legs,
          {
            uid: nextUid('leg'),
            leg: {
              id: `leg_${num}`,
              side: 'buy',
              right: 'put',
              qty_ratio: 1,
              dte: prev.legs[0]?.leg.dte ? { ...prev.legs[0].leg.dte } : { min: 0, max: 0 },
              selector: { mode: 'delta', min_delta: 0.05, max_delta: 0.15 },
              liquidity: { max_spread_pct: 0.35 },
            },
          },
        ],
      }
    })
  }

  const updateLeg = (uid: string, updater: (leg: LegSpec) => LegSpec) => {
    setDraft((prev) => ({
      ...prev,
      legs: prev.legs.map((item) =>
        item.uid === uid ? { ...item, leg: updater(item.leg) } : item,
      ),
    }))
  }

  const renameLegId = (uid: string, nextId: string) => {
    setDraft((prev) => {
      const target = prev.legs.find((item) => item.uid === uid)
      const oldId = target?.leg.id ?? ''
      return {
        ...prev,
        legs: prev.legs.map((item) => {
          if (item.uid === uid) {
            return { ...item, leg: { ...item.leg, id: nextId } }
          }
          if (
            oldId &&
            (item.leg.selector.mode === 'offset_from' || item.leg.selector.mode === 'delta_from') &&
            item.leg.selector.anchor_leg_id === oldId
          ) {
            return {
              ...item,
              leg: {
                ...item.leg,
                selector: { ...item.leg.selector, anchor_leg_id: nextId },
              },
            }
          }
          return item
        }),
      }
    })
  }

  const removeLeg = (uid: string) => {
    setDraft((prev) => {
      const removed = prev.legs.find((item) => item.uid === uid)
      const removedId = removed?.leg.id ?? ''
      const remaining = prev.legs.filter((item) => item.uid !== uid)
      return {
        ...prev,
        legs: remaining.map((item) => {
          if (
            removedId &&
            (item.leg.selector.mode === 'offset_from' || item.leg.selector.mode === 'delta_from') &&
            item.leg.selector.anchor_leg_id === removedId
          ) {
            const fallbackAnchor = remaining.find((other) => other.uid !== item.uid)?.leg.id ?? ''
            return {
              ...item,
              leg: {
                ...item.leg,
                selector: { ...item.leg.selector, anchor_leg_id: fallbackAnchor },
              },
            }
          }
          return item
        }),
      }
    })
  }

  // Filter handlers
  const addFilter = () => {
    setDraft((prev) => ({
      ...prev,
      filters: [
        ...prev.filters,
        {
          uid: nextUid('flt'),
          filter: { type: 'orb', window_min: 15, mode: 'breakout_up' } as FilterSpec,
        },
      ],
    }))
  }

  const updateFilter = (uid: string, next: FilterSpec) => {
    setDraft((prev) => ({
      ...prev,
      filters: prev.filters.map((item) => (item.uid === uid ? { ...item, filter: next } : item)),
    }))
  }

  const removeFilter = (uid: string) => {
    setDraft((prev) => ({
      ...prev,
      filters: prev.filters.filter((item) => item.uid !== uid),
    }))
  }

  // Exit rule handlers
  const addExitRule = () => {
    setDraft((prev) => ({
      ...prev,
      exits: [
        ...prev.exits,
        {
          uid: nextUid('ext'),
          rule: {
            name: 'Take Profit',
            trigger: { type: 'profit_pct', value: 0.5 },
            order_type: 'limit',
          } as ExitRuleSpec,
        },
      ],
    }))
  }

  const updateExitRule = (uid: string, next: ExitRuleSpec) => {
    setDraft((prev) => ({
      ...prev,
      exits: prev.exits.map((item) => (item.uid === uid ? { ...item, rule: next } : item)),
    }))
  }

  const removeExitRule = (uid: string) => {
    setDraft((prev) => ({
      ...prev,
      exits: prev.exits.filter((item) => item.uid !== uid),
    }))
  }

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    if (readOnly || !onSave) return
    setLocalError(null)

    let finalSpec: StrategySpec
    if (editorMode === 'json') {
      let parsedRaw: unknown
      try {
        parsedRaw = JSON.parse(jsonText)
      } catch (err) {
        setLocalError(err instanceof Error ? `Invalid JSON: ${err.message}` : 'Invalid JSON')
        return
      }
      const normalized = normalizeAndValidateJsonSpec(parsedRaw)
      if ('error' in normalized) {
        setLocalError(`Invalid Strategy Spec: ${normalized.error}`)
        return
      }
      finalSpec = normalized.spec
    } else {
      finalSpec = fromDraft(draft, symbolsText, fixedTimesText)
    }

    const validationError = validateStrategyForm(name, finalSpec)
    if (validationError) {
      setLocalError(validationError)
      return
    }

    onSave({
      name: name.trim(),
      spec: finalSpec,
    })
  }

  return (
    <div
      className="fixed inset-0 z-50 flex justify-end"
      role="dialog"
      aria-modal="true"
      aria-labelledby={titleId}
    >
      <button
        type="button"
        tabIndex={-1}
        aria-label="Close strategy drawer"
        onClick={handleRequestClose}
        className={BACKDROP_CLASS}
      />

      <div className="relative z-10 w-full max-w-3xl bg-(--e-canvas) border-l border-(--e-hairline) flex flex-col h-full">
        {/* Header */}
        <div className="px-6 py-4 border-b border-(--e-hairline) bg-(--e-surface) flex items-center justify-between gap-4 shrink-0">
          <div className="min-w-0">
            <h2
              id={titleId}
              className="font-serif-editorial text-xl font-normal text-(--e-ink) truncate"
            >
              {readOnly
                ? strategy?.name || 'Strategy Snapshot'
                : strategy
                  ? `Edit Strategy · ${strategy.name}`
                  : isBacktest
                    ? 'New Backtest Strategy'
                    : 'New Strategy'}
            </h2>
            {strategy && (
              <p className="text-xs text-(--e-muted) mt-0.5">
                {getStrategyMeta(strategy.structure).label}
              </p>
            )}
          </div>

          <div className="flex items-center gap-2 shrink-0">
            <div className="inline-flex rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-0.5">
              <button
                type="button"
                onClick={() => switchEditorMode('visual')}
                className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) text-xs font-medium transition-colors ${
                  editorMode === 'visual'
                    ? 'bg-(--e-btn-bg) text-(--e-btn-text)'
                    : 'text-(--e-muted) hover:text-(--e-ink)'
                }`}
              >
                <SlidersHorizontal className="w-3.5 h-3.5" />
                Builder
              </button>
              <button
                type="button"
                onClick={() => switchEditorMode('json')}
                className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-(--r-sm) text-xs font-medium transition-colors ${
                  editorMode === 'json'
                    ? 'bg-(--e-btn-bg) text-(--e-btn-text)'
                    : 'text-(--e-muted) hover:text-(--e-ink)'
                }`}
              >
                <Code2 className="w-3.5 h-3.5" />
                JSON
              </button>
            </div>
            <button
              type="button"
              onClick={handleRequestClose}
              className="p-1.5 rounded-(--r-sm) text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors"
              aria-label="Close drawer"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        {/* Body */}
        <form onSubmit={handleSubmit} noValidate className="flex-1 flex flex-col min-h-0">
          <div className="flex-1 overflow-y-auto px-6 py-5 space-y-6">
            {activeError && (
              <div
                ref={errorBannerRef}
                role="alert"
                className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss) px-3.5 py-2.5 text-sm"
              >
                {activeError}
              </div>
            )}

            {/* Preset Template Selector (create / edit) */}
            {!readOnly && presets.length > 0 && (
              <section className="space-y-2">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-medium uppercase tracking-wider text-(--e-muted)">
                    Start From Preset Template
                  </span>
                  <span className="text-xs text-(--e-muted)">Populates legs &amp; defaults</span>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {presets.map((p) => (
                    <button
                      key={p.name}
                      type="button"
                      onClick={() => handleSelectPreset(p)}
                      title={p.description}
                      className={`px-2.5 py-1 rounded-(--r-sm) border text-xs font-medium transition-colors ${
                        selectedPreset === p.name
                          ? 'border-(--e-ink) bg-(--e-btn-bg) text-(--e-btn-text)'
                          : 'border-(--e-hairline) bg-(--e-surface) text-(--e-secondary) hover:border-(--e-hairline-strong) hover:text-(--e-ink)'
                      }`}
                    >
                      {p.label}
                    </button>
                  ))}
                </div>
              </section>
            )}

            {/* Identity */}
            <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4">
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                <div>
                  <label
                    htmlFor="strategy-name"
                    className="block text-sm font-medium text-(--e-ink) mb-1"
                  >
                    Strategy Name
                  </label>
                  <input
                    id="strategy-name"
                    type="text"
                    value={name}
                    disabled={readOnly}
                    onChange={(e) => setName(e.target.value)}
                    placeholder="e.g. SPY 0DTE Bull Put"
                    className={INPUT_CLASS}
                  />
                </div>
              </div>
            </section>

            {editorMode === 'json' ? (
              <section className="space-y-2">
                <label
                  htmlFor="strategy-spec-json"
                  className="block text-xs font-medium uppercase tracking-wider text-(--e-muted)"
                >
                  Strategy Spec JSON
                </label>
                <textarea
                  id="strategy-spec-json"
                  value={jsonText}
                  readOnly={readOnly}
                  onChange={(e) => setJsonText(e.target.value)}
                  rows={24}
                  spellCheck={false}
                  className={`${INPUT_CLASS} font-mono-num text-xs leading-relaxed`}
                />
              </section>
            ) : (
              <>
                <ScheduleSection
                  symbolsText={symbolsText}
                  fixedTimesText={fixedTimesText}
                  schedule={draft.schedule}
                  readOnly={readOnly}
                  onSymbolsTextChange={setSymbolsText}
                  onFixedTimesTextChange={setFixedTimesText}
                  onScheduleChange={(updater) =>
                    setDraft((prev) => ({ ...prev, schedule: updater(prev.schedule) }))
                  }
                />

                <FiltersSection
                  filters={draft.filters}
                  hasIndexSymbol={Boolean(findIndexSymbol(parseSymbols(symbolsText)))}
                  readOnly={readOnly}
                  onAddFilter={addFilter}
                  onUpdateFilter={updateFilter}
                  onRemoveFilter={removeFilter}
                />

                <LegsSection
                  legs={draft.legs}
                  readOnly={readOnly}
                  onAddLeg={addLeg}
                  onUpdateLeg={updateLeg}
                  onRenameLegId={renameLegId}
                  onRemoveLeg={removeLeg}
                />

                <ConstraintsSection
                  constraints={draft.constraints}
                  readOnly={readOnly}
                  onConstraintsChange={(updater) =>
                    setDraft((prev) => ({ ...prev, constraints: updater(prev.constraints) }))
                  }
                />

                <EntrySizingSection
                  entry={draft.entry}
                  sizing={draft.sizing}
                  maxOpenPositions={draft.max_open_positions}
                  readOnly={readOnly}
                  onEntryChange={(updater) =>
                    setDraft((prev) => ({ ...prev, entry: updater(prev.entry) }))
                  }
                  onSizingChange={(updater) =>
                    setDraft((prev) => ({ ...prev, sizing: updater(prev.sizing) }))
                  }
                  onMaxOpenPositionsChange={(value) =>
                    setDraft((prev) => ({ ...prev, max_open_positions: value }))
                  }
                />

                <ExitsSection
                  exits={draft.exits}
                  readOnly={readOnly}
                  onAddExitRule={addExitRule}
                  onUpdateExitRule={updateExitRule}
                  onRemoveExitRule={removeExitRule}
                />
              </>
            )}
          </div>

          {/* Footer */}
          <div className="px-6 py-3.5 border-t border-(--e-hairline) bg-(--e-surface) flex items-center justify-between gap-3 shrink-0">
            <div>{footerLeft}</div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={handleRequestClose}
                disabled={isSaving}
                className="px-4 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink) disabled:opacity-50"
              >
                {readOnly ? 'Close' : 'Cancel'}
              </button>
              {!readOnly && (
                <button
                  type="submit"
                  disabled={isSaving}
                  className="px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
                >
                  {isSaving ? 'Saving...' : strategy ? 'Save Changes' : 'Create Strategy'}
                </button>
              )}
            </div>
          </div>
        </form>
      </div>

      {confirmDiscardOpen && (
        <ConfirmModal
          title="Discard Unsaved Changes"
          description="You have unsaved edits to this strategy. Discard them and close the drawer?"
          confirmLabel="Discard Changes"
          cancelLabel="Keep Editing"
          tone="caution"
          onConfirm={() => {
            setConfirmDiscardOpen(false)
            onClose()
          }}
          onClose={() => setConfirmDiscardOpen(false)}
        />
      )}

      {pendingPreset && (
        <ConfirmModal
          title="Apply Preset Template"
          description={
            <>
              Applying <span className="font-medium text-(--e-ink)">{pendingPreset.label}</span>{' '}
              will replace the current legs, filters, constraints, sizing, and exit rules (your
              symbols will be kept). Continue?
            </>
          }
          confirmLabel="Apply Preset"
          tone="caution"
          onConfirm={() => {
            const preset = pendingPreset
            setPendingPreset(null)
            applyPresetImmediately(preset)
          }}
          onClose={() => setPendingPreset(null)}
        />
      )}
    </div>
  )
}
