import { Plus, Trash2 } from 'lucide-react'
import type { FilterSpec, FilterType } from '../../../lib/api'
import { FILTER_TYPE_META } from '../../../lib/strategyMeta'
import { InfoTip } from '../../ui/InfoTip'
import { type SelectOption, SelectWithHints } from '../../ui/SelectWithHints'
import type { DraftFilter } from './drawerTypes'
import { NumericField } from './NumericField'

const FILTER_TYPE_OPTIONS: readonly SelectOption<FilterType>[] = (
  Object.keys(FILTER_TYPE_META) as FilterType[]
).map((type) => ({
  value: type,
  label: FILTER_TYPE_META[type].label,
  description: FILTER_TYPE_META[type].description,
}))

const ORB_MODE_OPTIONS: readonly SelectOption<'breakout_up' | 'breakout_down' | 'inside_range'>[] =
  [
    {
      value: 'breakout_up',
      label: 'Breakout Up',
      description: 'Passes only when spot price is strictly above the Opening Range High.',
    },
    {
      value: 'breakout_down',
      label: 'Breakout Down',
      description: 'Passes only when spot price is strictly below the Opening Range Low.',
    },
    {
      value: 'inside_range',
      label: 'Inside Range',
      description: 'Passes only when spot price stays within [ORB Low, ORB High].',
    },
  ]

const VWAP_RELATION_OPTIONS: readonly SelectOption<'above' | 'below'>[] = [
  {
    value: 'above',
    label: 'Spot Above VWAP',
    description:
      'Passes only when underlying spot price is strictly above today’s cumulative VWAP (bullish intraday bias).',
  },
  {
    value: 'below',
    label: 'Spot Below VWAP',
    description:
      'Passes only when underlying spot price is strictly below today’s cumulative VWAP (bearish intraday bias).',
  },
]

const VOL_METRIC_OPTIONS: readonly SelectOption<'atm_iv' | 'expected_move_pct'>[] = [
  {
    value: 'atm_iv',
    label: 'ATM IV',
    description:
      'Nearest-expiration at-the-money implied volatility as a decimal (e.g. 0.20 = 20% IV).',
  },
  {
    value: 'expected_move_pct',
    label: 'Expected Move %',
    description:
      'Nearest-expiration ATM straddle mid-price divided by spot (e.g. 0.015 = 1.5% implied move).',
  },
]

const MOMENTUM_METRIC_OPTIONS: readonly SelectOption<
  'session_move_pct' | 'rolling_return_pct' | 'range_to_em'
>[] = [
  {
    value: 'session_move_pct',
    label: 'Day Move from Open %',
    description:
      'Intraday return from today’s session open to current spot: (spot − open) / open (decimal, e.g. 0.01 = 1%).',
  },
  {
    value: 'rolling_return_pct',
    label: 'Recent N-Minute Return %',
    description:
      'Return from the close of the completed 1-minute bar N minutes ago to current spot (decimal, e.g. 0.01 = 1%).',
  },
  {
    value: 'range_to_em',
    label: 'Session Range / Expected Move',
    description:
      'Today’s realized high-low range divided by the ATM straddle expected dollar move (ratio, 1.0 = full expected move).',
  },
]

interface FiltersSectionProps {
  filters: DraftFilter[]
  hasIndexSymbol?: boolean
  readOnly: boolean
  onAddFilter: () => void
  onUpdateFilter: (uid: string, next: FilterSpec) => void
  onRemoveFilter: (uid: string) => void
}

