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
    <div v-if="probeHistory.length" class="mt-2 space-y-2" data-testid="intelligence-probe-history">
      <div v-for="kind in probeKinds" :key="kind" class="flex items-center gap-2">
        <span class="w-28 shrink-0 text-[11px] text-gray-500 dark:text-gray-400">{{ tr('probeKind.' + kind) }}</span>
        <div class="monitor-status-strip monitor-status-strip-compact min-w-0 flex-1" :aria-label="tr('probeKind.' + kind)">
          <span v-for="n in MONITOR_HISTORY_SLOTS - probesOf(kind).length" :key="'probe-blank-' + kind + n"
            class="monitor-status-slot" data-state="unknown" aria-hidden="true"><span class="monitor-status-mark" :class="colors.unknown" /></span>
          <button v-for="probe in probesOf(kind)" :key="kind + probe.finished_at" type="button" class="monitor-status-slot round-cell"
            :data-state="probe.state || 'unknown'" :aria-label="probeLabel(probe)" aria-haspopup="dialog" @click="details = { kind: 'probe', probeKind: kind }">
            <span class="monitor-status-mark" :class="colors[probe.state || 'unknown']" aria-hidden="true" />
          </button>
        </div>
      </div>
    </div>
    <IntelligenceRoundDialog
      v-if="details && group"
      :group="group"
      :rounds="dialogRounds"
      :probes="probeHistory"
      :probe-load-error="probeLoadError"
      :initial-type="details.kind === 'probe' ? details.probeKind : undefined"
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
const details = ref<{ kind: 'all' } | { kind: 'round'; id: string } | { kind: 'probe'; probeKind: 'fingerprint' | 'capability' } | null>(null)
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
const probeKinds = ['fingerprint', 'capability'] as const
const probesOf = (kind: typeof probeKinds[number]) => probeHistory.value.filter(probe => probe.kind === kind).slice(0, MONITOR_HISTORY_SLOTS).reverse()
const probeLabel = (probe: IntelligenceProbe) => `${time(probe.started_at)} · ${tr('probeStates.' + probe.kind + '.' + probe.status)}`
function probeState(probe: IntelligenceProbe): IntelligenceRound['state'] {
  if (probe.status === 'fail') return 'degraded'
  if (probe.status === 'pass') return 'pass'
  return 'unknown'
}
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
    const [rows, probes] = await Promise.allSettled([
      intelligenceRounds(id, model, request.signal),
      intelligenceProbes(id, model, request.signal),
    ])
    if (request.signal.aborted) return
    loadError.value = rows.status === 'rejected'
    probeLoadError.value = probes.status === 'rejected'
    rounds.value = rows.status === 'fulfilled' ? rows.value.slice(-MONITOR_HISTORY_SLOTS) : []
    probeHistory.value = probes.status === 'fulfilled'
      ? probes.value.map(probe => ({ ...probe, state: probeState(probe) }))
      : []
    if (!dialogRounds.value.length && !probeHistory.value.length) details.value = null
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
