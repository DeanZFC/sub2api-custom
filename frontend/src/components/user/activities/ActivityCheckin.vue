<template>
  <div class="min-w-0 space-y-5">
    <section class="card overflow-hidden">
      <header class="card-header flex flex-wrap items-center justify-between gap-4">
        <div class="flex min-w-0 items-center gap-3 sm:gap-4">
          <div aria-hidden="true" class="w-12 shrink-0 overflow-hidden rounded-xl border border-gray-200 text-center dark:border-dark-700">
            <div class="bg-primary-500 py-0.5 text-xs font-medium text-white">{{ month }}</div>
            <div class="py-0.5 text-lg font-semibold tabular-nums">{{ date.slice(-2) }}</div>
          </div>
          <div class="min-w-0 space-y-1">
            <div class="flex flex-wrap items-center gap-2">
              <h2 class="text-lg font-semibold">{{ status }}</h2>
              <span v-if="checkin.enabled && reward" class="badge badge-primary tabular-nums">
                <Icon name="gift" size="sm" /> {{ reward }}
              </span>
            </div>
            <p class="text-sm text-gray-500 dark:text-dark-300">
              {{ description }}
              <span v-if="tiers.length && canCheckin">{{ t('activities.tierPreview') }}</span>
            </p>
          </div>
        </div>
        <button
          v-if="checkin.enabled"
          type="button"
          class="btn btn-primary w-full shrink-0 sm:ml-auto sm:w-auto sm:px-6"
          :disabled="busy || !canCheckin"
          data-testid="checkin"
          @click="confirmCheckin"
        >
          <LoadingSpinner v-if="submitting" color="white" size="sm" />
          <Icon v-else :name="checkin.done ? 'checkCircle' : 'calendar'" size="sm" />
          {{ checkin.done ? t('activities.done') : t('activities.checkinNow') }}
        </button>
      </header>
      <p v-if="canCheckin && !checkin.counting_eligible" class="mx-4 mt-4 rounded-xl bg-amber-50 p-3 text-sm leading-6 text-amber-800 dark:bg-amber-900/20 dark:text-amber-300 sm:mx-6">
        <span v-if="!checkin.counting?.groups?.length">{{ checkin.counting_reason }}</span>
        {{ t('activities.countWarning') }}
      </p>
      <div class="card-body grid items-center gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)]">
        <dl class="grid grid-cols-3 gap-3">
          <div>
            <dt class="text-xs text-gray-500 dark:text-dark-400 sm:text-sm">{{ t('activities.streak') }}</dt>
            <dd class="mt-1 text-xl font-semibold tracking-tight tabular-nums sm:text-2xl">{{ t('activities.days', checkin.streak) }}</dd>
          </div>
          <div>
            <dt class="text-xs text-gray-500 dark:text-dark-400 sm:text-sm">{{ t('activities.total') }}</dt>
            <dd class="mt-1 text-xl font-semibold tracking-tight tabular-nums sm:text-2xl">{{ t('activities.days', checkin.total) }}</dd>
          </div>
          <div>
            <dt class="text-xs text-gray-500 dark:text-dark-400 sm:text-sm">{{ t('activities.week') }}</dt>
            <dd class="mt-1 text-xl font-semibold tracking-tight tabular-nums text-primary-600 dark:text-primary-400 sm:text-2xl">{{ rewardUSD(weeklyReward) }}</dd>
          </div>
        </dl>
        <div v-if="checkin.history?.length" class="space-y-2 border-t pt-3 lg:border-l lg:border-t-0 lg:pl-5 lg:pt-0">
          <ol :aria-label="t('activities.history')" class="grid grid-cols-7 gap-1">
            <li v-for="day in checkin.history" :key="day.date" class="min-w-0">
              <button
                type="button"
                class="flex w-full flex-col items-center gap-2 rounded-xl px-0.5 py-2.5 text-xs font-medium tabular-nums hover:bg-gray-100 dark:hover:bg-dark-700"
                :class="selected?.date === day.date ? 'bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300' : 'text-gray-500 dark:text-dark-300'"
                :aria-pressed="selected?.date === day.date"
                :aria-label="dayDetail(day)"
                @click="selectedDate = day.date"
              >
                <span v-if="day.date === date">{{ t('common.today') }}</span>
                <span v-else class="whitespace-nowrap"><span class="max-[360px]:hidden">{{ day.date.slice(5, 7) }}/</span>{{ day.date.slice(-2) }}</span>
                <span class="flex h-7 w-7 items-center justify-center rounded-full" :class="dayColor(day)">
                  <Icon v-if="day.done" :name="day.counted ? 'check' : 'gift'" size="sm" :stroke-width="2" />
                  <span v-else aria-hidden="true" class="h-1.5 w-1.5 rounded-full bg-current"></span>
                </span>
              </button>
            </li>
          </ol>
          <p v-if="selected" aria-live="polite" class="text-xs text-gray-500 dark:text-dark-400">{{ dayDetail(selected) }}</p>
        </div>
      </div>
    </section>

    <div v-if="checkin.enabled" class="grid items-start gap-5" :class="{ 'lg:grid-cols-2': hasMilestones && hasRules }">
      <section v-if="hasRules" class="card card-body space-y-5">
        <CheckinConditions
          v-if="checkin.participation?.groups?.length"
          :rules="checkin.participation"
          :title="t('activities.participation')"
        />
        <p v-else-if="!checkin.done && !checkin.eligible" class="whitespace-pre-line text-sm text-amber-700 dark:text-amber-300">
          {{ checkin.reason || t('activities.ineligible') }}
        </p>
        <CheckinConditions
          v-if="checkin.counting?.groups?.length"
          :rules="checkin.counting"
          :title="t('activities.counting')"
        />
        <details v-if="tiers.length" :open="!checkin.done && tiers.length === 1" class="space-y-3 text-sm">
          <summary class="cursor-pointer font-semibold">
            {{ t('activities.rewardTiers') }}
            <span v-if="!checkin.done" class="badge badge-primary ml-2">{{ t('activities.currentTier', { tier: tierName(matchedTier) }) }}</span>
          </summary>
          <p class="leading-6 text-gray-600 dark:text-dark-300">
            {{ t('activities.tierRule') }}
            <span v-if="checkin.done">{{ t('activities.tierAfterCheckin') }}</span>
          </p>
          <CheckinConditions
            v-for="(tier, index) in tiers"
            :key="index"
            :rules="tier.eligibility"
            :title="tierName(index) + ' · ' + rewardRange(tier.min_amount, tier.max_amount)"
            :aria-current="!checkin.done && tier.matched ? 'true' : undefined"
            class="rounded-xl border p-3 aria-[current=true]:border-primary-500"
          />
          <p
            :aria-current="!checkin.done && matchedTier === -1 ? 'true' : undefined"
            class="rounded-xl border p-3 font-semibold aria-[current=true]:border-primary-500"
          >
            {{ t('activities.defaultTier') }} · {{ rewardRange(checkin.default_min_amount ?? 0, checkin.default_max_amount ?? 0) }}
          </p>
        </details>
        <details v-if="checkin.rule" class="text-sm">
          <summary class="cursor-pointer font-medium text-primary-600 dark:text-primary-400">{{ t('activities.rules') }}</summary>
          <p class="mt-3 whitespace-pre-line leading-6 text-gray-600 dark:text-dark-300">{{ checkin.rule }}</p>
        </details>
      </section>

      <section v-if="hasMilestones" class="card card-body">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 class="flex items-center gap-2 font-semibold">
            <Icon name="gift" class="text-primary-600 dark:text-primary-400" />
            {{ t('activities.milestones') }}
          </h2>
          <button v-if="checkin.milestones?.length" type="button" class="btn btn-secondary btn-sm" :disabled="busy" data-testid="claim" @click="emit('claim')">
            <LoadingSpinner v-if="claiming" size="sm" />
            {{ t('activities.claim') }}
          </button>
        </div>
        <div v-if="checkin.streak_reward && checkin.streak_days" class="mt-4 space-y-2 text-sm">
          <p>{{ t('activities.streakReward', { days: checkin.streak_days, reward: checkin.streak_reward }) }}</p>
          <div class="progress">
            <div class="progress-bar rounded-full" :style="{ width: (100 * streakProgress / checkin.streak_days) + '%' }"></div>
          </div>
          <p class="text-xs text-gray-600 dark:text-dark-300">
            {{ streakProgress === checkin.streak_days ? t('activities.eligible') : t('activities.nextStreak', { count: checkin.streak_days - streakProgress }) }}
          </p>
        </div>
        <ActivityTasks v-if="checkin.milestones?.length" :tasks="checkin.milestones" />
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Activities } from '@/api/activities'
import Icon from '@/components/icons/Icon.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { requestConfirmation } from '@/composables/useDialogRequest'
import ActivityTasks from './ActivityTasks.vue'
import CheckinConditions from './CheckinConditions.vue'
import { rewardUSD } from './format'

