<template>
  <section class="card space-y-5 p-6">
    <h2 class="text-lg font-semibold">{{ t('qqbot.simple.templates') }}</h2><p class="text-sm text-gray-500">{{ t('qqbot.simple.templatesHelp') }}</p>
    <p v-if="error" role="alert" class="text-red-600">{{ error }}</p><p v-if="notice" role="status" class="text-green-700">{{ notice }}</p>
    <button v-if="error" type="button" class="btn btn-secondary" :disabled="busy" @click="reload">{{ t('common.refresh') }}</button>
    <form v-if="config" class="space-y-4 rounded-xl border border-gray-200 p-4 dark:border-dark-700" data-testid="activity-budget-form" @submit.prevent="saveBudget">
      <div class="grid gap-4 lg:grid-cols-2">
        <div class="space-y-2">
          <div class="flex flex-wrap items-center justify-between gap-2 text-sm">
            <label for="activity-budget" class="font-medium">{{ t('qqbot.simple.rewardBudget') }}</label>
            <label class="inline-flex items-center gap-2"><input ref="unlimitedInput" v-model="unlimited" type="checkbox" :disabled="busy" />{{ t('qqbot.simple.unlimited') }}</label>
          </div>
          <input id="activity-budget" v-model.number="budget" :disabled="busy || unlimited" type="number" class="input" min="0" max="1000000" step="0.00000001" required data-testid="reward-budget" />
          <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('qqbot.simple.budgetHelp') }}</p>
        </div>
        <div class="space-y-2">
          <label for="activity-alert" class="block text-sm font-medium">{{ t('qqbot.ops.rewardAlert') }}</label>
          <input id="activity-alert" v-model.number="alert" :disabled="busy" type="number" class="input" min="0" max="1000000" step="any" required data-testid="reward-alert" />
          <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('qqbot.ops.rewardAlertHelp') }}</p>
        </div>
      </div>
      <button class="btn btn-secondary" :disabled="busy || !dirty">{{ t('qqbot.simple.saveBudget') }}</button>
    </form>
    <template v-if="bundles && config">
      <div class="grid gap-3 sm:grid-cols-2"><button v-for="item in presets" :key="item" type="button" class="rounded-xl border p-4 text-left dark:border-dark-700" :class="selected === item ? 'ring-2 ring-primary-500' : ''" :disabled="busy" @click="selected = item; confirmed = false"><strong>{{ t('qqbot.simple.preset.' + item) }}</strong><p class="mt-2 text-sm text-gray-500">{{ t('qqbot.simple.preset.' + item + 'Help') }}</p></button></div>
      <template v-if="preview">
        <ul class="space-y-2 rounded-lg bg-gray-50 p-4 text-sm dark:bg-dark-800"><li>{{ t('qqbot.simple.previewCheckin', { min: preview.checkin.min_amount, max: preview.checkin.max_amount }) }}</li><li>{{ t('qqbot.simple.previewTasks') }}</li><li>{{ t(preview.lottery.enabled ? 'qqbot.simple.previewLottery' : 'qqbot.simple.noLottery') }}</li><li>{{ t(preview.invite.enabled ? 'qqbot.simple.previewInvite' : 'qqbot.simple.noInvite') }}</li><li>{{ t(preview.ranking.rewards_enabled ? 'qqbot.simple.previewRanking' : 'qqbot.simple.noRanking') }}</li></ul>
        <p v-if="bundles.current.checkin.reward_tiers?.length && !preview.checkin.reward_tiers?.length" class="text-sm text-amber-700 dark:text-amber-400">
          {{ t('qqbot.rewardTiers.templateReset', { tiers: bundles.current.checkin.reward_tiers.length }) }}
        </p>
        <p class="text-sm text-amber-700 dark:text-amber-400">{{ t('qqbot.simple.preserveTasks') }}</p>
        <details><summary class="cursor-pointer text-sm">{{ t('qqbot.simple.fullPreview') }}</summary><div class="mt-3 grid gap-3 md:grid-cols-2"><div><h4 class="text-sm font-medium">{{ t('qqbot.simple.currentRules') }}</h4><pre class="max-h-96 overflow-auto whitespace-pre-wrap break-all rounded bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ JSON.stringify(bundles.current, null, 2) }}</pre></div><div><h4 class="text-sm font-medium">{{ t('qqbot.simple.nextRules') }}</h4><pre class="max-h-96 overflow-auto whitespace-pre-wrap break-all rounded bg-gray-50 p-3 text-xs dark:bg-dark-800">{{ JSON.stringify({ ...preview, budget: unlimited ? null : budget }, null, 2) }}</pre></div></div></details>
        <label class="flex items-start gap-2 text-sm"><input v-model="confirmed" type="checkbox" class="mt-1" :disabled="busy" />{{ t('qqbot.simple.confirmRewards') }}</label>
        <p v-if="alertChanged" class="text-sm text-amber-700 dark:text-amber-400">{{ t('qqbot.ops.saveAlertFirst') }}</p>
        <button type="button" class="btn btn-primary" :disabled="busy || !confirmed || unlimited || !(budget > 0) || alertChanged" data-testid="apply-template" @click="apply">{{ t('qqbot.simple.applyTemplate') }}</button>
      </template>
    </template>
  </section>
