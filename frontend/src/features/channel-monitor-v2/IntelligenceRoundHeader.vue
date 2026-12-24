<template>
  <header class="mb-3 flex flex-wrap items-baseline gap-x-3 gap-y-1">
    <h4 class="flex flex-wrap items-center text-sm font-semibold">
      <Icon v-if="clock" name="clock" size="sm" class="mr-1.5 text-gray-400" aria-hidden="true" />
      {{ t('channelMonitorV2.intelligence.testTime') }}
      <time class="ml-1 tabular-nums" :datetime="round.started_at">{{ time }}</time>
    </h4>
    <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('channelMonitorV2.intelligence.legend.' + round.state) }}</span>
  </header>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { IntelligenceRound } from '@/api/intelligence'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ round: IntelligenceRound; clock?: boolean }>()
const { t, locale } = useI18n()
const time = computed(() => new Date(props.round.started_at).toLocaleString(locale.value))
</script>
