import { onUnmounted, ref } from 'vue'
import type { PlatformCount } from '@/types'

export function usePlatformCounts(fetchCounts: (options: { signal: AbortSignal }) => Promise<PlatformCount[]>) {
  const platformCounts = ref<PlatformCount[] | null>(null)
  const platformCountsLoading = ref(false)
  const platformCountsError = ref(false)
  let controller: AbortController | null = null

  const refreshPlatformCounts = async () => {
    controller?.abort()
    controller = new AbortController()
    const { signal } = controller
    platformCountsLoading.value = true
    try {
      const counts = await fetchCounts({ signal })
      if (signal.aborted) return
      platformCounts.value = counts
      platformCountsError.value = false
    } catch {
      if (!signal.aborted) platformCountsError.value = true
    } finally {
      if (!signal.aborted) platformCountsLoading.value = false
    }
  }

  onUnmounted(() => controller?.abort())
  return { platformCounts, platformCountsLoading, platformCountsError, refreshPlatformCounts }
}
