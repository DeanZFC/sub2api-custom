<template>
  <section class="space-y-4">
    <h3 class="flex flex-wrap items-center justify-between gap-2 font-semibold">
      {{ title }}
      <span v-if="rules.groups.length > 1" class="text-xs font-medium text-gray-500 dark:text-dark-300">
        {{ t(rules.operator === 'and' ? 'activities.allGroups' : 'activities.anyGroup') }}
      </span>
    </h3>
    <div
      v-for="(group, i) in rules.groups"
      :key="i"
      class="space-y-5"
      :class="{ 'rounded-2xl border p-4': rules.groups.length > 1 }"
    >
      <p v-if="group.conditions.length > 1" class="text-xs text-gray-600 dark:text-dark-300">
        {{ t(group.operator === 'and' ? 'activities.allConditions' : 'activities.anyCondition') }}
      </p>
      <div v-for="(item, j) in group.conditions" :key="j" class="space-y-2">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="text-sm font-medium">{{ label(item) }}</span>
          <span
            class="badge"
            :class="item.met ? 'badge-success' : 'badge-gray'"
          >
            <Icon :name="item.met ? 'checkCircle' : 'clock'" size="sm" />
            {{ item.met ? t('activities.eligible') : t('activities.inProgress') }}
          </span>
        </div>
        <div class="text-sm tabular-nums">
          <span class="font-semibold">{{ value(item, item.current) }}</span>
          <span class="text-gray-500 dark:text-dark-300"> / {{ value(item, item.target) }} {{ unit(item.kind) }}</span>
        </div>
        <div
          role="progressbar"
          :aria-label="label(item)"
          :aria-valuenow="percent(item)"
          class="progress"
        >
          <div class="progress-bar rounded-full" :style="{ width: percent(item) + '%' }"></div>
        </div>
        <p v-if="tip(item)" class="text-xs leading-5 text-gray-500 dark:text-dark-300">{{ tip(item) }}</p>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { CheckinCondition, CheckinRules } from '@/api/activities'
import Icon from '@/components/icons/Icon.vue'
import { rewardUSD } from './format'

defineProps<{ rules: CheckinRules; title: string }>()
const { t, te, locale } = useI18n()
function label(item: CheckinCondition) {
  const key = `activities.metrics.${item.kind}`
  return te(key) ? t(key, { days: item.window_days ?? 0 }) : item.label
}

function unit(kind: string) {
  if (kind.startsWith('usage_count')) return t('activities.times')
  if (kind.startsWith('usage_tokens')) return 'Token'
  if (kind.endsWith('_days') || kind.endsWith('_streak')) return t('activities.dayUnit')
  return ''
}

function value(item: CheckinCondition, amount: number) {
  return unit(item.kind) ? amount.toLocaleString(locale.value) : rewardUSD(amount)
}

function percent(item: CheckinCondition) {
  if (item.met) return 100
  return item.target > 0 ? Math.max(0, Math.min(99, Math.floor(100 * item.current / item.target))) : 0
}

function tip(item: CheckinCondition) {
  if (item.daily_amount) return t('activities.dailyAmount', { amount: rewardUSD(item.daily_amount) })
  if (item.kind.startsWith('usage_count')) return t('activities.callRule')
  if (item.kind.startsWith('recharge_')) return t('activities.rechargeRule')
  if (item.kind.startsWith('usage_amount')) return t('activities.costRule')
  return ''
}
</script>
