<template>
  <section class="card space-y-4 p-4 sm:p-5" :aria-label="t('qqbot.chatPreview.title')">
    <h2 class="text-lg font-semibold">{{ t('qqbot.chatPreview.title') }}</h2>
    <p class="text-sm text-gray-500">{{ t('qqbot.chatPreview.help') }}</p>
    <p v-if="hasDrafts" data-testid="qq-preview-drafts" role="status" class="text-sm font-medium text-amber-700 dark:text-amber-300">{{ t('qqbot.editor.previewDraft') }}</p>
    <p v-if="config.enabled === false" role="status" class="text-sm font-medium text-amber-700 dark:text-amber-300">{{ t('qqbot.editor.trialDisabled') }}</p>
    <p v-else-if="!config.allowed_groups.length" role="status" class="text-sm font-medium text-amber-700 dark:text-amber-300">{{ t('qqbot.editor.previewNoGroups') }}</p>
    <p class="rounded-xl bg-amber-50 p-3 text-xs leading-5 text-amber-800 dark:bg-amber-950/50 dark:text-amber-200">{{ t('qqbot.chatPreview.savedOnly') }}</p>
    <div class="grid gap-4 md:grid-cols-2">
      <label class="space-y-1 text-sm">{{ t('qqbot.group') }}
        <select v-model="group" class="input" data-testid="qq-preview-group">
          <option value="">{{ t('qqbot.workspace.chooseGroup') }}</option>
          <option v-for="id in config.allowed_groups" :key="id" :value="id">{{ groupCaption(id, config.group_policies?.find(policy => policy.group_id === id)?.label, names?.[id]) }}</option>
        </select>
      </label>
      <div>
        <QQMemberPicker v-if="group" v-model="member" :app-id="config.app_id" :group-id="group" :disabled="busy" @select="selectMember" />
        <p class="mt-1 text-xs text-gray-500">{{ t('qqbot.chatPreview.identityHelp') }}</p>
      </div>
    </div>
    <div class="flex flex-wrap gap-2" data-testid="qq-preview-examples">
      <button v-for="example in examples" :key="example" type="button" class="rounded-full border px-3 py-1 text-xs hover:border-primary-500 dark:border-dark-700" @click="question = t('qqbot.assistant.examples.' + example)">{{ t('qqbot.assistant.examples.' + example) }}</button>
    </div>
    <div v-if="history.length" class="space-y-2 text-xs">
      <div class="flex items-center justify-between">
        <span>{{ t('qqbot.assistant.previewCount', { count: history.length }) }}</span>
        <button type="button" class="text-primary-600" data-testid="qq-preview-reset" @click="reset">{{ t('qqbot.assistant.clear') }}</button>
      </div>
      <details v-for="(item, index) in history" :key="index" class="rounded-lg bg-gray-50 p-2 dark:bg-dark-800">
        <summary class="cursor-pointer break-words">{{ item.question }}</summary>
        <p class="mt-2 whitespace-pre-wrap break-words">{{ item.answer }}</p>
      </details>
    </div>
    <label class="block space-y-1 text-sm">
      <span class="flex flex-wrap items-center justify-between gap-1">
        {{ t('qqbot.chatPreview.question') }}
        <span class="text-xs tabular-nums" :class="questionSize > 6000 ? 'text-red-700 dark:text-red-400' : 'text-gray-500'" data-testid="qq-preview-count">{{ t('qqbot.editor.previewCharacters', { count: questionSize }) }}</span>
      </span>
      <textarea v-model="question" rows="3" class="input" :aria-invalid="questionSize > 6000" data-testid="qq-preview-question" :placeholder="t('qqbot.chatPreview.placeholder')" @keydown.ctrl.enter.prevent="shortcut" @keydown.meta.enter.prevent="shortcut" />
    </label>
    <button type="button" class="btn btn-primary" data-testid="qq-preview-run" :disabled="!canPreview" @click="preview">{{ t(busy ? 'qqbot.chatPreview.running' : 'qqbot.chatPreview.run') }}</button>
    <p v-if="busy" role="status" class="text-sm text-gray-500">{{ t('qqbot.chatPreview.wait') }}</p>
    <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    <article v-if="result" class="space-y-3 rounded-lg border p-4 dark:border-dark-700" data-testid="qq-preview-result">
      <p class="text-xs text-gray-500">{{ t('qqbot.chatPreview.action') }}: {{ actionLabel(result.action) }} · {{ t(result.chat_execution?.usage_complete === false ? 'qqbot.chatExecution.knownTokens' : 'qqbot.chatExecution.tokens') }}: {{ result.input_tokens }} / {{ result.output_tokens }} · {{ t('qqbot.chatPreview.duration', { ms: result.duration_ms }) }}</p>
      <QQAssistantTrace v-if="result.chat_execution" :execution="result.chat_execution" />
      <p v-if="result.route && !result.query" class="text-xs">{{ t('qqbot.assistant.route') }} · {{ result.route }}</p>
      <p v-if="result.private" class="text-xs text-amber-700 dark:text-amber-300">{{ t('qqbot.assistant.private') }}</p>
      <p v-if="result.chat_execution?.attempts" class="text-xs tabular-nums text-gray-500">{{ result.actual_cost == null ? t('qqbot.lab.costPending') : t('qqbot.lab.cost', { value: result.actual_cost }) }}</p>
      <div v-if="result.chat_execution?.attempts" class="space-y-1 text-xs" data-testid="qq-preview-chat-execution">
        <p>{{ t('qqbot.chatExecution.attempts', { attempts: result.chat_execution.attempts, retries: result.chat_execution.retries }) }}</p>
        <p v-if="result.chat_execution.last_error_code">{{ t('qqbot.chatExecution.lastError') }}: {{ result.chat_execution.last_error_code }}</p>
      </div>
      <p v-if="result.chat_execution?.usage_complete === false" class="text-xs text-amber-700 dark:text-amber-300" data-testid="qq-preview-usage-incomplete">{{ t('qqbot.chatExecution.incompleteUsage') }}</p>
      <p v-if="result.query" class="text-xs">{{ t(`qqbot.siteQuery.kinds.${result.query.kind}`) }} · {{ t(`qqbot.siteQuery.statuses.${result.query.status}`) }}<span v-if="result.query.error_code"> · {{ result.query.error_code }}</span></p>
      <p class="whitespace-pre-wrap break-words rounded-xl bg-gray-50 p-3 text-sm leading-6 [overflow-wrap:anywhere] dark:bg-dark-800">{{ result.text }}</p>
      <button v-if="result.can_continue" type="button" class="btn btn-secondary" data-testid="qq-preview-follow" @click="continueChat">{{ t('qqbot.assistant.follow') }}</button>
      <details v-if="webLinks.length" class="space-y-2 border-t pt-3 text-xs dark:border-dark-700" data-testid="qq-preview-web">
        <summary class="cursor-pointer font-medium">{{ t('qqbot.editor.trialWeb', { count: webLinks.length }) }}</summary>
        <p v-for="(link, index) in webLinks" :key="link.url" class="break-words leading-5 [overflow-wrap:anywhere]">
          <a :href="link.url" target="_blank" rel="noopener noreferrer" class="text-primary-700 underline dark:text-primary-300">[{{ index + 1 }}] {{ link.title || link.url }}</a>
          <span v-if="link.age" class="text-gray-500"> · {{ link.age }}</span>
        </p>
      </details>
      <div v-if="result.knowledge_sources?.length" class="space-y-1 border-t pt-3 text-xs dark:border-dark-700">
        <p class="font-medium">{{ t('qqbot.chatPreview.sources') }}</p>
        <p v-for="source in result.knowledge_sources" :key="source.id" class="break-words">
          <a v-if="safeURL(source.url)" :href="safeURL(source.url)" target="_blank" rel="noopener noreferrer" class="underline">{{ source.title || source.id }}</a>
          <span v-else>{{ source.title || source.id }}</span>
          <span v-if="source.updated_at" class="text-gray-500"> · {{ t('qqbot.chatPreview.updated', { time: source.updated_at }) }}</span>
        </p>
      </div>
    </article>
  </section>
