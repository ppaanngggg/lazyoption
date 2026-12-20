import type {
  EntrySpec,
  ExitRuleSpec,
  FilterSpec,
  LegSpec,
  ScheduleSpec,
  SizingSpec,
  StrategySpec,
} from '../../../lib/api'

type ConstraintsSpec = StrategySpec['constraints']

let uidCounter = 1
export function nextUid(prefix: string): string {
  uidCounter += 1
  return `${prefix}_${uidCounter}`
}

export interface DraftLeg {
  uid: string
  leg: LegSpec
}

export interface DraftFilter {
  uid: string
  filter: FilterSpec
}

export interface DraftExitRule {
  uid: string
  rule: ExitRuleSpec
}

export interface StrategyDraft {
  symbols: string[]
  schedule: ScheduleSpec
  filters: DraftFilter[]
  legs: DraftLeg[]
  constraints: ConstraintsSpec
  sizing: SizingSpec
  entry: EntrySpec
  exits: DraftExitRule[]
  max_open_positions?: number
}

export function cloneSpec(spec: StrategySpec): StrategySpec {
  return JSON.parse(JSON.stringify(spec)) as StrategySpec
}

export function toDraft(spec: StrategySpec): StrategyDraft {
  const cloned = cloneSpec(spec)
  const schedule: ScheduleSpec =
    cloned.schedule?.mode === 'interval'
      ? {
          ...cloned.schedule,
          mode: 'interval',
          interval_min: cloned.schedule.interval_min || 15,
        }
      : {
          ...cloned.schedule,
          mode: 'fixed_times',
          fixed_times: cloned.schedule?.fixed_times?.length
            ? cloned.schedule.fixed_times
            : ['10:00'],
        }

  return {
    symbols: cloned.symbols ?? [],
    schedule,
    filters: (cloned.filters ?? []).map((filter) => ({ uid: nextUid('flt'), filter })),
    legs: (cloned.legs ?? []).map((leg) => ({ uid: nextUid('leg'), leg })),
    constraints: cloned.constraints ?? { rank_by: 'risk_adjusted' },
    sizing: cloned.sizing ?? { mode: 'fixed', quantity: 1 },
    entry: {
      ...(cloned.entry ?? { order_type: 'limit', cancel_after_min: 5 }),
      order_type: cloned.entry?.order_type === 'market' ? 'market' : 'limit',
      valuation_mode: cloned.entry?.valuation_mode === 'natural' ? 'natural' : 'mid',
    },
    exits: (cloned.exits ?? []).map((rule) => ({ uid: nextUid('ext'), rule })),
    max_open_positions: cloned.max_open_positions,
  }
}

export function fromDraft(
  draft: StrategyDraft,
  symbolsText: string,
  fixedTimesText: string,
): StrategySpec {
  const schedule: ScheduleSpec = cloneSpec({
    ...draft,
    filters: [],
    legs: [],
    exits: [],
  }).schedule
  if (schedule.mode === 'fixed_times') {
    schedule.fixed_times = parseFixedTimes(fixedTimesText)
  }
  return {
    symbols: parseSymbols(symbolsText),
    schedule,
    filters: draft.filters.map((f) => JSON.parse(JSON.stringify(f.filter)) as FilterSpec),
    legs: draft.legs.map((l) => JSON.parse(JSON.stringify(l.leg)) as LegSpec),
    constraints: JSON.parse(JSON.stringify(draft.constraints)) as ConstraintsSpec,
    sizing: JSON.parse(JSON.stringify(draft.sizing)) as SizingSpec,
    entry: JSON.parse(JSON.stringify(draft.entry)) as EntrySpec,
    exits: draft.exits.map((e) => JSON.parse(JSON.stringify(e.rule)) as ExitRuleSpec),
    max_open_positions: draft.max_open_positions,
  }
}

export function parseSymbols(text: string): string[] {
  return text
    .split(/[,\s]+/)
    .map((s) => s.trim().toUpperCase())
    .filter(Boolean)
}

