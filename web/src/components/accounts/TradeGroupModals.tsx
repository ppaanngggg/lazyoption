import { useState } from 'react'
import type {
  ClaimPositionPayload,
  CloseTradeGroupPayload,
  MarkTradeGroupPayload,
  OrderDuration,
  OrderType,
  SignalLeg,
  Strategy,
  StrategyType,
  TradeGroup,
} from '../../lib/api'
import {
  formatCurrency,
  formatLegsSummary,
  getStrategyMeta,
  STRATEGY_OPTIONS,
} from '../../lib/format'
import { INPUT_CLASS, Modal } from '../ui/Modal'

export function estimateCloseRealizedPL(
  entryCredit: number,
  closePrice: number,
  quantity: number,
): number {
  const perSharePL = entryCredit < 0 ? closePrice - Math.abs(entryCredit) : entryCredit - closePrice
  return perSharePL * 100 * quantity
}

interface CloseTradeGroupModalProps {
  group: TradeGroup
  isProduction: boolean
  isPending: boolean
  error: string | null
  onClose: () => void
  onSubmit: (payload: CloseTradeGroupPayload) => void
}

export function CloseTradeGroupModal({
  group,
  isProduction,
  isPending,
  error,
  onClose,
  onSubmit,
}: CloseTradeGroupModalProps) {
  const isDebitPosition = group.entry_credit < 0
  const [quantity, setQuantity] = useState(group.remaining_quantity)
  const [orderType, setOrderType] = useState<OrderType>('limit')
  const [limitPrice, setLimitPrice] = useState(() =>
    isDebitPosition
      ? Math.max(0.01, Number(Math.abs(group.entry_credit).toFixed(2)))
      : Math.max(0.05, Number((group.entry_credit * 0.5).toFixed(2))),
  )
  const [duration, setDuration] = useState<OrderDuration>('day')
  const estRealizedPL = estimateCloseRealizedPL(group.entry_credit, limitPrice, quantity)

  const reversedLegs = group.legs.map((leg) => ({
    ...leg,
    action: leg.action === 'sell' ? 'buy_to_close' : 'sell_to_close',
  }))

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    onSubmit({
      quantity,
      order_type: orderType,
      limit_price: orderType === 'market' ? 0 : limitPrice,
      duration: orderType === 'market' ? 'day' : duration,
    })
  }

  return (
    <Modal
      title={`Close ${group.symbol} Position`}
      subtitle={`${group.strategy_name || 'Manual'} · ${getStrategyMeta(group.structure).label}`}
      onClose={onClose}
      maxWidthClass="max-w-lg"
    >
      <form onSubmit={handleSubmit} className="p-6 space-y-4 overflow-y-auto">
        {isProduction && (
          <div className="rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) px-3.5 py-2.5 text-sm text-(--e-caution)">
            Live account — submitting will send a real closing order to your broker.
          </div>
        )}

        {/* Reversed Closing Legs Preview */}
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3.5 space-y-1.5 text-sm">
          <div className="flex items-center justify-between text-(--e-muted)">
            <span>Closing Legs (Reversed)</span>
            <span className="font-mono-num">Exp {group.expiration || '—'}</span>
          </div>
          <div className="space-y-1 font-mono-num">
            {reversedLegs.map((leg) => (
              <div
                key={`${leg.contract_symbol}-${leg.leg_index}`}
                className="flex items-center justify-between text-(--e-ink)"
              >
                <span>
                  <span className="text-(--e-caution) uppercase">{leg.action}</span>{' '}
                  {leg.contract_symbol}
                </span>
                <span className="text-(--e-secondary)">
                  × {Math.max(1, leg.quantity) * quantity}
                </span>
              </div>
            ))}
          </div>
          <div className="pt-1.5 border-t border-(--e-hairline) flex items-center justify-between text-(--e-muted)">
            <span>
              {isDebitPosition
                ? `Entry Debit: $${Math.abs(group.entry_credit).toFixed(2)}`
                : `Entry Credit: $${group.entry_credit.toFixed(2)}`}
            </span>
            <span>
              Remaining: {group.remaining_quantity} / {group.open_quantity}
            </span>
          </div>
        </div>

        <div className="grid grid-cols-2 gap-3">
          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Close Quantity</span>
            <input
              type="number"
              min={1}
              max={group.remaining_quantity}
              value={quantity}
              onChange={(e) =>
                setQuantity(
                  Math.max(1, Math.min(group.remaining_quantity, Number(e.target.value) || 1)),
                )
              }
              className={`${INPUT_CLASS} font-mono-num`}
            />
          </label>

          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Order Type</span>
            <select
              value={orderType}
              onChange={(e) => setOrderType(e.target.value as OrderType)}
              className={INPUT_CLASS}
            >
              <option value="limit">Limit</option>
              <option value="market">Market</option>
            </select>
          </label>

          {orderType === 'limit' && (
            <>
              <label className="block text-sm">
                <span className="text-(--e-secondary) font-medium">Limit Price (per share)</span>
                <input
                  type="number"
                  step="0.01"
                  min="0.01"
                  value={limitPrice}
                  onChange={(e) => setLimitPrice(Math.max(0.01, Number(e.target.value) || 0.01))}
                  className={`${INPUT_CLASS} font-mono-num`}
                />
              </label>

              <label className="block text-sm">
                <span className="text-(--e-secondary) font-medium">Duration</span>
                <select
                  value={duration}
                  onChange={(e) => setDuration(e.target.value as OrderDuration)}
                  className={INPUT_CLASS}
                >
                  <option value="day">Day</option>
                  <option value="gtc">GTC</option>
                </select>
              </label>
            </>
          )}
        </div>

        {orderType === 'limit' && (
          <p className="text-sm text-(--e-muted) font-mono-num">
            Est. Realized P&amp;L on fill:{' '}
            <span className={estRealizedPL >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'}>
              {estRealizedPL > 0 ? '+' : ''}
              {formatCurrency(estRealizedPL)}
            </span>
          </p>
        )}

        {error && <p className="text-sm text-(--e-loss)">{error}</p>}

        <div className="flex justify-end gap-2 pt-2 border-t border-(--e-hairline)">
          <button
            type="button"
            onClick={onClose}
            className="px-4 py-2 rounded-(--r-sm) border border-(--e-hairline) text-sm text-(--e-secondary) hover:text-(--e-ink)"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={isPending}
            className="px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-45 transition-opacity"
          >
            {isPending ? 'Submitting...' : 'Submit Close Order'}
          </button>
        </div>
      </form>
    </Modal>
  )
}

