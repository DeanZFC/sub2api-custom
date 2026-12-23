<template>
  <section class="space-y-5 p-4 text-sm tabular-nums sm:p-6" :aria-label="tr(kind + 'Probe')">
    <p v-if="!selected" class="py-6 text-center text-gray-500 dark:text-dark-400" :role="loadError ? 'alert' : 'status'">
      {{ tr(loadError ? 'probeLoadError' : 'noProbeHistory') }}
    </p>
    <template v-else>
      <div v-if="days.length > 1">
        <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
          <h4 class="font-semibold">{{ label('days', { count: days.length }) }}</h4>
          <div class="flex flex-wrap gap-x-3 gap-y-1 text-xs text-gray-500 dark:text-dark-400">
            <span v-for="item in legend" :key="item.name" class="inline-flex items-center gap-1.5">
              <i class="h-2 w-2 rounded-full" :class="item.color" />{{ label(item.name) }}
            </span>
          </div>
        </div>
        <div ref="timeline" class="flex gap-1 overflow-x-auto py-1" role="group" :aria-label="label('selectDay')">
          <button
            v-for="day in days" :key="day.date" type="button"
            class="flex min-w-[3.25rem] max-w-24 flex-1 flex-col items-center gap-2 rounded-lg border px-1 py-2 text-xs transition-colors focus-visible:outline-offset-[-2px]"
            :class="day === selected
              ? 'border-primary-400 bg-primary-50 font-semibold text-primary-700 dark:bg-primary-950 dark:text-primary-200'
              : 'border-transparent text-gray-500 hover:bg-gray-50 dark:text-dark-400 dark:hover:bg-dark-800'"
            :aria-label="day.description" :title="day.description" :aria-pressed="day === selected"
            @click="selectedDate = day.date"
          >
            <span v-if="day.total" aria-hidden="true" class="flex h-14 w-6 flex-col-reverse overflow-hidden rounded-md sm:w-8">
              <span v-for="part in day.parts" :key="part.name" :class="part.color" :style="{ height: part.share + '%' }" />
            </span>
            <span v-else class="grid h-14 w-6 place-items-center rounded-md border border-dashed sm:w-8" aria-hidden="true">
              <Icon name="lock" size="xs" />
            </span>
            <time :datetime="day.date">{{ day.date.slice(5).replace('-', '/') }}</time>
          </button>
        </div>
      </div>

      <article aria-live="polite" class="space-y-4">
        <header class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex min-w-0 flex-wrap items-center gap-2">
            <h4 class="text-base font-semibold"><time :datetime="selected.date">{{ selected.date }}</time></h4>
            <span class="rounded-full px-2.5 py-1 text-xs font-medium" :class="badges[selected.status]">
              {{ tr('probeStates.' + kind + '.' + selected.status) }}
            </span>
            <span class="break-all text-xs text-gray-500 dark:text-dark-400">{{ model || t('channelMonitorV2.cards.allModels') }}</span>
          </div>
          <div v-if="selected.total" class="flex flex-wrap items-center gap-x-1.5 gap-y-1 text-xs text-gray-500 dark:text-dark-400">
            <Icon name="clock" size="xs" />
            {{ label('localTime') }}
            <time :datetime="selected.probe.started_at">{{ localTime(selected.probe.started_at) }}</time>
            –
            <time :datetime="selected.probe.finished_at">{{ localTime(selected.probe.finished_at) }}</time>
          </div>
        </header>

        <div v-if="!selected.total" class="flex items-start gap-3 rounded-2xl bg-gray-50 p-5 leading-6 text-gray-600 dark:bg-dark-800 dark:text-dark-300">
          <Icon name="lock" size="sm" class="mt-1 shrink-0" />
          {{ tr('probePrivacy') }}
        </div>
        <div v-else class="grid gap-4 lg:grid-cols-2">
          <section class="probe-card">
            <h5 class="font-semibold">{{ label('distribution') }}</h5>
            <p class="sr-only">{{ selected.description }}</p>
            <div class="flex flex-1 flex-wrap items-center justify-center gap-4 sm:gap-8 sm:py-3">
              <div class="relative grid h-24 w-24 shrink-0 place-items-center sm:h-36 sm:w-36">
                <svg class="absolute inset-0 h-full w-full -rotate-90" viewBox="0 0 100 100" aria-hidden="true">
                  <circle
                    v-for="part in selected.parts" :key="part.name"
                    cx="50" cy="50" r="43" fill="none" stroke-width="10" pathLength="100"
                    :class="part.stroke" :stroke-dasharray="part.share + ' 100'" :stroke-dashoffset="-part.offset"
                  />
                </svg>
                <div class="text-center">
                  <strong class="block text-xl sm:text-2xl">{{ selected.total }}</strong>
                  <span class="block max-w-16 text-[11px] leading-tight text-gray-500 dark:text-dark-400 sm:max-w-none sm:text-xs">{{ label('accounts') }}</span>
                </div>
              </div>
              <dl class="min-w-[10rem] flex-1 space-y-3 sm:space-y-4">
                <div v-for="part in selected.parts" :key="part.name" class="flex flex-wrap items-center justify-between gap-x-2">
                  <dt class="flex items-center gap-2">
                    <i class="h-2.5 w-2.5 shrink-0 rounded-full" :class="part.color" />{{ label(part.name) }}
                  </dt>
                  <dd class="flex items-baseline gap-2">
                    <strong>{{ part.count }}</strong>
                    <span class="w-14 text-right text-xs text-gray-500 dark:text-dark-400">{{ percent(part.share) }}</span>
                  </dd>
                </div>
              </dl>
            </div>
          </section>

          <section class="probe-card">
            <div class="flex flex-wrap items-baseline justify-between gap-2">
              <h5 class="font-semibold">{{ label(isFingerprint ? 'normalResults' : 'accuracy') }}</h5>
              <p v-if="grades" class="text-xs text-gray-500 dark:text-dark-400">
                {{ label('graded', { count: grades.graded_count, perfect: grades.perfect_count }) }}
              </p>
            </div>
            <div v-if="measures.length" class="flex flex-1 flex-col justify-center gap-4">
              <div v-for="measure in measures" :key="measure.name" :data-measure="measure.name">
                <div class="mb-1.5 flex flex-wrap items-baseline gap-x-2">
                  <span class="mr-auto">{{ label(measure.name) }}</span>
                  <span class="text-xs text-gray-500 dark:text-dark-400">{{ measure.count }}/{{ measure.total }}</span>
                  <strong class="min-w-14 text-right">{{ percent(measure.share) }}</strong>
                </div>
                <div class="h-2 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700" aria-hidden="true">
                  <div class="h-full rounded-full" :class="measure.color" :style="{ width: measure.share + '%' }" />
                </div>
              </div>
              <p v-if="isFingerprint" class="text-xs leading-5 text-gray-500 dark:text-dark-400">{{ label('matchHint') }}</p>
            </div>
            <p v-else class="my-auto py-5 text-gray-500 dark:text-dark-400">
              {{ label(!isFingerprint ? 'noGrades' : selected.probe.pass_count ? 'noEvidence' : 'noNormal') }}
            </p>
          </section>
        </div>
      </article>

      <aside class="space-y-3 rounded-2xl bg-gray-50 p-4 leading-5 dark:bg-dark-800 sm:p-5">
        <h5 class="font-semibold">{{ label(kind + 'Rules') }}</h5>
        <dl class="grid gap-4 md:grid-cols-3">
          <div v-for="item in topics" :key="item.name">
            <dt class="flex items-center gap-1.5 font-medium">
              <Icon :name="item.icon" size="sm" class="shrink-0 text-primary-600 dark:text-primary-300" aria-hidden="true" />
              {{ label(item.name) }}
            </dt>
            <dd class="mt-1 text-xs text-gray-600 dark:text-dark-300">{{ label(item.name + 'Help') }}</dd>
          </div>
        </dl>
        <p class="border-t pt-3 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ label(kind + 'Scope') }}</p>
      </aside>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { IntelligenceProbe } from '@/api/intelligence'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{
  probes: IntelligenceProbe[]
  kind: IntelligenceProbe['kind']
  model?: string
  loadError?: boolean
}>()
const { t, locale } = useI18n()
const tr = (key: string, params: Record<string, unknown> = {}) => t('channelMonitorV2.intelligence.' + key, params)
const label = (key: string, params?: Record<string, unknown>) => tr('probeHistory.' + key, params)
const isFingerprint = computed(() => props.kind === 'fingerprint')
const topics = computed(() => isFingerprint.value ? [
  { name: 'sampling', icon: 'chat' },
  { name: 'comparison', icon: 'database' },
  { name: 'threshold', icon: 'shield' },
] as const : [
  { name: 'candy', icon: 'calculator' },
  { name: 'state', icon: 'swap' },
  { name: 'instructions', icon: 'clipboard' },
] as const)
const badges = {
  pass: 'bg-emerald-100 text-emerald-800 dark:bg-emerald-900/40 dark:text-emerald-200',
  fail: 'bg-red-100 text-red-800 dark:bg-red-900/40 dark:text-red-200',
  unknown: 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-dark-200',
}
const legend = computed(() => [
  { key: 'pass_count', name: isFingerprint.value ? 'normal' : 'passed', color: 'bg-emerald-500', stroke: 'stroke-emerald-500' },
  { key: 'fail_count', name: isFingerprint.value ? 'deviation' : 'failed', color: 'bg-rose-500', stroke: 'stroke-rose-500' },
  { key: 'unknown_count', name: 'unknown', color: 'bg-slate-300 dark:bg-slate-500', stroke: 'stroke-slate-300 dark:stroke-slate-500' },
] as const)
const percentFormat = computed(() => new Intl.NumberFormat(locale.value, { maximumFractionDigits: 1, style: 'percent' }))
const percent = (value: number) => percentFormat.value.format(value / 100)
const selectedDate = ref<string>()
const timeline = ref<HTMLElement>()