</template>
<script setup lang="ts">
import { computed, onActivated, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { requestConfirmation } from '@/composables/useDialogRequest'
import { adminActivitiesAPI, type ActivityOverview } from '@/api/activities'
import { qqbotAPI, type QQActivityBundle } from '@/api/qqbot'
import { useQQDraft } from './useQQDraft'
const props = defineProps<{ beforeApply?: () => boolean | Promise<boolean> }>()
const emit = defineEmits<{ applied: []; loaded: [overview: ActivityOverview | undefined] }>()
const unlimitedInput = ref<HTMLInputElement>()
defineExpose({ focusBudget: () => unlimitedInput.value?.focus() })
const { t } = useI18n()
const bundles = ref<Record<'current' | 'light' | 'active', QQActivityBundle>>(), config = ref<ActivityOverview>()
const busy = ref(false), error = ref(''), notice = ref(''), budget = ref(0), unlimited = ref(false), confirmed = ref(false), selected = ref<'light' | 'active'>('light')
const presets = ['light', 'active'] as const
const preview = computed(() => bundles.value?.[selected.value])
const alert = ref(0)
const alertChanged = computed(() => config.value && alert.value !== config.value.reward_alert_daily)
const { dirty, markSaved } = useQQDraft(() => config.value ? { budget: budget.value, unlimited: unlimited.value, alert: alert.value } : undefined)

async function load(discard = false) {
  busy.value = true
  if (!dirty.value || discard) error.value = ''
  notice.value = ''
  try {
    const [overview, templates] = await Promise.allSettled([adminActivitiesAPI.overview(), qqbotAPI.activityTemplates()])
    if (overview.status === 'rejected') {
      emit('loaded', undefined)
      throw overview.reason
    }
    const saved = overview.value
    emit('loaded', saved)
    if (dirty.value && !discard) return
    config.value = saved
    budget.value = saved.reward_budget_daily ?? 0
    unlimited.value = saved.reward_budget_daily == null
    alert.value = saved.reward_alert_daily
    confirmed.value = false
    markSaved()
    bundles.value = undefined
    if (templates.status === 'rejected') throw templates.reason
    // A concurrent cap edit between the two reads must not be overwritten by a template.
    if (templates.value.current.budget !== saved.reward_budget_daily) throw new Error(t('qqbot.ops.budgetChanged'))
    bundles.value = templates.value
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

async function reload() {
  if (dirty.value && !await requestConfirmation(t('qqbot.workspace.discardModule'), { danger: true })) return
  await load(true)
}

async function saveBudget() {
  if (!config.value || busy.value || !dirty.value) return
  busy.value = true
  try {
    if (unlimited.value && config.value.reward_budget_daily != null && !await requestConfirmation(t('qqbot.simple.unlimitedConfirm'), { danger: true })) return
    error.value = ''
    notice.value = ''
    await adminActivitiesAPI.saveBudget({
      version: config.value.version,
      reward_budget_daily: unlimited.value ? null : budget.value,
      reward_alert_daily: alert.value
    })
    markSaved()
    await load()
    notice.value = t('common.saved')
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
async function apply() {
  if (busy.value || !bundles.value || alertChanged.value || !confirmed.value || unlimited.value || budget.value <= 0) return
  busy.value = true
  try {
    if (props.beforeApply && !await props.beforeApply()) return
    error.value = ''
    notice.value = ''
    await qqbotAPI.applyActivityTemplate({
      version: bundles.value.current.version, template: selected.value, budget: budget.value, confirmed: true
    })
    markSaved()
    emit('applied')
    notice.value = t('qqbot.simple.templateApplied')
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
onMounted(() => load())
onActivated(() => {
  if (!busy.value) void load()
})
</script>
