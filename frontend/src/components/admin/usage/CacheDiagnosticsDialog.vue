<template>
  <BaseDialog show width="wide" :title="t('admin.usage.cacheDiagnostics.title')" @close="emit('close')">
    <div v-if="failed" role="alert" class="flex items-center justify-center gap-3 py-10 text-sm text-gray-600 dark:text-gray-300">
      {{ t('admin.usage.cacheDiagnostics.failed') }}
      <button type="button" class="btn btn-secondary btn-sm" @click="retry++">{{ t('common.retry') }}</button>
    </div>
    <div v-else-if="!pair" class="flex justify-center py-10"><LoadingSpinner /></div>
    <div v-else class="space-y-3 text-sm text-gray-800 dark:text-gray-200">
      <div class="flex flex-wrap items-center gap-2">
        <span class="break-all font-semibold">{{ pair.current.model }}</span>
        <span class="text-xs text-gray-500 dark:text-gray-400">#{{ pair.current.id }}</span>
        <span class="badge" :class="pair.comparison_scope === 'session' ? 'badge-primary' : 'badge-warning'">
          {{ t(pair.comparison_scope === 'session' ? 'admin.usage.cacheDiagnostics.session' : 'admin.usage.cacheDiagnostics.key') }}
        </span>
      </div>
      <div class="space-y-1 text-xs leading-5 text-gray-600 dark:text-gray-300">
        <p>{{ t(pair.comparison_scope === 'session' ? 'admin.usage.cacheDiagnostics.sessionHint' : 'admin.usage.cacheDiagnostics.keyHint') }}</p>
        <p v-if="!pair.previous">{{ t('admin.usage.cacheDiagnostics.noPrevious') }}</p>
        <p v-if="rows.some(row => !row.diagnostics)" class="text-amber-700 dark:text-amber-300">{{ t('admin.usage.cacheDiagnostics.noData') }}</p>
        <p v-else-if="pair.previous && !comparable" class="text-amber-700 dark:text-amber-300">{{ t('admin.usage.cacheDiagnostics.incompatible') }}</p>
      </div>

      <div class="rounded-lg border border-gray-200 dark:border-dark-700">
        <table class="w-full table-fixed text-left text-xs tabular-nums sm:text-sm">
          <thead class="sticky -top-4 bg-gray-50 sm:-top-5 dark:bg-dark-800">
            <tr>
              <th scope="col" class="w-[29%]">{{ t('admin.usage.cacheDiagnostics.metric') }}</th>
              <th v-for="(row, i) in rows" :key="row.id" scope="col">
                {{ t(i === 0 ? 'admin.usage.cacheDiagnostics.current' : 'admin.usage.cacheDiagnostics.previous') }}
                <span class="font-normal text-gray-500 dark:text-gray-400">#{{ row.id }}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            <tr>
              <th scope="row">{{ t('admin.usage.cacheDiagnostics.report') }}</th>
              <td v-for="row in rows" :key="row.id" :class="row.diagnostics?.cache_read_known && row.cache_read_tokens > 0
                ? 'font-medium text-emerald-700 dark:text-emerald-400'
                : 'font-medium text-amber-700 dark:text-amber-300'">
                {{ report(row) }}
              </td>
            </tr>
            <tr v-for="field in metrics" :key="field.label">
              <th scope="row">{{ t(field.label) }}</th>
              <td v-for="row in rows" :key="row.id">{{ field.value(row) }}</td>
            </tr>
            <tr v-for="field in fingerprints" :key="field.key" class="bg-gray-50/60 dark:bg-dark-800/50">
              <th scope="row">
                {{ t(field.label) }}
                <span
                  v-if="field.change"
                  class="mt-1 block w-fit rounded px-1.5 py-0.5 text-[11px] font-medium md:ml-1 md:mt-0 md:inline-block"
                  :class="field.change !== 'same'
                    ? 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300'
                    : 'bg-emerald-100 text-emerald-800 dark:bg-emerald-900/40 dark:text-emerald-300'"
                >{{ t('admin.usage.cacheDiagnostics.' + field.change) }}</span>
              </th>
              <td v-for="row in rows" :key="row.id">
                <code class="break-all text-xs">{{ row.diagnostics?.[field.key] || '—' }}</code>
                <span v-if="field.key === 'prefix_hash' && row.diagnostics?.prefix_bytes" class="block text-xs text-gray-500 dark:text-gray-400">
                  {{ row.diagnostics.prefix_bytes }} B
                </span>
              </td>
            </tr>
            <tr v-for="field in details" :key="field.label">
              <th scope="row">{{ t(field.label) }}</th>
              <td v-for="row in rows" :key="row.id">{{ field.value(row) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('admin.usage.cacheDiagnostics.limitations') }}</p>
      <p v-if="rows.some(row => !row.upstream_request_id)" class="text-xs leading-5 text-gray-500 dark:text-gray-400">
        {{ t('admin.usage.cacheDiagnostics.missingId') }}
      </p>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getCacheDiagnostics, type CacheDiagnosticPair, type CacheDiagnosticRow } from '@/api/admin/usage'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { formatCacheHitRate } from '@/utils/cacheHitRate'
