<template>
  <section class="space-y-5 p-4 text-sm tabular-nums sm:p-6" :aria-label="tr(kind + 'Probe')">
    <p v-if="!entries.length" class="py-6 text-center text-gray-500 dark:text-dark-400" role="status">
      {{ tr('noProbeHistory') }}
    </p>
    <template v-else>
      <div v-if="days.length > 1" ref="timeline" class="flex gap-1 overflow-x-auto py-1" role="group" :aria-label="label('selectDay')">
        <button
          v-for="day in days" :key="day.day" type="button"
          class="flex min-w-14 max-w-24 flex-1 flex-col items-center gap-1.5 rounded-lg border px-1 py-2 text-xs transition-colors focus-visible:outline-offset-[-2px]"
          :class="day === selected
            ? 'border-primary-400 bg-primary-50 font-semibold text-primary-700 dark:bg-primary-950 dark:text-primary-200'
            : 'border-transparent text-gray-500 hover:bg-gray-50 dark:text-dark-400 dark:hover:bg-dark-800'"
          :aria-label="description(day)" :title="description(day)" :aria-pressed="day === selected"
          @click="selectedDate = day.day"
        >
          <time :datetime="day.day">{{ day.day.slice(5).replace('-', '/') }}</time>
          <span class="flex gap-1" aria-hidden="true">
            <i v-for="sample in day.samples" :key="sample.model" class="h-1.5 w-3 rounded-full" :class="colors[sample.status]" />
          </span>
        </button>
      </div>

      <article
        v-for="({ probe, round }, index) in entries" :key="round?.id ?? probe?.day"
        :data-testid="round ? 'intelligence-round-row' : undefined" :data-round-id="round?.id"
        :aria-live="round ? undefined : 'polite'" :class="{ 'border-t pt-5': index > 0 }"
      >
        <template v-if="round">
          <p v-if="index === 0" class="mb-4 text-xs leading-5 text-gray-500 dark:text-dark-400">{{ label('sampleHint') }}</p>
          <IntelligenceRoundHeader :round="round" clock />
        </template>
        <header v-else-if="probe" class="mb-4 flex flex-wrap items-baseline gap-x-3 gap-y-1">
          <h4 class="text-base font-semibold"><time :datetime="probe.day">{{ probe.day }}</time></h4>
          <p class="text-xs text-gray-500 dark:text-dark-400">{{ label('sampleHint') }}</p>
        </header>
        <p v-if="!probe" class="text-sm text-gray-500 dark:text-dark-400">{{ tr('noTypeResult') }}</p>
        <div v-else class="grid grid-cols-1 items-start gap-4" :class="{ 'lg:grid-cols-2': probe.samples.length > 1 }">
          <section
            v-for="sample in probe.samples" :key="sample.model"
            class="min-w-0 space-y-4 rounded-2xl border bg-white p-4 shadow-card dark:bg-dark-900 dark:shadow-none sm:p-5"
            data-testid="intelligence-probe-sample"
          >
            <div class="flex flex-wrap items-center gap-2">
              <h5 class="break-all text-base font-semibold">{{ sample.model }}</h5>
              <span class="rounded-full px-2.5 py-1 text-xs font-medium" :class="badges[sample.status]">
                {{ state(sample.status) }}
              </span>
              <div class="flex flex-wrap items-center gap-x-1.5 gap-y-1 text-xs text-gray-500 dark:text-dark-400 sm:ml-auto">
                <Icon name="clock" size="xs" aria-hidden="true" />
                {{ label('localTime') }}
                <time :datetime="sample.started_at">{{ localTime(sample.started_at, probe.day) }}</time>
                –
                <time :datetime="sample.finished_at">{{ localTime(sample.finished_at, probe.day) }}</time>
              </div>
            </div>
            <template v-if="isFingerprint && sample.fingerprint">
              <dl class="grid grid-cols-3 gap-2 rounded-xl bg-gray-50 px-3 py-4 dark:bg-dark-800 sm:px-5">
                <div>
                  <dt class="probe-caption">{{ label('conclusion') }}</dt>
                  <dd class="mt-1 font-semibold sm:text-base">{{ label(sample.fingerprint.conclusion) }}</dd>
                </div>
                <div>
                  <dt class="probe-caption">{{ label('used') }}</dt>
                  <dd class="mt-1 font-semibold sm:text-base">
                    {{ sample.fingerprint.used == null ? '—' : label('replies', { count: sample.fingerprint.used }) }}
                  </dd>
                </div>
                <div>
                  <dt class="probe-caption">{{ label('confidence') }}</dt>
                  <dd class="mt-1 font-semibold sm:text-base">{{ confidence(sample.fingerprint.confidence) }}</dd>
                </div>
              </dl>
              <p v-if="sample.fingerprint.conclusion === 'inconclusive'" class="probe-caption">{{ label(inconclusiveHint(sample.fingerprint)) }}</p>
              <table v-if="sample.fingerprint.sequences?.length" class="w-full text-right text-xs sm:text-sm">
                <caption class="sr-only">{{ label('sampling') }}</caption>
                <thead class="text-gray-500 dark:text-dark-400">
                  <tr>
                    <th scope="col" class="text-left">{{ label('sequence') }}</th>
                    <th scope="col">{{ label('expected') }}</th>
                    <th scope="col">{{ label('minimum') }}</th>
                    <th scope="col">{{ label('parsed') }}</th>
                    <th scope="col">{{ label('result') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(seq, index) in sample.fingerprint.sequences" :key="index" class="border-t">
                    <th scope="row" class="text-left">{{ label('sequenceIndex', { index: index + 1 }) }}</th>
                    <td>{{ seq.expected }}</td>
                    <td>{{ seq.minimum }}</td>
                    <td>{{ seq.parsed }}</td>
                    <td :class="seq.accepted ? good : warn">{{ label(seq.accepted ? 'accepted' : 'short') }}</td>
                  </tr>
                </tbody>
              </table>
              <p v-else class="probe-caption">{{ label('noSequences') }}</p>
            </template>
            <template v-else-if="!isFingerprint && sample.capability?.questions.length">
              <p class="font-medium">{{ label('score', { correct: sample.capability.questions.filter(q => q.verdict === 'pass').length }) }}</p>
              <div class="divide-y border-t">
                <details v-for="q in sample.capability.questions" :key="q.family" class="group py-3" :open="!!q.prompt">
                  <summary class="flex cursor-pointer list-none items-center gap-2 font-medium">
                    <Icon name="chevronRight" size="xs" class="text-gray-400 transition-transform group-open:rotate-90" aria-hidden="true" />
                    {{ label(q.family) }}
                    <span class="ml-auto text-xs" :class="q.verdict === 'pass' ? good : warn">{{ label(q.verdict === 'pass' ? 'correct' : 'incorrect') }}</span>
                  </summary>
                  <div v-if="q.prompt" class="space-y-3 pl-5 pt-2">
                    <p class="break-words leading-6 text-gray-600 dark:text-dark-300">{{ q.prompt }}</p>
                    <dl class="grid grid-cols-2 gap-3 rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
                      <div>
                        <dt class="probe-caption">{{ tr('modelAnswer') }}</dt>
                        <dd class="mt-1 break-all font-semibold">{{ q.answer ?? label('answerUnavailable') }}</dd>
                      </div>
                      <div>
                        <dt class="probe-caption">{{ tr('questionAnswer') }}</dt>
                        <dd class="mt-1 break-all font-semibold">{{ q.expected }}</dd>
                      </div>
                    </dl>
                  </div>
                  <p v-else class="probe-caption pl-5 pt-2">{{ label('noQuestion') }}</p>
                </details>
              </div>
            </template>
            <p v-else class="probe-caption">{{ label(sample.status === 'unknown' ? 'unscored' : 'noEvidence') }}</p>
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
      </aside>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { IntelligenceProbe, IntelligenceProbeSample, IntelligenceRound } from '@/api/intelligence'
import Icon from '@/components/icons/Icon.vue'
import IntelligenceRoundHeader from './IntelligenceRoundHeader.vue'

const props = defineProps<{
  probes: IntelligenceProbe[]
  rounds: IntelligenceRound[]
  kind: IntelligenceProbe['kind']
}>()
const { t, locale } = useI18n()
const tr = (key: string, params: Record<string, unknown> = {}) => t('channelMonitorV2.intelligence.' + key, params)
const label = (key: string, params?: Record<string, unknown>) => tr('probeHistory.' + key, params)
const state = (status: IntelligenceProbeSample['status']) => tr('probeStates.' + props.kind + '.' + status)
const description = (day: IntelligenceProbe) => [day.day, ...day.samples.map(s => s.model + ' · ' + state(s.status))].join(' · ')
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
const good = 'text-emerald-700 dark:text-emerald-300'
const warn = 'text-rose-700 dark:text-rose-300'
const badges = {
  pass: 'bg-emerald-100 text-emerald-800 dark:bg-emerald-900/40 dark:text-emerald-200',
  fail: 'bg-red-100 text-red-800 dark:bg-red-900/40 dark:text-red-200',
  unknown: 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-dark-200',
}
const colors = { pass: 'bg-emerald-500', fail: 'bg-rose-500', unknown: 'bg-slate-300 dark:bg-slate-500' }
const percent = computed(() => new Intl.NumberFormat(locale.value, { maximumFractionDigits: 2, style: 'percent' }))
function inconclusiveHint(result: NonNullable<IntelligenceProbeSample['fingerprint']>) {
  if (result.used != null && result.used < 3) return 'shortHint'
  if (result.confidence != null && result.confidence < 0.75) return 'confidenceHint'
  return 'matchHint'
}
function confidence(value?: number) {
  if (value == null) return '—'
  // Rounding must not turn a below-threshold observation into a match.
  const formatted = percent.value.format(value)
  return value < 0.75 && formatted === percent.value.format(0.75) ? '<' + formatted : formatted
}

const selectedDate = ref<string>()
const timeline = ref<HTMLElement>()
// Older servers and independent checks have reporting dates only. Never
// infer a round from the date, even when only one round is visible.
const days = computed(() => props.probes.filter(probe => !probe.run_id).reverse())
const selected = computed(() => days.value.find(day => day.day === selectedDate.value) ?? days.value[days.value.length - 1])
const entries = computed<{ probe?: IntelligenceProbe; round?: IntelligenceRound }[]>(() => {
  if (selected.value) return [{ probe: selected.value }]
  if (!props.probes.length) return []
  const byRun = new Map(props.probes.map(probe => [probe.run_id, probe]))
  return props.rounds.map(round => ({ round, probe: byRun.get(round.id) }))
})
watch(() => selected.value?.day, async () => {
  await nextTick()
  timeline.value?.querySelector('[aria-pressed="true"]')?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })
}, { immediate: true })

function localTime(stamp: string, day: string) {
  const time = new Date(stamp)
  const date = [time.getFullYear(), time.getMonth() + 1, time.getDate()].map(n => String(n).padStart(2, '0')).join('-')
  return date === day ? time.toLocaleTimeString(locale.value) : time.toLocaleString(locale.value)
}
</script>

<style scoped>
.probe-caption {
  @apply text-xs leading-5 text-gray-500 dark:text-dark-400;
}
th, td {
  @apply py-2 font-medium;
}
</style>
