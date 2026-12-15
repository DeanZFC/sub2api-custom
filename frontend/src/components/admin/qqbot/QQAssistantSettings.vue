<template>
  <div v-if="model.assistant">
      <div v-if="view === 'provider' && recent.length" class="space-y-1 rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800" data-testid="qq-assistant-metrics">
        <p>{{ t('qqbot.assistant.metrics', { total: recent.length, failed: failures, backup: fallbacks, retried: retries }) }}</p>
        <p v-if="latestAuthFailure" role="alert" class="text-amber-700 dark:text-amber-300">{{ t('qqbot.assistant.authFailure') }}</p>
      </div>
    <section v-show="view === 'assistant'" class="space-y-4" data-qq-view="assistant" data-testid="qq-assistant">
      <div class="space-y-1">
        <h3 class="text-base font-semibold">{{ t('qqbot.assistant.title') }}</h3>
        <p class="text-sm leading-5 text-gray-500">{{ t('qqbot.assistant.help') }}</p>
      </div>
      <div class="grid gap-3 md:grid-cols-2">
        <label v-for="key in options" :key="key" class="flex cursor-pointer items-start gap-3 rounded-xl border p-4 transition-colors" :class="model.assistant[key] ? 'border-primary-300 bg-primary-50/60 dark:border-primary-700 dark:bg-primary-950/30' : 'hover:border-primary-300 dark:border-dark-700'">
          <input v-model="model.assistant[key]" type="checkbox" class="mt-1" :data-testid="'qq-assistant-' + key" />
          <span>
            <span class="block font-medium">{{ t('qqbot.assistant.' + key) }}</span>
            <span class="mt-1 block text-xs leading-5 text-gray-500">{{ t('qqbot.assistant.' + key + 'Help') }}</span>
          </span>
        </label>
      </div>
      <label class="block space-y-2 rounded-xl border p-4 text-sm dark:border-dark-700">
        <span class="font-medium">{{ t('qqbot.assistant.direct_merge_seconds') }}</span>
        <select v-model.number="model.assistant.direct_merge_seconds" class="input sm:max-w-xs" data-testid="qq-direct-merge">
          <option :value="0">{{ t('qqbot.dialogue.noMerge') }}</option>
          <option v-for="seconds in [1, 2]" :key="seconds" :value="seconds">{{ t('qqbot.dialogue.wait', { seconds }) }}</option>
        </select>
        <span class="block text-xs leading-5 text-gray-500">{{ t('qqbot.dialogue.mergeHelp') }}</span>
      </label>
      <button v-if="!model.history_messages && (model.assistant.member_memory || model.assistant.group_summary)" type="button" class="text-left text-xs text-amber-700 underline dark:text-amber-300" @click="emit('persona')">{{ t('qqbot.assistant.historyRequired') }}</button>
      <div class="flex flex-wrap gap-x-5 gap-y-3 border-t pt-4 text-xs font-medium text-primary-700 dark:text-primary-300">
        <button type="button" data-testid="qq-assistant-participation" @click="emit('conversation', 'participation')">{{ t('qqbot.autonomous.title') }} →</button>
        <button type="button" data-testid="qq-assistant-knowledge" @click="emit('conversation', 'knowledge')">{{ t('qqbot.knowledge.title') }} →</button>
      </div>
    </section>
    <section v-show="view === 'persona'" class="space-y-4" data-qq-view="persona">
      <label class="block space-y-2">
        <span class="flex flex-wrap justify-between gap-2">
          <span class="font-medium">{{ t('qqbot.systemPrompt') }}</span>
          <span class="text-xs tabular-nums" :class="promptSize > 8000 ? 'text-red-600 dark:text-red-400' : 'text-gray-500'">{{ t('qqbot.editor.promptSize', { count: promptSize }) }}</span>
        </span>
        <textarea ref="prompt" v-model="model.system_prompt" data-testid="qq-persona" rows="6" class="input" :placeholder="t('qqbot.editor.promptExample')" :aria-invalid="promptSize > 8000" />
        <span class="block text-xs leading-5 text-gray-500">{{ t('qqbot.editor.promptHelp') }}</span>
      </label>
      <div class="grid gap-4 sm:grid-cols-2">
        <label class="space-y-1">{{ t('qqbot.maxTokens') }}
          <input v-model.number="model.max_output_tokens" class="input" type="number" min="64" max="8192" required />
        </label>
        <label class="space-y-1">{{ t('qqbot.history') }}
          <input v-model.number="model.history_messages" data-testid="history-messages" aria-describedby="qq-history-help" class="input" type="number" min="0" max="100" step="1" required />
        </label>
      </div>
      <p id="qq-history-help" class="text-xs leading-5 text-gray-500">{{ t('qqbot.historyHelp') }}</p>
      <label class="block space-y-1">
        <span>{{ t('qqbot.assistant.historyTokens') }}</span>
        <input :value="model.assistant.history_tokens || ''" type="number" class="input" placeholder="4096" min="512" max="16384" step="1" data-testid="qq-assistant-history" @input="model.assistant.history_tokens = Number(($event.target as HTMLInputElement).value)" />
        <span class="block text-xs leading-5 text-gray-500">{{ t('qqbot.assistant.historyBudget') }}</span>
      </label>
    </section>
    <section v-show="view === 'routing'" class="space-y-5" data-qq-view="routing">
      <datalist v-if="candidates?.length" :id="listId" data-testid="qq-routing-candidates">
        <option v-for="candidate in candidates" :key="candidate" :value="candidate" />
      </datalist>
      <div class="space-y-2">
        <h3 class="text-base font-semibold">{{ t('qqbot.assistant.models') }}</h3>
        <p class="mt-3 text-xs leading-5 text-gray-500">{{ t('qqbot.assistant.modelsHelp') }}</p>
        <div class="mt-3 grid gap-3 md:grid-cols-2">
          <label v-for="key in models" :key="key" class="space-y-1">
            <span>{{ t('qqbot.assistant.' + key) }}</span>
            <input v-model.trim="model.assistant[key]" v-validity="modelError(model.assistant[key])" :list="candidates?.length ? listId : undefined" class="input" maxlength="200" :data-testid="'qq-assistant-' + key" :placeholder="model.chat_model" />
          </label>
          <label class="space-y-1">
            <span>{{ t('qqbot.assistant.embedding') }}</span>
            <input v-model.trim="model.assistant.embedding_model" v-validity="modelError(model.assistant.embedding_model)" class="input" maxlength="200" data-testid="qq-assistant-embedding" :placeholder="t('qqbot.assistant.localOnly')" />
          </label>
        </div>
        <p class="mt-2 text-xs leading-5 text-gray-500">{{ t('qqbot.assistant.embeddingHelp') }}</p>
      </div>
      <div class="space-y-2 border-t pt-4">
        <h3 class="text-base font-semibold">{{ t('qqbot.assistant.backup') }}</h3>
        <p class="mt-3 text-xs leading-5 text-gray-500">{{ t('qqbot.assistant.backupHelp') }}</p>
        <div class="mt-3 grid gap-3 md:grid-cols-2">
          <label class="space-y-1">{{ t('qqbot.assistant.backupModel') }}
            <input v-model.trim="model.assistant.fallback_model" v-validity="modelError(model.assistant.fallback_model)" :list="!model.assistant.fallback_url && candidates?.length ? listId : undefined" class="input" data-testid="qq-fallback-model" maxlength="200" :required="!!model.assistant.fallback_url" />
          </label>
          <label class="space-y-1">{{ t('qqbot.assistant.protocol') }}
            <select v-model="model.assistant.fallback_protocol" class="input">
              <option value="">{{ t('qqbot.assistant.inherit') }}</option>
              <option value="responses">Responses</option>
              <option value="chat_completions">Chat Completions</option>
            </select>
          </label>
          <label class="space-y-1">{{ t('qqbot.assistant.address') }}
            <input v-model.trim="model.assistant.fallback_url" v-validity="validServiceURL(model.assistant.fallback_url, 2048) ? '' : t('qqbot.editor.badAddress')" class="input" type="url" maxlength="2048" :required="!!model.fallback_api_key || (!!model.fallback_api_key_set && !model.clear_fallback_api_key)" :disabled="model.clear_fallback_api_key" data-testid="qq-fallback-url" placeholder="https://example.com/v1" />
          </label>
          <label class="space-y-1">{{ t('qqbot.assistant.backupKey') }}
            <input v-model.trim="model.fallback_api_key" type="password" autocomplete="new-password" class="input" data-testid="qq-fallback-key" :disabled="model.clear_fallback_api_key" :required="!!model.assistant.fallback_url && (!model.fallback_api_key_set || changedFallbackAddress)" :placeholder="t(model.fallback_api_key_set ? 'qqbot.secretStored' : 'qqbot.secretEmpty')" />
          </label>
        </div>
        <p v-if="model.fallback_api_key_set && changedFallbackAddress && !model.clear_fallback_api_key" class="text-xs text-amber-700 dark:text-amber-300">{{ t('qqbot.editor.reenterKey') }}</p>
        <label v-if="model.fallback_api_key_set" class="mt-2 flex items-center gap-2 text-xs">
          <input v-model="model.clear_fallback_api_key" data-testid="qq-fallback-clear" type="checkbox" :disabled="!!model.fallback_api_key" @change="toggleBackup" />
          {{ t('qqbot.editor.clearBackup') }}
        </label>
        <p class="mt-2 text-xs leading-5 text-amber-700 dark:text-amber-300">{{ t('qqbot.assistant.backupAdvice') }}</p>
      </div>
    </section>
    <p v-if="clearsMemory" class="mt-4 rounded-lg bg-amber-50 p-3 text-xs text-amber-800 dark:bg-amber-950/50 dark:text-amber-300" data-testid="qq-clear-memory-warning">{{ t('qqbot.editor.memoryWarning') }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, useId, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QQBotConfig, QQBotRuntime } from '@/api/qqbot'
