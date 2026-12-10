<template>
  <span
    data-group-channel-status
    class="flex min-w-0 items-center leading-4"
    :class="compact ? 'gap-1.5 text-[11px]' : 'flex-wrap gap-x-2 gap-y-1 text-xs'"
    role="img"
    :aria-label="description"
    :aria-busy="loading && !unavailable ? 'true' : undefined"
    :title="description"
  >
    <span
      class="flex max-w-full gap-0.5"
      :class="compact ? 'h-3 w-[90px]' : 'h-3.5 w-[138px]'"
      aria-hidden="true"
    >
      <span
        v-for="(segment, index) in segments"
        :key="index"
        data-status-cell
        class="min-w-0 flex-1 rounded-[2px]"
        :class="{
          'bg-gray-200 dark:bg-dark-600': !segment.count,
          'bg-emerald-500': segment.count && segment.passed === segment.count,
          'bg-rose-500': segment.count && !segment.passed,
          'bg-amber-400': segment.passed > 0 && segment.passed < segment.count,
        }"
        :title="segment.count ? t('keys.groupChannelStatus.segment', { passed: segment.passed, count: segment.count }) : undefined"
      />
    </span>
    <span v-if="stateLabel" class="text-gray-500 dark:text-gray-400">{{ stateLabel }}</span>
    <span v-else class="inline-flex items-center gap-1 whitespace-nowrap">
      <strong
        class="font-semibold tabular-nums"
        :class="{
          'text-emerald-600 dark:text-emerald-400': passed === count,
          'text-amber-700 dark:text-amber-400': passed > 0 && passed < count,
          'text-rose-600 dark:text-rose-400': passed === 0,
        }"
      >{{ percentage }}</strong>
      <span v-if="!compact" class="text-gray-400 dark:text-gray-400">{{ sampleLabel }}</span>
    </span>
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MonitorOutcomeSegment } from '@/api/channelMonitorV2'

const props = defineProps<{
  outcomes?: MonitorOutcomeSegment[]
  loading?: boolean
  unavailable?: boolean
  compact?: boolean
}>()

const { t, locale } = useI18n()
const emptySegments: MonitorOutcomeSegment[] = Array.from({ length: 20 }, () => ({ count: 0, passed: 0 }))
const segments = computed(() => props.loading || props.unavailable ? emptySegments : props.outcomes ?? emptySegments)
const count = computed(() => segments.value.reduce((sum, segment) => sum + segment.count, 0))
const passed = computed(() => segments.value.reduce((sum, segment) => sum + segment.passed, 0))
const percentage = computed(() => new Intl.NumberFormat(locale.value, {
  style: 'percent', maximumFractionDigits: 1,
}).format(passed.value / count.value))
const sampleLabel = computed(() => t('keys.groupChannelStatus.sample', { count: count.value }))

const stateLabel = computed(() => {
  if (props.unavailable) return t('keys.groupChannelStatus.unavailable')
  if (props.loading) return t('common.loading')
  if (!count.value) return t('common.noData')
  return ''
})
const description = computed(() => stateLabel.value || t('keys.groupChannelStatus.summary', {
  rate: percentage.value, count: count.value,
}))
</script>