interface MarkTradeGroupModalProps {
  group: TradeGroup
  isPending: boolean
  error: string | null
  onClose: () => void
  onSubmit: (payload: MarkTradeGroupPayload) => void
}

export function MarkTradeGroupModal({
  group,
  isPending,
  error,
  onClose,
  onSubmit,
}: MarkTradeGroupModalProps) {
  const isDebitPosition = group.entry_credit < 0
  const [status, setStatus] = useState<'closed' | 'expired' | 'assigned'>('closed')
  const [quantity, setQuantity] = useState(group.remaining_quantity)
  const [closePrice, setClosePrice] = useState(0)
  const [notes, setNotes] = useState(group.notes || '')

  const effectiveClosePx = status === 'expired' ? 0 : closePrice
  const previewPLDelta = estimateCloseRealizedPL(group.entry_credit, effectiveClosePx, quantity)

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    onSubmit({
      status,
      quantity,
      close_price: effectiveClosePx,
      notes: notes.trim() || undefined,
    })
  }

  return (
    <Modal
      title={`Mark ${group.symbol} Position`}
      subtitle={`${group.strategy_name || 'Manual'} · ${formatLegsSummary(group.legs)}`}
      onClose={onClose}
      maxWidthClass="max-w-lg"
    >
      <form onSubmit={handleSubmit} className="p-6 space-y-4 overflow-y-auto">
        <p className="text-sm text-(--e-secondary)">
          Record an external close, expiration, or assignment in the local sub-ledger without
          submitting a brokerage order.
        </p>

        <div className="grid grid-cols-2 gap-3">
          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Outcome</span>
            <select
              value={status}
              onChange={(e) => setStatus(e.target.value as 'closed' | 'expired' | 'assigned')}
              className={INPUT_CLASS}
            >
              <option value="closed">Closed Externally</option>
              <option value="expired">Expired Worthless ($0)</option>
              <option value="assigned">Assigned / Exercised</option>
            </select>
          </label>

          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Quantity</span>
            <input
              type="number"
              min={1}
              max={group.remaining_quantity}
              value={quantity}
              onChange={(e) =>
                setQuantity(
                  Math.max(1, Math.min(group.remaining_quantity, Number(e.target.value) || 1)),
                )
              }
              className={`${INPUT_CLASS} font-mono-num`}
            />
          </label>

          {status !== 'expired' && (
            <label className="block text-sm col-span-2">
              <span className="text-(--e-secondary) font-medium">
                {isDebitPosition
                  ? 'Close Credit / Price ($ per share)'
                  : 'Close Debit / Price ($ per share)'}
              </span>
              <input
                type="number"
                step="0.01"
                min="0"
                value={closePrice}
                onChange={(e) => setClosePrice(Math.max(0, Number(e.target.value) || 0))}
                className={`${INPUT_CLASS} font-mono-num`}
              />
            </label>
          )}

          <label className="block text-sm col-span-2">
            <span className="text-(--e-secondary) font-medium">Notes (Optional)</span>
            <input
              type="text"
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              placeholder="e.g. Closed in Alpaca dashboard"
              className={INPUT_CLASS}
            />
          </label>
        </div>

        <p className="text-sm text-(--e-muted) font-mono-num">
          Realized P&amp;L delta:{' '}
          <span className={previewPLDelta >= 0 ? 'text-(--e-profit)' : 'text-(--e-loss)'}>
            {previewPLDelta > 0 ? '+' : ''}
            {formatCurrency(previewPLDelta)}
          </span>
        </p>

        {error && <p className="text-sm text-(--e-loss)">{error}</p>}

        <div className="flex justify-end gap-2 pt-2 border-t border-(--e-hairline)">
          <button
            type="button"
            onClick={onClose}
            className="px-4 py-2 rounded-(--r-sm) border border-(--e-hairline) text-sm text-(--e-secondary) hover:text-(--e-ink)"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={isPending}
            className="px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
          >
            {isPending ? 'Saving...' : 'Confirm Mark'}
          </button>
        </div>
      </form>
    </Modal>
  )
}