import { byteLength, validRoutingModel, validServiceURL, vValidity } from './fieldValidity'

const model = defineModel<QQBotConfig>({ required: true })
const props = defineProps<{ runtime: QQBotRuntime | null; view?: string; saved: QQBotConfig; candidates?: string[] }>()
const emit = defineEmits<{ persona: []; conversation: [view: 'knowledge' | 'participation'] }>()
const listId = useId()
const prompt = ref<HTMLTextAreaElement>()
const promptSize = computed(() => byteLength(model.value.system_prompt || ''))
function modelError(name: string) { return validRoutingModel(name) ? '' : t('qqbot.editor.badRouteName') }
const changedFallbackAddress = computed(() => props.saved.assistant?.fallback_url?.replace(/\/+$/, '') !== model.value.assistant?.fallback_url?.replace(/\/+$/, ''))
const addressDraft = ref('')
function toggleBackup() {
  if (!model.value.assistant) return
  if (model.value.clear_fallback_api_key) {
    addressDraft.value = model.value.assistant.fallback_url
    model.value.assistant.fallback_url = ''
  } else {
    model.value.assistant.fallback_url = addressDraft.value
    delete model.value.clear_fallback_api_key
  }
}
const clearsMemory = computed(() => (props.saved.history_messages > 0 && model.value.history_messages === 0)
  || (props.saved.assistant?.member_memory && !model.value.assistant?.member_memory))
const { t } = useI18n()
watchEffect(() => prompt.value?.setCustomValidity(promptSize.value > 8000 ? t('qqbot.editor.promptTooLong') : ''))
const options = ['member_memory', 'group_summary', 'web_search', 'web_read'] as const
const models = ['general_model', 'code_model', 'reasoning_model', 'vision_model', 'ambient_model'] as const
const recent = computed(() => props.runtime?.jobs?.filter(job => !!job.chat_execution?.attempts) ?? [])
const failures = computed(() => recent.value.filter(job => job.status === 'failed').length)
const fallbacks = computed(() => recent.value.filter(job => job.chat_execution?.fallback).length)
const retries = computed(() => recent.value.filter(job => job.chat_execution?.retries).length)
const latestAuthFailure = computed(() => {
  const last = recent.value[0]
  const code = last?.chat_execution?.primary_error || (last?.status === 'failed' ? last.chat_execution?.last_error_code : '')
  return ['http_401', 'http_403', 'auth'].includes(code || '')
})
</script>
