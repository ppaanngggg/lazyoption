import type { EChartsOption } from 'echarts'
import * as echarts from 'echarts'
import { useEffect, useRef } from 'react'

export interface EChartProps {
  option: EChartsOption
  className?: string
  /**
   * Explicit height (px number or CSS string). When omitted:
   * - If `className` already contains a Tailwind height utility (`h-*`), inline height is omitted
   *   so `className="h-full"` or `className="h-96"` works as expected.
   * - Otherwise defaults to `320px`.
   */
  height?: number | string
  onClick?: (params: { dataIndex?: number; name?: string }) => void
}

const HAS_HEIGHT_UTILITY_RE = /(?:^|\s)(?:[a-z0-9-]+:)*h-[^\s]+/

/**
 * Lightweight React wrapper around Apache ECharts with ResizeObserver support.
 */
export function EChart({ option, className = '', height, onClick }: EChartProps) {
  const containerRef = useRef<HTMLDivElement | null>(null)
  const chartRef = useRef<echarts.ECharts | null>(null)
  const onClickRef = useRef(onClick)
  onClickRef.current = onClick

  useEffect(() => {
    const el = containerRef.current
    if (!el) return

    const instance = echarts.init(el, undefined, { renderer: 'canvas' })
    chartRef.current = instance
    instance.on('click', (params) => {
      onClickRef.current?.({
        dataIndex: typeof params.dataIndex === 'number' ? params.dataIndex : undefined,
        name: typeof params.name === 'string' ? params.name : undefined,
      })
    })

    const observer = new ResizeObserver(() => {
      instance.resize()
    })
    observer.observe(el)

    return () => {
      observer.disconnect()
      instance.dispose()
      chartRef.current = null
    }
  }, [])

  useEffect(() => {
    chartRef.current?.setOption(option, { notMerge: true })
  }, [option])

  const resolvedHeight =
    height !== undefined
      ? typeof height === 'number'
        ? `${height}px`
        : height
      : HAS_HEIGHT_UTILITY_RE.test(className)
        ? undefined
        : '320px'

  return (
    <div
      ref={containerRef}
      className={className}
      style={{
        width: '100%',
        ...(resolvedHeight !== undefined ? { height: resolvedHeight } : {}),
      }}
    />
  )
}
