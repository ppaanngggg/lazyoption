import { Loader2 } from 'lucide-react'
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
  formatSignedCurrency,
  getStrategyMeta,
  parseOCCSymbol,
  pnlToneClass,
  STRATEGY_OPTIONS,
} from '../../lib/format'
import { BTN_PRIMARY_CLASS, BTN_SECONDARY_CLASS } from '../ui/formStyles'
import { INPUT_CLASS, Modal, ModalBody, ModalFooter } from '../ui/Modal'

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
  const maxQty = Math.max(1, group.remaining_quantity)
  const [quantityInput, setQuantityInput] = useState(String(maxQty))
  const [orderType, setOrderType] = useState<OrderType>('limit')
  const [limitPriceInput, setLimitPriceInput] = useState(() =>
    isDebitPosition
      ? Math.max(0.01, Number(Math.abs(group.entry_credit).toFixed(2))).toFixed(2)
      : Math.max(0.05, Number((group.entry_credit * 0.5).toFixed(2))).toFixed(2),
  )
  const [duration, setDuration] = useState<OrderDuration>('day')
  const [validationError, setValidationError] = useState<string | null>(null)

  const parsedQty = Number(quantityInput)
  const validQty = Number.isInteger(parsedQty) && parsedQty >= 1 && parsedQty <= maxQty
  const previewQty = validQty ? parsedQty : maxQty

  const parsedLimit = Number(limitPriceInput)
  const hasValidLimit =
    limitPriceInput.trim() !== '' && Number.isFinite(parsedLimit) && parsedLimit >= 0.01

  const estRealizedPL = hasValidLimit
    ? estimateCloseRealizedPL(group.entry_credit, parsedLimit, previewQty)
    : null

  const reversedLegs = group.legs.map((leg) => ({
    ...leg,
    action: leg.action.trim().toLowerCase().startsWith('sell') ? 'buy_to_close' : 'sell_to_close',
  }))

  const handleQuantityBlur = () => {
    const n = Number(quantityInput)
    if (Number.isFinite(n) && n >= 1) {
      setQuantityInput(String(Math.min(maxQty, Math.floor(n))))
    }
  }

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    setValidationError(null)

    if (!validQty) {
      setValidationError(`Close quantity must be a whole number between 1 and ${maxQty}.`)
      return
    }
    if (orderType === 'limit' && !hasValidLimit) {
      setValidationError('Please enter a valid limit price of at least $0.01.')
      return
    }

    onSubmit({
      quantity: parsedQty,
      order_type: orderType,
      limit_price: orderType === 'market' ? 0 : parsedLimit,
      duration: orderType === 'market' ? 'day' : duration,
    })
  }

  const displayError = validationError || error

  return (
    <Modal
      title={`Close ${group.symbol} Position`}
      subtitle={`${group.strategy_name || 'Manual'} · ${getStrategyMeta(group.structure).label}`}
      preventClose={isPending}
      onClose={onClose}
      maxWidthClass="max-w-lg"
    >
      <form onSubmit={handleSubmit} className="flex flex-col min-h-0 flex-1">
        <ModalBody className="space-y-4">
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
                    × {Math.max(1, leg.quantity) * previewQty}
                  </span>
                </div>
              ))}
            </div>
            <div className="pt-1.5 border-t border-(--e-hairline) flex items-center justify-between text-(--e-muted)">
              <span>
                {isDebitPosition
                  ? `Entry Debit: $${Math.abs(group.entry_credit).toFixed(2)}/sh`
                  : `Entry Credit: $${group.entry_credit.toFixed(2)}/sh`}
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
                max={maxQty}
                step={1}
                value={quantityInput}
                onChange={(e) => {
                  setQuantityInput(e.target.value)
                  setValidationError(null)
                }}
                onBlur={handleQuantityBlur}
                className={`${INPUT_CLASS} font-mono-num`}
              />
            </label>

            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Order Type</span>
              <select
                value={orderType}
                onChange={(e) => {
                  setOrderType(e.target.value as OrderType)
                  setValidationError(null)
                }}
                className={INPUT_CLASS}
              >
                <option value="limit">Limit</option>
                <option value="market">Market</option>
              </select>
            </label>

            {orderType === 'limit' && (
              <>
                <label className="block text-sm">
                  <span className="text-(--e-secondary) font-medium">Limit Price ($/sh)</span>
                  <input
                    type="number"
                    step="0.01"
                    min="0.01"
                    value={limitPriceInput}
                    onChange={(e) => {
                      setLimitPriceInput(e.target.value)
                      setValidationError(null)
                    }}
                    placeholder="e.g. 0.50"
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

          {orderType === 'limit' && estRealizedPL !== null && (
            <p className="text-sm text-(--e-muted) font-mono-num">
              Est. Realized P&amp;L on fill:{' '}
              <span className={pnlToneClass(estRealizedPL)}>
                {formatSignedCurrency(estRealizedPL)}
              </span>
            </p>
          )}

          {displayError && (
            <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2 text-sm text-(--e-loss)">
              {displayError}
            </div>
          )}
        </ModalBody>

        <ModalFooter>
          <button
            type="button"
            disabled={isPending}
            onClick={onClose}
            className={BTN_SECONDARY_CLASS}
          >
            Cancel
          </button>
          <button type="submit" disabled={isPending} className={BTN_PRIMARY_CLASS}>
            {isPending && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
            <span>{isPending ? 'Submitting…' : 'Submit Close Order'}</span>
          </button>
        </ModalFooter>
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
  const maxQty = Math.max(1, group.remaining_quantity)
  const [status, setStatus] = useState<'closed' | 'expired' | 'assigned'>('closed')
  const [quantityInput, setQuantityInput] = useState(String(maxQty))
  const [closePriceInput, setClosePriceInput] = useState('')
  const [notes, setNotes] = useState(group.notes || '')
  const [validationError, setValidationError] = useState<string | null>(null)

  const parsedQty = Number(quantityInput)
  const validQty = Number.isInteger(parsedQty) && parsedQty >= 1 && parsedQty <= maxQty
  const previewQty = validQty ? parsedQty : maxQty

  const parsedClosePx = Number(closePriceInput)
  const hasExplicitClosePx =
    closePriceInput.trim() !== '' && Number.isFinite(parsedClosePx) && parsedClosePx >= 0

  const effectiveClosePx = status === 'expired' ? 0 : hasExplicitClosePx ? parsedClosePx : null
  const previewPLDelta =
    effectiveClosePx !== null
      ? estimateCloseRealizedPL(group.entry_credit, effectiveClosePx, previewQty)
      : null

  const handleQuantityBlur = () => {
    const n = Number(quantityInput)
    if (Number.isFinite(n) && n >= 1) {
      setQuantityInput(String(Math.min(maxQty, Math.floor(n))))
    }
  }

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    setValidationError(null)

    if (!validQty) {
      setValidationError(`Quantity must be a whole number between 1 and ${maxQty}.`)
      return
    }
    if (status !== 'expired' && !hasExplicitClosePx) {
      setValidationError(
        'Please enter the closing price per share (or select "Expired Worthless ($0)").',
      )
      return
    }

    onSubmit({
      status,
      quantity: parsedQty,
      close_price: status === 'expired' ? 0 : parsedClosePx,
      notes: notes.trim() || undefined,
    })
  }

  const displayError = validationError || error

  return (
    <Modal
      title={`Mark ${group.symbol} Position`}
      subtitle={`${group.strategy_name || 'Manual'} · ${formatLegsSummary(group.legs)}`}
      preventClose={isPending}
      onClose={onClose}
      maxWidthClass="max-w-lg"
    >
      <form onSubmit={handleSubmit} className="flex flex-col min-h-0 flex-1">
        <ModalBody className="space-y-4">
          <p className="text-sm text-(--e-secondary)">
            Record an external close, expiration, or assignment in the local sub-ledger without
            submitting a brokerage order.
          </p>

          <div className="grid grid-cols-2 gap-3">
            <label className="block text-sm">
              <span className="text-(--e-secondary) font-medium">Outcome</span>
              <select
                value={status}
                onChange={(e) => {
                  setStatus(e.target.value as 'closed' | 'expired' | 'assigned')
                  setValidationError(null)
                }}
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
                max={maxQty}
                step={1}
                value={quantityInput}
                onChange={(e) => {
                  setQuantityInput(e.target.value)
                  setValidationError(null)
                }}
                onBlur={handleQuantityBlur}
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
                  value={closePriceInput}
                  onChange={(e) => {
                    setClosePriceInput(e.target.value)
                    setValidationError(null)
                  }}
                  placeholder="Enter fill price per share (e.g. 0.25)"
                  className={`${INPUT_CLASS} font-mono-num`}
                />
                {status === 'closed' && hasExplicitClosePx && parsedClosePx === 0 && (
                  <span className="block text-xs text-(--e-caution) mt-1">
                    Closing at $0.00 records full max credit/loss. Use &ldquo;Expired Worthless
                    ($0)&rdquo; if the contract expired.
                  </span>
                )}
              </label>
            )}

            <label className="block text-sm col-span-2">
              <span className="text-(--e-secondary) font-medium">Notes (Optional)</span>
              <input
                type="text"
                value={notes}
                onChange={(e) => setNotes(e.target.value)}
                placeholder="e.g. Closed in broker dashboard"
                className={INPUT_CLASS}
              />
            </label>
          </div>

          <p className="text-sm text-(--e-muted) font-mono-num">
            Realized P&amp;L delta:{' '}
            {previewPLDelta !== null ? (
              <span className={pnlToneClass(previewPLDelta)}>
                {formatSignedCurrency(previewPLDelta)}
              </span>
            ) : (
              <span>Enter close price to preview</span>
            )}
          </p>

          {displayError && (
            <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2 text-sm text-(--e-loss)">
              {displayError}
            </div>
          )}
        </ModalBody>

        <ModalFooter>
          <button
            type="button"
            disabled={isPending}
            onClick={onClose}
            className={BTN_SECONDARY_CLASS}
          >
            Cancel
          </button>
          <button type="submit" disabled={isPending} className={BTN_PRIMARY_CLASS}>
            {isPending && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
            <span>{isPending ? 'Saving…' : 'Confirm Mark'}</span>
          </button>
        </ModalFooter>
      </form>
    </Modal>
  )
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
  const maxQty = Math.max(1, Math.abs(deltaQty))

  const [strategyId, setStrategyId] = useState<string>('')
  const [structure, setStructure] = useState<StrategyType>(() => {
    if (defaultAction === 'buy') {
      return parsed?.optionType === 'call' ? 'long_call' : 'long_put'
    }
    return parsed?.optionType === 'call' ? 'cc' : 'csp'
  })
  const [quantityInput, setQuantityInput] = useState(String(maxQty))
  const [entrySign, setEntrySign] = useState<'credit' | 'debit'>(
    defaultAction === 'buy' ? 'debit' : 'credit',
  )
  const [entryCreditInput, setEntryCreditInput] = useState('')
  const [notes, setNotes] = useState('Claimed from broker position')
  const [validationError, setValidationError] = useState<string | null>(null)

  const parsedQty = Number(quantityInput)
  const validQty = Number.isInteger(parsedQty) && parsedQty >= 1 && parsedQty <= maxQty
  const previewQty = validQty ? parsedQty : maxQty

  const trimmedEntry = entryCreditInput.trim()
  const parsedEntry = Number(trimmedEntry)
  const hasValidEntry = trimmedEntry !== '' && Number.isFinite(parsedEntry)
  const effectiveEntryCredit = hasValidEntry ? parsedEntry : 0

  const effectiveIsDebit =
    hasValidEntry && Math.abs(parsedEntry) > 1e-9 ? parsedEntry < 0 : entrySign === 'debit'

  const computedCollateral =
    defaultAction === 'sell' && parsed?.optionType === 'put'
      ? parsed.strike * 100 * previewQty
      : defaultAction === 'buy' && effectiveEntryCredit < 0
        ? Math.abs(effectiveEntryCredit) * 100 * previewQty
        : 0

  const handleToggleSign = () => {
    const nextSign: 'credit' | 'debit' = effectiveIsDebit ? 'credit' : 'debit'
    setEntrySign(nextSign)
    setValidationError(null)
    if (trimmedEntry === '') {
      return
    }
    if (Number.isFinite(parsedEntry) && Math.abs(parsedEntry) > 1e-9) {
      const flipped = nextSign === 'debit' ? -Math.abs(parsedEntry) : Math.abs(parsedEntry)
      setEntryCreditInput(flipped.toFixed(2))
    } else if (trimmedEntry === '-') {
      setEntryCreditInput('')
    } else if (nextSign === 'debit' && !trimmedEntry.startsWith('-')) {
      setEntryCreditInput(`-${trimmedEntry}`)
    } else if (nextSign === 'credit' && trimmedEntry.startsWith('-')) {
      setEntryCreditInput(trimmedEntry.slice(1))
    }
  }

  const handleEntryChange = (raw: string) => {
    setEntryCreditInput(raw)
    setValidationError(null)
    const n = Number(raw)
    if (raw.trim().startsWith('-') || (Number.isFinite(n) && n < 0)) {
      setEntrySign('debit')
    } else if (Number.isFinite(n) && n > 0) {
      setEntrySign('credit')
    }
  }

  const handleQuantityBlur = () => {
    const n = Number(quantityInput)
    if (Number.isFinite(n) && n >= 1) {
      setQuantityInput(String(Math.min(maxQty, Math.floor(n))))
    }
  }

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    setValidationError(null)

    if (!validQty) {
      setValidationError(`Quantity must be a whole number between 1 and ${maxQty}.`)
      return
    }
    if (!hasValidEntry) {
      setValidationError('Please enter the entry credit or debit per share (e.g. 1.25 or -1.25).')
      return
    }

    const signedEntry = parsedEntry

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
    const finalCollateral =
      defaultAction === 'sell' && parsed?.optionType === 'put'
        ? parsed.strike * 100 * parsedQty
        : defaultAction === 'buy' && signedEntry < 0
          ? Math.abs(signedEntry) * 100 * parsedQty
          : 0

    onSubmit({
      strategy_id: strategyId ? Number(strategyId) : null,
      symbol: parsed?.underlying ?? contractSymbol,
      structure,
      expiration: parsed?.expiration ?? '',
      legs: [leg],
      quantity: parsedQty,
      entry_credit: signedEntry,
      collateral: finalCollateral,
      notes: notes.trim() || undefined,
    })
  }

  const displayError = validationError || error

  return (
    <Modal
      title="Claim Broker Position"
      subtitle={`Create a local Trade Group for ${contractSymbol}`}
      preventClose={isPending}
      onClose={onClose}
      maxWidthClass="max-w-lg"
    >
      <form onSubmit={handleSubmit} className="flex flex-col min-h-0 flex-1">
        <ModalBody className="space-y-4">
          <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-3.5 text-sm space-y-1 font-mono-num">
            <div className="flex justify-between">
              <span className="text-(--e-muted)">Contract</span>
              <span className="text-(--e-ink)">{contractSymbol}</span>
            </div>
            <div className="flex justify-between">
              <span className="text-(--e-muted)">Side / Unattributed</span>
              <span className="text-(--e-ink)">
                {defaultAction.toUpperCase()} × {maxQty}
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
              <span className="text-(--e-secondary) font-medium">
                Quantity{' '}
                <span className="text-xs text-(--e-muted) font-mono-num">(max {maxQty})</span>
              </span>
              <input
                type="number"
                min={1}
                max={maxQty}
                step={1}
                value={quantityInput}
                onChange={(e) => {
                  setQuantityInput(e.target.value)
                  setValidationError(null)
                }}
                onBlur={handleQuantityBlur}
                className={`${INPUT_CLASS} font-mono-num`}
              />
            </label>

            <label className="block text-sm">
              <span className="flex items-center justify-between gap-2">
                <span className="text-(--e-secondary) font-medium">Entry ($/sh)</span>
                <button
                  type="button"
                  onClick={handleToggleSign}
                  className="text-xs font-mono-num text-(--e-muted) hover:text-(--e-ink) underline"
                >
                  {effectiveIsDebit ? 'Debit (-)' : 'Credit (+)'}
                </button>
              </span>
              <input
                type="number"
                step="0.01"
                value={entryCreditInput}
                onChange={(e) => handleEntryChange(e.target.value)}
                placeholder={effectiveIsDebit ? 'e.g. -1.25' : 'e.g. 1.25'}
                className={`${INPUT_CLASS} font-mono-num`}
              />
            </label>

            <div className="col-span-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3 py-2 text-xs font-mono-num text-(--e-muted) flex flex-wrap items-center justify-between gap-2">
              <span>
                {!hasValidEntry
                  ? 'Enter credit (+) or debit (-) per share'
                  : effectiveEntryCredit < 0
                    ? `Net debit paid: $${Math.abs(effectiveEntryCredit).toFixed(2)}/sh (${formatCurrency(Math.abs(effectiveEntryCredit) * 100 * previewQty)} total)`
                    : effectiveEntryCredit > 0
                      ? `Net credit received: $${effectiveEntryCredit.toFixed(2)}/sh (${formatCurrency(effectiveEntryCredit * 100 * previewQty)} total)`
                      : 'Net entry: $0.00/sh'}
              </span>
              <span className="text-(--e-secondary)">
                Est. Collateral: {formatCurrency(computedCollateral, 0)}
              </span>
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

          {displayError && (
            <div className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2 text-sm text-(--e-loss)">
              {displayError}
            </div>
          )}
        </ModalBody>

        <ModalFooter>
          <button
            type="button"
            disabled={isPending}
            onClick={onClose}
            className={BTN_SECONDARY_CLASS}
          >
            Cancel
          </button>
          <button type="submit" disabled={isPending} className={BTN_PRIMARY_CLASS}>
            {isPending && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
            <span>{isPending ? 'Claiming…' : 'Claim Position'}</span>
          </button>
        </ModalFooter>
      </form>
    </Modal>
  )
}
