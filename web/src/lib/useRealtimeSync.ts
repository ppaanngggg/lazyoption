import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { queryKeys } from './queryKeys'

export interface RealtimeEvent {
  topic: string
  action: string
  resource_id?: number
  summary?: string
  timestamp: string
}

const TOAST_TTL_MS = 4000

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

    const es = new EventSource('/api/events')

    const handleChange = (msg: MessageEvent<string>) => {
      let evt: RealtimeEvent
      try {
        evt = JSON.parse(msg.data) as RealtimeEvent
      } catch {
        return
      }

      switch (evt.topic) {
        case 'strategies':
          queryClient.invalidateQueries({ queryKey: queryKeys.strategies })
          queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
          break
        case 'signals':
          queryClient.invalidateQueries({ queryKey: queryKeys.scanRuns })
          queryClient.invalidateQueries({ queryKey: queryKeys.signalsAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
          break
        case 'orders':
          queryClient.invalidateQueries({ queryKey: queryKeys.ordersAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
          queryClient.invalidateQueries({ queryKey: ['account-portfolio'] })
          queryClient.invalidateQueries({ queryKey: ['account-reconciliation'] })
          break
        case 'trade_groups':
          queryClient.invalidateQueries({ queryKey: queryKeys.tradeGroupsAll })
          queryClient.invalidateQueries({ queryKey: queryKeys.strategyPerformance })
          queryClient.invalidateQueries({ queryKey: ['account-reconciliation'] })
          break
        case 'broker_accounts':
          queryClient.invalidateQueries({ queryKey: queryKeys.brokerAccounts })
          queryClient.invalidateQueries({ queryKey: queryKeys.health })
          break
        case 'experiments':
          queryClient.invalidateQueries({ queryKey: queryKeys.experiments })
          queryClient.invalidateQueries({ queryKey: ['experiment-orders'] })
          queryClient.invalidateQueries({ queryKey: ['experiment-signals'] })
          queryClient.invalidateQueries({ queryKey: ['experiment-ledger'] })
          break
        case 'market_data':
          queryClient.invalidateQueries({ queryKey: queryKeys.marketDataStatus })
          break
        case 'settings':
          queryClient.invalidateQueries({ queryKey: queryKeys.settings })
          queryClient.invalidateQueries({ queryKey: queryKeys.health })
          break
        default:
          break
      }

      if (evt.summary) {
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

    es.addEventListener('change', handleChange as EventListener)

    return () => {
      es.removeEventListener('change', handleChange as EventListener)
      es.close()
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
        timerRef.current = null
      }
    }
  }, [queryClient])

  return { lastEvent, dismissEvent }
}