export function FiltersSection({
  filters,
  hasIndexSymbol = false,
  readOnly,
  onAddFilter,
  onUpdateFilter,
  onRemoveFilter,
}: FiltersSectionProps) {
  return (
    <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-3">
      <div className="flex items-center justify-between">
        <h3 className="text-base font-medium text-(--e-ink)">
          Market Filters <InfoTip term="market_filters" />
        </h3>
        {!readOnly && (
          <button
            type="button"
            onClick={onAddFilter}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink)"
          >
            <Plus className="w-3.5 h-3.5" />
            Add Filter
          </button>
        )}
      </div>

      {filters.length === 0 ? (
        <p className="text-xs text-(--e-muted)">
          No market filters configured (strategy scans on every scheduled slot).
        </p>
      ) : (
        <div className="space-y-2.5">
          {filters.map(({ uid, filter: f }) => (
            <div
              key={uid}
              className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3 space-y-2.5"
            >
              <div className="flex items-center justify-between gap-2">
                <SelectWithHints
                  value={f.type}
                  options={FILTER_TYPE_OPTIONS}
                  disabled={readOnly}
                  ariaLabel="Filter Type"
                  className="w-full max-w-xs"
                  onChange={(nextType) => {
                    if (nextType === 'orb') {
                      onUpdateFilter(uid, {
                        type: 'orb',
                        window_min: 15,
                        mode: 'breakout_up',
                      })
                    } else if (nextType === 'trend') {
                      onUpdateFilter(uid, {
                        type: 'trend',
                        indicator: 'vwap',
                        relation: 'above',
                      })
                    } else if (nextType === 'gap') {
                      onUpdateFilter(uid, {
                        type: 'gap',
                        has_min: true,
                        min: -0.01,
                        has_max: true,
                        max: 0.01,
                      })
                    } else if (nextType === 'vol_regime') {
                      onUpdateFilter(uid, {
                        type: 'vol_regime',
                        metric: 'atm_iv',
                        has_min: true,
                        min: 0.1,
                        has_max: true,
                        max: 0.35,
                      })
                    } else {
                      onUpdateFilter(uid, {
                        type: 'intraday_momentum',
                        metric: 'session_move_pct',
                        has_min: true,
                        min: -0.01,
                        has_max: true,
                        max: 0.03,
                      })
                    }
                  }}
                />
                {!readOnly && (
                  <button
                    type="button"
                    onClick={() => onRemoveFilter(uid)}
                    className="p-1 text-(--e-muted) hover:text-(--e-loss)"
                    title="Remove filter"
                    aria-label="Remove filter"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                )}
              </div>

              {f.type === 'orb' && (
                <div className="grid grid-cols-2 gap-3">
                  <NumericField
                    id={`${uid}-orb-window`}
                    label="Window (min)"
                    integer
                    min={1}
                    fallback={15}
                    value={f.window_min ?? 15}
                    disabled={readOnly}
                    onChange={(val) =>
                      onUpdateFilter(uid, {
                        ...f,
                        window_min: val ?? 15,
                      })
                    }
                  />
                  <div>
                    <span className="block text-xs text-(--e-muted) mb-1">Mode</span>
                    <SelectWithHints
                      value={
                        (f.mode as 'breakout_up' | 'breakout_down' | 'inside_range') ??
                        'breakout_up'
                      }
                      options={ORB_MODE_OPTIONS}
                      disabled={readOnly}
                      ariaLabel="ORB Mode"
                      onChange={(nextMode) => onUpdateFilter(uid, { ...f, mode: nextMode })}
                    />
                  </div>
                </div>
              )}

              {f.type === 'trend' && (
                <div className="space-y-2.5">
                  <div className="max-w-xs">
                    <span className="block text-xs text-(--e-muted) mb-1">Condition</span>
                    <SelectWithHints
                      value={(f.relation as 'above' | 'below') ?? 'above'}
                      options={VWAP_RELATION_OPTIONS}
                      disabled={readOnly}
                      ariaLabel="VWAP Condition"
                      onChange={(nextRel) =>
                        onUpdateFilter(uid, {
                          ...f,
                          indicator: 'vwap',
                          relation: nextRel,
                        })
                      }
                    />
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <NumericField
                      id={`${uid}-min-distance`}
                      label="Min distance from VWAP (decimal, e.g. 0.005 = 0.5%)"
                      step="0.001"
                      min={0}
                      nullable
                      placeholder="None"
                      value={f.has_min_distance ? (f.min_distance ?? 0) : undefined}
                      disabled={readOnly}
                      onChange={(val) =>
                        onUpdateFilter(uid, {
                          ...f,
                          has_min_distance: val !== undefined,
                          min_distance: val ?? 0,
                        })
                      }
                    />
                    <NumericField
                      id={`${uid}-max-distance`}
                      label="Max distance from VWAP (decimal, e.g. 0.005 = 0.5%)"
                      step="0.001"
                      min={0}
                      nullable
                      placeholder="None"
                      value={f.has_max_distance ? (f.max_distance ?? 0) : undefined}
                      disabled={readOnly}
                      onChange={(val) =>
                        onUpdateFilter(uid, {
                          ...f,
                          has_max_distance: val !== undefined,
                          max_distance: val ?? 0,
                        })
                      }
                    />
                  </div>
                  {hasIndexSymbol &&
                    (!f.indicator || f.indicator.trim().toLowerCase() === 'vwap') && (
                      <p className="text-xs text-(--e-caution)">
                        Index symbols (XSP, SPX, SPXW) have no trading volume and do not support
                        VWAP trend filters.
                      </p>
                    )}
                </div>
              )}

              {(f.type === 'gap' || f.type === 'vol_regime' || f.type === 'intraday_momentum') && (
                <div className="space-y-2.5">
                  {f.type === 'intraday_momentum' && (
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                      <div>
                        <span className="block text-xs text-(--e-muted) mb-1">Metric</span>
                        <SelectWithHints
                          value={
                            (f.metric as
                              | 'session_move_pct'
                              | 'rolling_return_pct'
                              | 'range_to_em') ?? 'session_move_pct'
                          }
                          options={MOMENTUM_METRIC_OPTIONS}
                          disabled={readOnly}
                          ariaLabel="Intraday Momentum Metric"
                          onChange={(nextMetric) =>
                            onUpdateFilter(uid, {
                              ...f,
                              metric: nextMetric,
                              window_min: nextMetric === 'rolling_return_pct' ? 30 : undefined,
                            })
                          }
                        />
                      </div>
                      {f.metric === 'rolling_return_pct' && (
                        <NumericField
                          id={`${uid}-momentum-window`}
                          label="Lookback Window (min)"
                          integer
                          min={1}
                          max={390}
                          fallback={30}
                          value={f.window_min ?? 30}
                          disabled={readOnly}
                          onChange={(val) =>
                            onUpdateFilter(uid, {
                              ...f,
                              window_min: val ?? 30,
                            })
                          }
                        />
                      )}
                    </div>
                  )}
                  <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                    {f.type === 'vol_regime' && (
                      <div>
                        <span className="block text-xs text-(--e-muted) mb-1">Metric</span>
                        <SelectWithHints
                          value={(f.metric as 'atm_iv' | 'expected_move_pct') ?? 'atm_iv'}
                          options={VOL_METRIC_OPTIONS}
                          disabled={readOnly}
                          ariaLabel="Volatility Metric"
                          onChange={(nextMetric) =>
                            onUpdateFilter(uid, { ...f, metric: nextMetric })
                          }
                        />
                      </div>
                    )}
                    <NumericField
                      id={`${uid}-min`}
                      label={
                        f.type === 'intraday_momentum' && f.metric === 'range_to_em'
                          ? 'Min ratio (e.g. 1.0 = 1x expected move)'
                          : 'Min (decimal, e.g. 0.01 = 1%)'
                      }
                      step="0.001"
                      nullable
                      placeholder="None"
                      value={f.has_min ? (f.min ?? 0) : undefined}
                      disabled={readOnly}
                      onChange={(val) =>
                        onUpdateFilter(uid, {
                          ...f,
                          has_min: val !== undefined,
                          min: val ?? 0,
                        })
                      }
                    />
                    <NumericField
                      id={`${uid}-max`}
                      label={
                        f.type === 'intraday_momentum' && f.metric === 'range_to_em'
                          ? 'Max ratio (e.g. 1.0 = 1x expected move)'
                          : 'Max (decimal, e.g. 0.01 = 1%)'
                      }
                      step="0.001"
                      nullable
                      placeholder="None"
                      value={f.has_max ? (f.max ?? 0) : undefined}
                      disabled={readOnly}
                      onChange={(val) =>
                        onUpdateFilter(uid, {
                          ...f,
                          has_max: val !== undefined,
                          max: val ?? 0,
                        })
                      }
                    />
                  </div>
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </section>
  )
}
