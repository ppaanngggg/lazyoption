import { useMutation, useQueryClient } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { api, type EventCalendarStatus } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { InfoTip } from '../ui/InfoTip'

interface EventCalendarSectionProps {
  calendar?: EventCalendarStatus | null
}

export function EventCalendarSection({ calendar }: EventCalendarSectionProps) {
  const queryClient = useQueryClient()

  const syncCalendarMutation = useMutation({
    mutationFn: api.syncEventCalendar,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.settings })
    },
  })

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-2">
        <div>
          <h3 className="font-serif-editorial text-lg text-(--e-ink) inline-flex items-center gap-1.5">
            Event Calendar (FOMC) <InfoTip term="blackout_events" />
          </h3>
          <p className="text-sm text-(--e-muted) mt-0.5">
            Event release dates used by Blackout Events schedule rules in backtests and live scans.
          </p>
        </div>
        <button
          type="button"
          onClick={() => syncCalendarMutation.mutate()}
          disabled={syncCalendarMutation.isPending}
          className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) hover:border-(--e-hairline-strong) text-sm font-medium text-(--e-ink) disabled:opacity-50 transition-colors"
        >
          <RefreshCw
            className={`w-3.5 h-3.5 ${syncCalendarMutation.isPending ? 'animate-spin' : ''}`}
          />
          {syncCalendarMutation.isPending ? 'Syncing...' : 'Sync Now'}
        </button>
      </div>

      <div className="rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) px-3.5 py-3 text-sm space-y-1.5">
        {calendar ? (
          <>
            <div className="flex items-center justify-between text-(--e-secondary)">
              <span>
                {calendar.name || calendar.event_type} · {calendar.event_count} events
              </span>
              <span className="font-mono-num text-xs text-(--e-muted)">Synced</span>
            </div>
            <div className="flex flex-wrap gap-x-4 gap-y-1 font-mono-num text-xs text-(--e-ink)">
              <span>
                <span className="text-(--e-muted)">Coverage:</span> {calendar.coverage_start} ..{' '}
                {calendar.coverage_end}
              </span>
              <span>
                <span className="text-(--e-muted)">Fetched:</span> {calendar.fetched_at}
              </span>
            </div>
            <p className="text-xs text-(--e-muted) break-all">Source: {calendar.source}</p>
          </>
        ) : (
          <p className="text-(--e-muted)">
            Not synced yet. Click Sync Now to download the official FOMC calendar before using
            Blackout Events rules.
          </p>
        )}
        {syncCalendarMutation.isError && (
          <p className="text-(--e-loss)">
            {syncCalendarMutation.error instanceof Error
              ? syncCalendarMutation.error.message
              : 'Failed to sync event calendar'}
          </p>
        )}
      </div>
    </div>
  )
}
