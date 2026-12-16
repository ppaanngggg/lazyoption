import type { EntrySpec, OrderType, PricingMode, SizingSpec } from '../../../lib/api'
import { InfoTip } from '../../ui/InfoTip'
import { type SelectOption, SelectWithHints } from '../../ui/SelectWithHints'
import { NumericField } from './NumericField'

const ENTRY_ORDER_OPTIONS: readonly SelectOption<OrderType>[] = [
  {
    value: 'limit',
    label: 'Limit',
    description:
      'Submits a limit order at the chosen Pricing Mode price (Mid or Natural); will not fill worse than the limit.',
  },
  {
    value: 'market',
    label: 'Market',
    description: 'Submits a market order for immediate execution at prevailing market prices.',
  },
]

const PRICING_MODE_OPTIONS: readonly SelectOption<PricingMode>[] = [
  {
    value: 'mid',
    label: 'Mid',
    description:
      'Prices the signal and limit order at the bid/ask midpoint for better execution price.',
  },
  {
    value: 'natural',
    label: 'Natural',
    description:
      'Prices at the natural side of the quote (sell at bid, buy at ask) for higher fill probability.',
  },
]

const SIZING_MODE_OPTIONS: readonly SelectOption<'fixed' | 'risk_pct'>[] = [
  {
    value: 'fixed',
    label: 'Fixed Contracts',
    description: 'Always trades a fixed number of option contracts per signal.',
  },
  {
    value: 'risk_pct',
    label: 'Risk % of Equity',
    description:
      'Computes contract count from account equity × Risk Fraction divided by max loss per contract, clamped to [Min Qty, Max Qty].',
  },
]

interface EntrySizingSectionProps {
  entry: EntrySpec
  sizing: SizingSpec
  maxOpenPositions: number | undefined
  readOnly: boolean
  onEntryChange: (updater: (prev: EntrySpec) => EntrySpec) => void
  onSizingChange: (updater: (prev: SizingSpec) => SizingSpec) => void
  onMaxOpenPositionsChange: (value: number) => void
}