import { formatDateTime } from '@/utils/format'

const props = defineProps<{ usageId: number }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const pair = ref<CacheDiagnosticPair | null>(null)
const failed = ref(false)
const retry = ref(0)

watch([() => props.usageId, retry], async ([id], _, onCleanup) => {
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  failed.value = false
  pair.value = null
  try {
    const data = await getCacheDiagnostics(id, controller.signal)
    if (!controller.signal.aborted) pair.value = data
  } catch {
    if (!controller.signal.aborted) failed.value = true
  }
}, { immediate: true })

const rows = computed(() => {
  const data = pair.value
  if (!data) return []
  return data.previous ? [data.current, data.previous] : [data.current]
})

function report(row: CacheDiagnosticRow) {
  const d = row.diagnostics
  if (!d) return t('admin.usage.cacheDiagnostics.notCollected')
  if (!d.cache_read_known) {
    return t(d.cache_usage_reported ? 'admin.usage.cacheDiagnostics.unconfirmed' : 'admin.usage.cacheDiagnostics.unreported')
  }
  return t(row.cache_read_tokens === 0 ? 'admin.usage.cacheDiagnostics.explicitZero' : 'admin.usage.cacheDiagnostics.reported')
}

const yesNo = (value?: boolean) => value == null ? '—' : t(value ? 'common.yes' : 'common.no')
type Field = { label: string; value: (row: CacheDiagnosticRow) => string }
const metrics: Field[] = [
  { label: 'usage.cacheHitRate', value: r => r.diagnostics?.cache_read_known ? formatCacheHitRate(r.input_tokens, r.cache_read_tokens, r.cache_creation_tokens, 2) : '—' },
  { label: 'admin.usage.cacheDiagnostics.promptTokens', value: r => (r.input_tokens + r.cache_creation_tokens + r.cache_read_tokens).toLocaleString() },
  { label: 'admin.usage.cacheReadTokens', value: r => r.cache_read_tokens > 0 || r.diagnostics?.cache_read_known ? r.cache_read_tokens.toLocaleString() : '—' },
  { label: 'admin.usage.cacheDiagnostics.native', value: r => yesNo(r.native_compaction_v2) },
  { label: 'admin.usage.cacheDiagnostics.trigger', value: r => yesNo(r.diagnostics?.compaction_trigger) }
]
const details: Field[] = [
  { label: 'admin.usage.cacheCreationTokens', value: r => r.cache_creation_tokens.toLocaleString() },
  { label: 'admin.usage.outputTokens', value: r => r.output_tokens.toLocaleString() },
  { label: 'usage.time', value: r => formatDateTime(r.created_at) },
  { label: 'usage.latencyDuration', value: r => r.duration_ms == null ? '—' : r.duration_ms.toLocaleString() + ' ms' },
  { label: 'admin.usage.account', value: r => '#' + r.account_id },
  { label: 'usage.sentUpstreamModel', value: r => r.upstream_model || r.model },
  { label: 'usage.inboundEndpoint', value: r => r.inbound_endpoint || '—' },
  { label: 'usage.upstreamEndpoint', value: r => r.upstream_endpoint || '—' },
  { label: 'admin.usage.upstreamRequestId', value: r => r.upstream_request_id || '—' }
]

const fingerprintFields = [
  { key: 'prompt_cache_key_hash', label: 'admin.usage.cacheDiagnostics.cacheKey' },
  { key: 'prefix_hash', label: 'admin.usage.cacheDiagnostics.prefix' },
  { key: 'system_hash', label: 'admin.usage.cacheDiagnostics.system' },
  { key: 'tools_hash', label: 'admin.usage.cacheDiagnostics.tools' }
] as const
const comparable = computed(() => {
  const a = pair.value?.current.diagnostics
  const b = pair.value?.previous?.diagnostics
  return !!a?.scope_hash && a.scope_hash === b?.scope_hash && a.version > 0 && a.version === b.version
})

const fingerprints = computed(() => fingerprintFields.map(({ key, label }) => {
  const a = pair.value?.current.diagnostics?.[key]
  const b = pair.value?.previous?.diagnostics?.[key]
  let change: 'same' | 'changed' | 'added' | 'removed' | null = null
  if (comparable.value && (a || b)) {
    if (!a) change = 'removed'
    else if (!b) change = 'added'
    else change = a === b ? 'same' : 'changed'
  }
  return { key, label, change }
}))
</script>

<style scoped>
th, td {
  @apply px-2 py-1.5 align-top sm:px-3 sm:py-2;
  overflow-wrap: anywhere;
}
th { @apply font-medium; }
tbody tr { @apply border-t border-gray-100 dark:border-dark-700; }
tbody th { @apply text-gray-600 dark:text-gray-400; }
</style>
