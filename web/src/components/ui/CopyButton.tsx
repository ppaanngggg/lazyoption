import { Check, Copy } from 'lucide-react'
import { useState } from 'react'

interface CopyButtonProps {
  value: string
  label?: string
  title?: string
  className?: string
}

export function CopyButton({ value, label, title = 'Copy', className = '' }: CopyButtonProps) {
  const [copied, setCopied] = useState(false)

  const handleCopy = (e: React.MouseEvent<HTMLButtonElement>) => {
    e.stopPropagation()
    if (!value) return
    void navigator.clipboard?.writeText(value).then(() => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    })
  }

  return (
    <button
      type="button"
      onClick={handleCopy}
      title={copied ? 'Copied' : title}
      aria-label={copied ? 'Copied' : title}
      className={`inline-flex items-center gap-1 rounded-(--r-sm) px-1.5 py-0.5 text-xs text-(--e-muted) hover:text-(--e-ink) hover:bg-(--e-subtle) transition-colors ${className}`}
    >
      {copied ? (
        <Check className="w-3.5 h-3.5 text-(--e-profit) shrink-0" />
      ) : (
        <Copy className="w-3.5 h-3.5 shrink-0" />
      )}
      {label && <span>{copied ? 'Copied' : label}</span>}
    </button>
  )
}
