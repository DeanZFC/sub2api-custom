<template>
  <section class="space-y-3 text-xs text-gray-600 dark:text-gray-300" data-testid="channel-tag-quality">
    <div class="flex flex-wrap items-center gap-2">
      <DateRangePicker
        :start-date="range.startDate" :end-date="range.endDate"
        :preset-values="['today', '7days', '30days']" @change="changeRange"
      />
      <label class="flex min-w-0 items-center gap-2">
        <span class="shrink-0">{{ tr('model') }}</span>
        <select v-model="model" class="input w-auto max-w-60 py-2" data-quality-model @change="load">
          <option value="">{{ t('admin.usage.allModels') }}</option>
          <option v-for="name in models" :key="name" :value="name">{{ name }}</option>
        </select>
      </label>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="load">{{ t('common.refresh') }}</button>
      <div class="flex flex-wrap rounded-lg bg-gray-100 p-1 dark:bg-dark-900 sm:ml-auto">
        <button
          v-for="scope in ['matched', 'all']" :key="scope" type="button" :data-quality-scope="scope"
          class="rounded-md px-3 py-1.5 font-medium"
          :class="mode === scope ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-700 dark:text-primary-300' : ''"
          :aria-pressed="mode === scope" @click="manualMode = scope"
        >{{ tr(scope) }}</button>
      </div>
    </div>
    <p class="leading-5 text-gray-500 dark:text-gray-400">{{ tr('scope') }}</p>
    <p v-if="invalidRange" role="alert" class="text-rose-600 dark:text-rose-400">{{ tr('invalidRange') }}</p>
    <div v-if="loading || failed" class="flex h-44 items-center justify-center gap-2">
      <LoadingSpinner v-if="loading" />
      <template v-else>
        <span role="alert">{{ tr('failed') }}</span>
        <button type="button" class="text-primary-600 dark:text-primary-400" @click="load">{{ t('common.retry') }}</button>
      </template>
    </div>
    <template v-else-if="report">
      <p v-if="report.unattributed" class="text-amber-700 dark:text-amber-300">{{ tr('unattributed', { count: report.unattributed }) }}</p>
      <p v-if="!manualMode && fallbackToAll" class="text-primary-700 dark:text-primary-300">{{ tr('fallback') }}</p>
      <p v-if="!items.length" class="py-12 text-center">{{ tr('empty') }}</p>
      <template v-else>
        <div class="max-h-96 overflow-auto rounded-lg border border-gray-100 dark:border-dark-700" tabindex="0">
          <table class="w-full whitespace-nowrap text-right tabular-nums" :aria-label="tr('title')">
            <thead class="sticky top-0 z-10 bg-gray-50 dark:bg-dark-800">
              <tr>
                <th class="text-left">{{ t('admin.usage.channelTags.label') }}</th>
                <th>{{ tr('accounts') }}</th>
                <th v-for="key in metrics" :key="key">{{ tr(key) }}</th>
              </tr>
            </thead>
            <tbody>
              <template v-for="{ row, rates } in rows" :key="row.channel_tag_id + '-' + (row.account_id ?? 'tag')">
                <tr class="border-t border-gray-100 dark:border-dark-700" :class="{ 'bg-gray-50 dark:bg-dark-900/40': row.account_id != null }">
                  <th scope="row" class="text-left font-medium" :class="row.account_id != null ? 'bg-gray-50 dark:bg-dark-900' : 'bg-white dark:bg-dark-800'">
                    <button
                      v-if="row.account_id == null" type="button" :data-quality-tag="row.channel_tag_id"
                      :aria-expanded="expanded === row.channel_tag_id"
                      class="flex items-center gap-1.5 text-primary-600 dark:text-primary-400" @click="toggle(row.channel_tag_id)"
                    >
                      <Icon :name="expanded === row.channel_tag_id ? 'chevronDown' : 'chevronRight'" size="sm" />
                      <span class="h-2 w-2 rounded-full" :style="{ backgroundColor: tags.get(row.channel_tag_id)?.color || '#94a3b8' }" />
                      <span class="max-w-[28vw] truncate sm:max-w-48" :title="tagName(row.channel_tag_id)">{{ tagName(row.channel_tag_id) }}</span>
                    </button>
                    <div v-else class="flex flex-col pl-5 sm:flex-row sm:gap-1">
                      <span class="max-w-[28vw] truncate sm:max-w-48" :title="row.account_name">{{ row.account_name }}</span>
                      <span class="text-gray-500 dark:text-gray-400">#{{ row.account_id }}</span>
                    </div>
                    <div v-if="matched && row.matched_batches" class="mt-0.5 pl-5 text-[11px] font-normal text-gray-500 dark:text-gray-400">
                      {{ tr('batches', { count: row.matched_batches }) }}
                    </div>
                  </th>
                  <td>{{ row.account_id == null ? row.account_count.toLocaleString() : '' }}</td>
                  <td v-for="rate in rates" :key="rate.key" :data-rate="rate.key">
                    <template v-if="rate.total">
                      <span class="font-semibold text-gray-900 dark:text-gray-100">{{ rate.text }}</span>
                      <span v-if="rate.small" class="text-amber-700 dark:text-amber-300" :title="tr('small')">*</span>
                      <div class="text-[11px] text-gray-500 dark:text-gray-400">{{ rate.fraction }}</div>
                    </template>
                    <template v-else>—</template>
                  </td>
                </tr>
                <tr v-if="row.account_id == null && expanded === row.channel_tag_id && !accounts.length">
                  <td colspan="6" class="text-center">
                    <LoadingSpinner v-if="accountLoading" size="sm" />
                    <template v-else-if="accountFailed">
                      <span role="alert">{{ tr('failed') }}</span>
                      <button type="button" class="ml-2 text-primary-600 dark:text-primary-400" @click="loadAccounts(row.channel_tag_id)">{{ t('common.retry') }}</button>
                    </template>
                    <template v-else>{{ tr('empty') }}</template>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>
        <p class="text-gray-500 dark:text-gray-400">
          <span class="mr-2 text-amber-700 dark:text-amber-300">* {{ tr('small') }}</span>
          {{ tr('samples') }}
        </p>
        <div class="flex flex-wrap items-center gap-2 pt-2">
          <h4 class="mr-auto text-sm font-semibold text-gray-900 dark:text-gray-100">{{ tr('trend') }}</h4>
          <select v-model="selected" :aria-label="t('admin.usage.channelTags.label')" class="input w-auto max-w-60 py-1.5 text-xs" data-trend-tag>
            <option v-for="row in items" :key="row.channel_tag_id" :value="row.channel_tag_id">{{ tagName(row.channel_tag_id) }}</option>
          </select>
          <select v-model="metric" :aria-label="tr('metric')" class="input w-auto py-1.5 text-xs" data-trend-metric>
            <option v-for="key in metrics" :key="key" :value="key">{{ tr(key) }}</option>
          </select>
        </div>
        <ChannelTagQualityTrend
          :points="points" :label="tr(metric)" :start="range.startDate" :end="range.endDate"
          :color="tags.get(selected)?.color" :empty="matched && (metric === 'passed' || metric === 'perfect') ? tr('noMatched') : tr('empty')"
        />
      </template>
    </template>
    <p class="leading-5 text-gray-500 dark:text-gray-400">{{ tr('rules', { timezone }) }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { getChannelTagQuality, type ChannelTagQualityReport, type ChannelTagQualityRow } from '@/api/admin/usage'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateLocalInput, getBrowserTimeZone } from '@/utils/format'
