import { Moon, Sun } from 'lucide-react'
import { useTheme } from '../../lib/theme'

export function AppearanceSection() {
  const { theme, setTheme } = useTheme()

  return (
    <div className="pt-4 border-t border-(--e-hairline) flex flex-wrap items-center justify-between gap-3">
      <div>
        <h4 className="text-sm font-medium text-(--e-ink)">Appearance</h4>
        <p className="text-xs text-(--e-muted) mt-0.5">
          Saved locally in your browser (localStorage).
        </p>
      </div>
      <div className="inline-flex rounded-(--r-sm) border border-(--e-hairline) bg-(--e-canvas) p-0.5">
        <button
          type="button"
          onClick={() => setTheme('dark')}
          className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) text-sm transition-colors ${
            theme === 'dark'
              ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
              : 'text-(--e-secondary) hover:text-(--e-ink)'
          }`}
        >
          <Moon className="w-3.5 h-3.5" />
          <span>Dark</span>
        </button>
        <button
          type="button"
          onClick={() => setTheme('light')}
          className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) text-sm transition-colors ${
            theme === 'light'
              ? 'bg-(--e-btn-bg) text-(--e-btn-text) font-medium'
              : 'text-(--e-secondary) hover:text-(--e-ink)'
          }`}
        >
          <Sun className="w-3.5 h-3.5" />
          <span>Light</span>
        </button>
      </div>
    </div>
  )
}
