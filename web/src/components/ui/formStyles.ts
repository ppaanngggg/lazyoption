/**
 * Shared editorial form, button, and overlay surface classes.
 * All tokens reference CSS variables in `web/src/index.css` using Tailwind v4 syntax.
 */

export const INPUT_BASE_CLASS =
  'w-full rounded-(--r-sm) bg-(--e-canvas) border border-(--e-hairline) px-3 py-2 text-sm text-(--e-ink) placeholder:text-(--e-muted) focus:outline-none focus:border-(--e-hairline-strong)'

export const INPUT_CLASS = `mt-1.5 ${INPUT_BASE_CLASS}`

export const LABEL_CLASS = 'block text-xs font-medium text-(--e-secondary)'

export const BTN_PRIMARY_CLASS =
  'inline-flex items-center justify-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 disabled:opacity-50 disabled:cursor-not-allowed transition-opacity'

export const BTN_SECONDARY_CLASS =
  'inline-flex items-center justify-center gap-1.5 px-3 py-1.5 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) text-sm text-(--e-secondary) hover:text-(--e-ink) hover:border-(--e-hairline-strong) disabled:opacity-50 disabled:cursor-not-allowed transition-colors'

export const BTN_DANGER_CLASS =
  'inline-flex items-center justify-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) border border-(--e-loss)/45 bg-(--e-loss-fill) text-sm font-medium text-(--e-loss) hover:border-(--e-loss) disabled:opacity-50 disabled:cursor-not-allowed transition-colors'

export const BTN_CAUTION_CLASS =
  'inline-flex items-center justify-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) border border-(--e-caution)/45 bg-(--e-caution-fill) text-sm font-medium text-(--e-caution) hover:border-(--e-caution) disabled:opacity-50 disabled:cursor-not-allowed transition-colors'

export const BACKDROP_CLASS = 'fixed inset-0 bg-(--e-canvas)/80 cursor-default'
