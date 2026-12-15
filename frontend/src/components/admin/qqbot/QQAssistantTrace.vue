<template>
  <div v-if="execution.model || execution.web_status || execution.fallback" class="flex flex-wrap gap-2 break-all text-xs text-gray-600 dark:text-gray-300" data-testid="qq-assistant-trace">
    <span v-if="execution.model">{{ label('routes', execution.route) }} · {{ execution.model }}</span>
    <span v-if="execution.fallback" class="font-medium text-amber-700 dark:text-amber-300">{{ t('qqbot.assistant.switched') }} {{ execution.primary_error }}</span>
    <span v-if="execution.retrieval">{{ label('retrieval', execution.retrieval) }} · {{ t('qqbot.assistant.hits', { count: execution.knowledge_hits || 0 }) }}</span>
    <span v-if="execution.web_status">{{ label('web', execution.web_status) }} · {{ t('qqbot.assistant.sources', { count: execution.source_count || 0 }) }}</span>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { QQChatExecution } from '@/api/qqbot'
defineProps<{ execution: QQChatExecution }>()
const { t, te } = useI18n()
function label(group: string, value?: string) {
  const key = 'qqbot.assistant.' + group + '.' + value
  return te(key) ? t(key) : value || ''
}
</script>