type Day = Activities['checkin']['history'][number]
const props = defineProps<{
  date: string
  checkin: Activities['checkin']
  busy: boolean
  submitting: boolean
  claiming: boolean
}>()
const emit = defineEmits<{ checkin: []; claim: [] }>()
const { t, locale } = useI18n()
const canCheckin = computed(() => props.checkin.enabled && props.checkin.eligible && !props.checkin.done)
const tiers = computed(() => props.checkin.reward_tiers ?? [])
const matchedTier = computed(() => tiers.value.findIndex(tier => tier.matched))
const hasMilestones = computed(() => Boolean(props.checkin.streak_reward || props.checkin.milestones?.length))
const hasRules = computed(() => Boolean(
  tiers.value.length || props.checkin.rule || props.checkin.participation?.groups?.length || props.checkin.counting?.groups?.length ||
  (!props.checkin.done && !props.checkin.eligible)
))
const month = computed(() => new Date(props.date + 'T00:00:00Z').toLocaleString(locale.value, { month: 'short', timeZone: 'UTC' }))
const weeklyReward = computed(() => props.checkin.history.reduce((total, day) => total + day.amount, 0))
const selectedDate = ref('')
const today = computed(() => props.checkin.history?.find(d => d.date === props.date))
const selected = computed(() => props.checkin.history?.find(d => d.date === selectedDate.value) ?? today.value)
const status = computed(() => {
  if (props.checkin.done) return t('activities.done')
  if (!props.checkin.enabled) return t('activities.inactive')
  return t(props.checkin.eligible ? 'activities.ready' : 'activities.ineligible')
})
const description = computed(() => {
  if (!props.checkin.enabled) return t('activities.closed')
  if (props.checkin.done) {
    if (!props.checkin.counting_eligible) return t('activities.notCounted')
    if (today.value?.amount) return t('activities.received', { amount: rewardUSD(today.value.amount) })
    return t('activities.comeBack')
  }
  return t(props.checkin.eligible ? 'activities.once' : 'activities.completeFirst')
})
const reward = computed(() => {
  const { min_amount, max_amount, coupon_quantity } = props.checkin
  // The current tier can change after today's reward has been paid.
  if (props.checkin.done && tiers.value.length) return ''
  return [
    max_amount > 0 || tiers.value.length ? rewardRange(min_amount, max_amount) : '',
    coupon_quantity ? t('activities.coupons', { count: coupon_quantity }) : '',
  ].filter(Boolean).join(' · ')
})
const streakProgress = computed(() => {
  const { streak, streak_days, done } = props.checkin
  if (streak > 0 && done && streak % streak_days === 0) return streak_days
  return streak % streak_days
})

