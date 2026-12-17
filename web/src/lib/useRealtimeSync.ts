import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import type { Experiment } from './api'
import { queryKeys } from './queryKeys'

export interface ExperimentProgressPayload {
  completed_days: number
  total_days: number
  current_date?: string
  progress_pct: number
}

export type RealtimeEventTone = 'profit' | 'caution' | 'loss'

export interface RealtimeEvent {
  topic: string
  action: string
  resource_id?: number
  summary?: string
  data?: unknown
  timestamp: string
}

export function classifyRealtimeEventTone(evt: RealtimeEvent): RealtimeEventTone {
  const haystack = `${evt.action} ${evt.summary ?? ''}`.toLowerCase()
  if (haystack.includes('error') || haystack.includes('failed') || haystack.includes('rejected')) {
    return 'loss'
  }
  if (haystack.includes('warning') || haystack.includes('drift')) {
    return 'caution'
  }
  return 'profit'
}

function isExperimentProgressPayload(v: unknown): v is ExperimentProgressPayload {
  if (!v || typeof v !== 'object') return false
  const rec = v as Record<string, unknown>
  return (
    typeof rec.progress_pct === 'number' &&
    typeof rec.completed_days === 'number' &&
    typeof rec.total_days === 'number'
  )
}

const TOAST_TTL_MS = 4000
const RECONNECT_DELAYS_MS = [1000, 2000, 5000, 10000]
const HEARTBEAT_TIMEOUT_MS = 10000

