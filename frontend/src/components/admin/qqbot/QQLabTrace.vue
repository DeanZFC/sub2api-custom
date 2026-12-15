<template>
  <article class="min-w-0 space-y-3 rounded-xl border p-4 text-sm dark:border-dark-700" :class="draft ? 'bg-primary-50/40 dark:bg-primary-950/20' : 'bg-gray-50/70 dark:bg-dark-800/50'">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h4 class="font-semibold">{{ t(draft ? 'qqbot.lab.draft' : 'qqbot.lab.saved') }}</h4>
      <span class="rounded-full px-2 py-1 text-xs font-medium" :class="trace.match === false ? 'bg-amber-100 text-amber-800 dark:bg-amber-900/50 dark:text-amber-200' : 'bg-primary-100 text-primary-800 dark:bg-primary-900 dark:text-primary-200'">
        {{ t('qqbot.lab.actions.' + trace.action) }}
      </span>
    </div>
    <dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1.5 break-words text-xs leading-5">
      <dt class="text-gray-500">{{ t('qqbot.lab.reply') }}</dt><dd>{{ t('qqbot.lab.' + (trace.action === 'ambient' ? 'decide' : trace.action === 'silence' ? 'silent' : 'respond')) }}</dd>
      <dt class="text-gray-500">{{ t('qqbot.lab.command') }}</dt><dd>{{ trace.command || '—' }}</dd>
      <dt class="text-gray-500">{{ t('qqbot.lab.model') }}</dt><dd class="min-w-0 break-all">{{ trace.answer?.chat_execution?.model || trace.model || '—' }} <span class="text-gray-500">{{ route }}</span></dd>
      <dt class="text-gray-500">{{ t('qqbot.lab.history') }}</dt><dd>{{ t('qqbot.lab.turns', { count: trace.history_turns }) }}</dd>
      <dt class="text-gray-500">{{ t('qqbot.lab.knowledge') }}</dt><dd class="min-w-0 break-all">{{ knowledge.join(' · ') || '—' }}</dd>
      <dt class="text-gray-500">{{ t('qqbot.lab.web') }}</dt><dd>{{ trace.action === 'web' ? (trace.route || '✓') : '—' }}</dd>
    </dl>
    <p v-if="trace.reason" class="text-xs leading-5 text-gray-500">{{ reason }}</p>
    <p v-if="trace.error" role="alert" class="text-sm text-red-600">{{ trace.error }}</p>
    <div v-if="trace.answer" class="space-y-2 border-t pt-3 dark:border-dark-700">
      <div class="whitespace-pre-wrap break-words leading-6 [overflow-wrap:anywhere]">{{ trace.answer.text }}</div>
      <div class="flex flex-wrap gap-x-4 gap-y-1 text-xs tabular-nums text-gray-500">
        <span>{{ t('qqbot.chatPreview.duration', { ms: trace.answer.duration_ms }) }}</span>
        <span>Token {{ trace.answer.input_tokens }} / {{ trace.answer.output_tokens }}</span>
        <span>{{ trace.answer.actual_cost == null ? t('qqbot.lab.costPending') : t('qqbot.lab.cost', { value: trace.answer.actual_cost }) }}</span>
      </div>
      <p v-if="trace.text_match != null" class="text-xs font-medium" :class="trace.text_match ? 'text-emerald-700 dark:text-emerald-300' : 'text-amber-700 dark:text-amber-300'">
        {{ t(trace.text_match ? 'qqbot.lab.textMatch' : 'qqbot.lab.textMiss') }}
      </p>
      <QQAssistantTrace v-if="trace.answer.chat_execution" :execution="trace.answer.chat_execution" />
    </div>
  </article>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QQLabTrace } from '@/api/qqbot'
import QQAssistantTrace from './QQAssistantTrace.vue'
const props = defineProps<{ trace: QQLabTrace; draft?: boolean }>()
const { t, te } = useI18n()
const knowledge = computed(() => props.trace.answer?.knowledge_sources?.map(entry => entry.title) ?? props.trace.knowledge ?? [])
function describe(code: string | undefined, namespaces: string[]) {
  if (!code) return ''
  const key = namespaces.map(space => 'qqbot.' + space + '.' + code).find(key => te(key))
  return key ? t(key) : code
}
const route = computed(() => describe(props.trace.route, ['assistant.routes', 'siteQuery.kinds']))
const reason = computed(() => describe(props.trace.reason, ['lab.reasons', 'autonomous.reasons', 'assistant.web']))
</script>
