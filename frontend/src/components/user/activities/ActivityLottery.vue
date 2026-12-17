<template>
  <div class="min-w-0 space-y-5">
    <div class="grid gap-5" :class="{ 'lg:grid-cols-2': lottery.enabled }">
      <section class="card flex min-w-0 flex-col overflow-hidden">
        <header class="card-header flex flex-wrap items-center justify-between gap-2">
          <h2 class="flex min-w-0 items-center gap-2 font-semibold">
            <Icon name="sparkles" class="shrink-0 text-primary-600 dark:text-primary-400" />
            {{ lottery.title || local('wheel') }}
          </h2>
          <span class="badge badge-primary tabular-nums">{{ local('available', lottery.remaining) }}</span>
        </header>
        <div v-if="lottery.enabled" class="card-body flex flex-1 flex-col justify-evenly gap-5">
          <PrizeWheel
            ref="wheel"
            :prizes="wheelPrizes"
            :guaranteed="wheelGuaranteed"
            :disabled="cannotDraw || !!retry"
            :label="actionLabel"
            :caption="count === 1 ? t('activities.draw') : '×' + count"
            @activate="draw"
          />
          <div v-if="!retry" class="mx-auto w-full max-w-sm space-y-2.5">
            <div class="flex items-stretch gap-3">
              <select v-model="count" :aria-label="t('activities.count')" :disabled="busy || !limit" class="input w-auto shrink-0">
                <option v-for="n in limit || 1" :key="n" :value="n">{{ t('activities.draws', n) }}</option>
              </select>
              <button
                type="button"
                class="btn btn-primary flex-1"
                :disabled="cannotDraw"
                data-testid="draw"
                @click="draw"
              >
                <LoadingSpinner v-if="submitting" color="white" size="sm" />
                <Icon v-else name="sparkles" size="sm" />
                {{ submitting ? local('spinning') : actionLabel }}
              </button>
            </div>
            <p v-if="!limit" class="text-[13px] text-gray-500 dark:text-dark-300">{{ t('activities.noChances') }}</p>
          </div>
          <div class="space-y-1 text-center text-xs leading-5 text-gray-500 dark:text-dark-300">
            <p>{{ local('intro') }} {{ count > 1 ? local('last') : '' }}</p>
            <p>{{ t('activities.used') }} · {{ lottery.used }}</p>
          </div>
        </div>
        <p v-else class="card-body text-sm text-gray-500 dark:text-dark-300">{{ t('activities.inactive') }}</p>
        <div v-if="retry" class="space-y-3 border-t border-gray-100 p-5 dark:border-dark-700">
          <p class="text-sm text-amber-700 dark:text-amber-300">{{ t('activities.drawUnknown') }}</p>
          <button type="button" class="btn btn-secondary" :disabled="busy" @click="emit('draw', retry.count)">
            <Icon name="refresh" size="sm" :class="{ 'animate-spin': submitting }" />
            {{ t('activities.drawAgain', { count: retry.count }) }}
          </button>
        </div>
      </section>

      <div v-if="lottery.enabled" class="min-w-0 space-y-5">
        <section v-if="nextTask || guarantee" class="card card-body space-y-5 text-sm">
          <div v-if="nextTask" class="space-y-2.5">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <h3 class="font-semibold">{{ local('next') }}</h3>
              <span class="tabular-nums text-gray-600 dark:text-dark-300">{{ nextTask.progress }}</span>
            </div>
            <div
              v-if="nextTask.percent != null"
              role="progressbar"
              :aria-label="local('next')"
              :aria-valuenow="nextTask.percent"
              class="progress"
            >
              <div class="progress-bar rounded-full" :style="{ width: nextTask.percent + '%' }" />
            </div>
            <div class="flex flex-wrap items-center justify-between gap-1.5">
              <p class="text-[13px] leading-5 text-gray-600 dark:text-dark-300">
                {{ local('earn', { name: nextTask.name, count: nextTask.chances }) }}
              </p>
              <button type="button" class="inline-flex items-center gap-1 font-medium text-primary-600 hover:underline dark:text-primary-400" :disabled="busy" @click="emit('tasks')">
                {{ local('tasks') }} <Icon name="arrowRight" size="sm" />
              </button>
            </div>
          </div>
          <div v-if="guarantee" class="space-y-2.5">
            <div class="flex items-center justify-between gap-2">
              <h3 class="flex items-center gap-2 font-semibold">{{ local('guarantee') }}</h3>
              <span class="font-medium tabular-nums">{{ guarantee.progress }} / {{ guarantee.every }}</span>
            </div>
            <div
              role="progressbar"
              :aria-label="local('guarantee')"
              :aria-valuemax="guarantee.every"
              :aria-valuenow="guarantee.progress"
              class="progress"
            >
              <div class="progress-bar rounded-full" :style="{ width: (100 * guarantee.progress / guarantee.every) + '%' }" />
            </div>
            <p class="text-[13px] leading-5 text-gray-600 dark:text-dark-300">{{ guarantee.left === 1 ? local('guaranteedNext') : local('guaranteed', guarantee) }}</p>
          </div>
        </section>
        <section class="card card-body min-w-0">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h3 class="font-semibold">{{ local('pool') }}</h3>
            <div v-if="guarantee" class="tabs">
              <button
                v-for="mode in [false, true]"
                :key="String(mode)"
                type="button"
                :aria-pressed="poolGuaranteed === mode"
                class="tab px-2.5 py-1.5 text-xs"
                :class="{ 'tab-active': poolGuaranteed === mode }"
                @click="poolGuaranteed = mode"
              >
                {{ t(mode ? 'activities.guaranteed' : 'activities.regular') }}
              </button>
            </div>
          </div>
          <p class="mb-2 mt-3 text-[13px] leading-5 text-gray-500 dark:text-dark-300">{{ local('odds') }}</p>
          <ul class="max-h-96 divide-y divide-gray-100 overflow-y-auto dark:divide-dark-700">
            <li v-for="(prize, i) in listedPrizes" :key="i" class="flex items-center gap-3 py-2 last:pb-0">
              <span class="badge badge-primary h-6 w-6 shrink-0 justify-center px-0 tabular-nums">{{ i + 1 }}</span>
              <div class="min-w-0 flex-1 sm:flex sm:flex-wrap sm:items-center sm:gap-x-3">
                <p class="text-sm font-medium">{{ prize.name }}</p>
                <p class="text-xs leading-5 text-gray-500 dark:text-dark-300">{{ prizeDetail(prize) }}</p>
              </div>
              <span class="shrink-0 text-sm font-semibold tabular-nums">{{ prize.probability_bps / 100 }}%</span>
            </li>
          </ul>
        </section>
      </div>
    </div>

    <section class="card card-body min-w-0">
      <h3 class="font-semibold">{{ local('history') }}</h3>
      <ul v-if="draws.length" class="mt-3 divide-y divide-gray-100 dark:divide-dark-700">
        <li v-for="(drawn, i) in draws" :key="i" class="flex flex-wrap items-center gap-3 pt-3 [&:not(:last-child)]:pb-3">
          <span class="rounded-full bg-primary-50 p-2 text-primary-600 dark:bg-primary-900/30 dark:text-primary-400">
            <Icon name="gift" size="sm" />
          </span>
          <div class="min-w-0 flex-1 sm:grid sm:grid-cols-2 sm:items-center sm:gap-4">
            <p class="text-sm font-medium">{{ drawn.name.replace(/^抽奖 · /, '') }}</p>
            <time class="text-xs text-gray-500 dark:text-dark-300" :datetime="drawn.created_at">
              {{ formatDateTime(drawn.created_at, beijingTime, locale) }}
            </time>
          </div>
          <span class="max-w-[45%] text-right sm:w-1/4 text-sm font-medium tabular-nums">{{ drawn.reward }}</span>
        </li>
      </ul>
      <div v-else class="flex flex-col items-center py-10 text-center">
        <span class="mb-3 rounded-full bg-primary-50 p-3 text-primary-600 dark:bg-primary-900/30 dark:text-primary-400">
          <Icon name="clock" />
        </span>
        <p class="text-sm font-medium">{{ local('empty') }}</p>
        <p class="mt-1 text-xs text-gray-500 dark:text-dark-300">{{ local('emptyHint') }}</p>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Activities, ActivityPrize, ActivityDraw, DrawRequest } from '@/api/activities'
