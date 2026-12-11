import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Database, Plus } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import { api, type Experiment } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { parsePositiveInt } from '../../lib/routing'
import { ExperimentDetail } from './ExperimentDetail'
import { ExperimentList } from './ExperimentList'
import { MarketDataModal } from './MarketDataModal'
import { NewExperimentModal } from './NewExperimentModal'

export function ExperimentsView() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const { experimentId: experimentIdParam } = useParams<{ experimentId?: string }>()
  const selectedId = parsePositiveInt(experimentIdParam)
  const [marketModalOpen, setMarketModalOpen] = useState(false)
  const [newExpOpen, setNewExpOpen] = useState(false)
  const [cloneSource, setCloneSource] = useState<Experiment | null>(null)

  const marketStatusQuery = useQuery({
    queryKey: queryKeys.marketDataStatus,
    queryFn: api.getMarketDataStatus,
  })

  const experimentsQuery = useQuery({
    queryKey: queryKeys.experiments,
    queryFn: api.getExperiments,
    refetchInterval: (query) => {
      const list = query.state.data ?? []
      return list.some((e) => e.status === 'running') ? 1500 : false
    },
  })

  const experiments = experimentsQuery.data ?? []

  useEffect(() => {
    if (experimentsQuery.isLoading) return
    if (experiments.length === 0) {
      if (experimentIdParam !== undefined) {
        navigate('/experiments', { replace: true })
      }
      return
    }
    if (selectedId === null || !experiments.some((e) => e.id === selectedId)) {
      navigate(`/experiments/${experiments[0].id}`, { replace: true })
    }
  }, [experimentsQuery.isLoading, experiments, experimentIdParam, selectedId, navigate])

  const selectedExp = useMemo(
    () => experiments.find((e) => e.id === selectedId) ?? null,
    [experiments, selectedId],
  )

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.deleteExperiment(id),
    onSuccess: (_void, deletedId) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.experiments })
      if (selectedId === deletedId) {
        const remaining = experiments.find((e) => e.id !== deletedId)
        navigate(remaining ? `/experiments/${remaining.id}` : '/experiments', { replace: true })
      }
    },
  })

  const mStatus = marketStatusQuery.data

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h2 className="font-serif-editorial text-2xl sm:text-3xl font-normal tracking-tight text-(--e-ink)">
          Experiments
        </h2>

        <div className="flex items-center gap-2.5">
          <button
            type="button"
            onClick={() => setMarketModalOpen(true)}
            className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) hover:border-(--e-hairline-strong) text-sm text-(--e-ink) transition-colors"
          >
            <Database className="w-4 h-4 text-(--e-secondary)" />
            <span>Market Data</span>
          </button>

          <button
            type="button"
            onClick={() => {
              setCloneSource(null)
              setNewExpOpen(true)
            }}
            className="inline-flex items-center gap-1.5 px-4 py-2 rounded-(--r-sm) bg-(--e-btn-bg) text-(--e-btn-text) text-sm font-medium hover:opacity-90 transition-opacity"
          >
            <Plus className="w-4 h-4" />
            <span>New Experiment</span>
          </button>
        </div>
      </div>

      {/* Market Lake Status Strip */}
      <div className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) px-4 py-3 flex flex-wrap items-center justify-between gap-3 text-sm">
        <div className="flex items-center gap-3 min-w-0">
          <span
            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
              mStatus?.exists ? 'bg-(--e-profit)' : 'bg-(--e-caution)'
            }`}
          />
          {mStatus?.exists ? (
            <span className="text-(--e-secondary) truncate">
              Data:{' '}
              <span className="font-mono-num text-(--e-ink)">{mStatus.symbols.join(', ')}</span> ·{' '}
              <span className="font-mono-num text-(--e-ink)">
                {mStatus.min_date} → {mStatus.max_date}
              </span>{' '}
              ·{' '}
              <span className="font-mono-num text-(--e-muted)">
                {mStatus.option_quote_files} option / {mStatus.underlying_files} equity files
              </span>
            </span>
          ) : (
            <span className="text-(--e-muted)">
              No cached data. Download via <strong>Market Data</strong> or enable auto-download.
            </span>
          )}
        </div>
      </div>

      {/* Master-Detail Workspace */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">
        <ExperimentList
          experiments={experiments}
          loading={experimentsQuery.isLoading}
          selectedId={selectedExp?.id ?? null}
          onDelete={(id) => deleteMutation.mutate(id)}
        />
        <ExperimentDetail
          experiment={selectedExp}
          onClone={(exp) => {
            setCloneSource(exp)
            setNewExpOpen(true)
          }}
        />
      </div>

      {marketModalOpen && (
        <MarketDataModal status={mStatus} onClose={() => setMarketModalOpen(false)} />
      )}
      {newExpOpen && (
        <NewExperimentModal
          marketStatus={mStatus}
          initialExperiment={cloneSource}
          onCreated={(exp) => navigate(`/experiments/${exp.id}`)}
          onClose={() => setNewExpOpen(false)}
        />
      )}
    </div>
  )
}
