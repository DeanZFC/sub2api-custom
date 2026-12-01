<template>
  <dialog
    ref="dialog"
    class="m-auto h-[90dvh] max-h-[95dvh] w-[min(90rem,96vw)] max-w-none overflow-hidden rounded-2xl border border-gray-200 bg-white p-0 text-gray-800 shadow-2xl backdrop:bg-black/40 dark:border-dark-700 dark:bg-dark-800 dark:text-white"
    :aria-label="tr('detailsTitle', { group: group.name })"
    @close="emit('close')"
    @click="onBackdrop"
  >
    <div class="flex h-full min-h-0 flex-col overflow-y-auto overscroll-contain md:overflow-hidden">
      <header class="sticky top-0 z-10 flex shrink-0 items-center justify-between gap-3 border-b border-gray-200 bg-white px-4 py-4 dark:border-dark-700 dark:bg-dark-800 sm:px-6">
        <h3 class="text-lg font-semibold">{{ tr('detailsTitle', { group: group.name }) }}</h3>
        <button type="button" class="btn btn-secondary btn-sm" autofocus @click="dialog?.close()">{{ t('common.close') }}</button>
      </header>
      <div class="shrink-0 space-y-3 border-b border-gray-200 px-4 py-3 dark:border-dark-700 sm:px-6">
        <label class="flex flex-wrap items-center gap-2 text-sm">
          <span class="font-medium">{{ tr('testTime') }}</span>
          <select
            :value="roundId"
            class="input w-auto min-w-0 max-w-full"
            data-testid="intelligence-round-select"
            @change="emit('selectRound', ($event.target as HTMLSelectElement).value)"
          >
            <option v-for="r in rounds" :key="r.id" :value="r.id">{{ time(r.started_at) }}</option>
          </select>
          <span v-if="model" class="text-gray-500">{{ model }}</span>
        </label>
        <div v-if="header" class="space-y-1 text-xs text-gray-500 dark:text-gray-400 md:max-h-[20dvh] md:overflow-y-auto" data-testid="intelligence-round-summary">
          <p>{{ tr('started') }} {{ time(header.started_at) }} · {{ tr('finished') }} {{ time(header.finished_at) }}</p>
          <p>{{ accountLabel(header) }} · {{ tr('modelRate', { pass: header.passed_targets, total: header.targets }) }}</p>
          <ul class="flex flex-wrap gap-x-4 gap-y-1">
            <li v-for="m in header.model_counts" :key="m.model">
              {{ m.model }} · {{ m.pass + m.degraded ? tr('modelNormalRate', { pass: m.pass, total: m.pass + m.degraded }) : tr('noDecidedAccounts') }}
            </li>
          </ul>
        </div>
      </div>
      <p v-if="detailBusy" role="status" class="p-6 text-sm">{{ t('common.loading') }}</p>
      <p v-else-if="detailError" role="alert" class="p-6 text-sm">
        {{ tr('loadError') }} <button type="button" class="underline" @click="detailRetry++">{{ t('common.retry') }}</button>
      </p>
      <div v-else-if="detail" class="flex flex-none flex-col md:min-h-0 md:flex-1 md:flex-row">
        <aside class="flex shrink-0 flex-col border-b border-gray-200 dark:border-dark-700 md:w-64 md:border-b-0 md:border-r lg:w-72">
          <nav :aria-label="tr('account')" class="flex gap-2 overflow-auto p-3 md:min-h-0 md:flex-1 md:flex-col" data-testid="intelligence-accounts">
            <button
              v-for="a in detail.accounts"
              :key="a.alias"
              type="button"
              class="w-52 shrink-0 rounded-xl border p-3 text-left text-sm focus-visible:outline focus-visible:outline-2 focus-visible:outline-emerald-500 md:w-full"
              :class="account?.alias === a.alias
                ? 'border-emerald-500 bg-emerald-50 dark:border-emerald-500 dark:bg-emerald-900/20'
                : 'border-gray-200 hover:bg-gray-50 dark:border-dark-700 dark:hover:bg-dark-900'"
              :aria-pressed="account?.alias === a.alias"
              @click="alias = a.alias"
            >
              <span class="block break-words font-semibold">{{ tr('account') }} {{ a.alias }}</span>
              <span class="mt-1 block" :class="verdictColors[a.verdict]">{{ tr('states.' + a.verdict) }}</span>
              <span class="mt-1 block text-xs text-gray-500">{{ tr('modelRate', { pass: a.passed_targets, total: a.targets }) }}</span>
            </button>
          </nav>
          <div v-if="pages > 1" class="flex shrink-0 items-center justify-between gap-2 border-t border-gray-200 px-3 py-2 text-xs dark:border-dark-700" data-testid="intelligence-account-pages">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="page <= 1" @click="page--">‹ {{ tr('prev') }}</button>
            <span>{{ page }}/{{ pages }}</span>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="page >= pages" @click="page++">{{ tr('next') }} ›</button>
          </div>
        </aside>
        <section ref="resultBody" class="min-w-0 space-y-4 p-4 sm:p-6 md:min-h-0 md:flex-1 md:overflow-y-auto md:overscroll-contain" data-testid="intelligence-account-result">
          <template v-if="account">
            <h4 class="font-semibold">{{ tr('account') }} {{ account.alias }}</h4>
            <div class="flex flex-wrap gap-2" :aria-label="t('tests.modelFilter')" data-testid="intelligence-models">
              <button
                v-for="m in account.models"
                :key="key(m)"
                type="button"
                class="rounded-lg border px-3 py-2 text-left text-sm focus-visible:outline focus-visible:outline-2 focus-visible:outline-emerald-500"
                :class="target === m
                  ? 'border-emerald-500 bg-emerald-50 text-emerald-800 dark:bg-emerald-900/20 dark:text-emerald-300'
                  : 'border-gray-200 text-gray-600 dark:border-dark-700 dark:text-gray-300'"
                :aria-pressed="target === m"
                @click="targetKey = key(m)"
              >
                <span class="block break-words font-medium">{{ m.model }}</span>
                <span class="text-xs">{{ m.effort || tr('defaultEffort') }}</span>
              </button>
            </div>
            <template v-if="target">
              <div class="flex flex-wrap gap-x-4 gap-y-1 text-sm">
                <strong :class="verdictColors[target.verdict]">{{ tr('verdict') }} · {{ tr('states.' + target.verdict) }}</strong>
                <span class="text-gray-500">{{ tr('completed') }} · {{ time(target.finished_at) }}</span>
              </div>
              <dl v-if="target.checks?.length" class="grid gap-2 rounded-xl bg-gray-50 p-3 text-sm dark:bg-dark-900 sm:grid-cols-2" data-testid="intelligence-checks">
                <div v-for="c in target.checks" :key="c.key">
                  <dt class="font-medium">{{ tr('checks.' + c.key) }}</dt>
                  <dd class="mt-1 break-words" :class="checkColors[c.status]">
                    {{ tr('checkStates.' + c.status) }}<span v-if="c.detail"> · {{ c.detail }}</span>
                  </dd>
                </div>
              </dl>
              <p v-else class="text-sm text-gray-500">{{ tr('checksUnavailable') }}</p>
              <p class="text-sm text-gray-500">{{ tr('artwork') }} · {{ tr('art.' + target.artwork_status) }}</p>
              <p v-if="artBusy" role="status" class="text-sm">{{ t('common.loading') }}</p>
              <p v-else-if="artError" role="alert" class="text-sm">
                {{ tr('artError') }} <button type="button" class="underline" @click="artRetry++">{{ t('common.retry') }}</button>
              </p>
              <TestResultOutput v-else-if="preview" :key="preview.id" :result="preview" />
            </template>
          </template>
          <p v-else class="text-sm text-gray-500">{{ tr('emptyResults') }}</p>
        </section>
      </div>
    </div>
  </dialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import TestResultOutput from '@/components/tests/TestResultOutput.vue'
