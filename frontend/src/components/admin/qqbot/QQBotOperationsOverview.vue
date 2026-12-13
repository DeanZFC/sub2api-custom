<template>
  <div class="space-y-6">
    <p class="text-sm text-gray-500">{{ t('qqbot.ops.overviewHelp') }}</p>
    <p v-if="error" role="alert" class="rounded-lg bg-red-50 p-4 text-red-700 dark:bg-red-950">{{ error }}</p>
    <div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
      <article
        v-for="module in modules"
        :key="module.key"
        :data-testid="'ops-module-' + module.key"
        class="card flex flex-col p-5"
      >
        <div class="flex items-start justify-between gap-3">
          <div class="flex items-center gap-2">
            <span aria-hidden="true">{{ module.icon }}</span>
            <h2 class="font-semibold">{{ t(module.titleKey) }}</h2>
          </div>
          <span
            class="rounded-full px-2 py-0.5 text-xs"
            :class="module.enabled
              ? 'bg-green-50 text-green-700 dark:bg-green-950 dark:text-green-300'
              : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'"
          >{{ t(module.enabled ? 'qqbot.ops.enabled' : 'qqbot.ops.disabled') }}</span>
        </div>
        <ul class="mt-3 flex-1 space-y-1 text-sm text-gray-600 dark:text-gray-300">
          <li v-for="line in module.lines" :key="line">{{ line }}</li>
        </ul>
        <RouterLink class="mt-4 text-sm font-medium text-primary-600 hover:text-primary-700 dark:text-primary-400" :to="{ path: '/admin/qqbot/activities', query: { tab: module.tab } }">
          {{ t('qqbot.ops.configure') }} →
        </RouterLink>
      </article>
    </div>
    <section v-if="bot" class="card flex flex-wrap items-center justify-between gap-4 p-5" data-testid="ops-budget">
      <div>
        <h2 class="font-semibold">{{ t('qqbot.ops.budgetTitle') }}</h2>
        <p class="mt-1 text-sm text-gray-600 dark:text-gray-300">
          {{ bot.reward_budget_daily == null ? t('qqbot.ops.budgetUnlimited') : t('qqbot.ops.budgetDaily', { amount: bot.reward_budget_daily }) }}
        </p>
        <p v-if="bot.reward_alert_daily" class="text-sm text-gray-500">{{ t('qqbot.ops.budgetAlert', { amount: bot.reward_alert_daily }) }}</p>
      </div>
      <RouterLink class="btn btn-secondary" :to="{ path: '/admin/qqbot/config' }">{{ t('qqbot.ops.budgetEdit') }}</RouterLink>
    </section>
    <QQActivityPreview />
    <QQBotActivityTemplates :before-apply="beforeApply" @applied="emit('applied')" />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { qqbotAPI, type QQBotConfig, type QQCheckinConfig, type QQLotteryConfig, type QQInviteConfig, type QQRankingConfig } from '@/api/qqbot'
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
const bot = ref<QQBotConfig>()
const error = ref('')

function money(value: number | undefined) {
  return '$' + (value ?? 0).toFixed(2)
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
      key: 'checkin', tab: 'checkin', icon: '📅', titleKey: 'qqbot.checkinTitle', enabled: Boolean(c?.enabled),
      lines: c ? [t('qqbot.ops.checkinSummary', { milestones, days: c.streak_days || 7 }), t('qqbot.ops.checkinRange', { min: money(c.min_amount), max: money(c.max_amount) })] : []
    },
    {
      key: 'growth', tab: 'growth', icon: '🌱', titleKey: 'qqbot.growth.tab', enabled: enabledGrowth > 0,
      lines: growthTasks.length ? [t('qqbot.ops.growthSummary', { enabled: enabledGrowth, total: growthTasks.length })] : [t('qqbot.ops.growthEmpty')]
    },
    {
      key: 'invite', tab: 'invite', icon: '🎁', titleKey: 'qqbot.inviteTitle', enabled: Boolean(i?.enabled),
      lines: i ? [t('qqbot.ops.inviteSummary', { reward: money(i.invite_reward), limit: i.invite_daily_limit })] : []
    },
    {
      key: 'rankings', tab: 'rankings', icon: '🏆', titleKey: 'qqbot.rankings.tab', enabled: Boolean(r?.rewards_enabled),
      lines: r ? [t('qqbot.ops.rankingSummary', { prizes }), r.effective_day ? t('qqbot.ops.rankingEffective', { day: r.effective_day }) : t('qqbot.ops.rankingImmediate')] : []
    },
    {
      key: 'lottery', tab: 'lottery', icon: '🎉', titleKey: 'qqbot.lotteryTitle', enabled: Boolean(l?.enabled),
      lines: lotteryLines
    }
  ]
})

onMounted(async () => {
  const results = await Promise.allSettled([
    qqbotAPI.checkinConfig(),
    qqbotAPI.inviteConfig(),
    qqbotAPI.rankingConfig(),
    qqbotAPI.lotteryConfig(),
    qqbotAPI.config()
  ])
  const [c, i, r, l, b] = results
  if (c?.status === 'fulfilled') checkin.value = c.value
  if (i?.status === 'fulfilled') invite.value = i.value
  if (r?.status === 'fulfilled') ranking.value = r.value
  if (l?.status === 'fulfilled') lottery.value = l.value
  if (b?.status === 'fulfilled') bot.value = b.value
  const failure = results.find(result => result.status === 'rejected')
  if (failure && failure.status === 'rejected') error.value = (failure.reason as Error)?.message || t('common.error')
})

defineExpose({ modules })
</script>
