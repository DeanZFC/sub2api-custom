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
      <div ref="history" class="min-h-0 flex-1 divide-y divide-gray-200 overflow-y-auto overscroll-contain dark:divide-dark-700">
        <IntelligenceRoundRow
          v-for="round in rounds"
          :key="round.id"
          :group-id="group.id"
          :round="round"
          :model="model"
          :selected="round.id === roundId"
          :refresh-key="refreshKey"
        />
      </div>
    </div>
  </dialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { IntelligenceGroup, IntelligenceRound } from '@/api/intelligence'
import IntelligenceRoundRow from './IntelligenceRoundRow.vue'

const props = defineProps<{
  group: IntelligenceGroup
  rounds: IntelligenceRound[]
  roundId: string
  model?: string
  refreshKey?: number
}>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const title = computed(() => t('channelMonitorV2.intelligence.detailsTitle', { group: props.group.name }))
const dialog = ref<HTMLDialogElement>()
const history = ref<HTMLElement>()

function scrollToRound() {
  const row = Array.from(history.value?.children ?? []).find(item => item.getAttribute('data-round-id') === props.roundId)
  row?.scrollIntoView?.({ block: 'start' })
}
onMounted(() => {
  dialog.value?.showModal()
  scrollToRound()
})
watch(() => props.roundId, scrollToRound, { flush: 'post' })
function onBackdrop(e: MouseEvent) {
  if (!dialog.value || e.target !== dialog.value) return
  const box = dialog.value.getBoundingClientRect()
  if (e.clientX < box.left || e.clientX > box.right || e.clientY < box.top || e.clientY > box.bottom) dialog.value.close()
}
</script>
