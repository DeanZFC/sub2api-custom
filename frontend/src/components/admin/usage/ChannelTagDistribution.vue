<template>
  <section ref="card" class="card scroll-mt-20 p-4" data-testid="channel-tag-distribution">
    <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
      <div>
        <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.usage.channelTags.title') }}</h3>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.usage.channelTags.hint') }}</p>
      </div>
      <div class="flex flex-wrap rounded-lg border border-gray-200 bg-gray-50 p-0.5 dark:border-dark-700 dark:bg-dark-800">
        <button
          v-for="option in metrics"
          :key="option.key"
          type="button"
          class="rounded-md px-2.5 py-1 text-xs font-medium"
          :class="metric === option.key
            ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
            : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'"
          :aria-pressed="metric === option.key"
          :data-metric="option.key"
          @click="metric = option.key"
        >{{ t(option.label) }}</button>
      </div>
    </div>
    <div v-if="loading || failed || !sorted.length" class="flex h-48 items-center justify-center gap-2 text-sm text-gray-500 dark:text-gray-400">
      <LoadingSpinner v-if="loading" />
      <template v-else-if="failed">
        {{ t('admin.usage.channelTags.failedToLoad') }}
        <button type="button" class="text-primary-600 dark:text-primary-400" @click="load(filters)">{{ t('common.retry') }}</button>
      </template>
      <template v-else>{{ t('admin.dashboard.noDataAvailable') }}</template>
    </div>
    <div v-else class="flex flex-col items-center gap-4 lg:flex-row lg:gap-6">
      <div class="relative h-48 w-48 shrink-0">
        <Doughnut v-if="total > 0" :data="chartData" :options="chartOptions" />
        <div v-else class="h-full w-full rounded-full border-[26px] border-gray-100 dark:border-dark-700" />
        <div class="pointer-events-none absolute inset-0 flex flex-col items-center justify-center">
          <span class="text-xs text-gray-500 dark:text-gray-400">{{ t(metricLabel) }}</span>
          <strong class="text-sm tabular-nums text-gray-900 dark:text-white">{{ formatValue(total) }}</strong>
        </div>
      </div>
      <div ref="scrollArea" class="max-h-80 w-full min-w-0 flex-1 overflow-auto">
        <table class="w-full whitespace-nowrap text-right text-xs tabular-nums text-gray-600 dark:text-gray-300">
          <thead class="sticky top-0 z-10 bg-white text-gray-500 dark:bg-dark-800 dark:text-gray-400">
            <tr>
              <th class="px-2 py-2 text-left">{{ t('admin.usage.channelTags.label') }}</th>
              <th class="px-2 py-2">{{ t('admin.usage.channelTags.activeAccounts') }}</th>
              <th v-for="option in metrics" :key="option.key" class="px-2 py-2">
                <button type="button" @click="metric = option.key">
                  {{ t(option.label) }}<span v-if="metric === option.key" aria-hidden="true"> ↓</span>
                </button>
              </th>
              <th class="px-2 py-2">{{ t('admin.usage.channelTags.share') }}</th>
              <th class="w-14"><span class="sr-only">{{ t('admin.usage.channelTags.details') }}</span></th>
            </tr>
          </thead>
          <tbody>
            <template v-for="row in rows" :key="row.channel_tag_id + '-' + (row.account_id ?? 'tag')">
              <tr
                class="border-t border-gray-100 dark:border-dark-700"
                :class="row.account_id != null ? 'bg-gray-50 dark:bg-dark-700/40' : ''"
              >
                <td class="px-2 py-2 text-left">
                  <button
                    v-if="row.account_id == null"
                    type="button"
                    class="flex items-center gap-1.5 font-medium text-primary-600 dark:text-primary-400"
                    :aria-expanded="expanded === row.channel_tag_id"
                    :data-tag-id="row.channel_tag_id"
                    @click="toggleAccounts(row.channel_tag_id)"
                  >
                    <Icon :name="expanded === row.channel_tag_id ? 'chevronDown' : 'chevronRight'" size="sm" />
                    <span class="h-2 w-2 shrink-0 rounded-full" :style="{ backgroundColor: tagColor(row.channel_tag_id) }" />
                    <span class="max-w-44 truncate" :title="tagName(row.channel_tag_id)">{{ tagName(row.channel_tag_id) }}</span>
                  </button>
                  <div v-else class="flex items-center gap-1 pl-6" :title="row.account_name">
                    <span class="max-w-40 truncate">{{ row.account_name }}</span>
                    <span class="text-gray-400">#{{ row.account_id }}</span>
                  </div>
                </td>
                <td class="px-2 py-2">{{ row.account_id == null ? row.account_count.toLocaleString() : '' }}</td>
                <td class="px-2 py-2">{{ row.requests.toLocaleString() }}</td>
                <td class="px-2 py-2" :title="tokenParts(row)">
                  {{ row.total_tokens.toLocaleString() }}
                  <div v-if="expanded === row.channel_tag_id" class="mt-0.5 text-[11px] text-gray-500 dark:text-gray-400">
                    {{ tokenParts(row) }}
                  </div>
                </td>
                <td class="px-2 py-2 text-green-600 dark:text-green-400">${{ formatCostFixed(row.actual_cost) }}</td>
                <td class="px-2 py-2 text-orange-600 dark:text-orange-400">${{ formatCostFixed(row.account_cost) }}</td>
                <td class="px-2 py-2 font-medium">{{ share(row[metric]) }}</td>
                <td class="px-2 py-2">
                  <button type="button" class="text-primary-600 hover:underline dark:text-primary-400" @click="emit('details', row)">
                    {{ t('admin.usage.channelTags.details') }}
                  </button>
                </td>
              </tr>
              <tr v-if="row.account_id == null && expanded === row.channel_tag_id && !accounts.length">
                <td colspan="8" class="bg-gray-50 p-3 text-center dark:bg-dark-700/40">
                  <LoadingSpinner v-if="accountsLoading" />
                  <template v-else-if="accountsFailed">
                    {{ t('admin.usage.channelTags.failedToLoad') }}
                    <button type="button" class="ml-2 text-primary-600 dark:text-primary-400" @click="loadAccounts(row.channel_tag_id)">{{ t('common.retry') }}</button>
                  </template>
                  <template v-else>{{ t('admin.dashboard.noDataAvailable') }}</template>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Chart as ChartJS, ArcElement, Tooltip, type ChartOptions } from 'chart.js'