import ChannelTagQualityTrend from './ChannelTagQualityTrend.vue'

const props = defineProps<{ tags: ReadonlyMap<number, { name: string; color: string }> }>()
const { t } = useI18n()
const tr = (key: string, params: Record<string, unknown> = {}) => t('admin.usage.channelQuality.' + key, params)
const tagName = (id: number) => props.tags.get(id)?.name ?? '#' + id
const timezone = getBrowserTimeZone()
const today = new Date()
const firstDay = new Date(today)
firstDay.setDate(firstDay.getDate() - 6)
const range = ref({ startDate: formatDateLocalInput(firstDay), endDate: formatDateLocalInput(today) })
const invalidRange = ref(false)
const model = ref('')
const models = computed(() => {
  const options = report.value?.models ?? []
  return model.value && !options.includes(model.value) ? [model.value, ...options] : options
})
const manualMode = ref('')
const fallbackToAll = computed(() => !items.value.some(row => row.matched_graded) && items.value.some(row => row.graded))
const mode = computed(() => manualMode.value || (fallbackToAll.value ? 'all' : 'matched'))
const matched = computed(() => mode.value === 'matched')
const report = shallowRef<ChannelTagQualityReport>()
const loading = ref(false)
const failed = ref(false)
const expanded = ref<number | null>(null)
const accounts = shallowRef<ChannelTagQualityRow[]>([])
const accountLoading = ref(false)
const accountFailed = ref(false)
const selected = ref(0)
const metrics = ['passed', 'perfect', 'deviation', 'failure'] as const
type Metric = typeof metrics[number]
const metric = ref<Metric>('passed')
const query = computed(() => ({
  start_date: range.value.startDate, end_date: range.value.endDate, timezone,
  ...(model.value && { model: model.value }),
}))
const items = computed(() => report.value?.items ?? [])