import type { TestResult } from '@/types'
import {
  intelligenceArtwork,
  intelligenceRound,
  type IntelligenceGroup,
  type IntelligenceModel,
  type IntelligenceRound,
  type IntelligenceVerdict,
  type RoundDetail,
} from '@/api/intelligence'

const props = defineProps<{
  group: IntelligenceGroup
  rounds: IntelligenceRound[]
  roundId: string
  model?: string
  refreshKey?: number
}>()
const emit = defineEmits<{ close: []; selectRound: [id: string] }>()
const { t, locale } = useI18n()
const tr = (name: string, params: Record<string, unknown> = {}) => t('channelMonitorV2.intelligence.' + name, params)
const time = (stamp: string | null) => stamp ? new Date(stamp).toLocaleString(locale.value) : '—'
const key = (m: IntelligenceModel) => JSON.stringify([m.model, m.effort])
const states: IntelligenceVerdict[] = ['pass', 'suspect', 'degraded', 'unknown']
const verdictColors = {
  pass: 'text-emerald-700 dark:text-emerald-300',
  suspect: 'text-amber-700 dark:text-amber-300',
  degraded: 'text-rose-700 dark:text-rose-300',
  unknown: 'text-gray-500 dark:text-gray-400',
}
const checkColors = { pass: verdictColors.pass, fail: verdictColors.degraded, unknown: verdictColors.unknown }
const accountLabel = (round: IntelligenceRound) => states
  .filter(state => round.counts[state] > 0)
  .map(state => tr('accountRate', { count: round.counts[state], total: round.accounts, state: tr('states.' + state) }))
  .join(' · ')
