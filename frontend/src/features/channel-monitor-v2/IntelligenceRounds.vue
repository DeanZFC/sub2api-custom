<template>
  <section class="my-3 min-w-0" data-testid="intelligence-rounds" :aria-label="tr('title')">
    <div class="mb-1 flex items-center justify-between gap-2 text-xs">
      <h4 class="font-medium text-gray-700 dark:text-gray-200">{{ tr('title') }}</h4>
      <button
        v-if="rounds.length"
        type="button"
        class="shrink-0 rounded text-emerald-700 focus-visible:outline focus-visible:outline-2 focus-visible:outline-emerald-500 dark:text-emerald-400"
        :aria-expanded="selectedRoundId !== null"
        aria-haspopup="dialog"
        data-testid="intelligence-details"
        @click="selectedRoundId = roundsByTestTime[0].id"
      >
        {{ tr('viewDetails') }} ›
      </button>
    </div>
    <div class="monitor-status-strip monitor-status-strip-compact" :aria-label="tr('title')">
      <span
        v-for="n in MONITOR_HISTORY_SLOTS - rounds.length"
        :key="'blank' + n"
        class="monitor-status-slot"
        data-state="unknown"
        aria-hidden="true"
      >
        <span class="monitor-status-mark" :class="colors.unknown" />
      </span>
      <button
        v-for="r in roundCells"
        :key="r.id"
        type="button"
        class="monitor-status-slot round-cell"
        :data-state="r.state"
        :aria-label="time(r.finished_at) + ' · ' + tr('legend.' + r.state) + ' · ' + roundAccountLabel(r)"
        :aria-expanded="selectedRoundId === r.id"
        aria-haspopup="dialog"
        @click="selectedRoundId = r.id"
      >
        <span class="monitor-status-mark" :class="colors[r.state]" aria-hidden="true" />
      </button>
    </div>
    <p v-if="loadError" class="mt-1 text-xs text-gray-500">
      {{ tr('loadError') }} <button type="button" class="underline" @click="reload++">{{ t('common.retry') }}</button>
    </p>
    <p v-else-if="!rounds.length" class="mt-1 text-xs text-gray-400">{{ emptyMessage }}</p>
    <IntelligenceRoundDialog
      v-if="selectedRoundId && group"
      :group="group"
      :rounds="roundsByTestTime"
      :round-id="selectedRoundId"
      :model="model"
      :refresh-key="refreshKey"
      @select-round="selectedRoundId = $event"
      @close="selectedRoundId = null"
    />
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  intelligenceRounds,
  type IntelligenceGroup,
  type IntelligenceVerdict,
  type IntelligenceRound,
  type IntelligenceModelCounts,
} from '@/api/intelligence'
import IntelligenceRoundDialog from './IntelligenceRoundDialog.vue'
import { MONITOR_HISTORY_SLOTS } from './monitorCards'
import './monitorHealthColors.css'
import './monitorStatusStrip.css'

const props = defineProps<{ group?: IntelligenceGroup; directoryMessage?: string; model?: string; refreshKey?: number }>()
const { t, locale } = useI18n()
const tr = (key: string, params: Record<string, unknown> = {}) => t('channelMonitorV2.intelligence.' + key, params)
const states: IntelligenceVerdict[] = ['pass', 'suspect', 'degraded', 'unknown']
const colors = {
  pass: 'health-score10',
  partial: 'health-score6',
  degraded: 'health-critical',
  unknown: 'health-unknown',
}
function roundState(models: IntelligenceModelCounts[]): keyof typeof colors {
  const decided = models.filter(m => m.pass + m.degraded > 0)
  const passing = decided.filter(m => m.pass > 0).length
  if (passing > 0 && passing < decided.length) return 'partial'
  if (decided.length === 0 || decided.length < models.length) return 'unknown'
  return passing > 0 ? 'pass' : 'degraded'
}
function roundAccountLabel(round: IntelligenceRound) {
  return states
    .filter((state) => round.counts[state] > 0)
    .map((state) => tr('accountRate', { count: round.counts[state], total: round.accounts, state: tr('states.' + state) }))
    .join(' · ')
}
const time = (stamp: string) => new Date(stamp).toLocaleString(locale.value)
const rounds = ref<IntelligenceRound[]>([])
const selectedRoundId = ref<string | null>(null)
const busy = ref(false)
const loadError = ref(false)
const reload = ref(0)
const roundCells = computed(() => rounds.value.map((round) => ({
  ...round,
  state: roundState(round.model_counts ?? []),
})))
const roundsByTestTime = computed(() => [...rounds.value].reverse().sort((a, b) => Date.parse(b.started_at) - Date.parse(a.started_at)))
const emptyMessage = computed(() => {
  if (!props.group && props.directoryMessage) return props.directoryMessage
  return busy.value ? t('common.loading') : tr('noRounds')
})
watch(
  [() => props.group?.id, () => props.model, () => props.refreshKey, reload],
  async ([id, model], old, cleanup) => {
    if (!old || old[0] !== id || old[1] !== model) {
      rounds.value = []
      selectedRoundId.value = null
    }
    loadError.value = false
    busy.value = id !== undefined
    if (id === undefined) return
    const request = new AbortController()
    cleanup(() => request.abort())
    try {
      const rows = await intelligenceRounds(id, model, request.signal)
      if (request.signal.aborted) return
      rounds.value = rows.slice(-MONITOR_HISTORY_SLOTS)
      if (!rounds.value.some((r) => r.id === selectedRoundId.value)) selectedRoundId.value = null
    } catch {
      if (!request.signal.aborted) {
        rounds.value = []
        selectedRoundId.value = null
        loadError.value = true
      }
    } finally {
      if (!request.signal.aborted) busy.value = false
    }
  },
  { immediate: true },
)
</script>

<style scoped>
.round-cell[aria-expanded='true'] .monitor-status-mark {
  outline: 2px solid currentColor;
  outline-offset: 1px;
}
</style>