function measure(row: ChannelTagQualityRow, key: Metric) {
  const [count, total] = {
    passed: matched.value ? [row.matched_passed, row.matched_graded] : [row.passed, row.graded],
    perfect: matched.value ? [row.matched_perfect, row.matched_graded] : [row.perfect, row.graded],
    deviation: [row.fingerprint_deviated, row.fingerprint_decided],
    failure: [row.failed_requests, row.requests],
  }[key]
  const value = total ? count / total * 100 : null
  return {
    key, total, value, text: value == null ? '—' : value.toFixed(1) + '%',
    fraction: count.toLocaleString() + '/' + total.toLocaleString(), small: total > 0 && total < 3,
  }
}
const rows = computed(() => items.value
  .flatMap(row => expanded.value === row.channel_tag_id ? [row, ...accounts.value] : [row])
  .map(row => ({ row, rates: metrics.map(key => measure(row, key)) })))
const points = computed(() => (report.value?.trend ?? [])
  .filter(row => row.channel_tag_id === selected.value && row.day)
  .map(row => ({ day: row.day!, ...measure(row, metric.value) })))

let request: AbortController | undefined
let accountRequest: AbortController | undefined
function changeRange(next: { startDate: string; endDate: string }) {
  invalidRange.value = !next.startDate || !next.endDate || next.startDate > next.endDate
  if (invalidRange.value) return
  range.value = next
  void load()
}
function collapse() {
  accountRequest?.abort()
  accounts.value = []
  expanded.value = null
}
async function load() {
  request?.abort()
  collapse()
  const controller = new AbortController()
  request = controller
  loading.value = true
  failed.value = false
  try {
    const result = await getChannelTagQuality(query.value, controller.signal)
    if (controller.signal.aborted) return
    if (!report.value || !result.items.some(row => row.channel_tag_id === selected.value)) {
      selected.value = (result.items.find(row => row.matched_graded) ?? result.items[0])?.channel_tag_id ?? 0
    }
    report.value = result
  } catch {
    if (!controller.signal.aborted) failed.value = true
  } finally {
    if (!controller.signal.aborted) loading.value = false
  }
}
function toggle(id: number) {
  if (expanded.value === id) return collapse()
  selected.value = id
  void loadAccounts(id)
}
async function loadAccounts(id: number) {
  collapse()
  expanded.value = id
  const controller = new AbortController()
  accountRequest = controller
  accountLoading.value = true
  accountFailed.value = false
  try {
    const result = await getChannelTagQuality({ ...query.value, channel_tag_id: id, breakdown: 'accounts' }, controller.signal)
    if (!controller.signal.aborted) accounts.value = result.items ?? []
  } catch {
    if (!controller.signal.aborted) accountFailed.value = true
  } finally {
    if (!controller.signal.aborted) accountLoading.value = false
  }
}
onMounted(load)
onUnmounted(() => {
  request?.abort()
  accountRequest?.abort()
})
</script>

<style scoped>
th, td {
  @apply px-2 py-2 sm:px-3;
}
th:first-child {
  @apply sticky left-0 z-[1];
}
thead th:first-child {
  @apply bg-gray-50 dark:bg-dark-800;
}
</style>
