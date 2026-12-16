import type { LegendComponentOption, TooltipComponentOption } from 'echarts'
import { useMemo } from 'react'
import { type ChartPalette, getChartPalette, type Theme, useTheme } from './theme'

export const SERIES_COLORS_DARK = [
  '#60a5fa',
  '#f59e0b',
  '#a78bfa',
  '#f472b6',
  '#2dd4bf',
  '#fb923c',
  '#818cf8',
  '#a3e635',
  '#22d3ee',
  '#facc15',
] as const

export const SERIES_COLORS_LIGHT = [
  '#2563eb',
  '#d97706',
  '#7c3aed',
  '#db2777',
  '#0d9488',
  '#ea580c',
  '#4f46e5',
  '#65a30d',
  '#0891b2',
  '#ca8a04',
] as const

export const SERIES_COLORS: readonly string[] = [
  '#3b82f6',
  '#f59e0b',
  '#8b5cf6',
  '#ec4899',
  '#14b8a6',
  '#f97316',
  '#6366f1',
  '#84cc16',
  '#06b6d4',
  '#eab308',
]

export function getSeriesColors(theme: Theme): readonly string[] {
  return theme === 'light' ? SERIES_COLORS_LIGHT : SERIES_COLORS_DARK
}

export function useChartPalette(): ChartPalette {
  const { theme } = useTheme()
  return useMemo(() => getChartPalette(theme), [theme])
}

export function buildChartTooltip(
  palette: ChartPalette,
  overrides: TooltipComponentOption = {},
): TooltipComponentOption {
  return {
    trigger: 'axis',
    backgroundColor: palette.surface,
    borderColor: palette.hairline,
    borderWidth: 1,
    textStyle: { color: palette.ink, fontSize: 12 },
    ...overrides,
  }
}

export function buildChartLegend(
  palette: ChartPalette,
  overrides: LegendComponentOption = {},
): LegendComponentOption {
  return {
    top: 0,
    left: 0,
    textStyle: { color: palette.secondary, fontSize: 12 },
    ...overrides,
  }
}

export function buildAxisLine(palette: ChartPalette) {
  return { lineStyle: { color: palette.hairline } }
}

export function buildSplitLine(palette: ChartPalette) {
  return { lineStyle: { color: palette.hairline } }
}

export function buildAxisLabel(palette: ChartPalette, overrides: Record<string, unknown> = {}) {
  return {
    color: palette.muted,
    fontSize: 12,
    ...overrides,
  }
}
