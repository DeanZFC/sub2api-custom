<template>
  <div class="relative h-44">
    <Line v-if="data.datasets[0].data.length" :data="data" :options="options" :aria-label="label" />
    <div v-else class="flex h-full items-center justify-center text-center text-gray-500 dark:text-gray-400">{{ empty }}</div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useMutationObserver } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { Chart as ChartJS, LinearScale, PointElement, LineElement, Tooltip, type ChartOptions } from 'chart.js'
import { Line } from 'vue-chartjs'

ChartJS.register(LinearScale, PointElement, LineElement, Tooltip)
const props = defineProps<{
  points: { day: string; value: number | null; text: string; fraction: string; small: boolean }[]
  start: string
  end: string
  label: string
  color?: string
  empty: string
}>()
const { t } = useI18n()
const root = document.documentElement
const dark = ref(root.classList.contains('dark'))
useMutationObserver(root, () => { dark.value = root.classList.contains('dark') }, { attributes: true, attributeFilter: ['class'] })

// Treat the server's local day labels as calendar ordinals, independent of DST.
const dayNumber = (day: string) => Date.parse(day) / 86400000
const samples = computed(() => props.points.filter(p => p.value != null).sort((a, b) => a.day.localeCompare(b.day)))
const data = computed(() => ({
  datasets: [{
    label: props.label,
    data: samples.value.map(p => ({ x: dayNumber(p.day), y: p.value! })),
    borderColor: props.color || '#3b82f6', backgroundColor: props.color || '#3b82f6',
    borderWidth: 2, pointRadius: 3, pointHitRadius: 12, clip: 5, spanGaps: 1,
  }],
}))
const options = computed<ChartOptions<'line'>>(() => {
  const color = dark.value ? '#cbd5e1' : '#475569'
  const begin = dayNumber(props.start)
  const end = dayNumber(props.end)
  return {
    responsive: true, maintainAspectRatio: false, animation: false,
    scales: {
      x: {
        type: 'linear', min: begin === end ? begin - 0.5 : begin, max: begin === end ? end + 0.5 : end,
        grid: { display: false },
        ticks: {
          color, maxRotation: 0, maxTicksLimit: 8, precision: 0,
          callback: value => Number.isInteger(value) ? new Date(Number(value) * 86400000).toISOString().slice(5, 10) : '',
        },
      },
      y: {
        min: 0, max: 100, grid: { color: dark.value ? '#374151' : '#e5e7eb' },
        ticks: { color, stepSize: 25, callback: value => value + '%' },
      },
    },
    plugins: {
      legend: { display: false },
      tooltip: { callbacks: {
        title: items => samples.value[items[0].dataIndex].day,
        label: item => {
          const p = samples.value[item.dataIndex]
          return props.label + ' · ' + p.text + ' (' + p.fraction + ')'
        },
        afterLabel: item => samples.value[item.dataIndex].small ? t('admin.usage.channelQuality.small') : '',
      } },
    },
  }
})
</script>
