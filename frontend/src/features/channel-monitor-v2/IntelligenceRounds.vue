<template>
  <section class="my-3 min-w-0" data-testid="intelligence-rounds" :aria-label="tr('title')">
    <div class="mb-1 flex items-center justify-between gap-2 text-xs">
      <h4 class="font-medium text-gray-700 dark:text-gray-200">{{ tr('title') }}</h4>
      <button
        v-if="rounds.length || probeHistory.length"
        type="button"
        class="shrink-0 rounded text-emerald-700 focus-visible:outline focus-visible:outline-2 focus-visible:outline-emerald-500 dark:text-emerald-400"
        :aria-expanded="details?.kind === 'all'"
        aria-haspopup="dialog"
        data-testid="intelligence-details"
        @click="details = { kind: 'all' }"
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
        v-for="r in rounds"
        :key="r.id"
        type="button"
        class="monitor-status-slot round-cell"
        :data-state="r.state"
        :aria-label="time(r.started_at) + ' · ' + tr('legend.' + r.state)"
        :aria-expanded="details?.kind === 'round' && details.id === r.id"
        aria-haspopup="dialog"
        @click="details = { kind: 'round', id: r.id }"
      >
        <span class="monitor-status-mark" :class="colors[r.state]" aria-hidden="true" />
      </button>
    </div>
    <p v-if="loadError || probeLoadError" class="mt-1 text-xs text-gray-500">
      {{ tr(loadError ? 'loadError' : 'probeLoadError') }} <button type="button" class="underline" @click="reload++">{{ t('common.retry') }}</button>
    </p>
    <p v-else-if="!rounds.length && !probeHistory.length" class="mt-1 text-xs text-gray-400">{{ emptyMessage }}</p>
    <IntelligenceRoundDialog
      v-if="details && group"
      :group="group"
      :rounds="dialogRounds"
      :round-id="details.kind === 'round' ? details.id : undefined"
      :probes="rounds.length ? undefined : probeHistory"
      :model="model"
      :refresh-key="refreshKey"
      @close="details = null"
    />
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  intelligenceRounds,
  intelligenceProbes,
  type IntelligenceGroup,
  type IntelligenceRound,
  type IntelligenceProbe,
} from '@/api/intelligence'
import IntelligenceRoundDialog from './IntelligenceRoundDialog.vue'
import { MONITOR_HISTORY_SLOTS } from './monitorCards'
import './monitorHealthColors.css'
import './monitorStatusStrip.css'

const props = defineProps<{ group?: IntelligenceGroup; directoryMessage?: string; model?: string; refreshKey?: number }>()
const { t, locale } = useI18n()
const tr = (key: string, params: Record<string, unknown> = {}) => t('channelMonitorV2.intelligence.' + key, params)
const colors = {
  pass: 'health-score10',
  partial: 'health-score6',
  degraded: 'health-critical',
  unknown: 'health-unknown',
}
const time = (stamp: string) => new Date(stamp).toLocaleString(locale.value)
const rounds = ref<IntelligenceRound[]>([])
const probeHistory = ref<IntelligenceProbe[]>([])
const details = ref<{ kind: 'all' } | { kind: 'round'; id: string } | null>(null)
const busy = ref(false)
const loadError = ref(false)
const probeLoadError = ref(false)
const reload = ref(0)
const dialogRounds = computed(() => {
  const selection = details.value
  if (!selection) return []
  if (selection.kind === 'round') return rounds.value.filter(round => round.id === selection.id)
  return [...rounds.value].reverse().sort((a, b) => Date.parse(b.started_at) - Date.parse(a.started_at))
})
const emptyMessage = computed(() => {
  if (!props.group && props.directoryMessage) return props.directoryMessage
  return busy.value ? t('common.loading') : tr('noRounds')
})
watch(
  [() => props.group?.id, () => props.model, () => props.refreshKey, reload],
  async ([id, model], old, cleanup) => {
    if (!old || old[0] !== id || old[1] !== model) {
      rounds.value = []
      probeHistory.value = []
      details.value = null
    }
    loadError.value = false
    probeLoadError.value = false
    busy.value = id !== undefined
    if (id === undefined) return
    const request = new AbortController()
    cleanup(() => request.abort())
    let rows: IntelligenceRound[] = []
    let probes: IntelligenceProbe[] = []
    try {
      rows = await intelligenceRounds(id, model, request.signal)
    } catch {
      if (!request.signal.aborted) loadError.value = true
    }
    if (request.signal.aborted) return
    // Avoid loading full question sets for every card. Only discover probes
    // here when they might be the sole way to open the details dialog.
    if (!rows.length) {
      try {
        probes = await intelligenceProbes(id, model, request.signal)
      } catch {
        if (!request.signal.aborted) probeLoadError.value = true
      }
    }
    if (request.signal.aborted) return
    rounds.value = rows.slice(-MONITOR_HISTORY_SLOTS)
    probeHistory.value = probes
    if (!dialogRounds.value.length && (details.value?.kind === 'round' || !probes.length)) details.value = null
    busy.value = false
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
