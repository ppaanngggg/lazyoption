export interface SegmentedOption<T extends string = string> {
  value: T
  label: string
  count?: number
  disabled?: boolean
}

export interface SegmentedControlProps<T extends string = string> {
  value: T
  options: readonly SegmentedOption<T>[]
  onChange: (value: T) => void
  size?: 'xs' | 'sm'
  ariaLabel?: string
  className?: string
}

export function SegmentedControl<T extends string = string>({
  value,
  options,
  onChange,
  size = 'xs',
  ariaLabel,
  className = '',
}: SegmentedControlProps<T>) {
  const padClass = size === 'sm' ? 'px-3 py-1.5 text-sm' : 'px-2.5 py-1 text-xs'

  return (
    <fieldset
      aria-label={ariaLabel}
      className={`m-0 p-0 inline-flex rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) overflow-hidden divide-x divide-(--e-hairline) ${className}`}
    >
      {options.map((opt) => {
        const active = opt.value === value
        return (
          <button
            key={opt.value}
            type="button"
            aria-pressed={active}
            disabled={opt.disabled}
            onClick={() => {
              if (!opt.disabled && !active) onChange(opt.value)
            }}
            className={`${padClass} inline-flex items-center gap-1.5 transition-colors disabled:opacity-40 disabled:cursor-not-allowed ${
              active
                ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
                : 'text-(--e-secondary) hover:text-(--e-ink) hover:bg-(--e-row-active)'
            }`}
          >
            <span>{opt.label}</span>
            {opt.count !== undefined && (
              <span
                className={`font-mono-num text-xs ${active ? 'opacity-80' : 'text-(--e-muted)'}`}
              >
                {opt.count}
              </span>
            )}
          </button>
        )
      })}
    </fieldset>
  )
}
