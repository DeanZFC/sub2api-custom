<template>
  <fieldset class="min-w-0 space-y-3 dark:border-dark-700 sm:rounded-lg sm:border sm:p-4" :disabled="disabled" data-testid="checkin-reward-tiers">
    <legend class="font-medium">{{ t('qqbot.rewardTiers.title') }}</legend>
    <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('qqbot.rewardTiers.help') }}</p>
    <p v-if="!tiers.length" class="text-sm text-gray-500">{{ t('qqbot.rewardTiers.example') }}</p>
    <article v-for="(tier, index) in tiers" :key="index" class="min-w-0 space-y-3 rounded-lg border bg-white p-3 dark:border-dark-700 dark:bg-dark-900" data-testid="checkin-reward-tier">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h4 class="font-semibold">{{ t('qqbot.rewardTiers.tier', { number: index + 1 }) }}</h4>
        <div class="flex flex-wrap gap-3 text-sm">
          <button type="button" class="text-primary-600 disabled:opacity-40" :data-testid="`tier-up-${index}`" :disabled="index === 0" @click="move(index, -1)">{{ t('qqbot.rewardTiers.up') }}</button>
          <button type="button" class="text-primary-600 disabled:opacity-40" :data-testid="`tier-down-${index}`" :disabled="index === tiers.length - 1" @click="move(index, 1)">{{ t('qqbot.rewardTiers.down') }}</button>
          <button type="button" class="text-red-600" :data-testid="`tier-remove-${index}`" :aria-label="t('qqbot.rewardTiers.remove', { number: index + 1 })" @click="tiers.splice(index, 1)">{{ t('common.delete') }}</button>
        </div>
      </div>
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="min-w-0 space-y-1 text-sm">
          <span>{{ t('qqbot.minAmount') }}</span>
          <input v-model.number="tier.min_amount" :data-testid="`tier-min-${index}`" class="input" type="number" min="0" max="1000" step="0.00000001" required />
        </label>
        <label class="min-w-0 space-y-1 text-sm">
          <span>{{ t('qqbot.maxAmount') }}</span>
          <input v-model.number="tier.max_amount" :data-testid="`tier-max-${index}`" class="input" type="number" min="0" max="1000" step="0.00000001" required />
        </label>
      </div>
      <p v-if="tier.min_amount > tier.max_amount" class="text-sm text-red-600">{{ t('qqbot.invalidRange') }}</p>
      <QQBotCheckinEligibility v-model="tier.eligibility" :tier-index="index" :tier-condition-count="conditionCount" :disabled="disabled">
        <template #summary-extra> → {{ tier.min_amount }} – {{ tier.max_amount }} USD</template>
      </QQBotCheckinEligibility>
    </article>
    <p v-if="tiers.length" class="rounded-lg bg-primary-50 p-3 text-sm dark:bg-primary-950" data-testid="tier-default">
      {{ t('qqbot.rewardTiers.fallback', { min, max }) }}
    </p>
    <div class="flex flex-wrap items-center gap-3">
      <button type="button" class="btn btn-secondary" data-testid="add-checkin-tier" :disabled="tiers.length >= maxCheckinRewardTiers || conditionCount >= maxEligibilityConditions" @click="add">
        {{ t('qqbot.rewardTiers.add') }}
      </button>
      <span class="text-xs text-gray-500">{{ t('qqbot.rewardTiers.limits', { tiers: tiers.length, conditions: conditionCount }) }}</span>
    </div>
  </fieldset>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QQCheckinRewardTier } from '@/api/qqbot'
import QQBotCheckinEligibility from './QQBotCheckinEligibility.vue'
import { maxEligibilityConditions } from './checkinEligibility'
import { maxCheckinRewardTiers, tierConditionCount } from './checkinSettings'

defineProps<{ min: number; max: number; disabled?: boolean }>()
const tiers = defineModel<QQCheckinRewardTier[]>({ default: () => [] })
const { t } = useI18n()
const conditionCount = computed(() => tierConditionCount(tiers.value))

function add() {
  tiers.value = [...tiers.value, {
    min_amount: 1,
    max_amount: 1.5,
    eligibility: { operator: 'and', groups: [{ operator: 'and', conditions: [{ kind: 'usage_amount_24h', target: 20 }] }] }
  }]
}

function move(index: number, offset: -1 | 1) {
  const list = tiers.value
  const [tier] = list.splice(index, 1)
  list.splice(index + offset, 0, tier)
}
</script>
