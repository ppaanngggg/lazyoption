export function parsePositiveInt(value: string | null | undefined): number | null {
  if (!value) return null
  if (!/^\d+$/.test(value)) return null
  const num = Number.parseInt(value, 10)
  return Number.isSafeInteger(num) && num > 0 ? num : null
}

export function parseAllowedInt<T extends number>(
  value: string | null | undefined,
  allowed: readonly T[],
  fallback: T,
): T {
  const num = parsePositiveInt(value)
  if (num !== null && (allowed as readonly number[]).includes(num)) {
    return num as T
  }
  return fallback
}

export function parseEnumParam<T extends string>(
  value: string | null | undefined,
  allowed: readonly T[],
  fallback: T,
): T {
  if (value && (allowed as readonly string[]).includes(value)) {
    return value as T
  }
  return fallback
}

export function parseCsvParam(value: string | null | undefined): string[] {
  if (!value) return []
  const unique = new Set<string>()
  for (const part of value.split(',')) {
    const normalized = part.trim().toLowerCase()
    if (normalized) unique.add(normalized)
  }
  return Array.from(unique).sort()
}

export function mergeSearchParams(
  current: URLSearchParams,
  updates: Record<string, string | null | undefined>,
): URLSearchParams {
  const next = new URLSearchParams(current)
  for (const [key, value] of Object.entries(updates)) {
    if (value === null || value === undefined || value === '') {
      next.delete(key)
    } else {
      next.set(key, value)
    }
  }
  return next
}

const LIST_SEARCH_PREFIX = 'lazyoption:list-search:'

export function saveListSearch(key: string, search: string): void {
  try {
    if (search && search !== '?') {
      sessionStorage.setItem(`${LIST_SEARCH_PREFIX}${key}`, search)
    } else {
      sessionStorage.removeItem(`${LIST_SEARCH_PREFIX}${key}`)
    }
  } catch {
    // ignore storage errors
  }
}

export function resolveParentListTo(
  basePath: string,
  locationState: unknown,
  storageKey: string,
): string {
  if (
    locationState &&
    typeof locationState === 'object' &&
    'from' in locationState &&
    typeof (locationState as { from?: unknown }).from === 'string'
  ) {
    const from = (locationState as { from: string }).from
    if (from === basePath || from.startsWith(`${basePath}?`)) {
      return from
    }
  }
  try {
    const saved = sessionStorage.getItem(`${LIST_SEARCH_PREFIX}${storageKey}`)
    if (saved?.startsWith('?')) {
      return `${basePath}${saved}`
    }
  } catch {
    // ignore storage errors
  }
  return basePath
}
