<template>
  <ul class="divide-y divide-gray-100 dark:divide-dark-700">
    <li v-for="task in tasks" :key="task.id" class="space-y-1.5 py-4 last:pb-0">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex min-w-0 flex-wrap items-center gap-2">
          <h3 class="font-semibold">{{ task.name }}</h3>
          <span v-if="task.period" class="badge badge-gray">
            {{ t(`activities.period.${task.period}`) }}
          </span>
        </div>
        <span class="flex items-center gap-1.5 text-sm font-medium text-primary-600 dark:text-primary-400">
          <Icon name="gift" size="sm" class="shrink-0" />
          {{ task.reward }}
        </span>
      </div>
      <div class="flex flex-wrap items-center justify-between gap-2 text-sm text-gray-600 dark:text-dark-300">
        <p>{{ task.progress }}</p>
        <span
          v-if="task.status || task.eligible"
          :class="{ 'font-medium text-emerald-700 dark:text-emerald-400': task.eligible || task.status === 'fulfilled' }"
        >
          {{ rewardStatus(task.status, t) }}
          {{ task.eligible ? t('activities.eligible') : '' }}
        </span>
      </div>
      <div
        v-if="task.percent != null && task.percent >= 0"
        role="progressbar"
        :aria-label="task.name"
        :aria-valuenow="Math.min(task.percent, 100)"
        class="progress h-1.5"
      >
        <div class="progress-bar rounded-full" :style="{ width: Math.min(task.percent, 100) + '%' }"></div>
      </div>
    </li>
  </ul>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { ActivityTask } from '@/api/activities'
import Icon from '@/components/icons/Icon.vue'
import { rewardStatus } from './format'

defineProps<{ tasks: ActivityTask[] }>()
const { t } = useI18n()
</script>