interface ParsedOCC {
  underlying: string
  expiration: string
  optionType: 'put' | 'call'
  strike: number
}

function parseOCCSymbol(sym: string): ParsedOCC | null {
  const m = /^([A-Z]{1,6})(\d{2})(\d{2})(\d{2})([CP])(\d{8})$/.exec(sym.trim().toUpperCase())
  if (!m) return null
  return {
    underlying: m[1],
    expiration: `20${m[2]}-${m[3]}-${m[4]}`,
    optionType: m[5] === 'P' ? 'put' : 'call',
    strike: Number(m[6]) / 1000,
  }
}

interface ClaimPositionModalProps {
  contractSymbol: string
  deltaQty: number // broker_qty - local_qty
  strategies: Strategy[]
  isPending: boolean
  error: string | null
  onClose: () => void
  onSubmit: (payload: ClaimPositionPayload) => void
}

export function ClaimPositionModal({
  contractSymbol,
  deltaQty,
  strategies,
  isPending,
  error,
  onClose,
  onSubmit,
}: ClaimPositionModalProps) {
  const parsed = parseOCCSymbol(contractSymbol)
  const defaultAction: 'sell' | 'buy' = deltaQty < 0 ? 'sell' : 'buy'
  const [strategyId, setStrategyId] = useState<string>('')
  const [structure, setStructure] = useState<StrategyType>(() => {
    if (defaultAction === 'buy') {
      return parsed?.optionType === 'call' ? 'long_call' : 'long_put'
    }
    return parsed?.optionType === 'call' ? 'cc' : 'csp'
  })
  const [quantity, setQuantity] = useState(Math.max(1, Math.abs(deltaQty)))
  const [entryCreditInput, setEntryCreditInput] = useState(() =>
    defaultAction === 'buy' ? '-1.00' : '1.00',
  )
  const [notes, setNotes] = useState('Claimed from broker position')

  const parsedEntryCredit = Number(entryCreditInput)
  const entryCredit = Number.isFinite(parsedEntryCredit) ? parsedEntryCredit : 0

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    const leg: SignalLeg = {
      leg_index: 0,
      action: defaultAction,
      option_type: parsed?.optionType ?? 'put',
      contract_symbol: contractSymbol,
      strike: parsed?.strike ?? 0,
      expiration: parsed?.expiration ?? '',
      quantity: 1,
      bid: 0,
      ask: 0,
      mid: 0,
      delta: 0,
      theta: 0,
      iv: 0,
      open_interest: 0,
      volume: 0,
      spread_pct: 0,
    }
    const computedCollateral =
      defaultAction === 'sell' && parsed?.optionType === 'put'
        ? parsed.strike * 100 * quantity
        : defaultAction === 'buy' && entryCredit < 0
          ? Math.abs(entryCredit) * 100 * quantity
          : 0
    onSubmit({
      strategy_id: strategyId ? Number(strategyId) : null,
      symbol: parsed?.underlying ?? contractSymbol,
      structure,
      expiration: parsed?.expiration ?? '',
      legs: [leg],
      quantity,
      entry_credit: entryCredit,
      collateral: computedCollateral,
      notes: notes.trim() || undefined,
    })
  }

  return (
    <Modal
      title="Claim Broker Position"
      subtitle={`Create a local Trade Group for ${contractSymbol}`}
      onClose={onClose}
      maxWidthClass="max-w-lg"
    >
      <form onSubmit={handleSubmit} className="p-6 space-y-4 overflow-y-auto">
        <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3.5 text-sm space-y-1 font-mono-num">
          <div className="flex justify-between">
            <span className="text-(--e-muted)">Contract</span>
            <span className="text-(--e-ink)">{contractSymbol}</span>
          </div>
          <div className="flex justify-between">
            <span className="text-(--e-muted)">Side / Unattributed</span>
            <span className="text-(--e-ink)">
              {defaultAction.toUpperCase()} × {Math.abs(deltaQty)}
            </span>
          </div>
          {parsed && (
            <div className="flex justify-between">
              <span className="text-(--e-muted)">Parsed Details</span>
              <span className="text-(--e-secondary)">
                {parsed.underlying} · {parsed.expiration} · ${parsed.strike}{' '}
                {parsed.optionType.toUpperCase()}
              </span>
            </div>
          )}
        </div>

        <div className="grid grid-cols-2 gap-3">
          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Assign to Strategy</span>
            <select
              value={strategyId}
              onChange={(e) => setStrategyId(e.target.value)}
              className={INPUT_CLASS}
            >
              <option value="">Manual (Unassigned)</option>
              {strategies.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </select>
          </label>

          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Structure</span>
            <select
              value={structure}
              onChange={(e) => setStructure(e.target.value as StrategyType)}
              className={INPUT_CLASS}
            >
              {STRATEGY_OPTIONS.map((st) => (
                <option key={st} value={st}>
                  {getStrategyMeta(st).label}
                </option>
              ))}
            </select>
          </label>

          <label className="block text-sm">
            <span className="text-(--e-secondary) font-medium">Quantity</span>
            <input
              type="number"
              min={1}
              value={quantity}
              onChange={(e) => setQuantity(Math.max(1, Number(e.target.value) || 1))}
              className={`${INPUT_CLASS} font-mono-num`}
            />
          </label>

          <label className="block text-sm">
            <span className="flex items-center justify-between gap-2">
              <span className="text-(--e-secondary) font-medium">Entry Credit / Debit ($/sh)</span>
              <button
                type="button"
                onClick={() => setEntryCreditInput((-entryCredit).toFixed(2))}
                className="text-xs font-mono-num text-(--e-muted) hover:text-(--e-ink) underline"
              >
                {entryCredit < 0 ? 'Debit (-)' : 'Credit (+)'}
              </button>
            </span>
            <input
              type="number"
              step="0.01"
              value={entryCreditInput}
              onChange={(e) => setEntryCreditInput(e.target.value)}
              className={`${INPUT_CLASS} font-mono-num`}
            />
          </label>

          <div className="col-span-2 text-xs font-mono-num text-(--e-muted)">
            {entryCredit < 0
              ? `Net debit paid: $${Math.abs(entryCredit).toFixed(2)}/sh (${formatCurrency(Math.abs(entryCredit) * 100 * quantity)} total)`
              : entryCredit > 0
                ? `Net credit received: $${entryCredit.toFixed(2)}/sh (${formatCurrency(entryCredit * 100 * quantity)} total)`
                : 'Net entry: $0.00/sh'}
          </div>

          <label className="block text-sm col-span-2">
            <span className="text-(--e-secondary) font-medium">Notes</span>
            <input
              type="text"
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              className={INPUT_CLASS}
            />
          </label>
        </div>

        {error && <p className="text-sm text-(--e-loss)">{error}</p>}

        <div className="flex justify-end gap-2 pt-2 border-t border-(--e-hairline)">
          <button
            type="button"
            onClick={onClose}
            className="px-4 py-2 rounded-(--r-sm) border border-(--e-hairline) text-sm text-(--e-secondary) hover:text-(--e-ink)"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={isPending}
            className="px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 transition-opacity"
          >
            {isPending ? 'Claiming...' : 'Claim Position'}
          </button>
        </div>
      </form>
    </Modal>
  )
}
