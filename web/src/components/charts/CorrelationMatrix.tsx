export interface CorrelationMatrixData {
  labels: string[]
  matrix: number[][]
  overlap_days?: number[][]
}

export interface CorrelationMatrixProps {
  data: CorrelationMatrixData | null | undefined
  entityLabel?: string
  emptyMessage?: string
  className?: string
}

/**
 * Shared correlation matrix table with threshold coloring (`|r| >= 0.7` caution, `r <= 0.2` profit)
 * and `overlap_days` hover tooltip.
 */
export function CorrelationMatrix({
  data,
  entityLabel = 'Series',
  emptyMessage = 'No correlation data.',
  className = '',
}: CorrelationMatrixProps) {
  if (!data?.labels || data.labels.length === 0) {
    return <p className="text-sm text-(--e-muted)">{emptyMessage}</p>
  }

  return (
    <div className={`overflow-x-auto ${className}`}>
      <table className="text-sm font-mono-num">
        <thead>
          <tr>
            <th className="text-left pr-3 py-1.5 text-xs text-(--e-muted) font-sans font-medium">
              {entityLabel}
            </th>
            {data.labels.map((lbl) => (
              <th
                key={lbl}
                className="px-2.5 py-1.5 text-xs text-(--e-muted) font-normal text-center max-w-32 truncate"
                title={lbl}
              >
                {lbl}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {data.labels.map((rowLbl, i) => {
            const row = data.matrix[i] ?? []
            return (
              <tr key={rowLbl} className="border-t border-(--e-hairline)">
                <td
                  className="pr-3 py-2 text-xs text-(--e-ink) font-sans max-w-44 truncate"
                  title={rowLbl}
                >
                  {rowLbl}
                </td>
                {row.map((val, j) => {
                  const abs = Math.abs(val)
                  const tone =
                    i === j
                      ? 'text-(--e-muted)'
                      : abs >= 0.7
                        ? 'text-(--e-caution) font-medium'
                        : val <= 0.2
                          ? 'text-(--e-profit)'
                          : 'text-(--e-ink)'
                  const overlap = data.overlap_days?.[i]?.[j]
                  return (
                    <td
                      key={data.labels[j] ?? j}
                      className={`px-2.5 py-2 text-center ${tone}`}
                      title={
                        overlap !== undefined
                          ? `${overlap} overlapping day${overlap === 1 ? '' : 's'}`
                          : undefined
                      }
                    >
                      {Number.isFinite(val) ? val.toFixed(2) : '—'}
                    </td>
                  )
                })}
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