import Icon from '@/components/icons/Icon.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { formatDateTime } from '@/utils/format'
import { rewardUSD } from './format'
import { lotteryMessages } from './lottery'
import PrizeWheel from './PrizeWheel.vue'

const props = defineProps<{
  lottery: Activities['lottery']
  tasks: Activities['tasks']
  recent: Activities['rewards']['recent']
  busy: boolean
  submitting: boolean
  retry: DrawRequest | null
}>()
const emit = defineEmits<{ draw: [count: number]; tasks: [] }>()
const { t, locale } = useI18n({ useScope: 'global' })
const { t: local } = useI18n({ useScope: 'local', messages: lotteryMessages })
const count = ref(1)
const limit = computed(() => Math.min(10, props.lottery.remaining))
watch(limit, max => { if (count.value > max) count.value = 1 })
const cannotDraw = computed(() => props.busy || count.value > limit.value || !props.lottery.enabled)
const actionLabel = computed(() => count.value === 1 ? local('start') : local('batch', { count: count.value }))
const guarantee = computed(() => {
  const { guarantee_every: every, draws_until_guarantee: left } = props.lottery
  return every > 0 && left > 0 ? { every, left, progress: every - left } : null
})
const nextTask = computed(() => (props.tasks || [])
  .filter(task => task.chances && task.chances > 0 && task.status !== 'fulfilled' && task.status !== 'pending')
  .sort((a, b) => (b.percent ?? 0) - (a.percent ?? 0))[0])
