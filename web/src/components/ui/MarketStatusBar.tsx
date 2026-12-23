import { useEffect, useState } from 'react'
import type { HealthResponse } from '../../lib/api'
import { getETClockSnapshot } from '../../lib/format'
import { InfoTip } from './InfoTip'

interface MarketStatusBarProps {
  health: HealthResponse | undefined
  variant?: 'sidebar' | 'strip'
}

const SESSION_META: Record<string, { label: string; dotClass: string; badgeClass: string }> = {
  open: {
    label: 'Market Open',
    dotClass: 'bg-(--e-profit)',
    badgeClass: 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)',
  },
  pre_market: {
    label: 'Pre-Market',
    dotClass: 'bg-(--e-caution)',
    badgeClass: 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)',
  },
  after_hours: {
    label: 'After-Hours',
    dotClass: 'bg-(--e-caution)',
    badgeClass: 'border-(--e-caution)/35 bg-(--e-caution-fill) text-(--e-caution)',
  },
  closed: {
    label: 'Market Closed',
    dotClass: 'bg-(--e-muted)',
    badgeClass: 'border-(--e-hairline) bg-(--e-subtle) text-(--e-muted)',
  },
}

export function MarketStatusBar({ health, variant = 'strip' }: MarketStatusBarProps) {
  const [clock, setClock] = useState(() => getETClockSnapshot())

  useEffect(() => {
    const id = window.setInterval(() => {
      setClock(getETClockSnapshot())
    }, 1000)
    return () => window.clearInterval(id)
  }, [])

  const sessionKey = health?.market_session ?? 'closed'
  const session = SESSION_META[sessionKey] ?? SESSION_META.closed
  const scheduler = health?.scheduler
  const hasQuoteSource = Boolean(health?.market_data_account_name)

  if (variant === 'sidebar') {
    return (
      <div className="px-2.5 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas)/60 space-y-1.5 text-xs">
        <div className="flex items-center justify-between gap-2">
          <span className="inline-flex items-center gap-1.5 font-medium text-(--e-ink)">
            <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${session.dotClass}`} />
            {session.label}
          </span>
          {health?.is_early_close && (
            <span className="font-mono-num text-(--e-caution)">13:00</span>
          )}
        </div>
        <div className="font-mono-num text-(--e-secondary)">
          {clock.dateKey} {clock.timeStr}
        </div>
        {scheduler && (
          <div className="flex items-center justify-between gap-2 font-mono-num text-(--e-muted)">
            <span className={scheduler.running ? 'text-(--e-profit)' : 'text-(--e-loss)'}>
              {scheduler.running ? 'Runtime On' : 'Runtime Off'}
            </span>
            <span>
              {scheduler.active_strategy_workers}s · {scheduler.active_position_workers}p
            </span>
          </div>
        )}
      </div>
    )
  }

  return (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) px-4 py-2.5 text-xs">
      <div className="flex flex-wrap items-center gap-3 min-w-0">
        <span
          className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-(--r-sm) border font-medium ${session.badgeClass}`}
        >
          <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${session.dotClass}`} />
          {session.label}
        </span>

        {health?.is_early_close && (
          <span className="inline-flex px-2 py-0.5 rounded-(--r-sm) border border-(--e-caution)/35 bg-(--e-caution-fill) font-mono-num text-(--e-caution)">
            Early Close {health.session_close_et || '13:00'} ET
          </span>
        )}

        <span className="font-mono-num text-(--e-ink)">
          {clock.dateKey} <span className="font-semibold">{clock.timeStr}</span>
        </span>

        {health?.is_trading_day && health.session_open_et && health.session_close_et && (
          <span className="font-mono-num text-(--e-muted) hidden sm:inline">
            Session {health.session_open_et}–{health.session_close_et} ET
          </span>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-3">
        {scheduler && (
          <span className="inline-flex items-center gap-1.5 font-mono-num text-(--e-secondary)">
            <span
              className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                scheduler.running ? 'bg-(--e-profit)' : 'bg-(--e-loss)'
              }`}
            />
            <span>
              Runtime: <span className="text-(--e-ink)">{scheduler.active_strategy_workers}</span>{' '}
              strat · <span className="text-(--e-ink)">{scheduler.active_position_workers}</span>{' '}
              pos
            </span>
          </span>
        )}

        <span className="inline-flex items-center gap-1 text-(--e-secondary)">
          <span className="text-(--e-muted)">Quotes:</span>
          <span
            className={`font-medium ${hasQuoteSource ? 'text-(--e-ink)' : 'text-(--e-caution)'}`}
          >
            {hasQuoteSource ? health?.market_data_account_name : 'Fallback'}
          </span>
          <InfoTip term="live_quote_source" />
        </span>
      </div>
    </div>
  )
}
