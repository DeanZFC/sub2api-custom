<template>
  <fieldset class="min-w-0 space-y-4 rounded-xl border p-4 dark:border-dark-700" :disabled="disabled" :data-testid="counting ? 'checkin-counting-eligibility' : 'checkin-eligibility'">
    <legend class="px-1 font-semibold">{{ t(counting ? 'qqbot.countingEligibility.title' : 'qqbot.eligibility.title') }}</legend>
    <p class="text-sm text-gray-500">{{ t(counting ? 'qqbot.countingEligibility.help' : 'qqbot.eligibility.help') }}</p>
    <label v-if="rules.groups.length > 1" class="block space-y-1">
      {{ t('qqbot.eligibility.betweenGroups') }}
      <select v-model="rules.operator" class="input" :data-testid="testPrefix + '-operator'">
        <option value="and">{{ t('qqbot.eligibility.and') }}</option>
        <option value="or">{{ t('qqbot.eligibility.or') }}</option>
      </select>
    </label>
    <article v-for="(group, groupIndex) in rules.groups" :key="groupIndex" class="space-y-3 rounded-lg border bg-gray-50 p-4 dark:border-dark-700 dark:bg-dark-800" :data-testid="testPrefix + '-group'">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h3 class="font-medium">{{ t('qqbot.eligibility.group', { number: groupIndex + 1 }) }}</h3>
        <button type="button" class="text-sm text-red-600" :data-testid="`${testPrefix}-remove-group-${groupIndex}`" @click="rules.groups.splice(groupIndex, 1)">{{ t('qqbot.eligibility.removeGroup') }}</button>
      </div>
      <label class="block space-y-1">
        {{ t('qqbot.eligibility.withinGroup') }}
        <select v-model="group.operator" class="input" :data-testid="`${testPrefix}-group-operator-${groupIndex}`">
          <option value="and">{{ t('qqbot.eligibility.and') }}</option>
          <option value="or">{{ t('qqbot.eligibility.or') }}</option>
        </select>
      </label>
      <div v-for="(condition, index) in group.conditions" :key="index" class="space-y-2 rounded-lg border bg-white p-3 dark:border-dark-700 dark:bg-dark-900">
        <div class="grid items-end gap-3 sm:grid-cols-2 xl:grid-cols-4">
          <label class="space-y-1">{{ t('qqbot.eligibility.dimension') }}
            <select v-model="condition.kind" class="input" :data-testid="`${testPrefix}-kind-${groupIndex}-${index}`" @change="resetCondition(condition)">
              <option v-for="kind in checkinConditionKinds" :key="kind" :value="kind">{{ kindLabel(kind) }}</option>
            </select>
          </label>
          <label class="space-y-1">{{ targetLabel(condition.kind) }}
            <input v-model.number="condition.target" type="number" :min="isMoneyCondition(condition.kind) ? .01 : 1" :max="conditionLimit(condition.kind)" :step="isMoneyCondition(condition.kind) ? .01 : 1" required class="input" :data-testid="`${testPrefix}-target-${groupIndex}-${index}`" />
          </label>
          <label v-if="condition.kind === 'recharge_recent'" class="space-y-1">{{ t('qqbot.rechargeWindowDays') }}
            <input v-model.number="condition.window_days" type="number" min="1" max="3650" step="1" required class="input" :data-testid="`${testPrefix}-window-${groupIndex}-${index}`" />
          </label>
          <label v-if="isAmountDayCondition(condition.kind)" class="space-y-1">{{ t('qqbot.eligibility.dailyAmount') }}
            <input v-model.number="condition.daily_amount" type="number" min="0.01" max="1000000000" step="0.01" required class="input" :data-testid="`${testPrefix}-daily-${groupIndex}-${index}`" />
          </label>
          <button type="button" class="justify-self-end py-2 text-sm text-red-600" :aria-label="t('qqbot.eligibility.removeCondition', { number: index + 1 })" :data-testid="`${testPrefix}-remove-${groupIndex}-${index}`" @click="removeCondition(groupIndex, index)">{{ t('common.delete') }}</button>
        </div>
        <p class="text-xs text-gray-500">{{ conditionHelp(condition.kind) }}</p>
      </div>
      <button type="button" class="btn btn-secondary" :disabled="conditionCount >= maxEligibilityConditions" :data-testid="`${testPrefix}-add-condition-${groupIndex}`" @click="group.conditions.push(newCheckinCondition())">{{ t('qqbot.eligibility.addCondition') }}</button>
    </article>
    <p v-if="!rules.groups.length" class="rounded-lg border border-dashed p-4 text-sm text-gray-500 dark:border-dark-700">{{ t(counting ? 'qqbot.countingEligibility.empty' : 'qqbot.eligibility.empty') }}</p>
    <button type="button" class="btn btn-secondary" :disabled="rules.groups.length >= maxEligibilityGroups || conditionCount >= maxEligibilityConditions" :data-testid="testPrefix + '-add-group'" @click="rules.groups.push({ operator: 'and', conditions: [newCheckinCondition()] })">{{ t('qqbot.eligibility.addGroup') }}</button>
    <div v-if="rules.groups.length" class="rounded-lg bg-primary-50 p-3 text-sm dark:bg-primary-950" :data-testid="testPrefix + '-summary'">
      <p class="mb-1 font-medium">{{ t('qqbot.eligibility.preview') }}</p>
      <p>{{ summary }}</p>
    </div>
    <p class="text-xs text-gray-500">{{ t('qqbot.eligibility.streakHelp') }}</p>
  </fieldset>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QQCheckinCondition, QQCheckinConditionKind, QQCheckinEligibility, QQCheckinOperator } from '@/api/qqbot'
