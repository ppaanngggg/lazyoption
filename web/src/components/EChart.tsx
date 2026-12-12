import type { EChartsOption } from 'echarts'
import * as echarts from 'echarts'
import { useEffect, useRef } from 'react'

interface EChartProps {
  option: EChartsOption
  className?: string
  height?: number | string
  onClick?: (params: { dataIndex?: number; name?: string }) => void
}

/**
 * Lightweight React wrapper around Apache ECharts with ResizeObserver support.
 */
export function EChart({ option, className = '', height = 320, onClick }: EChartProps) {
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

  return (
    <div
      ref={containerRef}
      className={className}
      style={{ width: '100%', height: typeof height === 'number' ? `${height}px` : height }}
    />
  )
}
