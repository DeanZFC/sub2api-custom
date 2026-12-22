<template>
  <dialog
    ref="dialog"
    class="modal-surface m-auto h-[90dvh] w-[calc(100%-1.5rem)] max-w-7xl overflow-hidden p-0 text-gray-800 shadow-2xl dark:text-white sm:w-[calc(100%-3rem)]"
    :aria-label="title"
    @close="emit('close')"
    @click="onBackdrop"
  >
    <div class="flex h-full min-h-0 flex-col">
      <header class="modal-header">
        <h3 class="modal-title">{{ title }}</h3>
        <button type="button" class="modal-close" :aria-label="t('common.close')" autofocus @click="dialog?.close()">
          <Icon name="x" size="sm" />
        </button>
      </header>
      <nav v-if="types.length" role="tablist" :aria-label="t('channelMonitorV2.intelligence.monitoringType')"
        class="flex shrink-0 gap-1 overflow-x-auto border-b border-gray-200 px-4 dark:border-dark-700 sm:px-6" @keydown="onTabKey">
        <button v-for="type in types" :id="tabId(type.key)" :key="type.key"
          type="button" role="tab" :aria-selected="type.key === activeType" :aria-controls="panelId"
          :tabindex="type.key === activeType ? 0 : -1"
          class="shrink-0 border-b-2 px-3 py-2 text-sm font-medium focus-visible:outline-offset-[-3px]"
          :class="type.key === activeType
            ? 'border-primary-500 text-primary-600 dark:border-primary-400 dark:text-primary-300'
            : 'border-transparent text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-100'"
          @click="chosenType = type.key">
          {{ type.name || typeLabel(type.key) }}
        </button>
      </nav>
      <div :id="panelId" ref="history" :role="activeType ? 'tabpanel' : undefined" :aria-labelledby="activeType ? tabId(activeType) : undefined"
        class="min-h-0 flex-1 divide-y divide-gray-200 overflow-y-auto overscroll-contain dark:divide-dark-700">
        <section v-if="isProbeType(activeType)" class="divide-y divide-gray-200 dark:divide-dark-700" :aria-label="typeLabel(activeType)">
          <p v-if="activeType === 'fingerprint' && visibleProbes.length" class="px-4 py-3 text-xs text-gray-500 dark:text-dark-400 sm:px-6">
            {{ t('channelMonitorV2.intelligence.fingerprintProbeHint') }}
          </p>
          <article v-for="probe in visibleProbes" :key="probe.kind + probe.finished_at" class="px-4 py-4 text-sm sm:px-6">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <time class="text-xs text-gray-500 dark:text-dark-400" :datetime="probe.finished_at">{{ formatTime(probe.finished_at) }}</time>
              <span class="rounded-full px-2 py-0.5 text-xs font-medium" :class="probeColor(probe.status)">{{ t('channelMonitorV2.intelligence.probeStates.' + probe.kind + '.' + probe.status) }}</span>
            </div>
            <p v-if="probe.status === 'unknown' && !probe.pass_count && !probe.fail_count && !probe.unknown_count" class="mt-2 text-gray-500 dark:text-dark-400">
              {{ t('channelMonitorV2.intelligence.probePrivacy') }}
            </p>
            <p v-else class="mt-2 text-gray-700 dark:text-gray-200">{{ t('channelMonitorV2.intelligence.probeSummary.' + probe.kind, {
              passed: probe.pass_count, failed: probe.fail_count, unknown: probe.unknown_count,
            }) }}</p>
          </article>
          <p v-if="!visibleProbes.length" class="px-4 py-6 text-sm text-gray-500 sm:px-6">
            {{ t(probeLoadError ? 'channelMonitorV2.intelligence.probeLoadError' : 'channelMonitorV2.intelligence.noProbeHistory') }}
          </p>
        </section>
        <IntelligenceRoundRow
          v-for="(round, index) in visibleRounds"
          :key="round.id"
          :group-id="group.id"
          :round="round"
          :model="model"
          :type-key="activeType"
          :eager="index === 0"
          :refresh-key="refreshKey"
        />
      </div>
    </div>
  </dialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { IntelligenceGroup, IntelligenceProbe, IntelligenceRound } from '@/api/intelligence'