export function parseFixedTimes(text: string): string[] {
  return text
    .split(/[,\s]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

function isPlainObject(val: unknown): val is Record<string, unknown> {
  return typeof val === 'object' && val !== null && !Array.isArray(val)
}

/**
 * Validates and normalizes parsed JSON into a safe StrategySpec before entering Visual mode
 * or submitting, preventing runtime crashes on malformed or partial JSON payloads.
 */
export function normalizeAndValidateJsonSpec(
  raw: unknown,
): { spec: StrategySpec } | { error: string } {
  if (!isPlainObject(raw)) {
    return { error: 'Strategy spec JSON must be a JSON object.' }
  }

  if (raw.symbols !== undefined && !Array.isArray(raw.symbols)) {
    return { error: 'Field "symbols" must be an array of ticker strings.' }
  }
  const symbols = Array.isArray(raw.symbols)
    ? raw.symbols
        .filter((s): s is string => typeof s === 'string')
        .map((s) => s.trim().toUpperCase())
    : []

  if (raw.schedule !== undefined && !isPlainObject(raw.schedule)) {
    return { error: 'Field "schedule" must be an object.' }
  }
  const rawSched = isPlainObject(raw.schedule) ? raw.schedule : {}
  const schedMode = rawSched.mode === 'interval' ? 'interval' : 'fixed_times'
  const schedule: ScheduleSpec = {
    mode: schedMode,
    fixed_times: Array.isArray(rawSched.fixed_times)
      ? rawSched.fixed_times.filter((t): t is string => typeof t === 'string')
      : schedMode === 'fixed_times'
        ? ['10:00']
        : undefined,
    interval_min: typeof rawSched.interval_min === 'number' ? rawSched.interval_min : undefined,
    entry_window: isPlainObject(rawSched.entry_window)
      ? {
          start: typeof rawSched.entry_window.start === 'string' ? rawSched.entry_window.start : '',
          end: typeof rawSched.entry_window.end === 'string' ? rawSched.entry_window.end : '',
        }
      : null,
    weekdays: Array.isArray(rawSched.weekdays)
      ? rawSched.weekdays.filter((d): d is number => typeof d === 'number')
      : undefined,
    blackout_events: Array.isArray(rawSched.blackout_events)
      ? rawSched.blackout_events
          .filter((ev): ev is string => typeof ev === 'string')
          .map((ev) => ev.trim().toUpperCase())
          .filter(Boolean)
      : undefined,
  }

  if (raw.legs !== undefined && !Array.isArray(raw.legs)) {
    return { error: 'Field "legs" must be an array of leg objects.' }
  }
  const legs: LegSpec[] = []
  for (let i = 0; i < (Array.isArray(raw.legs) ? raw.legs.length : 0); i += 1) {
    const item = (raw.legs as unknown[])[i]
    if (!isPlainObject(item)) {
      return { error: `Leg #${i + 1} must be an object.` }
    }
    const rawDte = isPlainObject(item.dte) ? item.dte : {}
    const rawSel = isPlainObject(item.selector) ? item.selector : {}
    const rawLiq = isPlainObject(item.liquidity) ? item.liquidity : undefined
    legs.push({
      id: typeof item.id === 'string' ? item.id : `leg_${i + 1}`,
      side: item.side === 'buy' ? 'buy' : 'sell',
      right: item.right === 'call' ? 'call' : 'put',
      qty_ratio: typeof item.qty_ratio === 'number' ? item.qty_ratio : 1,
      dte: {
        min: typeof rawDte.min === 'number' ? rawDte.min : 0,
        max: typeof rawDte.max === 'number' ? rawDte.max : 0,
      },
      selector: {
        mode:
          rawSel.mode === 'atm' ||
          rawSel.mode === 'offset_from' ||
          rawSel.mode === 'delta_from' ||
          rawSel.mode === 'delta'
            ? rawSel.mode
            : 'delta',
        min_delta: typeof rawSel.min_delta === 'number' ? rawSel.min_delta : undefined,
        max_delta: typeof rawSel.max_delta === 'number' ? rawSel.max_delta : undefined,
        anchor_leg_id: typeof rawSel.anchor_leg_id === 'string' ? rawSel.anchor_leg_id : undefined,
        strike_offset: typeof rawSel.strike_offset === 'number' ? rawSel.strike_offset : undefined,
        max_tolerance: typeof rawSel.max_tolerance === 'number' ? rawSel.max_tolerance : undefined,
      },
      liquidity: rawLiq
        ? {
            max_spread_pct:
              typeof rawLiq.max_spread_pct === 'number' ? rawLiq.max_spread_pct : undefined,
            max_spread_abs:
              typeof rawLiq.max_spread_abs === 'number' ? rawLiq.max_spread_abs : undefined,
            min_volume: typeof rawLiq.min_volume === 'number' ? rawLiq.min_volume : undefined,
          }
        : undefined,
    })
  }

  if (raw.filters !== undefined && !Array.isArray(raw.filters)) {
    return { error: 'Field "filters" must be an array.' }
  }
  const filters: FilterSpec[] = []
  for (let i = 0; i < (Array.isArray(raw.filters) ? raw.filters.length : 0); i += 1) {
    const item = (raw.filters as unknown[])[i]
    if (!isPlainObject(item) || typeof item.type !== 'string') {
      return { error: `Filter #${i + 1} must be an object with a "type" field.` }
    }
    filters.push(item as unknown as FilterSpec)
  }

  if (raw.exits !== undefined && !Array.isArray(raw.exits)) {
    return { error: 'Field "exits" must be an array.' }
  }
  const exits: ExitRuleSpec[] = []
  for (let i = 0; i < (Array.isArray(raw.exits) ? raw.exits.length : 0); i += 1) {
    const item = (raw.exits as unknown[])[i]
    if (!isPlainObject(item) || !isPlainObject(item.trigger)) {
      return { error: `Exit rule #${i + 1} must be an object with a "trigger" object.` }
    }
    exits.push(item as unknown as ExitRuleSpec)
  }

  if (raw.constraints !== undefined && !isPlainObject(raw.constraints)) {
    return { error: 'Field "constraints" must be an object.' }
  }
  if (raw.sizing !== undefined && !isPlainObject(raw.sizing)) {
    return { error: 'Field "sizing" must be an object.' }
  }
  if (raw.entry !== undefined && !isPlainObject(raw.entry)) {
    return { error: 'Field "entry" must be an object.' }
  }

  const rawSizing = isPlainObject(raw.sizing) ? raw.sizing : {}
  const rawEntry = isPlainObject(raw.entry) ? raw.entry : {}

  return {
    spec: {
      symbols,
      schedule,
      filters,
      legs,
      constraints: isPlainObject(raw.constraints)
        ? (raw.constraints as unknown as ConstraintsSpec)
        : { rank_by: 'risk_adjusted' },
      sizing: {
        mode: rawSizing.mode === 'risk_pct' ? 'risk_pct' : 'fixed',
        quantity: typeof rawSizing.quantity === 'number' ? rawSizing.quantity : 1,
        risk_pct: typeof rawSizing.risk_pct === 'number' ? rawSizing.risk_pct : undefined,
        min_qty: typeof rawSizing.min_qty === 'number' ? rawSizing.min_qty : undefined,
        max_qty: typeof rawSizing.max_qty === 'number' ? rawSizing.max_qty : undefined,
      },
      entry: {
        order_type: rawEntry.order_type === 'market' ? 'market' : 'limit',
        valuation_mode: rawEntry.valuation_mode === 'natural' ? 'natural' : 'mid',
        cancel_after_min:
          typeof rawEntry.cancel_after_min === 'number' ? rawEntry.cancel_after_min : undefined,
        price_concession:
          typeof rawEntry.price_concession === 'number' ? rawEntry.price_concession : undefined,
        fallback_to_market:
          typeof rawEntry.fallback_to_market === 'boolean'
            ? rawEntry.fallback_to_market
            : undefined,
      },
      exits,
      max_open_positions:
        typeof raw.max_open_positions === 'number' ? raw.max_open_positions : undefined,
    },
  }
}

const INDEX_SYMBOLS = new Set(['XSP', 'SPX', 'SPXW'])

export function isIndexSymbol(symbol: string): boolean {
  return INDEX_SYMBOLS.has(symbol.trim().toUpperCase())
}

export function findIndexSymbol(symbols: readonly string[]): string | undefined {
  for (const sym of symbols) {
    const normalized = sym.trim().toUpperCase()
    if (INDEX_SYMBOLS.has(normalized)) {
      return normalized
    }
  }
  return undefined
}

const HH_MM_RE = /^([01]\d|2[0-3]):([0-5]\d)$/

export function validateStrategyForm(name: string, spec: StrategySpec): string | null {
  if (!name.trim()) {
    return 'Strategy name is required.'
  }

  if (!spec.symbols || spec.symbols.length === 0) {
    return 'At least one underlying symbol is required (e.g. SPY).'
  }

  if (spec.schedule.mode === 'fixed_times') {
    const times = spec.schedule.fixed_times ?? []
    if (times.length === 0) {
      return 'At least one fixed scan time (HH:MM) is required.'
    }
    for (const t of times) {
      if (!HH_MM_RE.test(t)) {
        return `Invalid scan time "${t}". Use 24-hour HH:MM format (e.g. 09:45).`
      }
    }
  } else {
    if (!spec.schedule.interval_min || spec.schedule.interval_min < 1) {
      return 'Schedule interval must be at least 1 minute.'
    }
    const start = spec.schedule.entry_window?.start?.trim() ?? ''
    const end = spec.schedule.entry_window?.end?.trim() ?? ''
    if (start && !HH_MM_RE.test(start)) {
      return `Invalid window start "${start}". Use 24-hour HH:MM format (e.g. 09:45).`
    }
    if (end && !HH_MM_RE.test(end)) {
      return `Invalid window end "${end}". Use 24-hour HH:MM format (e.g. 15:00).`
    }
    if (start && end && start >= end) {
      return `Entry window start (${start}) must be earlier than end (${end}).`
    }
  }

  if (!spec.legs || spec.legs.length === 0) {
    return 'At least one option leg is required.'
  }

  const legIds = new Set<string>()
  for (let i = 0; i < spec.legs.length; i += 1) {
    const leg = spec.legs[i]
    const id = leg.id.trim()
    if (!id) {
      return `Option leg #${i + 1} must have a non-empty Leg ID.`
    }
    if (legIds.has(id)) {
      return `Duplicate Leg ID "${id}". Each option leg must have a unique ID.`
    }
    legIds.add(id)
  }

  for (let i = 0; i < spec.legs.length; i += 1) {
    const leg = spec.legs[i]
    const label = leg.id.trim() || `leg #${i + 1}`
    if ((leg.qty_ratio ?? 1) < 1) {
      return `Leg "${label}": Ratio must be at least 1.`
    }
    const minDte = leg.dte?.min ?? 0
    const maxDte = leg.dte?.max ?? 0
    if (minDte < 0 || maxDte < 0) {
      return `Leg "${label}": DTE bounds cannot be negative.`
    }
    if (minDte > maxDte) {
      return `Leg "${label}": Min DTE (${minDte}) cannot exceed Max DTE (${maxDte}).`
    }
    if (leg.selector.mode === 'delta' || leg.selector.mode === 'delta_from') {
      const minD = leg.selector.min_delta ?? 0
      const maxD = leg.selector.max_delta ?? 0
      if (minD < 0 || maxD < 0 || minD > 1 || maxD > 1) {
        return `Leg "${label}": |Delta| bounds must be between 0 and 1.`
      }
      if (minD > maxD) {
        return `Leg "${label}": Min |Delta| (${minD}) cannot exceed Max |Delta| (${maxD}).`
      }
    }
    if (leg.selector.mode === 'offset_from' || leg.selector.mode === 'delta_from') {
      const anchor = leg.selector.anchor_leg_id?.trim() ?? ''
      if (!anchor) {
        return `Leg "${label}": Anchor Leg ID is required for "${leg.selector.mode}".`
      }
      if (anchor === leg.id.trim()) {
        return `Leg "${label}": Cannot anchor a leg to itself.`
      }
      if (!legIds.has(anchor)) {
        return `Leg "${label}": Anchor Leg ID "${anchor}" does not match any leg in this strategy.`
      }
    }
  }

  const idxSym = findIndexSymbol(spec.symbols)
  for (let i = 0; i < (spec.filters ?? []).length; i += 1) {
    const f = spec.filters?.[i]
    if (!f) continue
    if (f.type === 'orb' && (f.window_min ?? 0) < 1) {
      return `Filter #${i + 1} (ORB): Window must be at least 1 minute.`
    }
    if (
      idxSym &&
      f.type === 'trend' &&
      (!f.indicator || f.indicator.trim().toLowerCase() === 'vwap')
    ) {
      return `VWAP trend filter is not supported for index symbol ${idxSym} (indices have no trading volume).`
    }
    if (f.type === 'trend') {
      const minDist = f.has_min_distance ? (f.min_distance ?? 0) : undefined
      const maxDist = f.has_max_distance ? (f.max_distance ?? 0) : undefined
      if ((minDist ?? 0) < 0 || (maxDist ?? 0) < 0) {
        return `Filter #${i + 1} (VWAP): Distance bounds must be non-negative.`
      }
      if (minDist !== undefined && maxDist !== undefined && minDist > maxDist) {
        return `Filter #${i + 1} (VWAP): Min distance (${minDist}) cannot exceed Max distance (${maxDist}).`
      }
    }
    if (
      (f.type === 'gap' || f.type === 'vol_regime' || f.type === 'intraday_momentum') &&
      f.has_min &&
      f.has_max
    ) {
      if ((f.min ?? 0) > (f.max ?? 0)) {
        return `Filter #${i + 1}: Min (${f.min}) cannot exceed Max (${f.max}).`
      }
    }
    if (f.type === 'intraday_momentum') {
      if (!f.has_min && !f.has_max) {
        return `Filter #${i + 1} (Intraday Momentum): Set at least one Min or Max bound.`
      }
      if (f.metric === 'rolling_return_pct') {
        const win = f.window_min ?? 30
        if (win < 1 || win > 390) {
          return `Filter #${i + 1} (Intraday Momentum): Lookback window must be between 1 and 390 minutes.`
        }
      }
    }
  }

  if (spec.sizing.mode === 'fixed') {
    if ((spec.sizing.quantity ?? 0) < 1) {
      return 'Fixed position quantity must be at least 1 contract.'
    }
  } else {
    const riskPct = spec.sizing.risk_pct ?? 0
    if (riskPct <= 0 || riskPct > 1) {
      return 'Risk Fraction must be greater than 0 and at most 1 (e.g. 0.01 = 1%).'
    }
    const minQty = spec.sizing.min_qty ?? 0
    const maxQty = spec.sizing.max_qty ?? 0
    if (maxQty > 0 && minQty > maxQty) {
      return `Sizing Min Qty (${minQty}) cannot exceed Max Qty (${maxQty}).`
    }
  }

  return null
}
