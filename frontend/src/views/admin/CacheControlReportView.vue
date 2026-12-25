<template>
  <AppLayout>
    <div class="min-w-0 space-y-4 text-sm text-gray-900 dark:text-gray-100">
      <section class="card space-y-4 p-4 sm:p-5" :aria-label="tr('scope')">
        <div class="flex flex-wrap items-center gap-3">
          <DateRangePicker
            :start-date="filters.start_date" :end-date="filters.end_date"
            :preset-values="['today', 'yesterday', '7days', '30days', 'thisMonth', 'lastMonth']"
            @change="changeRange"
          />
          <span class="text-xs text-gray-500 dark:text-gray-400">{{ filters.timezone }}</span>
          <div class="flex flex-wrap items-center gap-2 sm:ml-auto">
            <button class="btn btn-secondary btn-sm" type="button" @click="reset">{{ t('common.reset') }}</button>
            <button class="btn btn-secondary btn-sm" type="button" :disabled="loading" @click="load">
              <Icon name="refresh" size="sm" />{{ t('common.refresh') }}
            </button>
            <button class="btn btn-primary btn-sm" type="button" :disabled="!report?.days.length || exporting" @click="exportReport">
              <Icon name="download" size="sm" />{{ t('usage.exportExcel') }}
            </button>
          </div>
        </div>
        <div class="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-5">
          <div v-for="field in selectors" :key="field.key" class="min-w-0">
            <label :for="field.key" class="input-label">{{ field.title }}</label>
            <Select
              :id="field.key" v-model="filters[field.key]" :options="field.options"
              :aria-label="field.title" searchable clearable
            />
          </div>
          <div class="min-w-0">
            <label for="cache-user" class="input-label">{{ t('admin.usage.user') }}</label>
            <Select
              id="cache-user" v-model="filters.user_id" :options="userOptions" remote clearable
              :loading="searching" :aria-label="t('admin.usage.user')" :placeholder="tr('allUsers')"
              :search-placeholder="t('admin.usage.searchUserPlaceholder')"
              :empty-text="searchFailed ? tr('userFailed') : (searched ? t('common.noData') : t('admin.usage.searchUserPlaceholder'))"
              @search="findUsers"
            />
          </div>
          <div class="col-span-2 min-w-0 md:col-span-1">
            <label for="cache-billing" class="input-label">{{ t('admin.usage.billingType') }}</label>
            <Select
              id="cache-billing" v-model="filters.billing_type" :options="billingOptions"
              :aria-label="t('admin.usage.billingType')"
            />
          </div>
        </div>
        <p v-if="invalidRange" role="alert" class="text-rose-600">{{ tr('invalidRange') }}</p>
        <div class="flex flex-wrap items-start justify-between gap-3 border-t border-gray-100 pt-3 text-xs text-gray-600 dark:border-dark-700 dark:text-gray-300">
          <label class="flex cursor-pointer items-center gap-2">
            <input v-model="filters.exact_only" type="checkbox" class="rounded accent-primary-600" />
            {{ tr('exactOnly') }}
          </label>
          <details class="max-w-3xl">
            <summary class="cursor-pointer text-primary-600 dark:text-primary-400">{{ tr('calculation') }}</summary>
            <p class="mt-2 leading-5">{{ tr('rules') }}</p>
            <p class="mt-1 leading-5">{{ tr('history') }}</p>
          </details>
        </div>
      </section>

      <div v-if="loading" class="flex justify-center py-16"><LoadingSpinner /></div>
      <div v-else-if="failed" role="alert" class="card flex items-center justify-center gap-3 p-10">
        {{ tr('failed') }}
        <button type="button" class="btn btn-secondary btn-sm" @click="load">{{ t('common.retry') }}</button>
      </div>
      <template v-else-if="report">
        <div v-if="!report.days.length" class="card py-14 text-center text-gray-500 dark:text-gray-400">
          <Icon name="chartBar" size="xl" class="mx-auto mb-3" />
          {{ tr('empty') }}
        </div>
        <template v-else>
          <div class="grid grid-cols-2 gap-3 lg:grid-cols-3" data-testid="cache-summary">
            <article
              v-for="card in cards" :key="card.kind" class="card min-w-0 p-4 sm:p-5"
              :class="{ 'col-span-2 lg:col-span-1': card.kind === 'net' }"
            >
              <div class="flex items-center gap-2 font-medium text-gray-600 dark:text-gray-300">
                <span class="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg" :class="card.color">
                  <Icon :name="card.icon" size="sm" :stroke-width="2" />
                </span>
                {{ tr(card.kind) }}
              </div>
              <p class="my-2 break-all text-xl font-semibold tabular-nums tracking-tight sm:text-2xl" :data-amount="card.kind">
                {{ dollars(amount(report.summary, card.kind)) }}
              </p>
              <div class="flex flex-wrap gap-x-3 gap-y-1 text-xs tabular-nums text-gray-500 dark:text-gray-400">
                <span>{{ tr('requests', { count: number(card.requests) }) }}</span>
                <span v-if="card.tokens != null">{{ tr('tokens', { count: number(card.tokens) }) }}</span>
                <span v-else>{{ tr('cap') }} − {{ tr('floor') }}</span>
              </div>
            </article>
          </div>
          <div class="flex flex-wrap items-center gap-2 px-1 text-xs text-gray-500 dark:text-gray-400">
            <Icon name="infoCircle" size="sm" />
            <span>{{ coverage(report.summary) }}</span>
            <span v-if="!filters.exact_only && report.summary.estimated_requests" class="notice">{{ tr('includesEstimates') }}</span>
            <span v-if="report.summary.net_amount == null" class="notice">{{ tr('noAmounts') }}</span>
            <span v-else-if="report.summary.unpriced_requests || (filters.exact_only && report.summary.estimated_requests)" class="notice">{{ tr('partial') }}</span>
          </div>

          <CacheControlTrend :days="report.days" :start="filters.start_date" :end="filters.end_date" />

          <section class="card min-w-0 overflow-hidden">
            <div class="flex flex-wrap items-center justify-between gap-3 px-4 py-4 sm:px-5">
              <h2 class="font-semibold">{{ tr('detail') }}</h2>
              <div class="flex flex-wrap gap-1 rounded-lg bg-gray-100 p-1 text-xs font-medium dark:bg-dark-800">
                <button
                  v-for="tab in dimensions" :key="tab" type="button" :aria-pressed="dimension === tab"
                  :data-dimension="tab" class="rounded-md px-3 py-1.5"
                  :class="dimension === tab ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-700 dark:text-primary-300' : 'text-gray-500 dark:text-gray-400'"
                  @click="dimension = tab"
                >{{ tr(tab) }}</button>
              </div>
            </div>
            <div class="overflow-x-auto" tabindex="0">
              <table class="breakdown w-full whitespace-nowrap text-right text-xs tabular-nums sm:text-sm" :aria-label="tr(dimension)">
                <thead>
                  <tr>
                    <th v-for="header in headers(dimension)" :key="header" scope="col" class="font-medium">{{ header }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="row in visibleRows" :key="row.key" class="border-t border-gray-100 dark:border-dark-700">
                    <th scope="row" class="max-w-[40vw] truncate font-medium sm:max-w-60" :title="label(row, dimension)">{{ label(row, dimension) }}</th>
                    <td>{{ number(row.cap_requests) }}</td>
                    <td>{{ number(row.cap_tokens) }}</td>
                    <td class="text-emerald-700 dark:text-emerald-400">{{ dollars(amount(row, 'cap')) }}</td>
                    <td>{{ number(row.floor_requests) }}</td>
                    <td>{{ number(row.floor_tokens) }}</td>
                    <td class="text-amber-700 dark:text-amber-400">{{ dollars(amount(row, 'floor')) }}</td>
                    <td class="font-semibold">{{ dollars(row.net_amount) }}</td>
                    <td v-if="report.summary.estimated_requests">{{ number(row.estimated_requests) }}</td>
                    <td v-if="report.summary.unpriced_requests">{{ number(row.unpriced_requests) }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <Pagination
              v-if="rows.length > pageSize" v-model:page="page" :total="rows.length"
              :page-size="pageSize" :show-page-size-selector="false"
            />
          </section>
        </template>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  getCacheControlReport, searchUsers, type CacheControlMetrics, type CacheControlQuery,
  type CacheControlReport, type CacheControlRow, type SimpleUser
} from '@/api/admin/usage'
import CacheControlTrend from '@/components/admin/usage/CacheControlTrend.vue'
import { amount, dimensions, dollars, exactCount, requestCount, type CacheDimension } from '@/components/admin/usage/cacheControlReport'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import { useAppStore } from '@/stores/app'
import { formatDateLocalInput, getBrowserTimeZone } from '@/utils/format'

const { t, locale } = useI18n()
const app = useAppStore()
const tr = (key: string, args: Record<string, string> = {}) => t('admin.cacheReport.' + key, args)
const number = (value: number) => value.toLocaleString(locale.value)
const coverage = (s: CacheControlMetrics) => tr('coverage', {
  exact: number(exactCount(s)), estimated: number(s.estimated_requests), skipped: number(s.unpriced_requests)
})

function defaults(): CacheControlQuery {
  const today = new Date()
  const start = new Date(today)
  start.setDate(today.getDate() - 6)
  return {
    start_date: formatDateLocalInput(start), end_date: formatDateLocalInput(today), timezone: getBrowserTimeZone(),
    channel_id: null, group_id: null, model: null, user_id: null, billing_type: null, exact_only: false
  }
}
const filters = ref(defaults())
const report = shallowRef<CacheControlReport>()
const loading = ref(false)
const failed = ref(false)
const invalidRange = ref(false)
const exporting = ref(false)
const dimension = ref<CacheDimension>('days')
const page = ref(1)
const pageSize = 20
const rows = computed(() => report.value?.[dimension.value] ?? [])
const visibleRows = computed(() => rows.value.slice((page.value - 1) * pageSize, page.value * pageSize))
watch(dimension, () => { page.value = 1 })

const cards = computed(() => {
  const s = report.value?.summary
  if (!s) return []
  return [
    { kind: 'cap', requests: s.cap_requests, tokens: s.cap_tokens, icon: 'arrowUp', color: 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-400' },
    { kind: 'floor', requests: s.floor_requests, tokens: s.floor_tokens, icon: 'arrowDown', color: 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-400' },
    { kind: 'net', requests: requestCount(s), tokens: null, icon: 'calculator', color: 'bg-primary-50 text-primary-700 dark:bg-primary-500/15 dark:text-primary-400' }
  ] as const
})

function label(row: CacheControlRow, key: CacheDimension) {
  if (key === 'days' || key === 'models') return row.key
  if (row.key === '0') return tr('unassigned')
  return row.name ? row.name + ' · #' + row.key : '#' + row.key
}

// Use the identities in the report, including groups and channels no longer active.
const choices = ref<{ channels: CacheControlRow[]; groups: CacheControlRow[]; models: CacheControlRow[] }>({
  channels: [], groups: [], models: []
})
const facetFields = computed(() => [
  { key: 'channel_id', data: 'channels', title: tr('channel'), all: tr('allChannels') },
  { key: 'group_id', data: 'groups', title: t('admin.usage.group'), all: t('admin.usage.allGroups') },
  { key: 'model', data: 'models', title: tr('model'), all: t('admin.usage.allModels') }
] as const)
const selectors = computed(() => facetFields.value.map(field => ({
  ...field,
  options: [
    { value: null, label: field.all },
    ...choices.value[field.data].map(row => ({
      value: field.data === 'models' ? row.key : Number(row.key), label: label(row, field.data)
    }))
  ]
})))
const billingOptions = computed(() => [
  { value: null, label: t('admin.usage.allBillingTypes') },
  { value: 0, label: t('admin.usage.billingTypeBalance') },
  { value: 1, label: t('admin.usage.billingTypeSubscription') }
])

const users = shallowRef<SimpleUser[]>([])
const searching = ref(false)
const searched = ref(false)
const searchFailed = ref(false)
const userOptions = computed(() => users.value.map(u => ({
  value: u.id, label: u.email + ' · #' + u.id + (u.deleted ? ' (' + t('admin.usage.userDeletedBadge') + ')' : '')
})))
let searchId = 0
async function findUsers(keyword: string) {
  const id = ++searchId
  const selected = users.value.find(u => u.id === filters.value.user_id)
  users.value = selected ? [selected] : []
  searched.value = !!keyword
  searching.value = true
  searchFailed.value = false
  try {
    const matches = keyword ? await searchUsers(keyword) : []
    if (id === searchId) users.value = selected && !matches.some(u => u.id === selected.id) ? [selected, ...matches] : matches
  } catch {
    if (id === searchId) {
      users.value = selected ? [selected] : []
      searchFailed.value = true
    }
  } finally {
    if (id === searchId) searching.value = false
  }
}

function changeRange(next: { startDate: string; endDate: string }) {
  invalidRange.value = !next.startDate || !next.endDate || next.startDate > next.endDate
  if (invalidRange.value) return
  filters.value.start_date = next.startDate
  filters.value.end_date = next.endDate
}

function reset() {
  searchId++
  users.value = []
  searching.value = searched.value = searchFailed.value = invalidRange.value = false
  filters.value = defaults()
  dimension.value = 'days'
}

let request: AbortController | undefined
async function load() {
  request?.abort()
  const controller = new AbortController()
  request = controller
  report.value = undefined
  loading.value = true
  failed.value = false
  page.value = 1
  try {
    const result = await getCacheControlReport({ ...filters.value }, controller.signal)
    if (controller.signal.aborted) return
    for (const field of facetFields.value) {
      if (filters.value[field.key] == null) choices.value[field.data] = result[field.data]
    }
    report.value = result
  } catch {
    if (!controller.signal.aborted) failed.value = true
  } finally {
    if (!controller.signal.aborted) loading.value = false
  }
}
watch(filters, load, { deep: true, immediate: true })
onBeforeUnmount(() => { request?.abort(); searchId++ })

function headers(key: CacheDimension) {
  const first = { days: tr('date'), channels: tr('channel'), groups: t('admin.usage.group'), models: tr('model') }
  const result = [first[key], tr('capRequests'), tr('capTokens'), tr('cap'), tr('floorRequests'), tr('floorTokens'), tr('floor'), tr('net')]
  if (report.value?.summary.estimated_requests) result.push(tr('estimated'))
  if (report.value?.summary.unpriced_requests) result.push(tr('skipped'))
  return result
}

async function exportReport() {
  const data = report.value
  if (!data || exporting.value) return
  exporting.value = true
  const q = filters.value
  const scope = [
    [tr('range'), q.start_date, q.end_date, q.timezone, 'USD'],
    ...selectors.value.map(field => [field.title, field.options.find(o => o.value === q[field.key])?.label]),
    [t('admin.usage.user'), userOptions.value.find(u => u.value === q.user_id)?.label ?? tr('allUsers')],
    [t('admin.usage.billingType'), billingOptions.value.find(o => o.value === q.billing_type)?.label],
    [tr('exactOnly'), q.exact_only], [coverage(data.summary)]
  ]
  function values(name: string, s: CacheControlMetrics) {
    const result = [name, s.cap_requests, s.cap_tokens, amount(s, 'cap'), s.floor_requests, s.floor_tokens, amount(s, 'floor'), s.net_amount]
    if (data?.summary.estimated_requests) result.push(s.estimated_requests)
    if (data?.summary.unpriced_requests) result.push(s.unpriced_requests)
    return result
  }
  try {
    const sheets = dimensions.map(key => ({
      name: tr(key),
      rows: [headers(key), ...data[key].map(item => values(label(item, key), item)), values(t('common.total'), data.summary)]
    }))
    const filename = 'cache-control-' + q.start_date + '-' + q.end_date + '.xlsx'
    const xlsx = await import('xlsx')
    const book = xlsx.utils.book_new()
    for (const sheet of sheets) {
      const ws = xlsx.utils.aoa_to_sheet(sheet.rows)
      ws['!cols'] = sheet.rows[0].map((_, i) => ({ wch: i === 0 ? 36 : 20 }))
      xlsx.utils.book_append_sheet(book, ws, sheet.name)
    }
    xlsx.utils.book_append_sheet(book, xlsx.utils.aoa_to_sheet(scope), tr('scope'))
    xlsx.writeFile(book, filename)
  } catch {
    app.showError(t('usage.exportExcelFailed'))
  } finally {
    exporting.value = false
  }
}
</script>

<style scoped>
.notice {
  @apply rounded-md bg-amber-50 px-2 py-1 font-medium text-amber-800 dark:bg-amber-500/15 dark:text-amber-300;
}
.breakdown th, .breakdown td {
  @apply px-3 py-3 sm:px-4;
}
.breakdown thead th {
  @apply bg-gray-50 text-xs text-gray-600 dark:bg-dark-800 dark:text-gray-300;
}
.breakdown th:first-child {
  @apply sticky left-0 text-left;
}
.breakdown tbody th {
  @apply bg-white dark:bg-dark-900;
}
.breakdown tbody tr:hover, .breakdown tbody tr:hover th {
  @apply bg-gray-50 dark:bg-dark-800;
}
</style>