function rewardRange(min: number, max: number) {
  return min === max ? rewardUSD(min) : rewardUSD(min) + ' – ' + rewardUSD(max)
}

function tierName(index: number) {
  return index < 0 ? t('activities.defaultTier') : t('activities.rewardTier', { number: index + 1 })
}

function dayDetail(day: Day) {
  const state = day.done
    ? t(day.counted ? 'activities.counted' : 'activities.uncredited')
    : t(day.date === props.date ? 'activities.waiting' : 'activities.missed')
  return [day.date, state, day.amount > 0 ? '+' + rewardUSD(day.amount) : ''].filter(Boolean).join(' · ')
}

function dayColor(day: Day) {
  if (day.done) return day.counted ? 'bg-primary-500 text-white' : 'bg-amber-100 text-amber-800'
  return day.date === props.date
    ? 'border border-dashed border-primary-500 text-primary-600 dark:text-primary-400'
    : 'bg-gray-100 text-gray-400 dark:bg-dark-700'
}

async function confirmCheckin() {
  if (!props.checkin.counting_eligible && !await requestConfirmation(t('activities.countWarning'), {
    title: t('activities.checkin'), confirmText: t('activities.continueCheckin'),
  })) return
  if (canCheckin.value && !props.busy) emit('checkin')
}
</script>
