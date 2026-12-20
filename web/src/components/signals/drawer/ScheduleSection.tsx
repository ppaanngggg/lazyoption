import type { ScheduleMode, ScheduleSpec } from '../../../lib/api'
import { WEEKDAYS } from '../../../lib/strategyMeta'
import { INPUT_CLASS } from '../../ui/formStyles'
import { InfoTip } from '../../ui/InfoTip'
import { type SelectOption, SelectWithHints } from '../../ui/SelectWithHints'
import { NumericField } from './NumericField'

const SCHEDULE_MODE_OPTIONS: readonly SelectOption<ScheduleMode>[] = [
  {
    value: 'fixed_times',
    label: 'Fixed Times (ET)',
    description:
      'Scans at specific US Eastern HH:MM timestamps each allowed trading day (e.g. 09:45, 10:30).',
  },
  {
    value: 'interval',
    label: 'Interval (Minutes)',
    description:
      'Scans repeatedly every N minutes during regular market hours, optionally restricted by Window Start / End (ET).',
  },
]

const ALL_WEEKDAY_IDS = WEEKDAYS.map((w) => w.id)

const BLACKOUT_EVENT_OPTIONS = [{ id: 'FOMC', label: 'FOMC' }] as const

interface ScheduleSectionProps {
  symbolsText: string
  fixedTimesText: string
  schedule: ScheduleSpec
  readOnly: boolean
  onSymbolsTextChange: (value: string) => void
  onFixedTimesTextChange: (value: string) => void
  onScheduleChange: (updater: (prev: ScheduleSpec) => ScheduleSpec) => void
}

