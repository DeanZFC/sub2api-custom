<template>
  <section ref="row" class="min-w-0 px-4 py-5 sm:px-6" :data-round-id="round.id" data-testid="intelligence-round-row">
    <header class="mb-3 flex flex-wrap items-baseline gap-x-3 gap-y-1">
      <h4 class="text-sm font-semibold">
        {{ tr('testTime') }} <time class="ml-1 tabular-nums" :datetime="round.started_at">{{ time }}</time>
      </h4>
      <span class="text-xs text-gray-500 dark:text-gray-400">{{ tr('legend.' + round.state) }}</span>
    </header>
    <div v-if="samples?.length" class="grid grid-cols-1 items-start gap-3 sm:grid-cols-2" data-testid="intelligence-artworks">
      <article v-for="(sample, index) in samples" :key="sample.model" class="min-w-0 space-y-2" data-testid="intelligence-sample">
        <div class="flex flex-wrap items-baseline gap-x-2 gap-y-1 text-sm">
          <h5 class="break-words font-medium">{{ sample.model }}</h5>
          <span v-if="sample.effort" class="text-xs text-gray-500 dark:text-gray-400">{{ sample.effort }}</span>
          <span class="text-xs text-emerald-700 dark:text-emerald-300">{{ tr('states.pass') }}</span>
        </div>
        <TestResultOutput
          v-if="sample.output_html && !sample.artworks?.length"
          :result="{ id: index, output_kind: 'html', output_html: sample.output_html, status: 'success' }"
          :max-preview-height="360"
          compact
        />
        <div v-for="(art, i) in sample.artworks" :key="i" class="space-y-1">
          <p class="text-xs">{{ art.name }}</p>
          <TestResultOutput :result="{ id: i, output_kind: 'html', output_html: art.html, status: 'success' }" :max-preview-height="360" compact />
        </div>
        <details class="text-xs text-gray-600 dark:text-gray-300">
          <summary class="w-fit cursor-pointer">{{ tr('checkDetails') }}</summary>
          <p class="mt-2">{{ tr('artwork') }} · {{ tr('art.' + sample.artwork_status) }}</p>
          <dl v-if="sample.checks?.length" class="mt-2 space-y-1" data-testid="intelligence-checks">
            <div v-for="check in sample.checks" :key="check.key" class="flex flex-wrap gap-x-2">
              <dt class="font-medium">{{ check.name || tr('checks.' + check.key) }}</dt>
              <dd class="break-words">{{ tr('checkStates.' + check.status) }}<span v-if="check.detail"> · {{ check.detail }}</span></dd>
            </div>
          </dl>
        </details>
      </article>
    </div>
    <p v-else-if="failed" role="alert" class="text-sm text-gray-600 dark:text-gray-300">
      {{ tr('loadError') }} <button type="button" class="underline" @click="retry++">{{ t('common.retry') }}</button>
    </p>
    <p v-else-if="samples" class="text-sm text-gray-500">{{ tr('noPassingArtworks') }}</p>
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
  selected: boolean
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
const load = computed(() => props.selected || nearby.value || manualLoad.value)
const samples = shallowRef<IntelligenceSample[]>()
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
