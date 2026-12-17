<template>
  <AppLayout>
    <div class="min-w-0 space-y-4 [overflow-wrap:anywhere]">
      <div v-if="tabs.length" role="tablist" :aria-label="t('activities.title')" class="tabs flex-wrap">
        <button
          v-for="(tab, i) in tabs"
          :id="`activity-${tab.key}`"
          :key="tab.key"
          type="button"
          role="tab"
          aria-controls="activity-panel"
          :aria-selected="current === tab.key"
          :tabindex="current === tab.key ? 0 : -1"
          :aria-disabled="!!action"
          class="tab flex min-h-10 min-w-0 flex-1 items-center justify-center gap-1.5 px-1 text-xs sm:text-sm"
          :class="{
            'tab-active': current === tab.key,
            'basis-1/3 md:basis-0': tabs.length === 4,
            'basis-1/4 md:basis-0': tabs.length > 4,
          }"
          @click="selectTab(tab.key)"
          @keydown="handleTabKey($event, i)"
        >
          <Icon :name="tab.icon" size="sm" class="hidden shrink-0 sm:block" :class="{ 'text-primary-600 dark:text-primary-400': current === tab.key }" />
          {{ t(`activities.${tab.key}`) }}
        </button>
      </div>
      <div class="flex items-center justify-between gap-3 px-1">
        <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-gray-500 dark:text-dark-300 sm:text-sm">
          <time v-if="data" :datetime="data.date" class="flex items-center gap-1.5 font-medium">
            <Icon name="clock" size="sm" />
            {{ t('activities.date', { date: data.date }) }}
          </time>
          <span>{{ t('activities.sync') }}</span>
        </div>
        <button type="button" class="btn btn-secondary btn-sm shrink-0" :disabled="busy" @click="load">
          <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
          {{ t('activities.refresh') }}
        </button>
      </div>
      <div v-if="error" role="alert" class="rounded-xl bg-red-50 p-4 text-sm text-red-700 dark:bg-red-950/30 dark:text-red-300">
        {{ data ? t('activities.stale') : error }}
      </div>
      <div v-if="loading && !data" class="flex justify-center py-12"><LoadingSpinner /></div>
      <div v-if="data" id="activity-panel" role="tabpanel" :aria-labelledby="`activity-${current}`" :aria-busy="busy" tabindex="0">
        <ActivityCheckin
          v-if="current === 'checkin'"
          :date="data.date"
          :checkin="data.checkin"
          :busy="disabled"
          :submitting="action === 'checkin'"
          :claiming="action === 'claim'"
          @checkin="perform('checkin')"
          @claim="perform('claim')"
        />
        <ActivityLottery
          v-else-if="current === 'lottery'"
          ref="lotteryPanel"
          :lottery="data.lottery"
          :tasks="data.tasks"
          :recent="data.rewards.recent"
          :busy="disabled"
          :submitting="action === 'draw'"
          :retry="retryDraw"
          @tasks="selectTab('tasks')"
          @draw="perform('draw', $event)"
        />
        <section v-else class="card card-body">
          <ActivityRankings v-if="current === 'rankings'" :key="revision" />
          <ActivityRewards v-else-if="current === 'rewards'" :rewards="data.rewards" />
          <template v-else>
            <div class="mb-5 flex flex-wrap items-center justify-between gap-4 border-b pb-5">
              <h2 class="flex items-center gap-3 text-lg font-semibold">
                <span class="rounded-xl bg-primary-50 p-2.5 text-primary-600 dark:bg-primary-900/30 dark:text-primary-400">
                  <Icon :name="current === 'invite' ? 'users' : 'badge'" />
                </span>
                {{ t(`activities.${current}`) }}
              </h2>
              <button
                v-if="current === 'invite' ? data.invite.enabled && data.bound : data.tasks?.length"
                type="button"
                class="btn btn-secondary"
                :disabled="disabled"
                data-testid="claim"
                @click="perform('claim')"
              >
                <LoadingSpinner v-if="action === 'claim'" size="sm" />
                <Icon v-else name="gift" size="sm" />
                {{ t('activities.claim') }}
              </button>
            </div>
            <template v-if="current === 'invite'">
              <p v-if="!data.invite.enabled" class="text-sm text-gray-500 dark:text-dark-300">{{ t('activities.inactive') }}</p>
              <div v-else class="space-y-5 text-sm">
                <dl class="grid grid-cols-2 gap-4 rounded-xl bg-gray-50 p-4 dark:bg-dark-800 sm:grid-cols-4">
                  <div v-for="(value, label) in invitationStats" :key="label">
                    <dt class="text-gray-600 dark:text-dark-300">{{ t(`activities.${label}`) }}</dt>
                    <dd class="mt-1 text-xl font-semibold tabular-nums">{{ value }}</dd>
                  </div>
                </dl>
                <p class="whitespace-pre-line font-medium">{{ data.invite.rule }}</p>
                <p class="leading-6 text-gray-600 dark:text-dark-300">{{ t('activities.inviteHelp') }}</p>
                <RouterLink v-if="!data.bound" class="btn btn-primary" to="/profile">
                  {{ t('activities.bind') }} <Icon name="arrowRight" size="sm" />
                </RouterLink>
                <p v-else-if="!data.invite.eligible" class="text-amber-700 dark:text-amber-300">{{ t('activities.ineligible') }}</p>
              </div>
            </template>
            <template v-else-if="data.tasks?.length">
              <p class="mb-2 text-sm text-gray-600 dark:text-dark-300">{{ t('activities.claimHelp') }}</p>
              <ActivityTasks :tasks="data.tasks" />
            </template>
            <p v-else class="text-sm text-gray-500 dark:text-dark-300">{{ t('activities.emptyTasks') }}</p>
          </template>
        </section>
      </div>
      <BaseDialog :show="!!result" :title="t('activities.result')" width="narrow" @close="result = ''">
        <p role="status" class="whitespace-pre-line text-sm leading-6 [overflow-wrap:anywhere]">{{ result }}</p>
      </BaseDialog>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useEventListener } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { activitiesAPI, type Activities, type DrawRequest } from '@/api/activities'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import ActivityCheckin from '@/components/user/activities/ActivityCheckin.vue'