const dialog = ref<HTMLDialogElement>()
const resultBody = ref<HTMLElement>()
const header = computed(() => detail.value?.round || props.rounds.find(r => r.id === props.roundId))
const page = ref(1)
const detail = ref<RoundDetail>()
const detailBusy = ref(false)
const detailError = ref(false)
const detailRetry = ref(0)
const pages = computed(() => detail.value && detail.value.page_size > 0 ? Math.ceil(detail.value.total / detail.value.page_size) : 0)
const alias = ref('')
const targetKey = ref('')
const account = computed(() => detail.value?.accounts.find(a => a.alias === alias.value) || detail.value?.accounts[0])
const target = computed(() => account.value?.models.find(m => key(m) === targetKey.value) || account.value?.models[0])
const html = ref('')
const artBusy = ref(false)
const artError = ref(false)
const artRetry = ref(0)
const preview = computed<TestResult | undefined>(() => html.value && target.value?.artwork_id
  ? { id: target.value.artwork_id, output_kind: 'html', output_html: html.value, status: 'success' }
  : undefined)

watch(() => props.roundId, () => { page.value = 1 })
const detailQuery = computed(() => ({ group: props.group.id, round: props.roundId, model: props.model, page: page.value }))
watch(
  [detailQuery, () => props.refreshKey, detailRetry],
  async ([query], [previousQuery], cleanup) => {
    const request = new AbortController()
    cleanup(() => request.abort())
    if (query !== previousQuery) {
      detail.value = undefined
      alias.value = ''
      targetKey.value = ''
    }
    detailBusy.value = !detail.value
    detailError.value = false
    try {
      const data = await intelligenceRound(query.group, query.round, query.model, query.page, request.signal)
      if (!request.signal.aborted) detail.value = data
    } catch {
      if (!request.signal.aborted) detailError.value = true
    } finally {
      if (!request.signal.aborted) detailBusy.value = false
    }
  },
  { immediate: true },
)
watch(
  [() => props.group.id, () => target.value?.artwork_id, artRetry],
  async ([group, artwork], _, cleanup) => {
    const request = new AbortController()
    cleanup(() => request.abort())
    html.value = ''
    artError.value = false
    artBusy.value = Boolean(artwork)
    if (!artwork) return
    try {
      const output = await intelligenceArtwork(group, artwork, request.signal)
      if (!request.signal.aborted) {
        html.value = output
        artError.value = !output
      }
    } catch {
      if (!request.signal.aborted) artError.value = true
    } finally {
      if (!request.signal.aborted) artBusy.value = false
    }
  },
  { immediate: true },
)
watch([() => account.value?.alias, () => target.value && key(target.value)], () => {
  if (resultBody.value) resultBody.value.scrollTop = 0
}, { flush: 'post' })
onMounted(() => dialog.value?.showModal())
function onBackdrop(e: MouseEvent) {
  if (e.target !== dialog.value || !dialog.value) return
  const box = dialog.value.getBoundingClientRect()
  if (e.clientX < box.left || e.clientX > box.right || e.clientY < box.top || e.clientY > box.bottom) dialog.value.close()
}
</script>