export function ScheduleSection({
  symbolsText,
  fixedTimesText,
  schedule,
  readOnly,
  onSymbolsTextChange,
  onFixedTimesTextChange,
  onScheduleChange,
}: ScheduleSectionProps) {
  // Backend treats empty weekdays array as "all 5 weekdays (Mon–Fri)".
  // Reflect all 5 as visually selected so toggling the 5th day never clears all buttons.
  const effectiveWeekdays =
    !schedule.weekdays || schedule.weekdays.length === 0 ? ALL_WEEKDAY_IDS : schedule.weekdays

  const toggleWeekday = (day: number) => {
    onScheduleChange((prev) => {
      const current = !prev.weekdays || prev.weekdays.length === 0 ? ALL_WEEKDAY_IDS : prev.weekdays
      const exists = current.includes(day)
      if (exists && current.length <= 1) {
        // Prevent deselecting the last remaining weekday
        return prev
      }
      const next = exists
        ? current.filter((d) => d !== day)
        : [...current, day].sort((a, b) => a - b)
      return {
        ...prev,
        weekdays: next.length === ALL_WEEKDAY_IDS.length ? [] : next,
      }
    })
  }

  const toggleBlackoutEvent = (eventId: string) => {
    onScheduleChange((prev) => {
      const current = prev.blackout_events ?? []
      const exists = current.includes(eventId)
      const next = exists ? current.filter((ev) => ev !== eventId) : [...current, eventId]
      return {
        ...prev,
        blackout_events: next.length > 0 ? next : undefined,
      }
    })
  }

  return (
    <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-4">
      <h3 className="text-base font-medium text-(--e-ink)">Universe &amp; Schedule</h3>
      <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
        <div>
          <label
            htmlFor="strategy-symbols"
            className="block text-sm font-medium text-(--e-ink) mb-1"
          >
            Symbols (comma-separated)
          </label>
          <input
            id="strategy-symbols"
            type="text"
            value={symbolsText}
            disabled={readOnly}
            onChange={(e) => onSymbolsTextChange(e.target.value)}
            placeholder="SPY, XSP, QQQ, IWM"
            className={`${INPUT_CLASS} font-mono-num`}
          />
        </div>
        <div>
          <span className="block text-sm font-medium text-(--e-ink) mb-1">
            Schedule Mode <InfoTip term="schedule_mode" />
          </span>
          <SelectWithHints
            value={schedule.mode}
            options={SCHEDULE_MODE_OPTIONS}
            disabled={readOnly}
            ariaLabel="Schedule Mode"
            onChange={(nextMode) =>
              onScheduleChange((prev) => ({
                ...prev,
                mode: nextMode,
                interval_min: nextMode === 'interval' ? prev.interval_min || 15 : prev.interval_min,
              }))
            }
          />
        </div>
      </div>

      {schedule.mode === 'fixed_times' && (
        <div>
          <label
            htmlFor="strategy-fixed-times"
            className="block text-sm font-medium text-(--e-ink) mb-1"
          >
            Fixed Scan Times (US Eastern HH:MM, comma-separated)
          </label>
          <input
            id="strategy-fixed-times"
            type="text"
            value={fixedTimesText}
            disabled={readOnly}
            onChange={(e) => onFixedTimesTextChange(e.target.value)}
            placeholder="09:45, 10:00, 14:30"
            className={`${INPUT_CLASS} font-mono-num`}
          />
        </div>
      )}

      {schedule.mode === 'interval' && (
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
          <NumericField
            id="strategy-interval-min"
            label="Interval (min)"
            labelClassName="block text-sm font-medium text-(--e-ink) mb-1"
            integer
            min={1}
            fallback={15}
            value={schedule.interval_min ?? 15}
            disabled={readOnly}
            onChange={(val) =>
              onScheduleChange((prev) => ({
                ...prev,
                interval_min: val ?? 15,
              }))
            }
          />
          <div>
            <label
              htmlFor="strategy-window-start"
              className="block text-sm font-medium text-(--e-ink) mb-1"
            >
              <span className="inline-flex items-center gap-1">
                Window Start (ET) <InfoTip term="entry_window" />
              </span>
            </label>
            <input
              id="strategy-window-start"
              type="text"
              value={schedule.entry_window?.start ?? ''}
              disabled={readOnly}
              placeholder="09:45"
              onChange={(e) => {
                const start = e.target.value
                onScheduleChange((prev) => ({
                  ...prev,
                  entry_window:
                    start || prev.entry_window?.end
                      ? { start, end: prev.entry_window?.end ?? '' }
                      : null,
                }))
              }}
              className={`${INPUT_CLASS} font-mono-num`}
            />
          </div>
          <div>
            <label
              htmlFor="strategy-window-end"
              className="block text-sm font-medium text-(--e-ink) mb-1"
            >
              Window End (ET)
            </label>
            <input
              id="strategy-window-end"
              type="text"
              value={schedule.entry_window?.end ?? ''}
              disabled={readOnly}
              placeholder="15:00"
              onChange={(e) => {
                const end = e.target.value
                onScheduleChange((prev) => ({
                  ...prev,
                  entry_window:
                    end || prev.entry_window?.start
                      ? { start: prev.entry_window?.start ?? '', end }
                      : null,
                }))
              }}
              className={`${INPUT_CLASS} font-mono-num`}
            />
          </div>
        </div>
      )}

      <div>
        <span className="block text-xs font-medium text-(--e-muted) mb-1.5">
          Allowed Weekdays (all 5 selected = Mon–Fri) <InfoTip term="weekdays" />
        </span>
        <div className="flex flex-wrap gap-1.5">
          {WEEKDAYS.map((wd) => {
            const active = effectiveWeekdays.includes(wd.id)
            return (
              <button
                key={wd.id}
                type="button"
                disabled={readOnly}
                aria-pressed={active}
                onClick={() => toggleWeekday(wd.id)}
                className={`px-2.5 py-1 rounded-(--r-sm) border text-xs font-medium transition-colors ${
                  active
                    ? 'border-(--e-ink) bg-(--e-btn-bg) text-(--e-btn-text)'
                    : 'border-(--e-hairline) bg-(--e-canvas) text-(--e-muted) hover:text-(--e-ink)'
                }`}
              >
                {wd.label}
              </button>
            )
          })}
        </div>
      </div>
      <div>
        <span className="block text-xs font-medium text-(--e-muted) mb-1.5">
          Blackout Events (skip holding periods overlapping selected dates){' '}
          <InfoTip term="blackout_events" />
        </span>
        <div className="flex flex-wrap gap-1.5">
          {BLACKOUT_EVENT_OPTIONS.map((ev) => {
            const active = (schedule.blackout_events ?? []).includes(ev.id)
            return (
              <button
                key={ev.id}
                type="button"
                disabled={readOnly}
                aria-pressed={active}
                onClick={() => toggleBlackoutEvent(ev.id)}
                className={`px-2.5 py-1 rounded-(--r-sm) border text-xs font-medium transition-colors ${
                  active
                    ? 'border-(--e-ink) bg-(--e-btn-bg) text-(--e-btn-text)'
                    : 'border-(--e-hairline) bg-(--e-canvas) text-(--e-muted) hover:text-(--e-ink)'
                }`}
              >
                {ev.label}
              </button>
            )
          })}
        </div>
      </div>
    </section>
  )
}