import ActivityLottery from '@/components/user/activities/ActivityLottery.vue'
import ActivityTasks from '@/components/user/activities/ActivityTasks.vue'
import ActivityRankings from '@/components/user/activities/ActivityRankings.vue'
import ActivityRewards from '@/components/user/activities/ActivityRewards.vue'
import { useAuthStore } from '@/stores/auth'
import { extractApiErrorMessage } from '@/utils/apiError'

const { t } = useI18n()
const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const allTabs = [
  { key: 'checkin', icon: 'calendar' },
  { key: 'lottery', icon: 'sparkles' },
  { key: 'tasks', icon: 'badge' },
  { key: 'invite', icon: 'users' },
  { key: 'rankings', icon: 'chartBar' },
  { key: 'rewards', icon: 'gift' },
] as const
type Tab = typeof allTabs[number]['key']
const data = ref<Activities>()
const tabs = computed(() => {
  const snapshot = data.value
  if (!snapshot) return []
  // Eligibility, completed tasks and remaining chances do not affect visibility.
  const visible: Record<Tab, boolean> = {
    checkin: snapshot.checkin.enabled,
    lottery: snapshot.lottery.enabled,
    tasks: snapshot.tasks.length > 0,
    invite: snapshot.invite.enabled,
    rankings: snapshot.rankings_enabled,
    rewards: true,
  }
  return allTabs.filter(tab => visible[tab.key])
})
const current = computed(() => tabs.value.find(tab => tab.key === route.query.tab)?.key ?? tabs.value[0]?.key)

// A bookmarked activity may have been switched off since the last visit.
watch([current, () => route.query.tab], ([active, requested]) => {
  if (active && requested !== undefined && active !== requested && route.path === '/activities') {
    void router.replace({ query: { ...route.query, tab: active }, hash: route.hash })
  }
})

const lotteryPanel = ref<InstanceType<typeof ActivityLottery> | null>(null)
const revision = ref(0)
const loading = ref(false)
const error = ref('')
const result = ref('')
type Action = 'checkin' | 'claim' | 'draw'
const action = ref<Action>()
const retryDraw = ref<DrawRequest | null>(null)
const busy = computed(() => loading.value || !!action.value)
const disabled = computed(() => busy.value || !!error.value)
const invitationStats = computed(() => {
  const invite = data.value?.invite
  if (!invite) return {}
  return {
    today: `${invite.today} / ${invite.daily_limit}`,
    rewarded: invite.rewarded,
    joining: invite.pending_join,
    binding: invite.pending_binding,
  }
})

async function selectTab(tab: Tab) {
  if (action.value || tab === current.value || !tabs.value.some(item => item.key === tab)) return
  await router.replace({ query: { ...route.query, tab }, hash: route.hash })
  await nextTick()
  document.getElementById(`activity-${tab}`)?.focus()
}

function handleTabKey(event: KeyboardEvent, index: number) {
  const count = tabs.value.length
  const twoRows = count > 3 && !window.matchMedia('(min-width: 768px)').matches
  const columns = Math.ceil(count / 2)
  let next: number
  switch (event.key) {
    case 'ArrowLeft': next = index - 1; break
    case 'ArrowRight': next = index + 1; break
    case 'ArrowUp':
    case 'ArrowDown':
      next = twoRows
        ? (index >= columns ? index - columns : Math.min(index + columns, count - 1))
        : index + (event.key === 'ArrowUp' ? -1 : 1)
      break
    case 'Home': next = 0; break
    case 'End': next = count - 1; break
    default: return
  }
  event.preventDefault()
  void selectTab(tabs.value[(next + count) % count].key)
}

async function load() {
  if (loading.value) return
  loading.value = true
  error.value = ''
  try {
    data.value = await activitiesAPI.overview()
    revision.value++
  } catch (e) {
    error.value = extractApiErrorMessage(e, t('activities.loadError'))
  } finally {
    loading.value = false
  }
}

async function perform(kind: Action, count = 1) {
  if (disabled.value || !data.value) return
  action.value = kind
  let draw: DrawRequest | undefined
  try {
    if (kind === 'draw') {
      // Keep the request ID until the server returns a receipt, even if the last chance was used.
      draw = retryDraw.value ?? { count, request_id: crypto.randomUUID() }
      const receipt = await activitiesAPI.draw(draw)
      retryDraw.value = null
      draw = undefined
      const last = receipt.draws?.[receipt.draws.length - 1]
      // A visual effect must never hide a confirmed draw or encourage a duplicate request.
      if (last) await lotteryPanel.value?.spin(last).catch(() => undefined)
      result.value = receipt.message
    } else {
      result.value = (await activitiesAPI[kind]()).message
    }
    void auth.refreshUser().catch(() => {})
  } catch (e) {
    if (draw) retryDraw.value = draw
    result.value = extractApiErrorMessage(e, t('activities.actionError'))
  } finally {
    await load()
    action.value = undefined
  }
}

onMounted(load)
// Returning from QQ may change the account's check-in, rewards and available draws.
useEventListener(document, 'visibilitychange', () => {
  if (!document.hidden && !busy.value) void load()
})
</script>
