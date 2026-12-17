<template>
  <dl class="grid gap-4 sm:grid-cols-2">
    <div>
      <dt class="text-sm text-gray-600 dark:text-dark-300">{{ t('activities.credit') }}</dt>
      <dd class="mt-1 text-2xl font-semibold tabular-nums text-primary-600 dark:text-primary-400">
        {{ rewardUSD(rewards.total) }}
      </dd>
    </div>
    <div>
      <dt class="text-sm text-gray-600 dark:text-dark-300">{{ t('activities.available') }}</dt>
      <dd class="mt-1 text-2xl font-semibold tabular-nums">{{ rewards.coupon_available }} / {{ rewards.coupon_total }}</dd>
    </div>
  </dl>
  <ul v-if="rewards.sources?.length" class="mt-4 flex flex-wrap gap-2 text-sm">
    <li v-for="source in rewards.sources" :key="source.label" class="rounded-lg bg-gray-50 px-3 py-2 dark:bg-dark-800">
      {{ source.label }} <span class="font-medium tabular-nums">{{ rewardUSD(source.amount) }}</span>
    </li>
  </ul>
  <h2 class="mt-6 font-semibold">{{ t('activities.recent') }}</h2>
  <ul v-if="rewards.recent?.length" class="mt-1 divide-y divide-gray-100 dark:divide-dark-700">
    <li v-for="(item, i) in rewards.recent" :key="i" class="flex flex-wrap items-center justify-between gap-2 py-3 text-sm">
      <div>
        <p class="font-medium">{{ item.name }}</p>
        <time class="text-xs text-gray-500 dark:text-dark-300" :datetime="item.created_at">
          {{ formatDateTime(item.created_at, beijingTime, locale) }}
        </time>
      </div>
      <div class="sm:text-right">
        <p class="font-medium">{{ item.reward }}</p>
        <p :class="item.status === 'pending' ? 'text-amber-700 dark:text-amber-300' : 'text-gray-500 dark:text-dark-300'">
          {{ rewardStatus(item.status, t) }}
        </p>
      </div>
    </li>
  </ul>
  <p v-else class="mt-3 text-sm text-gray-500 dark:text-dark-300">{{ t('activities.emptyRewards') }}</p>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { Activities } from '@/api/activities'
import { formatDateTime } from '@/utils/format'
import { rewardStatus, rewardUSD } from './format'

defineProps<{ rewards: Activities['rewards'] }>()
const { t, locale } = useI18n()
const beijingTime: Intl.DateTimeFormatOptions = {
  timeZone: 'Asia/Shanghai', dateStyle: 'medium', timeStyle: 'short', hour12: false,
}
</script>