import { checkinConditionKinds, conditionLimit, isAmountDayCondition, isMoneyCondition, isRollingUsageCondition, rollingUsageKinds, maxEligibilityConditions, maxEligibilityGroups, newCheckinCondition } from './checkinEligibility'

const props = defineProps<{ disabled?: boolean; counting?: boolean }>()
const testPrefix = computed(() => props.counting ? 'counting-eligibility' : 'eligibility')
const rules = defineModel<QQCheckinEligibility>({ required: true })
const { t } = useI18n()
const conditionCount = computed(() => rules.value.groups.reduce((sum, group) => sum + group.conditions.length, 0))
const kindLabel = (kind: QQCheckinConditionKind) => isRollingUsageCondition(kind) ? t(`qqbot.eligibility.rollingKinds.${kind}`) : kind === 'recharge_recent' ? t('qqbot.eligibility.recentRecharge') : t(`qqbot.growth.kinds.${kind}`)
const targetLabel = (kind: QQCheckinConditionKind) => kind === 'recharge_recent' ? t('qqbot.growth.targets.recharge_total') : t(`qqbot.growth.targets.${isRollingUsageCondition(kind) ? rollingUsageKinds[kind] : kind}`)
const conditionHelp = (kind: QQCheckinConditionKind) => isRollingUsageCondition(kind) ? t('qqbot.eligibility.rollingHelp') : kind === 'recharge_recent' ? t('qqbot.eligibility.recentHelp') : t(`qqbot.growth.typeHelp.${kind}`)
function resetCondition(condition: QQCheckinCondition) {
  delete condition.daily_amount
  delete condition.window_days
  Object.assign(condition, newCheckinCondition(condition.kind))
}
function removeCondition(group: number, index: number) {
  rules.value.groups[group]!.conditions.splice(index, 1)
  if (!rules.value.groups[group]!.conditions.length) rules.value.groups.splice(group, 1)
}
const join = (operator: QQCheckinOperator) => ` ${t(`qqbot.eligibility.${operator}Short`)} `
const summary = computed(() => rules.value.groups.map(group => '(' + group.conditions.map(condition => {
  const label = condition.kind === 'recharge_recent' ? t('qqbot.eligibility.recentLabel', { days: condition.window_days ?? 30 }) : kindLabel(condition.kind)
  let text = `${label} ≥ ${condition.target}${isMoneyCondition(condition.kind) ? ' USD' : ''}`
  if (isAmountDayCondition(condition.kind)) text += ` (${t('qqbot.eligibility.dailySummary', { amount: condition.daily_amount ?? 0 })})`
  return text
}).join(join(group.operator)) + ')').join(join(rules.value.operator)))
</script>