export function EntrySizingSection({
  entry,
  sizing,
  maxOpenPositions,
  readOnly,
  onEntryChange,
  onSizingChange,
  onMaxOpenPositionsChange,
}: EntrySizingSectionProps) {
  return (
    <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-4">
      <h3 className="text-base font-medium text-(--e-ink)">Entry, Sizing &amp; Position Cap</h3>
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
        <div>
          <span className="block text-xs text-(--e-muted) mb-1">
            Entry Order <InfoTip term="order_type" />
          </span>
          <SelectWithHints
            value={entry.order_type}
            options={ENTRY_ORDER_OPTIONS}
            disabled={readOnly}
            ariaLabel="Entry Order"
            onChange={(nextOrderType) =>
              onEntryChange((prev) => ({ ...prev, order_type: nextOrderType }))
            }
          />
        </div>
        <div>
          <span className="block text-xs text-(--e-muted) mb-1">
            Pricing Mode <InfoTip term="pricing_mode" />
          </span>
          <SelectWithHints
            value={entry.pricing_mode}
            options={PRICING_MODE_OPTIONS}
            disabled={readOnly}
            ariaLabel="Pricing Mode"
            onChange={(nextPricing) =>
              onEntryChange((prev) => ({ ...prev, pricing_mode: nextPricing }))
            }
          />
        </div>
        <NumericField
          id="entry-cancel-ttl"
          label="Cancel TTL (m)"
          infoTip="cancel_after_min"
          integer
          min={0}
          fallback={0}
          value={entry.cancel_after_min ?? 0}
          disabled={readOnly}
          onChange={(val) => {
            const ttl = val ?? 0
            onEntryChange((prev) => ({
              ...prev,
              cancel_after_min: ttl,
              fallback_to_market: ttl > 0 ? prev.fallback_to_market : false,
            }))
          }}
        />
        {entry.order_type === 'limit' && entry.pricing_mode === 'mid' && (
          <NumericField
            id="entry-price-concession"
            label="Concession (%)"
            infoTip="price_concession"
            integer
            min={0}
            max={100}
            step={5}
            fallback={0}
            value={Math.round((entry.price_concession ?? 0) * 100)}
            disabled={readOnly}
            onChange={(val) => {
              const pct = Math.max(0, Math.min(100, val ?? 0))
              onEntryChange((prev) => ({
                ...prev,
                price_concession: pct > 0 ? pct / 100 : undefined,
              }))
            }}
          />
        )}
        {entry.order_type === 'limit' && (entry.cancel_after_min ?? 0) > 0 && (
          <div className="flex items-end pb-1.5">
            <label
              htmlFor="entry-fallback-market"
              className="inline-flex items-center gap-2 text-xs text-(--e-ink) cursor-pointer select-none"
            >
              <input
                id="entry-fallback-market"
                type="checkbox"
                checked={Boolean(entry.fallback_to_market)}
                disabled={readOnly}
                onChange={(e) =>
                  onEntryChange((prev) => ({
                    ...prev,
                    fallback_to_market: e.target.checked || undefined,
                  }))
                }
                className="accent-(--e-ink)"
              />
              <span className="inline-flex items-center gap-1">
                TTL Fallback to Market <InfoTip term="fallback_to_market" />
              </span>
            </label>
          </div>
        )}
        <NumericField
          id="entry-max-open-pos"
          label="Max Open Pos"
          infoTip="max_open_positions"
          integer
          min={0}
          fallback={0}
          value={maxOpenPositions ?? 0}
          disabled={readOnly}
          onChange={(val) => onMaxOpenPositionsChange(val ?? 0)}
        />
      </div>

      <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 pt-2 border-t border-(--e-hairline)">
        <div>
          <span className="block text-xs text-(--e-muted) mb-1">
            Sizing Mode <InfoTip term="sizing_mode" />
          </span>
          <SelectWithHints
            value={sizing.mode}
            options={SIZING_MODE_OPTIONS}
            disabled={readOnly}
            ariaLabel="Sizing Mode"
            onChange={(m) => {
              onSizingChange((prev) =>
                m === 'fixed'
                  ? { mode: 'fixed', quantity: prev.quantity || 1 }
                  : {
                      mode: 'risk_pct',
                      risk_pct: prev.risk_pct || 0.01,
                      min_qty: prev.min_qty || 1,
                      max_qty: prev.max_qty || 10,
                    },
              )
            }}
          />
        </div>
        {sizing.mode === 'fixed' ? (
          <NumericField
            id="sizing-quantity"
            label="Quantity"
            integer
            min={1}
            fallback={1}
            value={sizing.quantity ?? 1}
            disabled={readOnly}
            onChange={(val) => onSizingChange((prev) => ({ ...prev, quantity: val ?? 1 }))}
          />
        ) : (
          <>
            <NumericField
              id="sizing-risk-pct"
              label="Risk Fraction (0.01 = 1%)"
              step="0.002"
              min={0.001}
              max={1}
              fallback={0.01}
              value={sizing.risk_pct ?? 0.01}
              disabled={readOnly}
              onChange={(val) => onSizingChange((prev) => ({ ...prev, risk_pct: val ?? 0.01 }))}
            />
            <NumericField
              id="sizing-min-qty"
              label="Min Qty"
              integer
              min={0}
              fallback={1}
              value={sizing.min_qty ?? 1}
              disabled={readOnly}
              onChange={(val) => onSizingChange((prev) => ({ ...prev, min_qty: val ?? 0 }))}
            />
            <NumericField
              id="sizing-max-qty"
              label="Max Qty"
              integer
              min={0}
              fallback={10}
              value={sizing.max_qty ?? 10}
              disabled={readOnly}
              onChange={(val) => onSizingChange((prev) => ({ ...prev, max_qty: val ?? 0 }))}
            />
          </>
        )}
      </div>
    </section>
  )
}
