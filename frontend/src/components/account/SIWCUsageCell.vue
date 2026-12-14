<template>
  <div class="w-fit space-y-1 whitespace-nowrap text-xs tabular-nums">
    <div class="grid grid-cols-[auto_minmax(3rem,auto)_minmax(3.5rem,auto)] items-center gap-x-2 gap-y-1 text-right">
      <span class="text-center text-[10px] text-gray-500 dark:text-gray-400">{{ t('admin.accounts.oauth.siwc.local') }}</span>
      <span class="text-[10px] text-gray-500 dark:text-gray-400">{{ t('admin.accounts.stats.requests') }}</span>
      <span class="text-[10px] text-gray-500 dark:text-gray-400">{{ t('admin.accounts.stats.tokens') }}</span>
      <template v-for="row in windows" :key="row.label">
        <span
          class="min-w-[32px] rounded px-1 text-center text-[10px] font-medium"
          :class="row.label === '5h'
            ? 'bg-indigo-100 text-indigo-700 dark:bg-indigo-900/40 dark:text-indigo-300'
            : 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'"
        >{{ row.label }}</span>
        <template v-if="row.stats">
          <span :title="String(row.stats.requests)">{{ formatCompactNumber(row.stats.requests, { allowBillions: false }) }}</span>
          <span :title="String(row.stats.tokens)">{{ formatCompactNumber(row.stats.tokens) }}</span>
        </template>
        <span v-else-if="loading" class="col-span-2 h-3 animate-pulse rounded bg-gray-200 dark:bg-gray-700"></span>
        <template v-else>
          <span class="text-gray-400">—</span>
          <span class="text-gray-400">—</span>
        </template>
      </template>
    </div>
    <div v-if="failed" role="alert" class="text-[10px] text-amber-700 dark:text-amber-300">
      {{ t('admin.accounts.oauth.siwc.refreshFailed') }}
    </div>
    <div v-if="retryIn" class="text-[11px] text-amber-700 dark:text-amber-300">
      {{ t('admin.accounts.oauth.siwc.retryIn', { time: retryIn }) }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useIntervalFn } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import type { AccountUsageInfo } from '@/types'
import { formatCompactNumber } from '@/utils/format'

const props = defineProps<{
  usage: AccountUsageInfo | null
  loading: boolean
  failed: boolean
  retryAt?: string | null
}>()
const { t } = useI18n()
const windows = computed(() => [
  { label: '5h', stats: props.usage?.five_hour?.window_stats },
  { label: '7d', stats: props.usage?.seven_day?.window_stats }
])

// Retry-After can be a local cooldown. It says nothing about the plan reset.
const retryIn = ref('')
const { pause, resume } = useIntervalFn(updateCountdown, 1000, { immediate: false })
function updateCountdown() {
  const seconds = Math.ceil((Date.parse(props.retryAt ?? '') - Date.now()) / 1000)
  if (!(seconds > 0)) {
    retryIn.value = ''
    pause()
    return
  }
  const hours = Math.floor(seconds / 3600)
  const minutes = Math.floor(seconds / 60) % 60
  retryIn.value = hours ? `${hours}h ${minutes}m` : minutes ? `${minutes}m ${seconds % 60}s` : `${seconds}s`
}
watch(() => props.retryAt, () => {
  updateCountdown()
  if (retryIn.value) resume()
}, { immediate: true })
</script>
