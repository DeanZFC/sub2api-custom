<template>
  <dialog
    ref="dialog"
    class="m-auto h-[90dvh] max-h-[95dvh] w-[min(90rem,96vw)] max-w-none overflow-hidden rounded-2xl border border-gray-200 bg-white p-0 text-gray-800 shadow-2xl backdrop:bg-black/40 dark:border-dark-700 dark:bg-dark-800 dark:text-white"
    :aria-label="title"
    @close="emit('close')"
    @click="onBackdrop"
  >
    <div class="flex h-full min-h-0 flex-col">
      <header class="flex shrink-0 items-center justify-between gap-3 border-b border-gray-200 px-4 py-4 dark:border-dark-700 sm:px-6">
        <h3 class="text-lg font-semibold">{{ title }}</h3>
        <button type="button" class="btn btn-secondary btn-sm" autofocus @click="dialog?.close()">{{ t('common.close') }}</button>
      </header>
      <nav v-if="types.length" role="tablist" :aria-label="t('channelMonitorV2.intelligence.monitoringType')"
        class="flex shrink-0 gap-1 overflow-x-auto border-b border-gray-200 px-4 dark:border-dark-700 sm:px-6" @keydown="onTabKey">
        <button v-for="type in types" :id="tabId(type.key)" :key="type.key"
          type="button" role="tab" :aria-selected="type.key === activeType" :aria-controls="panelId"
          :tabindex="type.key === activeType ? 0 : -1"
          class="shrink-0 border-b-2 px-3 py-2 text-sm font-medium focus-visible:outline-offset-[-3px]"
          :class="type.key === activeType
            ? 'border-emerald-600 text-emerald-700 dark:border-emerald-400 dark:text-emerald-300'
            : 'border-transparent text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-100'"
          @click="chosenType = type.key">
          {{ type.name || (type.key === 'pelican' ? t('channelMonitorV2.tests.pelican') : t('channelMonitorV2.intelligence.checks.' + type.key)) }}
        </button>
      </nav>
      <div :id="panelId" ref="history" :role="activeType ? 'tabpanel' : undefined" :aria-labelledby="activeType ? tabId(activeType) : undefined"
        class="min-h-0 flex-1 divide-y divide-gray-200 overflow-y-auto overscroll-contain dark:divide-dark-700">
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
import type { IntelligenceGroup, IntelligenceRound } from '@/api/intelligence'
import IntelligenceRoundRow from './IntelligenceRoundRow.vue'

const props = defineProps<{
  group: IntelligenceGroup
  rounds: IntelligenceRound[]
  model?: string
  refreshKey?: number
}>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const title = computed(() => t('channelMonitorV2.intelligence.detailsTitle', { group: props.group.name }))
const dialog = ref<HTMLDialogElement>()
const history = ref<HTMLElement>()
const panelId = useId()
const tabId = (key: string) => panelId + '-' + key
const chosenType = ref<string>()
const types = computed(() => {
  const byKey = new Map<string, { key: string; name?: string }>()
  for (const round of props.rounds) {
    for (const type of round.types ?? []) {
      if (!byKey.has(type.key)) byKey.set(type.key, type)
    }
  }
  return [...byKey.values()].sort((a, b) => Number(b.key === 'pelican') - Number(a.key === 'pelican'))
})
const activeType = computed(() => types.value.find(type => type.key === chosenType.value)?.key ?? types.value[0]?.key)
const visibleRounds = computed(() => props.rounds.filter(round =>
  !round.types?.length || round.types.some(type => type.key === activeType.value)))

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
watch(activeType, () => { if (history.value) history.value.scrollTop = 0 }, { flush: 'post' })
function onBackdrop(e: MouseEvent) {
  if (!dialog.value || e.target !== dialog.value) return
  const box = dialog.value.getBoundingClientRect()
  if (e.clientX < box.left || e.clientX > box.right || e.clientY < box.top || e.clientY > box.bottom) dialog.value.close()
}
</script>
