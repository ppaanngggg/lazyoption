import { useState } from 'react'
import type { GlossaryKey } from '../../../lib/glossary'
import { INPUT_CLASS } from '../../ui/formStyles'
import { InfoTip } from '../../ui/InfoTip'

export interface NumericFieldProps {
  id: string
  label: string
  infoTip?: GlossaryKey
  value: number | undefined
  onChange: (value: number | undefined) => void
  nullable?: boolean
  fallback?: number
  integer?: boolean
  min?: number
  max?: number
  step?: number | string
  placeholder?: string
  disabled?: boolean
  className?: string
  labelClassName?: string
}

function clampAndFormat(
  raw: string,
  opts: { nullable: boolean; fallback: number; integer: boolean; min?: number; max?: number },
): number | undefined {
  const trimmed = raw.trim()
  if (trimmed === '') {
    return opts.nullable ? undefined : opts.fallback
  }
  const parsed = opts.integer ? Number.parseInt(trimmed, 10) : Number(trimmed)
  if (!Number.isFinite(parsed)) {
    return opts.nullable ? undefined : opts.fallback
  }
  let result = parsed
  if (opts.min !== undefined && result < opts.min) result = opts.min
  if (opts.max !== undefined && result > opts.max) result = opts.max
  return result
}

/**
 * Controlled numeric input that keeps a local string draft while focused so users can
 * freely clear or type partial numbers (e.g. "", "-", "0.") without snapping to 0/1.
 */
export function NumericField({
  id,
  label,
  infoTip,
  value,
  onChange,
  nullable = false,
  fallback = 0,
  integer = false,
  min,
  max,
  step,
  placeholder,
  disabled = false,
  className = '',
  labelClassName = 'block text-xs text-(--e-muted) mb-1',
}: NumericFieldProps) {
  const [focused, setFocused] = useState(false)
  const [draft, setDraft] = useState('')

  const displayValue = focused ? draft : value === undefined ? '' : String(value)

  return (
    <div className={className}>
      <label htmlFor={id} className={labelClassName}>
        <span className="inline-flex items-center gap-1">
          {label}
          {infoTip && <InfoTip term={infoTip} />}
        </span>
      </label>
      <input
        id={id}
        type="number"
        min={min}
        max={max}
        step={step}
        placeholder={placeholder}
        disabled={disabled}
        value={displayValue}
        onFocus={() => {
          setFocused(true)
          setDraft(value === undefined ? '' : String(value))
        }}
        onChange={(e) => {
          const next = e.target.value
          setDraft(next)
          const trimmed = next.trim()
          if (trimmed === '') {
            if (nullable) onChange(undefined)
            return
          }
          if (trimmed === '-' || trimmed === '.' || trimmed === '-.') {
            return
          }
          const parsed = integer ? Number.parseInt(trimmed, 10) : Number(trimmed)
          if (Number.isFinite(parsed)) {
            onChange(parsed)
          }
        }}
        onBlur={() => {
          setFocused(false)
          const committed = clampAndFormat(draft, { nullable, fallback, integer, min, max })
          onChange(committed)
        }}
        className={`${INPUT_CLASS} font-mono-num`}
      />
    </div>
  )
}
