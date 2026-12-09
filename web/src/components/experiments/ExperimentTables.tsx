import type { Experiment, LedgerEvent, Signal, TradeOrder } from '../../lib/api'
import {
  formatCurrency,
  formatLegsSummary,
  formatPct,
  STRATEGY_META,
  statusBadgeClass,
} from '../../lib/format'

export function ExperimentOrdersTable({
  loading,
  orders,
}: {
  loading: boolean
  orders: TradeOrder[]
}) {
  if (loading) return <div className="text-xs text-(--e-muted) py-4">Loading orders...</div>
  if (orders.length === 0) {
    return <div className="text-xs text-(--e-muted) py-4">No orders placed in this experiment.</div>
  }
  return (
    <table className="w-full text-left text-xs border-collapse">
      <thead>
        <tr className="border-b border-(--e-hairline) text-[11px] text-(--e-muted)">
          <th className="py-2 pr-3 font-medium">Time (UTC)</th>
          <th className="py-2 pr-3 font-medium">Strategy</th>
          <th className="py-2 pr-3 font-medium">Symbol / Legs</th>
          <th className="py-2 pr-3 font-medium">Exp</th>
          <th className="py-2 pr-3 font-medium text-right">Price / Fill</th>
          <th className="py-2 pr-3 font-medium text-right">Collateral</th>
          <th className="py-2 font-medium">Status</th>
        </tr>
      </thead>
      <tbody className="divide-y divide-(--e-hairline)">
        {orders.map((o) => (
          <tr key={o.id} className="hover:bg-(--e-row-active)">
            <td className="py-2 pr-3 font-mono-num text-[11px] text-(--e-muted) whitespace-nowrap">
              {o.created_at}
            </td>
            <td className="py-2 pr-3 text-(--e-ink)">{o.strategy_name || '—'}</td>
            <td className="py-2 pr-3 font-mono-num text-(--e-ink)">
              {o.symbol} · {formatLegsSummary(o.legs)}
            </td>
            <td className="py-2 pr-3 font-mono-num text-(--e-secondary)">{o.expiration}</td>
            <td className="py-2 pr-3 font-mono-num text-right text-(--e-ink) whitespace-nowrap">
              {(() => {
                const cfTag =
                  o.order_intent === 'close' || o.order_type?.toLowerCase() === 'debit'
                    ? 'DB'
                    : 'CR'
                const isMarket = o.order_type?.toLowerCase() === 'market'
                return (
                  <>
                    <span>{isMarket ? 'Market' : `$${o.limit_price.toFixed(2)} ${cfTag}`}</span>
                    {o.avg_fill_price > 0 && (
                      <span className="text-(--e-profit) ml-1.5">
                        / ${o.avg_fill_price.toFixed(2)} {cfTag}
                      </span>
                    )}
                  </>
                )
              })()}
            </td>
            <td className="py-2 pr-3 font-mono-num text-right text-(--e-secondary)">
              {formatCurrency(o.collateral)}
            </td>
            <td className="py-2">
              <span
                className={`inline-block px-1.5 py-0.5 rounded-(--r-sm) border font-mono-num text-[10px] uppercase ${statusBadgeClass(
                  o.status,
                )}`}
              >
                {o.status}
              </span>
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

export function ExperimentSignalsTable({
  loading,
  signals,
}: {
  loading: boolean
  signals: Signal[]
}) {
  if (loading) return <div className="text-xs text-(--e-muted) py-4">Loading signals...</div>
  if (signals.length === 0) {
    return (
      <div className="text-xs text-(--e-muted) py-4">No signals generated in this experiment.</div>
    )
  }
  return (
    <table className="w-full text-left text-xs border-collapse">
      <thead>
        <tr className="border-b border-(--e-hairline) text-[11px] text-(--e-muted)">
          <th className="py-2 pr-3 font-medium">Time (UTC)</th>
          <th className="py-2 pr-3 font-medium">Symbol</th>
          <th className="py-2 pr-3 font-medium">Structure</th>
          <th className="py-2 pr-3 font-medium">Legs</th>
          <th className="py-2 pr-3 font-medium">Exp (DTE)</th>
          <th className="py-2 pr-3 font-medium text-right">Credit</th>
          <th className="py-2 font-medium text-right">Ann. Return</th>
        </tr>
      </thead>
      <tbody className="divide-y divide-(--e-hairline)">
        {signals.map((sig) => (
          <tr key={sig.id} className="hover:bg-(--e-row-active)">
            <td className="py-2 pr-3 font-mono-num text-[11px] text-(--e-muted) whitespace-nowrap">
              {sig.created_at}
            </td>
            <td className="py-2 pr-3 font-mono-num text-(--e-ink)">
              {sig.symbol}{' '}
              <span className="text-(--e-muted)">@ ${sig.underlying_price.toFixed(2)}</span>
            </td>
            <td className="py-2 pr-3 text-(--e-secondary)">
              {STRATEGY_META[sig.structure]?.label ?? sig.structure}
            </td>
            <td className="py-2 pr-3 font-mono-num text-(--e-ink)">
              {formatLegsSummary(sig.legs)}
            </td>
            <td className="py-2 pr-3 font-mono-num text-(--e-secondary)">
              {sig.expiration} ({sig.dte}d)
            </td>
            <td className="py-2 pr-3 font-mono-num text-right text-(--e-ink)">
              ${sig.net_credit.toFixed(2)}
            </td>
            <td className="py-2 font-mono-num text-right text-(--e-profit)">
              {formatPct(sig.annual_return)}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

export function ExperimentConfigSnapshot({ exp }: { exp: Experiment }) {
  return (
    <div className="space-y-5 text-xs">
      <div>
        <h4 className="font-medium text-(--e-ink) mb-2">Experiment Parameters</h4>
        <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 font-mono-num text-[11px]">
          <div className="p-2.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas)">
            <div className="text-(--e-muted)">Initial Cash</div>
            <div className="text-(--e-ink) mt-0.5">{formatCurrency(exp.initial_cash)}</div>
          </div>
          <div className="p-2.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas)">
            <div className="text-(--e-muted)">Fill / Step</div>
            <div className="text-(--e-ink) mt-0.5">
              {exp.fill_model} / {exp.step_mode}
            </div>
          </div>
          <div className="p-2.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas)">
            <div className="text-(--e-muted)">Comm / Slippage</div>
            <div className="text-(--e-ink) mt-0.5">
              ${exp.commission.toFixed(2)} / ${exp.slippage.toFixed(2)}
            </div>
          </div>
          <div className="p-2.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas)">
            <div className="text-(--e-muted)">Cron / Rate</div>
            <div className="text-(--e-ink) mt-0.5">
              {exp.cron_spec} · {(exp.risk_free_rate * 100).toFixed(2)}%
            </div>
          </div>
        </div>
      </div>

      <div>
        <h4 className="font-medium text-(--e-ink) mb-2">
          Frozen Strategy Snapshot ({exp.strategies_snapshot.length})
        </h4>
        <table className="w-full text-left text-xs border-collapse">
          <thead>
            <tr className="border-b border-(--e-hairline) text-[11px] text-(--e-muted)">
              <th className="py-2 pr-3 font-medium">Name</th>
              <th className="py-2 pr-3 font-medium">Structure</th>
              <th className="py-2 pr-3 font-medium">Symbols</th>
              <th className="py-2 pr-3 font-medium">DTE</th>
              <th className="py-2 pr-3 font-medium">Delta</th>
              <th className="py-2 font-medium">Min Ann. Return</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-(--e-hairline)">
            {exp.strategies_snapshot.map((st) => (
              <tr key={`${st.id}-${st.name}-${st.structure}`}>
                <td className="py-2 pr-3 text-(--e-ink)">{st.name}</td>
                <td className="py-2 pr-3 font-mono-num uppercase text-(--e-secondary)">
                  {st.structure}
                </td>
                <td className="py-2 pr-3 font-mono-num text-(--e-ink)">
                  {st.symbols.join(', ') || 'Auto CC'}
                </td>
                <td className="py-2 pr-3 font-mono-num text-(--e-secondary)">
                  {st.min_dte}–{st.max_dte}d
                </td>
                <td className="py-2 pr-3 font-mono-num text-(--e-secondary)">
                  {st.min_delta.toFixed(2)}–{st.max_delta.toFixed(2)}
                </td>
                <td className="py-2 font-mono-num text-(--e-profit)">
                  {formatPct(st.min_annual_return)}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {exp.final_positions.length > 0 && (
        <div>
          <h4 className="font-medium text-(--e-ink) mb-2">
            Ending Positions ({exp.final_positions.length})
          </h4>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 font-mono-num text-[11px]">
            {exp.final_positions.map((pos) => (
              <div
                key={pos.symbol}
                className="p-2.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) flex items-center justify-between"
              >
                <span className="text-(--e-ink)">{pos.symbol}</span>
                <span className="text-(--e-secondary)">
                  Qty {pos.quantity} · Basis {formatCurrency(pos.cost_basis)}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}

export function ExperimentLedgerTable({
  loading,
  events,
}: {
  loading: boolean
  events: LedgerEvent[]
}) {
  if (loading) return <div className="text-xs text-(--e-muted) py-4">Loading ledger...</div>
  if (events.length === 0) {
    return (
      <div className="text-xs text-(--e-muted) py-4">
        No settlement or cashflow events recorded in this experiment.
      </div>
    )
  }

  const eventPill = (eventType: string) => {
    switch (eventType) {
      case 'expire_otm':
        return 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
      case 'assign_put':
      case 'assign_call':
      case 'spread_settle':
        return 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)'
      default:
        return 'border-(--e-hairline) bg-(--e-subtle) text-(--e-secondary)'
    }
  }

  const formatSignedCurrency = (val: number) => {
    if (Math.abs(val) < 0.005) return '—'
    return `${val > 0 ? '+' : '-'}${formatCurrency(Math.abs(val))}`
  }

  return (
    <table className="w-full text-left text-xs border-collapse">
      <thead>
        <tr className="border-b border-(--e-hairline) text-[11px] text-(--e-muted)">
          <th className="py-2 pr-3 font-medium">Time (UTC)</th>
          <th className="py-2 pr-3 font-medium">Event</th>
          <th className="py-2 pr-3 font-medium">Contract</th>
          <th className="py-2 pr-3 font-medium text-right">Spot</th>
          <th className="py-2 pr-3 font-medium text-right">Cash Δ</th>
          <th className="py-2 pr-3 font-medium text-right">Realized P&amp;L Δ</th>
          <th className="py-2 pr-3 font-medium text-right">Cash After</th>
          <th className="py-2 font-medium">Note</th>
        </tr>
      </thead>
      <tbody className="divide-y divide-(--e-hairline)">
        {events.map((ev) => (
          <tr key={ev.id} className="hover:bg-(--e-row-active)">
            <td className="py-2 pr-3 font-mono-num text-[11px] text-(--e-muted) whitespace-nowrap">
              {ev.timestamp}
            </td>
            <td className="py-2 pr-3">
              <span
                className={`inline-block px-1.5 py-0.5 rounded-(--r-sm) border font-mono-num text-[10px] uppercase ${eventPill(
                  ev.event_type,
                )}`}
              >
                {ev.event_type}
              </span>
            </td>
            <td className="py-2 pr-3 font-mono-num text-(--e-ink) whitespace-nowrap">
              {ev.contract_symbol || ev.symbol}
            </td>
            <td className="py-2 pr-3 font-mono-num text-right text-(--e-secondary)">
              {ev.underlying_price > 0 ? `$${ev.underlying_price.toFixed(2)}` : '—'}
            </td>
            <td
              className={`py-2 pr-3 font-mono-num text-right ${
                ev.cash_delta > 0
                  ? 'text-(--e-profit)'
                  : ev.cash_delta < 0
                    ? 'text-(--e-loss)'
                    : 'text-(--e-muted)'
              }`}
            >
              {formatSignedCurrency(ev.cash_delta)}
            </td>
            <td
              className={`py-2 pr-3 font-mono-num text-right ${
                ev.realized_pl_delta > 0
                  ? 'text-(--e-profit)'
                  : ev.realized_pl_delta < 0
                    ? 'text-(--e-loss)'
                    : 'text-(--e-muted)'
              }`}
            >
              {formatSignedCurrency(ev.realized_pl_delta)}
            </td>
            <td className="py-2 pr-3 font-mono-num text-right text-(--e-ink)">
              {formatCurrency(ev.cash_after)}
            </td>
            <td className="py-2 text-[11px] text-(--e-secondary)">{ev.note}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}
