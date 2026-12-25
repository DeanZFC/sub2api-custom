<template>
  <section class="card min-w-0 space-y-4 p-4 sm:p-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="font-semibold">{{ t('admin.cacheReport.trend') }}</h2>
      <div class="flex rounded-lg bg-gray-100 p-1 text-xs font-medium dark:bg-dark-800">
        <button
          v-for="unit in ['amount', 'tokens'] as const" :key="unit"
          type="button" :aria-pressed="metric === unit" :disabled="unit === 'amount' && !hasAmounts"
          class="rounded-md px-3 py-1.5 disabled:opacity-50"
          :class="metric === unit ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-700 dark:text-primary-300' : 'text-gray-500 dark:text-gray-400'"
          @click="metric = unit"
        >{{ unit === 'amount' ? t('admin.cacheReport.amounts') + ' (USD)' : 'Token' }}</button>
      </div>
    </div>
    <div class="relative h-56">
      <Bar :data="data" :options="options" role="img" :aria-label="t('admin.cacheReport.trend')" />
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Chart as ChartJS, BarElement, LinearScale, Tooltip, Legend, type ChartOptions } from 'chart.js'
import { Bar } from 'vue-chartjs'
import type { CacheControlRow } from '@/api/admin/usage'
import { formatCompactNumber } from '@/utils/format'
import { amount, dollars } from './cacheControlReport'

ChartJS.register(BarElement, LinearScale, Tooltip, Legend)
const props = defineProps<{ days: CacheControlRow[]; start: string; end: string }>()
const { t } = useI18n()
const hasAmounts = computed(() => props.days.some(row => row.net_amount != null))
const metric = ref<'amount' | 'tokens'>(hasAmounts.value ? 'amount' : 'tokens')
const isMoney = computed(() => metric.value === 'amount')
// Use calendar positions so that gaps and daylight-saving changes do not shift bars.
const dayNumber = (date: string) => Date.parse(date) / 86400000
const rows = computed(() => [...props.days].reverse())
const data = computed(() => ({
  datasets: (['cap', 'floor'] as const).map(kind => ({
    label: isMoney.value ? t('admin.cacheReport.' + kind) : t('admin.usage.' + (kind === 'cap' ? 'cacheLimitApplied' : 'cacheFloorApplied')),
    backgroundColor: kind === 'cap' ? '#10b981' : '#f59e0b',
    borderRadius: 4,
    maxBarThickness: 36,
    data: rows.value.map(row => ({
      x: dayNumber(row.key),
      y: isMoney.value ? amount(row, kind) : row[`${kind}_tokens`]
    }))
  }))
}))
const options = computed<ChartOptions<'bar'>>(() => ({
  responsive: true, maintainAspectRatio: false, animation: false,
  interaction: { mode: 'index', intersect: false },
  scales: {
    x: {
      type: 'linear', min: dayNumber(props.start) - 0.5, max: dayNumber(props.end) + 0.5,
      offset: false, grid: { display: false }, bounds: 'data',
      ticks: {
        maxRotation: 0, precision: 0, maxTicksLimit: 10, color: '#8491a3',
        callback: tick => Number.isInteger(tick) ? new Date(Number(tick) * 86400000).toISOString().slice(5, 10) : ''
      }
    },
    y: {
      beginAtZero: true, grid: { color: 'rgba(148,163,184,0.15)' },
      ticks: {
        maxTicksLimit: 6, color: '#8491a3',
        callback: tick => isMoney.value ? '$' + Number(tick).toLocaleString('en-US', { maximumFractionDigits: 8 }) : formatCompactNumber(Number(tick))
      }
    }
  },
  plugins: {
    legend: { position: 'bottom', labels: { usePointStyle: true, pointStyle: 'circle', boxHeight: 7, color: '#8491a3' } },
    tooltip: { callbacks: {
      title: items => rows.value[items[0].dataIndex].key,
      label: item => item.dataset.label + '  ' + (isMoney.value ? dollars(item.parsed.y) : item.formattedValue),
      afterBody: items => isMoney.value
        ? t('admin.cacheReport.net') + '  ' + dollars(rows.value[items[0].dataIndex].net_amount) : ''
    } }
  }
}))
</script>
