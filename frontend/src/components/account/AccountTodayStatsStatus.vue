<template>
  <div v-if="row?.failedAt" data-testid="today-stats-error" class="space-y-0.5 text-[11px] text-amber-700 dark:text-amber-400">
    <div>{{ t('admin.accounts.stats.refreshFailedAt', { time: formatDateTime(row.failedAt) }) }}</div>
    <div v-if="row.updatedAt">{{ t('admin.accounts.stats.lastUpdatedAt', { time: formatDateTime(row.updatedAt) }) }}</div>
    <button type="button" class="text-primary-600 underline disabled:opacity-50 dark:text-primary-400" :disabled="loading" @click.stop="emit('retry')">
      {{ t('common.retry') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { TodayStatsRow } from '@/composables/useAccountTodayStats'
import { formatDateTime } from '@/utils/format'

defineProps<{ row?: TodayStatsRow; loading: boolean }>()
const emit = defineEmits<{ retry: [] }>()
const { t } = useI18n()
</script>