import { Doughnut } from 'vue-chartjs'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import { getChannelTagUsage, type AdminUsageStatsParams, type ChannelTagUsage } from '@/api/admin/usage'
import { formatCompactNumber, formatCostFixed } from '@/utils/format'

ChartJS.register(ArcElement, Tooltip)

const metrics = [
  { key: 'requests', label: 'admin.usage.tokenRanking.columns.requests' },
  { key: 'total_tokens', label: 'admin.usage.tokenRanking.columns.totalTokens' },
  { key: 'actual_cost', label: 'admin.usage.channelTags.userCost' },
  { key: 'account_cost', label: 'admin.usage.channelTags.accountCost' },
] as const
type Metric = (typeof metrics)[number]['key']
export interface ChannelTagViewState {
  metric: Metric
  expanded: number | null
  scrollTop: number
  scrollLeft: number
}

const props = defineProps<{
  tags: ReadonlyMap<number, { name: string; color: string }>
}>()
const emit = defineEmits<{ details: [row: ChannelTagUsage] }>()
const { t } = useI18n()
const card = ref<HTMLElement>()
const scrollArea = ref<HTMLElement>()
const metric = ref<Metric>('account_cost')
const expanded = ref<number | null>(null)
const items = ref<ChannelTagUsage[]>([])
const accounts = ref<ChannelTagUsage[]>([])
const loading = ref(false)
const failed = ref(false)
const accountsLoading = ref(false)
const accountsFailed = ref(false)
let filters: AdminUsageStatsParams = {}
let request: AbortController | undefined
let accountRequest: AbortController | undefined

const tagName = (id: number) => props.tags.get(id)?.name ?? '#' + id
const tagColor = (id: number) => props.tags.get(id)?.color || '#94a3b8'
const metricLabel = computed(() => metrics.find(option => option.key === metric.value)!.label)
const sorted = computed(() => [...items.value].sort((a, b) => b[metric.value] - a[metric.value] || a.channel_tag_id - b.channel_tag_id))
const total = computed(() => items.value.reduce((sum, row) => sum + row[metric.value], 0))
const share = (value: number) => total.value > 0 ? (value / total.value * 100).toFixed(1) + '%' : '—'
const tokenParts = (row: ChannelTagUsage) => t('admin.usage.channelTags.tokenParts', {
  input: row.input_tokens.toLocaleString(), output: row.output_tokens.toLocaleString(), cache: row.cache_tokens.toLocaleString(),
})
const formatValue = (value: number) => metric.value === 'account_cost' || metric.value === 'actual_cost'
  ? '$' + (value < 1000 ? formatCostFixed(value) : formatCompactNumber(value))
  : formatCompactNumber(value)

