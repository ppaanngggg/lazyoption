import { createContext, type ReactNode, useContext, useEffect, useState } from 'react'

export type Theme = 'dark' | 'light'

const STORAGE_KEY = 'lazyoption-theme'

interface ThemeContextValue {
  theme: Theme
  setTheme: (theme: Theme) => void
  toggleTheme: () => void
}

const ThemeContext = createContext<ThemeContextValue | null>(null)

function getInitialTheme(): Theme {
  if (typeof window === 'undefined') return 'dark'
  try {
    const saved = window.localStorage.getItem(STORAGE_KEY)
    if (saved === 'light' || saved === 'dark') return saved
  } catch {
    // ignore storage errors
  }
  return 'dark'
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [theme, setTheme] = useState<Theme>(getInitialTheme)

  useEffect(() => {
    const root = document.documentElement
    root.dataset.theme = theme
    root.classList.toggle('dark', theme === 'dark')
    try {
      window.localStorage.setItem(STORAGE_KEY, theme)
    } catch {
      // ignore storage errors
    }
  }, [theme])

  const toggleTheme = () => setTheme((prev) => (prev === 'dark' ? 'light' : 'dark'))

  return (
    <ThemeContext.Provider value={{ theme, setTheme, toggleTheme }}>
      {children}
    </ThemeContext.Provider>
  )
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext)
  if (!ctx) {
    throw new Error('useTheme must be used within a ThemeProvider')
  }
  return ctx
}

export interface ChartPalette {
  canvas: string
  surface: string
  hairline: string
  ink: string
  secondary: string
  muted: string
  profit: string
  loss: string
  caution: string
  spot: string
}

export function getChartPalette(theme: Theme): ChartPalette {
  if (theme === 'light') {
    return {
      canvas: '#F7F5F0',
      surface: '#FDFCFA',
      hairline: 'rgba(28, 25, 23, 0.12)',
      ink: '#191715',
      secondary: '#524C45',
      muted: '#6E675D',
      profit: '#166534',
      loss: '#B91C1C',
      caution: '#A16207',
      spot: '#191715',
    }
  }

  return {
    canvas: '#11100E',
    surface: '#171613',
    hairline: 'rgba(245, 240, 230, 0.12)',
    ink: '#F2EFE9',
    secondary: '#B5AFA4',
    muted: '#928B80',
    profit: '#34D399',
    loss: '#F87171',
    caution: '#FBBF24',
    spot: '#E7E2D8',
  }
}
