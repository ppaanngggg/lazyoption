export function parsePositiveInt(value: string | null | undefined): number | null {
  if (!value) return null
  if (!/^\d+$/.test(value)) return null
  const num = Number.parseInt(value, 10)
  return Number.isSafeInteger(num) && num > 0 ? num : null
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
