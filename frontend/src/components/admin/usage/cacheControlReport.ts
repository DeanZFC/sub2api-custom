import type { CacheControlMetrics } from '@/api/admin/usage'

export const dimensions = ['days', 'channels', 'groups', 'models'] as const
export type CacheDimension = typeof dimensions[number]

export const requestCount = (row: CacheControlMetrics) => row.cap_requests + row.floor_requests
export const exactCount = (row: CacheControlMetrics) =>
  requestCount(row) - row.estimated_requests - row.unpriced_requests

// No events means zero. A null sum on a non-empty bucket has no usable price.
export function amount(row: CacheControlMetrics, kind: 'cap' | 'floor' | 'net') {
  if (kind === 'net') return requestCount(row) ? row.net_amount : 0
  return row[`${kind}_requests`] ? row[`${kind}_amount`] : 0
}

const usd = new Intl.NumberFormat('en-US', {
  style: 'currency', currency: 'USD', minimumFractionDigits: 2, maximumFractionDigits: 8
})
export const dollars = (value: number | null) => value == null ? '—' : usd.format(value)
