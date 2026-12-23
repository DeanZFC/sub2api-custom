<template>
  <details class="mt-2 text-xs tabular-nums" data-testid="capability-comparison" @toggle="toggle">
    <summary class="cursor-pointer leading-5 text-primary-700 dark:text-primary-300">
      <span class="font-medium">{{ label('title') }}</span>
      <span class="ml-2 inline-block">{{ graded ? label('summary', { rate: rate(comparison), passed: comparison.passed, graded }) : label('noGrades') }}</span>
      <span class="ml-2 inline-block text-gray-600 dark:text-gray-300">
        {{ otherPasses ? label('others', { count: otherPasses }) : label('noOthers') }}
      </span>
    </summary>
    <div v-if="expanded" class="mt-1 space-y-2 rounded-lg bg-gray-50 p-2 leading-5 text-gray-700 dark:bg-dark-800 dark:text-gray-200">
      <p class="break-words">
        {{ label(comparison.source) }} · {{ comparison.mapped_model }} · {{ effort }}
        <span v-if="comparison.platform"> · {{ platformLabel(comparison.platform) }}</span>
        <span v-if="protocol"> · {{ protocol }}</span>
      </p>
      <div class="overflow-x-auto">
        <table class="w-full text-right">
          <thead class="text-gray-500 dark:text-gray-400">
            <tr>
              <th scope="col" class="text-left">{{ label('channel') }}</th>
              <th scope="col">{{ label('rate') }}</th>
              <th scope="col">{{ label('passed') }}</th>
              <th scope="col">{{ label('failed') }}</th>
              <th scope="col">{{ label('unknown') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-200 dark:divide-dark-700">
            <tr class="font-semibold">
              <th scope="row" class="text-left">{{ label('all') }}</th>
              <td>{{ rate(comparison) }}</td>
              <td>{{ comparison.passed }}</td>
              <td>{{ comparison.failed }}</td>
              <td>{{ comparison.unknown }}</td>
            </tr>
            <tr v-for="row in comparison.channels" :key="row.channel_tag_id ?? 0">
              <th scope="row" class="min-w-16 break-all text-left">
                {{ row.channel_tag_name || (row.channel_tag_id ? '' : label('untagged')) }}
                <span v-if="row.channel_tag_id" class="whitespace-nowrap text-gray-500 dark:text-gray-400">#{{ row.channel_tag_id }}</span>
              </th>
              <td>{{ rate(row) }}</td>
              <td>{{ row.passed }}</td>
              <td>{{ row.failed }}</td>
              <td>{{ row.unknown }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-if="!otherPasses">{{ label('noReference') }}</p>
      <p class="text-gray-500 dark:text-gray-400">{{ label('scope') }}</p>
      <p class="text-gray-500 dark:text-gray-400">{{ label('rules') }}</p>
    </div>
  </details>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { IntelligenceCapabilityComparison } from '@/api/admin/intelligence'
import { platformLabel } from '@/utils/platformColors'

const props = defineProps<{ comparison: IntelligenceCapabilityComparison; passed: boolean }>()
const { t, locale } = useI18n()
const label = (key: string, params: Record<string, unknown> = {}) =>
  t('channelMonitorV2.intelligence.capabilityComparison.' + key, params)
const graded = computed(() => props.comparison.passed + props.comparison.failed)
const otherPasses = computed(() => Math.max(0, props.comparison.passed - Number(props.passed)))
const protocol = computed(() => {
  if (props.comparison.protocol === props.comparison.platform) return ''
  switch (props.comparison.protocol) {
    case 'chat_completions': return 'Chat Completions'
    case 'responses': return 'Responses'
    case 'anthropic': return 'Anthropic Messages'
    default: return props.comparison.protocol
  }
})
const effort = computed(() => {
  const value = props.comparison.reasoning_effort
  return value && value !== 'default' ? value : t('channelMonitorV2.intelligence.defaultEffort')
})
const percent = computed(() => new Intl.NumberFormat(locale.value, { style: 'percent', maximumFractionDigits: 1 }))
function rate({ passed, failed }: Pick<IntelligenceCapabilityComparison, 'passed' | 'failed'>) {
  return passed + failed ? percent.value.format(passed / (passed + failed)) : '—'
}

// Several probes can share the same comparison. Render its channel rows only on demand.
const expanded = ref(false)
function toggle(event: Event) {
  expanded.value = (event.currentTarget as HTMLDetailsElement).open
}
</script>

<style scoped>
th, td {
  @apply px-1 py-0.5;
}
th {
  font-weight: inherit;
}
thead, td {
  white-space: nowrap;
}
</style>
