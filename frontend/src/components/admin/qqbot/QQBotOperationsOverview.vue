<template>
  <div class="space-y-6">
    <p class="text-sm leading-6 text-gray-500 dark:text-gray-400">{{ t('qqbot.ops.overviewHelp') }}</p>
    <p v-if="error" role="alert" class="rounded-lg bg-red-50 p-4 text-red-700 dark:bg-red-950">{{ error }}</p>
    <section v-if="overview" class="card space-y-4 p-5" data-testid="ops-budget">
      <div class="grid grid-cols-2 gap-4 xl:grid-cols-3">
        <RouterLink :to="{ path: '/admin/activities/reports', query: { day: overview.day } }" class="group block">
          <h2 class="text-sm text-gray-600 dark:text-gray-300">{{ t('qqbot.ops.todayRewards') }}</h2>
          <p class="my-1 break-all text-xl font-semibold tabular-nums sm:text-2xl text-primary-600 group-hover:underline dark:text-primary-400">
            {{ money(overview.reward_amount) }}
          </p>
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('qqbot.ops.beijingDay', { day: overview.day }) }}</p>
        </RouterLink>
        <RouterLink :to="{ path: '/admin/activities', query: { tab: 'rewards', status: 'pending' } }" class="group block" data-testid="pending-rewards">
          <h2 class="text-sm text-gray-600 dark:text-gray-300">{{ t('qqbot.ops.pendingRewards') }}</h2>
          <p class="my-1 break-all text-xl font-semibold tabular-nums sm:text-2xl text-primary-600 group-hover:underline dark:text-primary-400">{{ overview.pending_rewards }}</p>
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('qqbot.ops.viewPending') }} →</p>
        </RouterLink>
        <div class="col-span-2 xl:col-span-1">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h2 class="font-semibold">{{ t('qqbot.ops.budgetTitle') }}</h2>
            <button type="button" class="text-sm font-medium text-primary-600 hover:underline dark:text-primary-400" @click="templates?.focusBudget()">
              {{ t('qqbot.ops.budgetEdit') }}
            </button>
          </div>
          <p class="mt-1 text-sm text-gray-600 dark:text-gray-300">
            {{ overview.reward_budget_daily == null ? t('qqbot.ops.budgetUnlimited') : overview.reward_budget_daily === 0
              ? t('qqbot.ops.budgetPaused') : t('qqbot.ops.budgetDaily', { amount: overview.reward_budget_daily }) }}
          </p>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ overview.reward_alert_daily ? t('qqbot.ops.budgetAlert', { amount: overview.reward_alert_daily }) : t('qqbot.ops.alertOff') }}
          </p>
        </div>
      </div>
      <p v-if="overview.reward_alert" role="alert" class="rounded-lg bg-amber-50 px-4 py-3 text-sm text-amber-800 dark:bg-amber-950/50 dark:text-amber-300">
        {{ t('qqbot.ops.budgetExceeded') }}
      </p>
    </section>
    <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-5">
      <article
        v-for="module in modules"
        :key="module.key"
        :data-testid="'ops-module-' + module.key"
        class="card flex min-w-0 flex-col p-5"
      >
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div class="flex items-center gap-2">
            <Icon :name="module.icon" class="text-primary-600 dark:text-primary-400" aria-hidden="true" />
            <h2 class="font-semibold">{{ t(module.titleKey) }}</h2>
          </div>
          <span
            class="rounded-full px-2 py-0.5 text-xs"
            :class="module.enabled
              ? 'bg-green-50 text-green-700 dark:bg-green-950 dark:text-green-300'
              : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'"
          >{{ t(module.enabled ? 'qqbot.ops.enabled' : 'qqbot.ops.disabled') }}</span>
        </div>
        <ul class="mt-3 flex-1 space-y-1 text-pretty text-sm text-gray-600 dark:text-gray-300">
          <li v-for="line in module.lines" :key="line">{{ line }}</li>
        </ul>
        <RouterLink class="mt-4 text-sm font-medium text-primary-600 hover:text-primary-700 dark:text-primary-400" :to="{ path: '/admin/activities', query: { tab: module.tab } }">
          {{ t('qqbot.ops.configure') }} →
        </RouterLink>
      </article>
    </div>
    <QQActivityPreview />
    <QQBotActivityTemplates ref="templates" :before-apply="beforeApply" @loaded="overview = $event" @applied="emit('applied')" />
  </div>
</template>

