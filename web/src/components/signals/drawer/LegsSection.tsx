import { Plus, Trash2 } from 'lucide-react'
import type { LegSelectorMode, LegSpec } from '../../../lib/api'
import { INPUT_CLASS } from '../../ui/formStyles'
import { type SelectOption, SelectWithHints } from '../../ui/SelectWithHints'
import type { DraftLeg } from './drawerTypes'
import { NumericField } from './NumericField'

const LEG_SIDE_OPTIONS: readonly SelectOption<'sell' | 'buy'>[] = [
  {
    value: 'sell',
    label: 'Sell',
    description:
      'Short option leg: collects premium upfront (credit) and carries assignment obligation.',
  },
  {
    value: 'buy',
    label: 'Buy',
    description:
      'Long option leg: pays premium upfront (debit) for directional exposure or defined-risk wing protection.',
  },
]

const LEG_RIGHT_OPTIONS: readonly SelectOption<'put' | 'call'>[] = [
  {
    value: 'put',
    label: 'Put',
    description: 'Put option contract (gains value when the underlying falls below the strike).',
  },
  {
    value: 'call',
    label: 'Call',
    description: 'Call option contract (gains value when the underlying rises above the strike).',
  },
]

const LEG_SELECTOR_OPTIONS: readonly SelectOption<LegSelectorMode>[] = [
  {
    value: 'delta',
    label: 'Target Delta Range',
    description:
      'Selects contracts whose absolute Black-Scholes |Delta| falls within [Min |Delta|, Max |Delta|].',
  },
  {
    value: 'atm',
    label: 'At-The-Money (ATM)',
    description: 'Selects the strike closest to the current underlying spot price.',
  },
  {
    value: 'offset_from',
    label: 'Strike Offset From Leg',
    description:
      'Anchors this leg’s strike at Anchor Strike + Offset ($) within Max Tolerance (e.g. −$5 wing for a bull put spread).',
  },
  {
    value: 'delta_from',
    label: 'Delta Range From Leg',
    description:
      'Matches the anchor leg’s expiration and selects a strike within [Min |Delta|, Max |Delta|].',
  },
]

interface LegsSectionProps {
  legs: DraftLeg[]
  readOnly: boolean
  onAddLeg: () => void
  onUpdateLeg: (uid: string, updater: (leg: LegSpec) => LegSpec) => void
  onRenameLegId: (uid: string, nextId: string) => void
  onRemoveLeg: (uid: string) => void
}

