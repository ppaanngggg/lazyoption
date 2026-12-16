interface EnvBadgeProps {
  env: string
  provider?: string
  showDot?: boolean
  className?: string
}

export function EnvBadge({ env, provider, showDot = false, className = '' }: EnvBadgeProps) {
  const isProd = env === 'production'
  const label = isProd ? 'Live' : 'Sandbox'
  const text = provider ? `${provider} · ${label}` : label

  return (
    <span
      className={`inline-flex items-center gap-1.5 px-2 py-0.5 rounded-(--r-sm) border font-mono-num text-xs uppercase whitespace-nowrap ${
        isProd
          ? 'border-(--e-loss)/35 bg-(--e-loss-fill) text-(--e-loss)'
          : 'border-(--e-profit)/35 bg-(--e-profit-fill) text-(--e-profit)'
      } ${className}`}
    >
      {showDot && (
        <span
          className={`w-1.5 h-1.5 rounded-full shrink-0 ${
            isProd ? 'bg-(--e-loss)' : 'bg-(--e-profit)'
          }`}
        />
      )}
      <span>{text}</span>
    </span>
  )
}