const draws = computed(() => (props.recent || []).filter(item => item.kind === 'lottery').slice(0, 6))
const beijingTime: Intl.DateTimeFormatOptions = {
  timeZone: 'Asia/Shanghai', dateStyle: 'medium', timeStyle: 'short', hour12: false,
}

const wheel = ref<InstanceType<typeof PrizeWheel> | null>(null)
const wheelGuaranteed = ref(false)
const poolGuaranteed = ref(false)
watch(() => props.lottery, () => {
  wheelGuaranteed.value = guarantee.value?.left === 1
  poolGuaranteed.value = wheelGuaranteed.value
}, { immediate: true })
const wheelPrizes = computed(() => wheelGuaranteed.value ? props.lottery.guarantee_prizes : props.lottery.prizes)
const listedPrizes = computed(() => poolGuaranteed.value ? props.lottery.guarantee_prizes : props.lottery.prizes)

function draw() {
  if (!cannotDraw.value && !props.retry) emit('draw', count.value)
}

async function spin(draw: ActivityDraw) {
  const pool = draw.is_guaranteed ? props.lottery.guarantee_prizes : props.lottery.prizes
  // A retry can return an older pool. Show the receipt directly in that case.
  if (!props.lottery.enabled || pool[draw.prize_index]?.name !== draw.name) return
  wheelGuaranteed.value = draw.is_guaranteed
  poolGuaranteed.value = draw.is_guaranteed
  await nextTick()
  await wheel.value?.spin(draw.prize_index)
}

function prizeDetail(prize: ActivityPrize) {
  return [
    prize.amount ? rewardUSD(prize.amount) : '',
    prize.chances ? t('activities.bonus', { count: prize.chances }) : '',
    prize.coupon_quantity ? t('activities.coupons', { count: prize.coupon_quantity }) : '',
  ].filter(Boolean).join(' · ') || local('noPrize')
}

defineExpose({ spin })
</script>