// The API returns one row per reporting day, newest first. Keep the day
// selected across refreshes even if its latest observation time changes.
const days = computed(() => props.probes.slice().reverse().map(probe => {
  const date = probe.day || probe.finished_at.slice(0, 10)
  const total = probe.pass_count + probe.fail_count + probe.unknown_count
  if (total < 3) return { probe, date, status: 'unknown' as const, total: 0, parts: [], description: date + ' · ' + label('privateDay') }
  let offset = 0
  const parts = legend.value.map(item => {
    const count = probe[item.key]
    const part = { ...item, count, share: 100 * count / total, offset }
    offset += part.share
    return part
  })
  const description = date + ' · ' + tr('probeSummary.' + probe.kind, {
    passed: probe.pass_count, failed: probe.fail_count, unknown: probe.unknown_count,
  })
  return { probe, date, status: probe.status, total, parts, description }
}))
const selected = computed(() => days.value.find(day => day.date === selectedDate.value) ?? days.value[days.value.length - 1])
watch(() => selected.value?.date, async () => {
  // Wait for the parent dialog to open before measuring the scroll area.
  await nextTick()
  timeline.value?.querySelector('[aria-pressed="true"]')?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })
}, { immediate: true })

function localTime(stamp: string) {
  const time = new Date(stamp)
  const date = [time.getFullYear(), time.getMonth() + 1, time.getDate()].map(n => String(n).padStart(2, '0')).join('-')
  return date === selected.value.date ? time.toLocaleTimeString(locale.value) : time.toLocaleString(locale.value)
}

const grades = computed(() => {
  const result = selected.value?.probe.capability
  return !isFingerprint.value && result && result.graded_count >= 3 ? result : undefined
})
function measure(name: string, count: number, total: number, color = 'bg-primary-500') {
  return { name, count, total, color, share: 100 * count / total }
}
const measures = computed(() => {
  const { fingerprint, pass_count: normal } = selected.value.probe
  if (isFingerprint.value && normal && fingerprint) {
    return [
      measure('matched', fingerprint.matched_count, normal, 'bg-emerald-500'),
      measure('inconclusive', fingerprint.inconclusive_count, normal, 'bg-amber-400'),
    ]
  }
  const result = grades.value
  if (!result) return []
  return [
    measure('candy', result.candy_correct, result.graded_count),
    measure('state', result.state_correct, result.graded_count),
    measure('instructions', result.instructions_correct, result.graded_count),
  ]
})
</script>

<style scoped>
.probe-card {
  @apply flex min-w-0 flex-col gap-4 rounded-2xl border bg-white p-4 shadow-card dark:bg-dark-900 dark:shadow-none sm:gap-5 sm:p-5;
}
</style>
