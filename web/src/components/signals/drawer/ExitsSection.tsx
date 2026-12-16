import { Plus, Trash2 } from 'lucide-react'
import type { ExitRuleSpec, ExitTriggerType, OrderType } from '../../../lib/api'
import { EXIT_TRIGGER_META } from '../../../lib/strategyMeta'
import { INPUT_CLASS } from '../../ui/formStyles'
import { InfoTip } from '../../ui/InfoTip'
import { type SelectOption, SelectWithHints } from '../../ui/SelectWithHints'
import type { DraftExitRule } from './drawerTypes'
import { NumericField } from './NumericField'

const EXIT_TRIGGER_OPTIONS: readonly SelectOption<ExitTriggerType>[] = (
  Object.keys(EXIT_TRIGGER_META) as ExitTriggerType[]
).map((type) => ({
  value: type,
  label: EXIT_TRIGGER_META[type].label,
  description: EXIT_TRIGGER_META[type].description,
}))

const EXIT_ORDER_OPTIONS: readonly SelectOption<OrderType>[] = [
  {
    value: 'limit',
    label: 'Limit Exit',
    description: 'Submits a limit order to close the position at the current mid price.',
  },
  {
    value: 'market',
    label: 'Market Exit',
    description:
      'Submits a market order to guarantee immediate exit fill (recommended for stop-loss and EOD exits).',
  },
]

interface ExitsSectionProps {
  exits: DraftExitRule[]
  readOnly: boolean
  onAddExitRule: () => void
  onUpdateExitRule: (uid: string, next: ExitRuleSpec) => void
  onRemoveExitRule: (uid: string) => void
}

export function ExitsSection({
  exits,
  readOnly,
  onAddExitRule,
  onUpdateExitRule,
  onRemoveExitRule,
}: ExitsSectionProps) {
  return (
    <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-3">
      <div className="flex items-center justify-between">
        <h3 className="text-base font-medium text-(--e-ink)">
          Exit Rules <InfoTip term="exit_rules" />
        </h3>
        {!readOnly && (
          <button
            type="button"
            onClick={onAddExitRule}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-xs font-medium text-(--e-ink)"
          >
            <Plus className="w-3.5 h-3.5" />
            Add Exit Rule
          </button>
        )}
      </div>

      {exits.length === 0 ? (
        <p className="text-xs text-(--e-muted)">
          No automated exit rules (positions hold to expiration or manual close).
        </p>
      ) : (
        <div className="space-y-2.5">
          {exits.map(({ uid, rule }) => {
            const triggerMeta = EXIT_TRIGGER_META[rule.trigger.type]
            const isIntegerTrigger =
              rule.trigger.type === 'time_before_close' || rule.trigger.type === 'dte_lte'

            return (
              <div
                key={uid}
                className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3 space-y-2.5"
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="grid grid-cols-1 sm:grid-cols-3 gap-2 flex-1">
                    <div>
                      <label htmlFor={`${uid}-name`} className="sr-only">
                        Exit rule name
                      </label>
                      <input
                        id={`${uid}-name`}
                        type="text"
                        value={rule.name ?? ''}
                        disabled={readOnly}
                        placeholder="Rule name"
                        onChange={(e) => onUpdateExitRule(uid, { ...rule, name: e.target.value })}
                        className={INPUT_CLASS}
                      />
                    </div>
                    <SelectWithHints
                      value={rule.trigger.type}
                      options={EXIT_TRIGGER_OPTIONS}
                      disabled={readOnly}
                      ariaLabel="Exit Trigger"
                      onChange={(t) => {
                        onUpdateExitRule(uid, {
                          ...rule,
                          trigger: {
                            type: t,
                            value:
                              t === 'profit_pct'
                                ? 0.5
                                : t === 'loss_pct'
                                  ? 2.0
                                  : t === 'time_before_close'
                                    ? 15
                                    : t === 'short_delta_gte'
                                      ? 0.4
                                      : t === 'dte_lte'
                                        ? 7
                                        : 0.2,
                            arm_at: t === 'trailing_stop' || t === 'breakeven' ? 0.3 : undefined,
                            buffer: t === 'underlying_breach' ? 0 : undefined,
                            only_within_min_of_close:
                              t === 'time_before_close'
                                ? undefined
                                : rule.trigger.only_within_min_of_close,
                          },
                        })
                      }}
                    />
                    <SelectWithHints
                      value={rule.order_type}
                      options={EXIT_ORDER_OPTIONS}
                      disabled={readOnly}
                      ariaLabel="Exit Order Type"
                      onChange={(nextOrderType) =>
                        onUpdateExitRule(uid, { ...rule, order_type: nextOrderType })
                      }
                    />
                  </div>
                  {!readOnly && (
                    <button
                      type="button"
                      onClick={() => onRemoveExitRule(uid)}
                      className="p-1 text-(--e-muted) hover:text-(--e-loss)"
                      title="Remove exit rule"
                      aria-label={`Remove exit rule ${rule.name || rule.trigger.type}`}
                    >
                      <Trash2 className="w-4 h-4" />
                    </button>
                  )}
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                  {rule.trigger.type !== 'breakeven' &&
                    rule.trigger.type !== 'underlying_breach' && (
                      <NumericField
                        id={`${uid}-value`}
                        label={triggerMeta?.thresholdLabel ?? 'Threshold Value'}
                        integer={isIntegerTrigger}
                        step={triggerMeta?.thresholdStep ?? '0.05'}
                        fallback={0}
                        value={rule.trigger.value}
                        disabled={readOnly}
                        onChange={(val) =>
                          onUpdateExitRule(uid, {
                            ...rule,
                            trigger: { ...rule.trigger, value: val ?? 0 },
                          })
                        }
                      />
                    )}
                  {(rule.trigger.type === 'trailing_stop' || rule.trigger.type === 'breakeven') && (
                    <NumericField
                      id={`${uid}-arm-at`}
                      label="Arm At Profit (0.30 = 30%)"
                      step="0.05"
                      min={0}
                      fallback={0.3}
                      value={rule.trigger.arm_at ?? 0.3}
                      disabled={readOnly}
                      onChange={(val) =>
                        onUpdateExitRule(uid, {
                          ...rule,
                          trigger: { ...rule.trigger, arm_at: val ?? 0 },
                        })
                      }
                    />
                  )}
                  {rule.trigger.type === 'underlying_breach' && (
                    <NumericField
                      id={`${uid}-buffer`}
                      label="Strike Buffer ($)"
                      step="0.5"
                      fallback={0}
                      value={rule.trigger.buffer ?? 0}
                      disabled={readOnly}
                      onChange={(val) =>
                        onUpdateExitRule(uid, {
                          ...rule,
                          trigger: { ...rule.trigger, buffer: val ?? 0 },
                        })
                      }
                    />
                  )}
                  {rule.trigger.type !== 'time_before_close' && (
                    <NumericField
                      id={`${uid}-only-within`}
                      label="Only within last (min)"
                      infoTip="only_within_min_of_close"
                      integer
                      nullable
                      min={1}
                      max={389}
                      placeholder="Anytime"
                      value={rule.trigger.only_within_min_of_close}
                      disabled={readOnly}
                      onChange={(val) =>
                        onUpdateExitRule(uid, {
                          ...rule,
                          trigger: {
                            ...rule.trigger,
                            only_within_min_of_close:
                              val !== undefined && val > 0 ? val : undefined,
                          },
                        })
                      }
                    />
                  )}
                </div>
              </div>
            )
          })}
        </div>
      )}
    </section>
  )
}