import { MONITOR_HISTORY_SLOTS } from './monitorCards'
import Icon from '@/components/icons/Icon.vue'
import IntelligenceRoundRow from './IntelligenceRoundRow.vue'

const props = defineProps<{
  group: IntelligenceGroup
  rounds: IntelligenceRound[]
  probes: IntelligenceProbe[]
  probeLoadError?: boolean
  initialType?: string
  model?: string
  refreshKey?: number
}>()
const emit = defineEmits<{ close: [] }>()
const { t, locale } = useI18n()
const title = computed(() => t('channelMonitorV2.intelligence.detailsTitle', { group: props.group.name }))
const dialog = ref<HTMLDialogElement>()
const history = ref<HTMLElement>()
const panelId = useId()
const tabId = (key: string) => panelId + '-' + key
const chosenType = ref<string>(props.initialType ?? '')
const probes = computed(() => props.probes)
const types = computed(() => {
  const byKey = new Map<string, { key: string; name?: string }>()
  for (const round of props.rounds) {
    for (const type of round.types ?? []) {
      if (!byKey.has(type.key)) byKey.set(type.key, type)
    }
  }
  if (!byKey.size && props.rounds.length) byKey.set('pelican', { key: 'pelican' })
  const probeTypes = ['fingerprint', 'capability']
    .filter(key => !byKey.has(key)).map(key => ({ key }))
  const combined: { key: string; name?: string }[] = [...byKey.values(), ...probeTypes]
  return combined.sort((a, b) => Number(b.key === 'pelican') - Number(a.key === 'pelican'))
})
const activeType = computed(() => types.value.find(type => type.key === chosenType.value)?.key
  ?? types.value.find(type => !isProbeType(type.key))?.key ?? probes.value[0]?.kind ?? types.value[0]?.key)
const visibleProbes = computed(() => probes.value.filter(probe => probe.kind === activeType.value).slice(0, MONITOR_HISTORY_SLOTS))
const visibleRounds = computed(() => props.rounds.filter(round =>
  !isProbeType(activeType.value) && (!round.types?.length || round.types.some(type => type.key === activeType.value))))

function isProbeType(key?: string) { return key === 'fingerprint' || key === 'capability' }
function typeLabel(key: string) {
  if (key === 'fingerprint') return t('channelMonitorV2.intelligence.fingerprintProbe')
  if (key === 'capability') return t('channelMonitorV2.intelligence.capabilityProbe')
  return key === 'pelican' ? t('channelMonitorV2.tests.pelican') : t('channelMonitorV2.intelligence.checks.' + key)
}
function formatTime(value: string) { return new Date(value).toLocaleString(locale.value) }
function probeColor(status: IntelligenceProbe['status']) {
  return status === 'pass' ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-900/40 dark:text-emerald-200'
    : status === 'fail' ? 'bg-red-100 text-red-800 dark:bg-red-900/40 dark:text-red-200'
      : 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-dark-200'
}

function onTabKey(event: KeyboardEvent) {
  const tabs = Array.from((event.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>('[role="tab"]'))
  const index = tabs.indexOf(event.target as HTMLButtonElement)
  if (index < 0) return
  let next: number
  switch (event.key) {
    case 'ArrowRight': next = (index + 1) % tabs.length; break
    case 'ArrowLeft': next = (index + tabs.length - 1) % tabs.length; break
    case 'Home': next = 0; break
    case 'End': next = tabs.length - 1; break
    default: return
  }
  event.preventDefault()
  tabs[next].focus()
  chosenType.value = types.value[next].key
}
onMounted(() => dialog.value?.showModal())
watch(() => props.initialType, type => { if (type) chosenType.value = type })
watch(activeType, () => { if (history.value) history.value.scrollTop = 0 }, { flush: 'post' })
function onBackdrop(e: MouseEvent) {
  if (!dialog.value || e.target !== dialog.value) return
  const box = dialog.value.getBoundingClientRect()
  if (e.clientX < box.left || e.clientX > box.right || e.clientY < box.top || e.clientY > box.bottom) dialog.value.close()
}
</script>
