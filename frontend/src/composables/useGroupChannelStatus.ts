import { computed, onScopeDispose, shallowRef, ref, watch, type Ref } from 'vue'
import { getGroupOutcomes, type MonitorOutcomeSegment } from '@/api/channelMonitorV2'

const CACHE_TTL_MS = 60_000

/** The key list and its selectors share one user-scoped request and cached response. */
export function useGroupChannelStatus(options: {
  enabled: Ref<boolean>
  selectorOpen: Ref<boolean>
  userId: Ref<number | null>
  groupIds: Ref<number[]>
  visibleGroupIds: Ref<number[]>
}) {
  const outcomes = shallowRef<Record<number, MonitorOutcomeSegment[]>>({})
  const loading = ref(false)
  const unavailable = ref(false)
  const groupIds = computed(() => [...new Set(options.groupIds.value)].sort((a, b) => a - b))
  const requestedIds = computed(() => {
    if (options.selectorOpen.value) return groupIds.value
    const visible = new Set(options.visibleGroupIds.value)
    return groupIds.value.filter(id => visible.has(id))
  })
  const scope = computed(() => JSON.stringify([
    options.enabled.value, options.userId.value, groupIds.value,
  ]))
  let controller: AbortController | null = null
  let pending: Promise<void> | null = null
  let attemptedAt: number | null = null
  let snapshotIds = new Set<number>()
  let disposed = false

  function reset() {
    controller?.abort()
    controller = null
    pending = null
    attemptedAt = null
    snapshotIds.clear()
    outcomes.value = {}
    loading.value = false
    unavailable.value = false
  }

  function ensureLoaded(): Promise<void> {
    const ids = requestedIds.value
    if (disposed || !options.enabled.value || options.userId.value === null || !ids.length) return Promise.resolve()
    if (ids.every(id => snapshotIds.has(id))) {
      if (pending) return pending
      if (attemptedAt !== null && Date.now() - attemptedAt < CACHE_TTL_MS) return Promise.resolve()
    }

    controller?.abort()
    snapshotIds = new Set(ids)
    const request = new AbortController()
    controller = request
    loading.value = true
    unavailable.value = false
    // Never present an expired green strip as a current result while refreshing.
    outcomes.value = {}
    pending = (async () => {
      try {
        const result = await getGroupOutcomes(ids, request.signal)
        if (!request.signal.aborted) outcomes.value = result
      } catch {
        if (!request.signal.aborted) unavailable.value = true
      } finally {
        if (controller === request) {
          loading.value = false
          attemptedAt = Date.now()
          controller = null
          pending = null
        }
      }
    })()
    return pending
  }

  watch(scope, reset, { flush: 'sync' })
  watch([requestedIds, scope], () => { void ensureLoaded() }, { immediate: true })
  onScopeDispose(() => {
    disposed = true
    reset()
  })

  return { outcomes, loading, unavailable, ensureLoaded }
}