export function LegsSection({
  legs,
  readOnly,
  onAddLeg,
  onUpdateLeg,
  onRenameLegId,
  onRemoveLeg,
}: LegsSectionProps) {
  return (
    <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-3">
      <div className="flex items-center justify-between">
        <h3 className="text-base font-medium text-(--e-ink)">Option Legs ({legs.length})</h3>
        {!readOnly && (
          <button
            type="button"
            onClick={onAddLeg}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink)"
          >
            <Plus className="w-3.5 h-3.5" />
            Add Leg
          </button>
        )}
      </div>

      <div className="space-y-3">
        {legs.map(({ uid, leg }) => {
          const otherLegs = legs.filter((other) => other.uid !== uid)
          const otherLegIds = otherLegs.map((other) => other.leg.id).filter(Boolean)
          const currentAnchor = leg.selector.anchor_leg_id ?? ''
          const hasDanglingAnchor = Boolean(currentAnchor) && !otherLegIds.includes(currentAnchor)
          const defaultAnchor = otherLegIds[0] ?? ''

          return (
            <div
              key={uid}
              className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3.5 space-y-3"
            >
              <div className="flex items-center justify-between gap-2">
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 flex-1">
                  <div>
                    <label htmlFor={`${uid}-id`} className="block text-xs text-(--e-muted) mb-1">
                      Leg ID
                    </label>
                    <input
                      id={`${uid}-id`}
                      type="text"
                      value={leg.id}
                      disabled={readOnly}
                      onChange={(e) => onRenameLegId(uid, e.target.value)}
                      className={`${INPUT_CLASS} font-mono-num`}
                    />
                  </div>
                  <div>
                    <span className="block text-xs text-(--e-muted) mb-1">Side</span>
                    <SelectWithHints
                      value={leg.side}
                      options={LEG_SIDE_OPTIONS}
                      disabled={readOnly}
                      ariaLabel="Leg Side"
                      onChange={(nextSide) => onUpdateLeg(uid, (l) => ({ ...l, side: nextSide }))}
                    />
                  </div>
                  <div>
                    <span className="block text-xs text-(--e-muted) mb-1">Right</span>
                    <SelectWithHints
                      value={leg.right}
                      options={LEG_RIGHT_OPTIONS}
                      disabled={readOnly}
                      ariaLabel="Leg Right"
                      onChange={(nextRight) =>
                        onUpdateLeg(uid, (l) => ({ ...l, right: nextRight }))
                      }
                    />
                  </div>
                  <NumericField
                    id={`${uid}-ratio`}
                    label="Ratio"
                    integer
                    min={1}
                    fallback={1}
                    value={leg.qty_ratio ?? 1}
                    disabled={readOnly}
                    onChange={(val) =>
                      onUpdateLeg(uid, (l) => ({ ...l, qty_ratio: Math.max(1, val ?? 1) }))
                    }
                  />
                </div>
                {!readOnly && legs.length > 1 && (
                  <button
                    type="button"
                    onClick={() => onRemoveLeg(uid)}
                    className="p-1 text-(--e-muted) hover:text-(--e-loss) self-end mb-1.5"
                    title="Remove leg"
                    aria-label={`Remove leg ${leg.id || uid}`}
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                )}
              </div>

              {/* Per-leg DTE & Selector */}
              <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
                <NumericField
                  id={`${uid}-min-dte`}
                  label="Min DTE"
                  infoTip="dte"
                  integer
                  min={0}
                  fallback={0}
                  value={leg.dte?.min ?? 0}
                  disabled={readOnly}
                  onChange={(val) =>
                    onUpdateLeg(uid, (l) => ({ ...l, dte: { ...l.dte, min: val ?? 0 } }))
                  }
                />
                <NumericField
                  id={`${uid}-max-dte`}
                  label="Max DTE"
                  integer
                  min={0}
                  fallback={0}
                  value={leg.dte?.max ?? 0}
                  disabled={readOnly}
                  onChange={(val) =>
                    onUpdateLeg(uid, (l) => ({ ...l, dte: { ...l.dte, max: val ?? 0 } }))
                  }
                />
                <div className="col-span-2">
                  <span className="block text-xs text-(--e-muted) mb-1">Strike Selector</span>
                  <SelectWithHints
                    value={leg.selector.mode}
                    options={LEG_SELECTOR_OPTIONS}
                    disabled={readOnly}
                    ariaLabel="Strike Selector"
                    onChange={(m) => {
                      onUpdateLeg(uid, (l) => ({
                        ...l,
                        selector:
                          m === 'delta'
                            ? { mode: 'delta', min_delta: 0.1, max_delta: 0.25 }
                            : m === 'atm'
                              ? { mode: 'atm' }
                              : m === 'offset_from'
                                ? {
                                    mode: 'offset_from',
                                    anchor_leg_id: defaultAnchor,
                                    strike_offset: l.right === 'put' ? -5 : 5,
                                    max_tolerance: 0,
                                  }
                                : {
                                    mode: 'delta_from',
                                    anchor_leg_id: defaultAnchor,
                                    min_delta: 0.03,
                                    max_delta: 0.1,
                                  },
                      }))
                    }}
                  />
                </div>
              </div>

              {/* Selector-specific inputs */}
              {(leg.selector.mode === 'delta' || leg.selector.mode === 'delta_from') && (
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                  {leg.selector.mode === 'delta_from' && (
                    <div>
                      <label
                        htmlFor={`${uid}-anchor-delta`}
                        className="block text-xs text-(--e-muted) mb-1"
                      >
                        Anchor Leg
                      </label>
                      <select
                        id={`${uid}-anchor-delta`}
                        value={currentAnchor}
                        disabled={readOnly || otherLegIds.length === 0}
                        onChange={(e) =>
                          onUpdateLeg(uid, (l) => ({
                            ...l,
                            selector: { ...l.selector, anchor_leg_id: e.target.value },
                          }))
                        }
                        className={`${INPUT_CLASS} font-mono-num`}
                      >
                        {otherLegIds.length === 0 ? (
                          <option value="">Add another leg first</option>
                        ) : (
                          <>
                            {!currentAnchor && <option value="">Select anchor leg…</option>}
                            {hasDanglingAnchor && (
                              <option value={currentAnchor}>{currentAnchor} (missing leg)</option>
                            )}
                            {otherLegIds.map((id) => (
                              <option key={id} value={id}>
                                {id}
                              </option>
                            ))}
                          </>
                        )}
                      </select>
                    </div>
                  )}
                  <NumericField
                    id={`${uid}-min-delta`}
                    label="Min |Delta| (0–1)"
                    step="0.01"
                    min={0}
                    max={1}
                    fallback={0}
                    value={leg.selector.min_delta ?? 0}
                    disabled={readOnly}
                    onChange={(val) =>
                      onUpdateLeg(uid, (l) => ({
                        ...l,
                        selector: { ...l.selector, min_delta: val ?? 0 },
                      }))
                    }
                  />
                  <NumericField
                    id={`${uid}-max-delta`}
                    label="Max |Delta| (0–1)"
                    step="0.01"
                    min={0}
                    max={1}
                    fallback={0}
                    value={leg.selector.max_delta ?? 0}
                    disabled={readOnly}
                    onChange={(val) =>
                      onUpdateLeg(uid, (l) => ({
                        ...l,
                        selector: { ...l.selector, max_delta: val ?? 0 },
                      }))
                    }
                  />
                </div>
              )}

              {leg.selector.mode === 'offset_from' && (
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                  <div>
                    <label
                      htmlFor={`${uid}-anchor-offset`}
                      className="block text-xs text-(--e-muted) mb-1"
                    >
                      Anchor Leg
                    </label>
                    <select
                      id={`${uid}-anchor-offset`}
                      value={currentAnchor}
                      disabled={readOnly || otherLegIds.length === 0}
                      onChange={(e) =>
                        onUpdateLeg(uid, (l) => ({
                          ...l,
                          selector: { ...l.selector, anchor_leg_id: e.target.value },
                        }))
                      }
                      className={`${INPUT_CLASS} font-mono-num`}
                    >
                      {otherLegIds.length === 0 ? (
                        <option value="">Add another leg first</option>
                      ) : (
                        <>
                          {!currentAnchor && <option value="">Select anchor leg…</option>}
                          {hasDanglingAnchor && (
                            <option value={currentAnchor}>{currentAnchor} (missing leg)</option>
                          )}
                          {otherLegIds.map((id) => (
                            <option key={id} value={id}>
                              {id}
                            </option>
                          ))}
                        </>
                      )}
                    </select>
                  </div>
                  <NumericField
                    id={`${uid}-strike-offset`}
                    label="Strike Offset ($)"
                    step="0.5"
                    fallback={0}
                    value={leg.selector.strike_offset ?? 0}
                    disabled={readOnly}
                    onChange={(val) =>
                      onUpdateLeg(uid, (l) => ({
                        ...l,
                        selector: { ...l.selector, strike_offset: val ?? 0 },
                      }))
                    }
                  />
                  <NumericField
                    id={`${uid}-max-tol`}
                    label="Max Tolerance ($)"
                    infoTip="max_tolerance"
                    step="0.5"
                    min={0}
                    fallback={0}
                    value={leg.selector.max_tolerance ?? 0}
                    disabled={readOnly}
                    onChange={(val) =>
                      onUpdateLeg(uid, (l) => ({
                        ...l,
                        selector: { ...l.selector, max_tolerance: val ?? 0 },
                      }))
                    }
                  />
                </div>
              )}

              {/* Per-leg Liquidity */}
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5 pt-1 border-t border-(--e-hairline)">
                <NumericField
                  id={`${uid}-max-spread-pct`}
                  label="Max Spread (0.25 = 25%)"
                  infoTip="max_spread"
                  step="0.01"
                  min={0}
                  fallback={0}
                  value={leg.liquidity?.max_spread_pct ?? 0}
                  disabled={readOnly}
                  onChange={(val) =>
                    onUpdateLeg(uid, (l) => ({
                      ...l,
                      liquidity: { ...l.liquidity, max_spread_pct: val ?? 0 },
                    }))
                  }
                />
                <NumericField
                  id={`${uid}-max-spread-abs`}
                  label="Max Spread ($)"
                  infoTip="max_spread_abs"
                  step="0.01"
                  min={0}
                  fallback={0}
                  value={leg.liquidity?.max_spread_abs ?? 0}
                  disabled={readOnly}
                  onChange={(val) =>
                    onUpdateLeg(uid, (l) => ({
                      ...l,
                      liquidity: { ...l.liquidity, max_spread_abs: val ?? 0 },
                    }))
                  }
                />
                <NumericField
                  id={`${uid}-min-vol`}
                  label="Min Volume"
                  infoTip="min_volume"
                  integer
                  min={0}
                  fallback={0}
                  value={leg.liquidity?.min_volume ?? 0}
                  disabled={readOnly}
                  onChange={(val) =>
                    onUpdateLeg(uid, (l) => ({
                      ...l,
                      liquidity: { ...l.liquidity, min_volume: val ?? 0 },
                    }))
                  }
                />
              </div>
            </div>
          )
        })}
      </div>
    </section>
  )
}
