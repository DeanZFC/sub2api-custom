import { computed, onScopeDispose, ref, watch } from 'vue'
import { adminAPI } from '@/api/admin'
import type { WindowStats } from '@/types'

export interface TodayStatsRow {
  stats?: WindowStats
  updatedAt?: string
  failedAt?: string
}

function validStats(value?: WindowStats): value is WindowStats {
  return !!value && [value.requests, value.tokens, value.cost].every(Number.isFinite)
    && [value.standard_cost, value.user_cost, value.upstream_errors].every(n => n == null || Number.isFinite(n))
}

export function useAccountTodayStats(visibleIDs: () => number[]) {
  const rows = ref<Record<number, TodayStatsRow>>({})
  const loading = ref(false)
  const selection = computed(() => [...new Set(visibleIDs())].sort((a, b) => a - b).join(','))
  let pending: AbortController | undefined
  let rollover: ReturnType<typeof setTimeout> | undefined
  let expiresAt = 0
  let disposed = false

  function cancel() {
    pending?.abort()
    pending = undefined
    loading.value = false
  }

  // Cancel on membership changes, even if the next page has yet to request its stats.
  watch(selection, () => {
    cancel()
    const visible = new Set(visibleIDs())
    rows.value = Object.fromEntries(Object.entries(rows.value).filter(([id]) => visible.has(Number(id))))
  }, { flush: 'sync' })

  function resetDay() {
    clearTimeout(rollover)
    expiresAt = 0
    rows.value = {}
  }

  async function refresh() {
    if (disposed) return
    cancel()
    if (expiresAt && expiresAt <= Date.now()) resetDay()
    const ids = visibleIDs()
    if (!ids.length) return
    const request = new AbortController()
    pending = request
    loading.value = true
    try {
      const result = await adminAPI.accounts.getBatchTodayStats(ids, request.signal)
      if (pending !== request) return
      // Legacy servers have no site-timezone metadata. Never keep their data
      // beyond the browser's next midnight.
      const dayEnd = result.day_end ? Date.parse(result.day_end) : new Date().setHours(24, 0, 0, 0)
      const now = Date.now()
      if (!Number.isFinite(dayEnd) || dayEnd <= now) throw new Error('Expired account statistics')
      if (dayEnd !== expiresAt) {
        resetDay()
        expiresAt = dayEnd
        rollover = setTimeout(() => {
          resetDay()
          void refresh()
        }, dayEnd - now)
      }
      const receivedAt = new Date(now).toISOString()
      const next: Record<number, TodayStatsRow> = {}
      for (const id of ids) {
        const stats = result.stats?.[id]
        next[id] = validStats(stats)
          ? { stats, updatedAt: result.updated_at || receivedAt }
          : { ...rows.value[id], failedAt: receivedAt }
      }
      rows.value = next
    } catch {
      if (pending !== request) return
      if (expiresAt && expiresAt <= Date.now()) resetDay()
      const failedAt = new Date().toISOString()
      rows.value = Object.fromEntries(ids.map(id => [id, { ...rows.value[id], failedAt }]))
    } finally {
      if (pending === request) {
        pending = undefined
        loading.value = false
      }
    }
  }

  onScopeDispose(() => {
    disposed = true
    cancel()
    clearTimeout(rollover)
  })
  return { rows, loading, refresh }
}