export function useRealtimeSync() {
  const queryClient = useQueryClient()
  const [lastEvent, setLastEvent] = useState<RealtimeEvent | null>(null)
  const timerRef = useRef<number | null>(null)

  const dismissEvent = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current)
      timerRef.current = null
    }
    setLastEvent(null)
  }, [])

  useEffect(() => {
    if (typeof EventSource === 'undefined') {
      return
    }

    let disposed = false
    let es: EventSource | null = null
    let reconnectTimer: number | null = null
    let heartbeatTimer: number | null = null
    let retryAttempt = 0
    let hasConnectedOnce = false
    let needsSyncOnOpen = false

    const clearReconnectTimer = () => {
      if (reconnectTimer !== null) {
        window.clearTimeout(reconnectTimer)
        reconnectTimer = null
      }
    }

    const clearHeartbeatTimer = () => {
      if (heartbeatTimer !== null) {
        window.clearTimeout(heartbeatTimer)
        heartbeatTimer = null
      }
    }

    const resetHeartbeat = () => {
      clearHeartbeatTimer()
      if (disposed) {
        return
      }
      heartbeatTimer = window.setTimeout(() => {
        heartbeatTimer = null
        if (disposed) {
          return
        }
        needsSyncOnOpen = true
        closeCurrent()
        scheduleReconnect()
      }, HEARTBEAT_TIMEOUT_MS)
    }

    const handlePing = () => {
      resetHeartbeat()
    }

    const handleChange = (msg: MessageEvent<string>) => {
      resetHeartbeat()
      let evt: RealtimeEvent
      try {
        evt = JSON.parse(msg.data) as RealtimeEvent
      } catch {
        return
      }

      switch (evt.topic) {
        case 'strategies':
          queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
          queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
          break
        case 'account_strategies':
          queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
          queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
          queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
          break
        case 'reconciliation':
          queryClient.invalidateQueries({ queryKey: queryKeys.reconciliationSummary })
          if (typeof evt.resource_id === 'number' && evt.resource_id > 0) {
            queryClient.invalidateQueries({
              queryKey: queryKeys.accountReconciliation(evt.resource_id),
            })
          } else {
            queryClient.invalidateQueries({ queryKey: queryKeys.accountReconciliationAll })
          }
          break
        case 'signals':
          queryClient.invalidateQueries({ queryKey: queryKeys.scanRuns })
          queryClient.invalidateQueries({ queryKey: queryKeys.signalsAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
          break
        case 'orders':
          queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccountOrdersAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
          queryClient.invalidateQueries({ queryKey: queryKeys.accountPortfolioAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.accountReconciliationAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.reconciliationSummary })
          break
        case 'trade_groups':
          queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
          queryClient.invalidateQueries({ queryKey: queryKeys.accountReconciliationAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.reconciliationSummary })
          break
        case 'broker_accounts':
          queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
          queryClient.invalidateQueries({ queryKey: queryKeys.accountStrategiesAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.reconciliationSummary })
          queryClient.invalidateQueries({ queryKey: queryKeys.health })
          break
        case 'experiments':
          if (
            evt.action === 'progress' &&
            typeof evt.resource_id === 'number' &&
            evt.resource_id > 0 &&
            isExperimentProgressPayload(evt.data)
          ) {
            const expId = evt.resource_id
            const progress = evt.data
            let foundInAnyList = false
            queryClient.setQueriesData<Experiment[]>(
              { queryKey: queryKeys.experiments },
              (prev) => {
                if (!Array.isArray(prev)) return prev
                let found = false
                let changed = false
                const next = prev.map((exp) => {
                  if (exp.id !== expId) return exp
                  found = true
                  if (exp.status !== 'running' && exp.status !== 'queued') return exp
                  changed = true
                  return {
                    ...exp,
                    status: 'running' as const,
                    progress_pct: progress.progress_pct,
                    completed_days: progress.completed_days,
                    total_days: progress.total_days,
                    current_date: progress.current_date ?? exp.current_date,
                  }
                })
                if (found) {
                  foundInAnyList = true
                }
                return changed ? next : prev
              },
            )
            queryClient.setQueryData<Experiment>(queryKeys.experiment(expId), (prev) => {
              if (!prev || (prev.status !== 'running' && prev.status !== 'queued')) return prev
              return {
                ...prev,
                status: 'running' as const,
                progress_pct: progress.progress_pct,
                completed_days: progress.completed_days,
                total_days: progress.total_days,
                current_date: progress.current_date ?? prev.current_date,
              }
            })
            if (!foundInAnyList) {
              queryClient.invalidateQueries({ queryKey: queryKeys.experiments })
            }
          } else {
            queryClient.invalidateQueries({ queryKey: queryKeys.experiments })
            queryClient.invalidateQueries({ queryKey: queryKeys.experimentTags })
            queryClient.invalidateQueries({ queryKey: queryKeys.experimentSymbols })
            queryClient.invalidateQueries({ queryKey: queryKeys.experimentAll })
            if (evt.action !== 'progress') {
              queryClient.invalidateQueries({ queryKey: queryKeys.experimentOrdersAll })
              queryClient.invalidateQueries({ queryKey: queryKeys.experimentSignalsAll })
              queryClient.invalidateQueries({ queryKey: queryKeys.experimentLedgerAll })
              queryClient.invalidateQueries({ queryKey: queryKeys.experimentTimelineAll })
            }
          }
          break
        case 'portfolios':
          queryClient.invalidateQueries({ queryKey: queryKeys.portfolios })
          queryClient.invalidateQueries({ queryKey: queryKeys.portfolioAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.portfoliosCompareAll })
          break
        case 'market_data':
          queryClient.invalidateQueries({ queryKey: queryKeys.marketDataStatus })
          queryClient.invalidateQueries({ queryKey: queryKeys.marketDataInventory })
          queryClient.invalidateQueries({ queryKey: queryKeys.marketDataJobs })
          break
        case 'settings':
          queryClient.invalidateQueries({ queryKey: queryKeys.settings })
          queryClient.invalidateQueries({ queryKey: queryKeys.health })
          break
        default:
          break
      }

      if (evt.summary && evt.action !== 'progress') {
        setLastEvent(evt)
        if (timerRef.current !== null) {
          window.clearTimeout(timerRef.current)
        }
        timerRef.current = window.setTimeout(() => {
          setLastEvent(null)
          timerRef.current = null
        }, TOAST_TTL_MS)
      }
    }

    const closeCurrent = () => {
      clearHeartbeatTimer()
      if (es) {
        es.removeEventListener('change', handleChange as EventListener)
        es.removeEventListener('ping', handlePing as EventListener)
        es.onopen = null
        es.onerror = null
        es.close()
        es = null
      }
    }

    const scheduleReconnect = () => {
      if (disposed || reconnectTimer !== null) {
        return
      }
      const delay = RECONNECT_DELAYS_MS[Math.min(retryAttempt, RECONNECT_DELAYS_MS.length - 1)]
      retryAttempt += 1
      reconnectTimer = window.setTimeout(() => {
        reconnectTimer = null
        connect()
      }, delay)
    }

    const connect = () => {
      if (disposed) {
        return
      }
      clearReconnectTimer()
      closeCurrent()

      const next = new EventSource('/api/events')
      es = next

      next.onopen = () => {
        if (disposed || es !== next) {
          return
        }
        retryAttempt = 0
        resetHeartbeat()
        if (hasConnectedOnce || needsSyncOnOpen) {
          void queryClient.invalidateQueries()
        }
        hasConnectedOnce = true
        needsSyncOnOpen = false
      }

      next.onerror = () => {
        if (disposed || es !== next) {
          return
        }
        needsSyncOnOpen = true
        // Always tear down and drive reconnect with our own backoff; behind Vite's dev proxy
        // an upstream restart can stall native EventSource in CONNECTING without firing CLOSED.
        closeCurrent()
        scheduleReconnect()
      }

      next.addEventListener('change', handleChange as EventListener)
      next.addEventListener('ping', handlePing as EventListener)
    }

    const handleOnline = () => {
      if (disposed) {
        return
      }
      if (!es || es.readyState !== EventSource.OPEN) {
        retryAttempt = 0
        connect()
      }
    }

    const handleVisibility = () => {
      if (disposed || document.visibilityState !== 'visible') {
        return
      }
      if (!es || es.readyState !== EventSource.OPEN) {
        retryAttempt = 0
        connect()
      }
    }

    window.addEventListener('online', handleOnline)
    document.addEventListener('visibilitychange', handleVisibility)
    connect()

    return () => {
      disposed = true
      window.removeEventListener('online', handleOnline)
      document.removeEventListener('visibilitychange', handleVisibility)
      clearReconnectTimer()
      closeCurrent()
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
        timerRef.current = null
      }
    }
  }, [queryClient])

  const lastEventTone: RealtimeEventTone = lastEvent
    ? classifyRealtimeEventTone(lastEvent)
    : 'profit'

  return { lastEvent, lastEventTone, dismissEvent }
}
