import type { RankBy, StrategySpec } from '../../../lib/api'
import { RANK_BY_META, RANK_BY_OPTIONS } from '../../../lib/format'
import { InfoTip } from '../../ui/InfoTip'
import { type SelectOption, SelectWithHints } from '../../ui/SelectWithHints'
import { NumericField } from './NumericField'

type ConstraintsSpec = StrategySpec['constraints']

const RANK_BY_SELECT_OPTIONS: readonly SelectOption<RankBy>[] = RANK_BY_OPTIONS.map((r) => ({
  value: r,
  label: RANK_BY_META[r].shortLabel,
  description: `${RANK_BY_META[r].label}: ${RANK_BY_META[r].description}`,
}))

interface ConstraintsSectionProps {
  constraints: ConstraintsSpec
  readOnly: boolean
  onConstraintsChange: (updater: (prev: ConstraintsSpec) => ConstraintsSpec) => void
}

export function ConstraintsSection({
  constraints,
  readOnly,
  onConstraintsChange,
}: ConstraintsSectionProps) {
  return (
    <section className="rounded-(--r-md) border border-(--e-hairline) bg-(--e-surface) p-4 space-y-3">
      <h3 className="text-base font-medium text-(--e-ink)">Candidate Constraints</h3>
      <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
        <div>
          <span className="block text-xs text-(--e-muted) mb-1">
            Rank By <InfoTip term="rank_by" />
          </span>
          <SelectWithHints
            value={constraints.rank_by ?? 'risk_adjusted'}
            options={RANK_BY_SELECT_OPTIONS}
            disabled={readOnly}
            ariaLabel="Rank By"
            onChange={(nextRank) => onConstraintsChange((prev) => ({ ...prev, rank_by: nextRank }))}
          />
        </div>
        <NumericField
          id="constraints-min-credit"
          label="Min Credit ($/sh)"
          infoTip="min_net_credit"
          step="0.05"
          min={0}
          fallback={0}
          value={constraints.min_net_credit ?? 0}
          disabled={readOnly}
          onChange={(val) => onConstraintsChange((prev) => ({ ...prev, min_net_credit: val ?? 0 }))}
        />
        <NumericField
          id="constraints-max-debit"
          label="Max Debit ($/sh)"
          infoTip="max_net_debit"
          step="0.05"
          min={0}
          fallback={0}
          value={constraints.max_net_debit ?? 0}
          disabled={readOnly}
          onChange={(val) => onConstraintsChange((prev) => ({ ...prev, max_net_debit: val ?? 0 }))}
        />
        <NumericField
          id="constraints-min-ctw"
          label="Min Credit/Width (0–1)"
          infoTip="min_credit_to_width"
          step="0.01"
          min={0}
          max={1}
          fallback={0}
          value={constraints.min_credit_to_width ?? 0}
          disabled={readOnly}
          onChange={(val) =>
            onConstraintsChange((prev) => ({ ...prev, min_credit_to_width: val ?? 0 }))
          }
        />
        <NumericField
          id="constraints-min-ar"
          label="Min Ann. Yield (0.20 = 20%)"
          infoTip="min_annual_return"
          step="0.01"
          min={0}
          fallback={0}
          value={constraints.min_annual_return ?? 0}
          disabled={readOnly}
          onChange={(val) =>
            onConstraintsChange((prev) => ({ ...prev, min_annual_return: val ?? 0 }))
          }
        />
        <NumericField
          id="constraints-min-pop"
          label="Min POP (0–1)"
          infoTip="min_pop"
          step="0.01"
          min={0}
          max={1}
          fallback={0}
          value={constraints.min_pop ?? 0}
          disabled={readOnly}
          onChange={(val) => onConstraintsChange((prev) => ({ ...prev, min_pop: val ?? 0 }))}
        />
      </div>
    </section>
  )
}