const rows = computed(() => sorted.value.flatMap(tag => {
  if (expanded.value !== tag.channel_tag_id) return [tag]
  const sortedAccounts = [...accounts.value].sort((a, b) => b[metric.value] - a[metric.value])
  return [tag, ...sortedAccounts]
}))

// Only collapse small slices in the chart. The full table and denominator include every tag.
const chartData = computed(() => {
  const tagged = sorted.value.filter(row => row.channel_tag_id !== 0)
  const slices = tagged.slice(0, 8)
  const untagged = sorted.value.find(row => row.channel_tag_id === 0)
  if (untagged) slices.push(untagged)
  const labels = slices.map(row => tagName(row.channel_tag_id))
  const data = slices.map(row => row[metric.value])
  const backgroundColor = slices.map(row => tagColor(row.channel_tag_id))
  if (tagged.length > 8) {
    labels.push(t('admin.usage.channelTags.other'))
    data.push(tagged.slice(8).reduce((sum, row) => sum + row[metric.value], 0))
    backgroundColor.push('#cbd5e1')
  }
  return { labels, datasets: [{ data, backgroundColor, borderWidth: 0 }] }
})

const chartOptions: ChartOptions<'doughnut'> = {
  responsive: true,
  maintainAspectRatio: false,
  cutout: '70%',
  plugins: {
    legend: { display: false },
    tooltip: { callbacks: { label: ({ label, parsed }) => label + ' · ' + formatValue(parsed) + ' (' + share(parsed) + ')' } },
  },
}

const loadAccounts = async (id: number) => {
  accountRequest?.abort()
  const controller = new AbortController()
  accountRequest = controller
  expanded.value = id
  accounts.value = []
  accountsLoading.value = true
  accountsFailed.value = false
  try {
    const result = await getChannelTagUsage({ ...filters, channel_tag_id: id, breakdown: 'accounts' }, controller.signal)
    if (!controller.signal.aborted) accounts.value = result.items ?? []
  } catch {
    if (!controller.signal.aborted) accountsFailed.value = true
  } finally {
    if (!controller.signal.aborted) accountsLoading.value = false
  }
}

const toggleAccounts = (id: number) => {
  if (expanded.value !== id) return loadAccounts(id)
  accountRequest?.abort()
  expanded.value = null
  accounts.value = []
}

const getState = (): ChannelTagViewState => ({
  metric: metric.value,
  expanded: expanded.value,
  scrollTop: scrollArea.value?.scrollTop ?? 0,
  scrollLeft: scrollArea.value?.scrollLeft ?? 0,
})

// Triggered together with the summary cards so both see exactly the same applied filters.
const load = async (params: AdminUsageStatsParams, restore?: ChannelTagViewState) => {
  request?.abort()
  accountRequest?.abort()
  const controller = new AbortController()
  request = controller
  filters = params
  if (restore) metric.value = restore.metric
  expanded.value = null
  loading.value = true
  failed.value = false
  try {
    const result = await getChannelTagUsage(params, controller.signal)
    if (controller.signal.aborted) return
    items.value = (result.items ?? []).filter(row => row.requests > 0)
  } catch {
    if (!controller.signal.aborted) failed.value = true
    return
  } finally {
    if (!controller.signal.aborted) loading.value = false
  }
  if (restore?.expanded != null && items.value.some(row => row.channel_tag_id === restore.expanded)) {
    await loadAccounts(restore.expanded)
  }
  if (restore) {
    await nextTick()
    if (!controller.signal.aborted && scrollArea.value) {
      scrollArea.value.scrollTop = restore.scrollTop
      scrollArea.value.scrollLeft = restore.scrollLeft
    }
  }
}

onUnmounted(() => {
  request?.abort()
  accountRequest?.abort()
})
defineExpose({ load, getState, scrollToCard: () => card.value?.scrollIntoView?.({ block: 'start' }) })
</script>
