import type { UsageRequestTypeLike } from './usageRequestType'

type TokenCount = number | null | undefined

/** Keep an empty number input distinct from a valid 0% limit. */
export const parseCacheHitRateLimit = (value: number | ''): number | undefined =>
  typeof value === 'number' && value >= 0 && value <= 100 && Number(value.toFixed(2)) === value
    ? value
    : undefined

/** Keep the live preview and submitted values in sync, including a floor-only policy. */
export const parseCacheControlRates = (lower: number | '', upper: number | '', increase: number | '') => {
  const floor = lower === '' ? 0 : parseCacheHitRateLimit(lower)
  const limit = upper === '' && floor ? 100 : parseCacheHitRateLimit(upper)
  const jitter = parseCacheHitRateLimit(increase)
  const invalidRange = floor !== undefined && limit !== undefined && floor > limit
  return { floor, limit, jitter, invalidRange }
}

const normalizeTokenCount = (value: TokenCount): number => {
  const numeric = Number(value)
  return Number.isFinite(numeric) && numeric > 0 ? numeric : 0
}

/** Calculates cache reads as a share of all prompt tokens. */
export const calculateCacheHitRate = (
  inputTokens: TokenCount,
  cacheReadTokens: TokenCount,
  cacheCreationTokens: TokenCount,
): number | null => {
  const input = normalizeTokenCount(inputTokens)
  const cacheRead = normalizeTokenCount(cacheReadTokens)
  const cacheCreation = normalizeTokenCount(cacheCreationTokens)
  const promptTokens = input + cacheRead + cacheCreation

  return promptTokens > 0 ? cacheRead / promptTokens : null
}

export const formatCacheHitRate = (
  inputTokens: TokenCount,
  cacheReadTokens: TokenCount,
  cacheCreationTokens: TokenCount,
  fractionDigits = 1,
): string => {
  const rate = calculateCacheHitRate(inputTokens, cacheReadTokens, cacheCreationTokens)
  return rate == null ? '-' : `${(rate * 100).toFixed(fractionDigits)}%`
}

/** Match the backend cache-telemetry eligibility rule, including legacy rows. */
export const isCacheEligibleRequest = (request: UsageRequestTypeLike): boolean => {
  if (request.request_type === 'sync' || request.request_type === 'cyber') return false
  return request.stream === true || request.openai_ws_mode === true ||
    (request.openai_ws_mode == null && request.request_type === 'ws_v2')
}

export const formatCacheRate = (rate: number | null | undefined, fractionDigits = 1): string =>
  rate == null || !Number.isFinite(rate) ? '-' : (rate * 100).toFixed(fractionDigits) + '%'
