import type { ReactNode } from 'react'
import type { GlossaryKey } from '../../lib/glossary'
import { InfoTip } from './InfoTip'

export type KpiTone = 'default' | 'profit' | 'loss' | 'caution' | 'muted'

export interface KpiCardProps {
  label: string
  value: ReactNode
  subValue?: ReactNode
  tone?: KpiTone
  tipTerm?: GlossaryKey
  tipTitle?: string
  tipDescription?: string
  size?: 'sm' | 'md'
  className?: string
}

const TONE_CLASS: Record<KpiTone, string> = {
  default: 'text-(--e-ink)',
  profit: 'text-(--e-profit)',
  loss: 'text-(--e-loss)',
  caution: 'text-(--e-caution)',
  muted: 'text-(--e-muted)',
}

export function KpiCard({
  label,
  value,
  subValue,
  tone = 'default',
  tipTerm,
  tipTitle,
  tipDescription,
  size = 'md',
  className = '',
}: KpiCardProps) {
  const hasTip = Boolean(tipTerm || tipTitle || tipDescription)
  const padClass = size === 'sm' ? 'p-3' : 'p-3.5'
  const valClass = size === 'sm' ? 'text-base font-semibold' : 'text-xl font-medium'

  return (
    <div
      className={`rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) ${padClass} ${className}`}
    >
      <div className="inline-flex items-center gap-1 text-xs text-(--e-muted)">
        <span>{label}</span>
        {hasTip && <InfoTip term={tipTerm} title={tipTitle} description={tipDescription} />}
      </div>
      <div className={`mt-1 font-mono-num ${valClass} ${TONE_CLASS[tone]}`}>{value}</div>
      {subValue !== undefined && subValue !== null && (
        <div className="text-xs font-mono-num text-(--e-muted) mt-0.5">{subValue}</div>
      )}
    </div>
  )
}