<script setup lang="ts">
import { computed, onActivated, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { ActivityOverview } from '@/api/activities'
import { qqbotAPI, type QQCheckinConfig, type QQLotteryConfig, type QQInviteConfig, type QQRankingConfig } from '@/api/qqbot'
import QQActivityPreview from './QQActivityPreview.vue'
import QQBotActivityTemplates from './QQBotActivityTemplates.vue'
import { rewardEnabled } from './growthReward'

defineProps<{ beforeApply?: () => boolean | Promise<boolean> }>()
const emit = defineEmits<{ applied: [] }>()
const { t } = useI18n()

const checkin = ref<QQCheckinConfig>()
const invite = ref<QQInviteConfig>()
const ranking = ref<QQRankingConfig>()
const lottery = ref<QQLotteryConfig>()
const templates = ref<InstanceType<typeof QQBotActivityTemplates>>()
const overview = ref<ActivityOverview>()
const error = ref('')

function money(value: number | undefined) {
  return '$' + (value ?? 0).toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 8 })
}

const modules = computed(() => {
  const c = checkin.value
  const growthTasks = c?.growth ? [...(c.growth.tasks ?? []), ...(c.growth.periodic_tasks ?? [])] : []
  const enabledGrowth = growthTasks.filter(task => task.enabled && rewardEnabled(task.reward)).length
  const milestones = (c?.milestones ?? []).filter(milestone => milestone.enabled).length
  const i = invite.value
  const r = ranking.value
  const prizes = (r?.token_rewards?.length ?? 0) + (r?.amount_rewards?.length ?? 0)
  const l = lottery.value
  const lotteryLines = l ? [t(l.guarantee_enabled ? 'qqbot.ops.lotterySummary' : 'qqbot.ops.lotteryNoGuarantee', { prizes: l.prizes?.length ?? 0, every: l.guarantee_every || 0 })] : []
  return [
    {
      key: 'checkin', tab: 'checkin', icon: 'calendar', titleKey: 'qqbot.checkinTitle', enabled: Boolean(c?.enabled),
      lines: c ? [
        t('qqbot.ops.checkinSummary', { milestones, days: c.streak_days || 7 }),
        t(c.reward_tiers?.length ? 'qqbot.ops.checkinTiers' : 'qqbot.ops.checkinRange', {
          min: money(c.min_amount), max: money(c.max_amount), tiers: c.reward_tiers?.length
        })
      ] : []
    },
    {
      key: 'growth', tab: 'growth', icon: 'badge', titleKey: 'qqbot.growth.tab', enabled: enabledGrowth > 0,
      lines: growthTasks.length ? [t('qqbot.ops.growthSummary', { enabled: enabledGrowth, total: growthTasks.length })] : [t('qqbot.ops.growthEmpty')]
    },
    {
      key: 'invite', tab: 'invite', icon: 'users', titleKey: 'qqbot.inviteTitle', enabled: Boolean(i?.enabled),
      lines: i ? [t('qqbot.ops.inviteSummary', { reward: money(i.invite_reward), limit: i.invite_daily_limit })] : []
    },
    {
      key: 'rankings', tab: 'rankings', icon: 'trophy', titleKey: 'qqbot.rankings.tab', enabled: Boolean(r?.rewards_enabled),
      lines: r ? [t('qqbot.ops.rankingSummary', { prizes }), r.effective_day ? t('qqbot.ops.rankingEffective', { day: r.effective_day }) : t('qqbot.ops.rankingImmediate')] : []
    },
    {
      key: 'lottery', tab: 'lottery', icon: 'sparkles', titleKey: 'qqbot.lotteryTitle', enabled: Boolean(l?.enabled),
      lines: lotteryLines
    }
  ] as const
})

let request = 0
onActivated(async () => {
  const current = ++request
  error.value = ''
  const results = await Promise.allSettled([
    qqbotAPI.checkinConfig(),
    qqbotAPI.inviteConfig(),
    qqbotAPI.rankingConfig(),
    qqbotAPI.lotteryConfig()
  ])
  if (current !== request) return
  const [c, i, r, l] = results
  if (c?.status === 'fulfilled') checkin.value = c.value
  if (i?.status === 'fulfilled') invite.value = i.value
  if (r?.status === 'fulfilled') ranking.value = r.value
  if (l?.status === 'fulfilled') lottery.value = l.value
  const failure = results.find(result => result.status === 'rejected')
  if (failure && failure.status === 'rejected') error.value = (failure.reason as Error)?.message || t('common.error')
})

defineExpose({ modules })
</script>
