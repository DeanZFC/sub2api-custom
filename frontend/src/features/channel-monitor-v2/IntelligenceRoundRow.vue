<template>
  <section ref="row" class="min-w-0 px-4 py-5 sm:px-6" :data-round-id="round.id" data-testid="intelligence-round-row">
    <header class="mb-3 flex flex-wrap items-baseline gap-x-3 gap-y-1">
      <h4 class="text-sm font-semibold">
        {{ tr('testTime') }} <time class="ml-1 tabular-nums" :datetime="round.started_at">{{ time }}</time>
      </h4>
      <span class="text-xs text-gray-500 dark:text-gray-400">{{ tr('legend.' + round.state) }}</span>
    </header>
    <div v-if="entries.length" class="grid grid-cols-1 items-start gap-3 sm:grid-cols-2" data-testid="intelligence-artworks">
      <article v-for="{ sample, html, check } in entries" :key="sample.model" class="min-w-0 space-y-2" data-testid="intelligence-sample">
        <div class="flex flex-wrap items-baseline gap-x-2 gap-y-1 text-sm">
          <h5 class="break-words font-medium">{{ sample.model }}</h5>
          <span v-if="sample.effort" class="text-xs text-gray-500 dark:text-gray-400">{{ sample.effort }}</span>
          <span class="text-xs" :class="!check || check.status === 'pass' ? 'text-emerald-700 dark:text-emerald-300' : 'text-amber-700 dark:text-amber-300'">
            {{ tr('checkStates.' + (check?.status ?? 'pass')) }}
          </span>
        </div>
        <TestResultOutput
          v-if="html"
          :result="{ id: 0, output_kind: 'html', output_html: html, status: 'success' }"
          :max-preview-height="360"
          compact
        />
        <p v-if="html" class="text-xs text-gray-500 dark:text-gray-400">{{ tr('art.' + sample.artwork_status) }}</p>
        <p v-if="check?.detail" class="break-words text-sm text-gray-700 dark:text-gray-300">{{ check.detail }}</p>
      </article>
    </div>
    <p v-else-if="failed" role="alert" class="text-sm text-gray-600 dark:text-gray-300">
      {{ tr('loadError') }} <button type="button" class="underline" @click="retry++">{{ t('common.retry') }}</button>
    </p>
    <p v-else-if="samples" class="text-sm text-gray-500">{{ tr(samples.length ? 'noTypeResult' : 'noPassingArtworks') }}</p>
    <div v-else class="flex min-h-48 items-center justify-center rounded-lg bg-gray-50 text-sm text-gray-500 dark:bg-dark-900 sm:min-h-64">
      <span v-if="busy" role="status">{{ t('common.loading') }}</span>
      <button v-else-if="!supportsObserver" type="button" class="btn btn-secondary btn-sm" @click="manualLoad = true">{{ tr('viewDetails') }}</button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { intelligenceRound, type IntelligenceRound, type IntelligenceSample } from '@/api/intelligence'
import TestResultOutput from '@/components/tests/TestResultOutput.vue'

const props = defineProps<{
  groupId: number
  round: IntelligenceRound
  model?: string
  typeKey?: string
  eager: boolean
  refreshKey?: number
}>()
const { t, locale } = useI18n()
const tr = (key: string) => t('channelMonitorV2.intelligence.' + key)
const time = computed(() => new Date(props.round.started_at).toLocaleString(locale.value))

const row = ref<HTMLElement>()
const nearby = ref(false)
const manualLoad = ref(false)
const supportsObserver = typeof IntersectionObserver !== 'undefined'
let observer: IntersectionObserver | undefined
onMounted(() => {
  if (!supportsObserver || !row.value) return
  observer = new IntersectionObserver(([entry]) => { nearby.value = entry.isIntersecting }, {
    root: row.value.parentElement,
    rootMargin: '160px 0px',
  })
  observer.observe(row.value)
})
onBeforeUnmount(() => observer?.disconnect())

const query = computed(() => ({ group: props.groupId, run: props.round.id, model: props.model }))
const load = computed(() => props.eager || nearby.value || manualLoad.value)
const samples = shallowRef<IntelligenceSample[]>()
const entries = computed(() => (samples.value ?? []).flatMap(sample => {
  const check = sample.checks?.find(item => item.key === props.typeKey)
  const html = sample.artworks?.find(art => art.key === props.typeKey)?.html
    ?? (props.typeKey === 'pelican' && !sample.artworks?.length ? sample.output_html : '')
  return check || html ? [{ sample, check, html }] : []
}))
const failed = ref(false)
const busy = ref(false)
const retry = ref(0)
let loadedRefresh: number | undefined
watch([query, load, () => props.refreshKey, retry], async ([q, loadNow, refresh], [previous], cleanup) => {
  if (q !== previous) {
    samples.value = undefined
    failed.value = false
  }
  busy.value = false
  if (!loadNow || (samples.value && loadedRefresh === refresh)) return
  const request = new AbortController()
  cleanup(() => request.abort())
  failed.value = false
  busy.value = true
  try {
    const result = await intelligenceRound(q.group, q.run, q.model, request.signal)
    if (request.signal.aborted) return
    samples.value = result.samples
    loadedRefresh = refresh
  } catch {
    if (!request.signal.aborted) {
      samples.value = undefined
      failed.value = true
    }
  } finally {
    if (!request.signal.aborted) busy.value = false
  }
}, { immediate: true })
</script>