</template>
<script setup lang="ts">
import { requestConfirmation } from '@/composables/useDialogRequest'
import { useQQIdentityLabels } from '@/composables/useQQIdentityLabels'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { qqbotAPI, type QQBotConfig, type QQChatPreviewResult, type QQMemberOption } from '@/api/qqbot'
import QQAssistantTrace from './QQAssistantTrace.vue'
import QQMemberPicker from './QQMemberPicker.vue'
const props = defineProps<{ config: QQBotConfig; names?: Record<string, string>; hasDrafts?: boolean }>()
const { groupCaption } = useQQIdentityLabels()
const { t, te } = useI18n()
const group = ref(''), member = ref(''), question = ref(''), busy = ref(false), error = ref('')
const result = ref<QQChatPreviewResult>()
const questionSize = computed(() => Array.from(question.value.trim()).length)
const canPreview = computed(() => !busy.value && props.config.enabled !== false && !!group.value && questionSize.value > 0 && questionSize.value <= 6000)
const webLinks = computed(() => (result.value?.web_sources || []).flatMap(source => {
  const url = safeURL(source.url)
  return url ? [{ url, age: source.age, title: source.title }] : []
}))
const history = ref<{ question: string; answer: string }[]>([])
const examples = ['general', 'coding', 'billing', 'binding', 'checkin'] as const
function reset() { history.value = []; invalidate() }
function continueChat() {
  if (!result.value?.can_continue) return
  history.value = [...history.value, {
    question: Array.from(question.value.trim()).slice(0, 1000).join(''),
    answer: Array.from(result.value.text).slice(0, 1500).join('')
  }].slice(-4)
  question.value = ''
}
let request = 0
function invalidate() { ++request; result.value = undefined; error.value = '' }
watch([group, member, () => JSON.stringify(props.config)], reset, { flush: 'sync' })
watch(question, invalidate, { flush: 'sync' })
watch(group, () => { member.value = '' }, { flush: 'sync' })
watch([() => props.config.app_id, () => props.config.sandbox], () => { group.value = ''; member.value = '' }, { flush: 'sync' })
watch(() => props.config.allowed_groups, groups => { if (!groups.includes(group.value)) group.value = '' }, { deep: true, flush: 'sync' })
function selectMember(selected: QQMemberOption) { if (selected.group_id === group.value) member.value = selected.member_id }
function safeURL(value: string) {
  try { const url = new URL(value); return ['http:', 'https:'].includes(url.protocol) && !url.username && !url.password ? url.href : undefined } catch { return undefined }
}
function actionLabel(action: string) { const key = `qqbot.chatPreview.actions.${action}`; return te(key) ? t(key) : action }
function shortcut(event: KeyboardEvent) {
  if (!event.isComposing && !event.repeat) void preview()
}
async function preview() {
  if (!canPreview.value) return
  const seq = ++request
  busy.value = true; error.value = ''; result.value = undefined
  try {
    if (!await requestConfirmation(t('qqbot.lab.previewConfirm')) || seq !== request) return
    const value = await qqbotAPI.chatPreview({ group_id: group.value, member_id: member.value || undefined, question: question.value.trim(), ...(history.value.length ? { history: history.value } : {}) })
    if (seq === request) result.value = value
  } catch (e) { if (seq === request) error.value = (e as Error).message || t('common.error') }
  finally { busy.value = false }
}
onBeforeUnmount(invalidate)
</script>
