<template>
  <section ref="root" class="card min-w-0 space-y-4 p-4 sm:p-5" :aria-label="t('qqbot.knowledge.title')">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-lg font-semibold">{{ t('qqbot.knowledge.title') }}</h2>
      <label class="flex items-center gap-2">
        <input v-model="value.enabled" data-testid="knowledge-enabled" type="checkbox" role="switch" />
        {{ t('qqbot.knowledge.enabled') }}
      </label>
    </div>
    <p class="text-sm text-gray-500">{{ t('qqbot.knowledge.help') }}</p>
    <label class="block space-y-2">
      <span class="flex flex-wrap justify-between gap-1">
        <span class="font-medium">{{ t('qqbot.knowledge.content') }}</span>
        <span class="text-xs tabular-nums" :class="introCount > introLimit ? 'text-red-600 dark:text-red-400' : 'text-gray-500'">{{ t('qqbot.assistant.introCount', { count: introCount, max: introLimit }) }}</span>
      </span>
      <textarea
        ref="textarea"
        v-model="value.content"
        data-testid="knowledge-content"
        class="input"
        rows="6"
        :placeholder="t('qqbot.knowledge.placeholder')"
        :aria-invalid="!!validationError"
        aria-describedby="qq-knowledge-scope qq-knowledge-count qq-knowledge-validation"
      />
    </label>
    <div class="space-y-1">
      <p id="qq-knowledge-count" data-testid="knowledge-count" class="text-xs tabular-nums text-gray-500">{{ t('qqbot.knowledge.count', { count: characterCount, max: maxCharacters }) }}</p>
      <div class="h-1.5 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700" aria-hidden="true">
        <div class="h-full rounded-full" :class="characterCount > maxCharacters ? 'bg-red-500' : 'bg-primary-500'" :style="{ width: Math.min(100, 100 * characterCount / maxCharacters) + '%' }" />
      </div>
    </div>
    <div v-show="validationError" id="qq-knowledge-validation" class="flex flex-wrap items-center gap-2 text-sm text-red-600 dark:text-red-400" :role="validationError ? 'alert' : undefined">
      <span>{{ problem ? t('qqbot.editor.issueEntry', { index: problem.index + 1, message: validationError }) : validationError }}</span>
      <button v-if="problem" type="button" class="underline" data-testid="knowledge-reveal" @click="revealInvalid">{{ t('qqbot.editor.reveal') }}</button>
    </div>
    <div class="flex flex-wrap items-center justify-between gap-3 border-t pt-4">
      <div>
        <h3 class="font-semibold">{{ t('qqbot.knowledge.entries') }}</h3>
        <p class="mt-1 text-xs text-gray-500">{{ t('qqbot.editor.entryCount', { enabled: enabledCount, count: entries.length }) }}</p>
      </div>
      <button type="button" class="btn btn-secondary px-3 py-2 text-xs" data-testid="knowledge-add" :disabled="entries.length >= maxEntries" @click="addEntry()">
        <Icon name="plus" size="xs" aria-hidden="true" />{{ t('qqbot.knowledge.add') }}
      </button>
    </div>
    <p class="text-xs leading-5 text-gray-500">{{ t('qqbot.knowledge.entriesHelp') }}</p>
    <div v-if="entries.length" class="flex flex-wrap gap-2">
      <input v-model="search" type="search" class="input flex-1 basis-48" data-testid="knowledge-search" :aria-label="t('qqbot.editor.entrySearch')" :placeholder="t('qqbot.editor.entrySearch')" @keydown.enter.prevent />
      <select v-model="filter" class="input w-auto max-w-full" data-testid="knowledge-filter" :aria-label="t('qqbot.editor.entryStatus')">
        <option value="all">{{ t('common.all') }}</option>
        <option value="enabled">{{ t('common.enabled') }}</option>
        <option value="disabled">{{ t('common.disabled') }}</option>
        <option value="invalid">{{ t('qqbot.editor.invalidOnly') }}</option>
      </select>
    </div>
    <div v-if="removed" role="status" class="flex items-center justify-between gap-2 rounded-xl bg-gray-50 p-3 text-sm dark:bg-dark-800">
      {{ t('qqbot.editor.removed') }}
      <button type="button" data-testid="knowledge-undo" class="text-primary-700 underline dark:text-primary-300" :disabled="entries.length >= maxEntries" @click="undoRemoval">{{ t('qqbot.editor.undo') }}</button>
    </div>
    <p v-if="entries.length && !filtered.length" class="flex items-center gap-2 text-sm text-gray-500">
      {{ t('qqbot.editor.noMatches') }}
      <button type="button" class="text-primary-700 underline dark:text-primary-300" @click="resetFilter">{{ t('common.reset') }}</button>
    </p>
    <div v-if="filtered.length" class="space-y-2" :class="filtered.length > 8 ? 'max-h-[75vh] overflow-auto pr-1' : ''">
      <article v-for="{ entry, index, issue } in filtered" :key="entry.id" class="rounded-xl border" :class="issue ? 'border-red-300 dark:border-red-700' : 'dark:border-dark-700'">
        <div class="flex min-w-0 flex-wrap items-center gap-2 px-3 py-2">
          <button type="button" class="flex min-w-0 flex-1 items-center gap-2 py-1 text-left" :aria-expanded="expanded === entry.id" :data-testid="'knowledge-open-' + index" @click="expanded = expanded === entry.id ? '' : entry.id">
            <Icon :name="expanded === entry.id ? 'chevronDown' : 'chevronRight'" size="sm" class="shrink-0" aria-hidden="true" />
            <span class="min-w-0">
              <span class="block truncate font-medium">{{ entry.title.trim() || t('qqbot.editor.untitled', { index: index + 1 }) }}</span>
              <span v-if="entry.category || entry.keywords.length" class="block truncate text-xs text-gray-500">{{ [entry.category, ...entry.keywords].filter(Boolean).join(' · ') }}</span>
            </span>
          </button>
          <span class="text-xs" :class="issue ? 'text-red-600 dark:text-red-400' : entry.enabled ? 'text-emerald-700 dark:text-emerald-300' : 'text-gray-500'">{{ t(issue ? 'qqbot.editor.invalidOnly' : entry.enabled ? 'common.enabled' : 'common.disabled') }}</span>
          <button type="button" class="rounded-lg p-2 text-gray-500 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/30" :title="t('qqbot.knowledge.remove')" :aria-label="t('qqbot.knowledge.remove') + ' ' + (index + 1)" :data-testid="'knowledge-remove-' + index" @click="removeEntry(index)">
            <Icon name="trash" size="sm" aria-hidden="true" />
          </button>
        </div>
        <div v-if="expanded === entry.id" class="space-y-3 border-t p-3 sm:p-4">
          <label class="flex items-center gap-2 text-sm">
            <input v-model="entry.enabled" type="checkbox" :data-testid="'knowledge-entry-enabled-' + index" />{{ t('qqbot.knowledge.entryEnabled') }}
          </label>
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="block space-y-1 text-sm"><span>{{ t('qqbot.knowledge.entryTitle') }}</span><input v-model="entry.title" class="input" maxlength="120" :required="entry.enabled" :data-testid="`knowledge-entry-title-${index}`" /></label>
            <label class="block space-y-1 text-sm"><span>{{ t('qqbot.knowledge.category') }}</span><input v-model="entry.category" class="input" maxlength="60" :data-testid="`knowledge-entry-category-${index}`" /></label>
          </div>
          <label class="block space-y-1 text-sm"><span>{{ t('qqbot.knowledge.keywords') }}</span><input :value="keywordDrafts[entry.id] ?? entry.keywords.join(', ')" class="input" :placeholder="t('qqbot.knowledge.keywordsPlaceholder')" :data-testid="`knowledge-entry-keywords-${index}`" @input="setKeywords(index, ($event.target as HTMLInputElement).value)" /></label>
          <label class="block space-y-1 text-sm"><span>{{ t('qqbot.knowledge.entryContent') }}</span><textarea v-model="entry.content" class="input min-h-32" rows="5" :required="entry.enabled" :data-testid="`knowledge-entry-content-${index}`" /></label>
          <p class="text-right text-xs tabular-nums text-gray-500">{{ t('qqbot.editor.entryChars', { count: Array.from(entry.content).length }) }}</p>
          <label class="block space-y-1 text-sm"><span>{{ t('qqbot.knowledge.url') }}</span><input v-model="entry.url" class="input" type="url" maxlength="2048" :data-testid="`knowledge-entry-url-${index}`" /></label>
          <p v-if="entry.updated_at" class="text-xs text-gray-500">{{ t('qqbot.knowledge.updatedAt') }}: {{ entry.updated_at }}</p>
          <p v-if="issue" class="text-xs text-red-600 dark:text-red-400">{{ issue.message }}</p>
        </div>
      </article>
    </div>
    <p id="qq-knowledge-scope" class="text-xs leading-5 text-gray-500">{{ t('qqbot.knowledge.scope') }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QQSiteKnowledgeConfig, QQSiteKnowledgeEntry } from '@/api/qqbot'
import Icon from '@/components/icons/Icon.vue'
import { byteLength } from './fieldValidity'

const value = defineModel<QQSiteKnowledgeConfig>({ required: true })
const { t } = useI18n()
const maxEntries = 160
const maxCharacters = 120000
const introLimit = 12000
const root = ref<HTMLElement>()
const textarea = ref<HTMLTextAreaElement | null>(null)
const search = ref(''), filter = ref('all'), expanded = ref('')
const removed = ref<{ entry: QQSiteKnowledgeEntry; index: number }>()
const keywordDrafts = ref<Record<string, string>>({})
watch(() => value.value, () => {
  keywordDrafts.value = {}
  removed.value = undefined
  if (!value.value.entries?.some(entry => entry.id === expanded.value)) expanded.value = ''
}, { flush: 'sync' })
const entries = computed(() => value.value.entries ?? [])
const introCount = computed(() => Array.from(value.value.content).length)
const enabledCount = computed(() => entries.value.filter(entry => entry.enabled).length)
const characterCount = computed(() => introCount.value + entries.value.reduce((total, entry) =>
  total + Array.from(entry.title + entry.category + entry.content + entry.url + entry.keywords.join('')).length, 0))
const rows = computed(() => entries.value.map((entry, index) => ({ entry, index, issue: entryIssue(entry) })))
const filtered = computed(() => {
  const term = search.value.trim().toLowerCase()
  return rows.value.filter(({ entry, issue }) => {
    // Keep the editor in place when a change makes the row stop matching.
    if (entry.id === expanded.value) return true
    if (filter.value === 'invalid' && !issue) return false
    if (filter.value === 'enabled' && !entry.enabled) return false
    if (filter.value === 'disabled' && entry.enabled) return false
    return !term || [entry.title, entry.category, entry.content, ...entry.keywords].join(' ').toLowerCase().includes(term)
  })
})
watch([filter, search], () => { expanded.value = '' }, { flush: 'sync' })
function resetFilter() { search.value = ''; filter.value = 'all' }
function focusEntry(index: number, field: string) {
  const entry = entries.value[index]
  if (!entry) return
  resetFilter()
  expanded.value = entry.id
  void nextTick(() => {
    const input = root.value?.querySelector<HTMLElement>('[data-testid="knowledge-entry-' + field + '-' + index + '"]')
    input?.focus()
    input?.scrollIntoView?.({ block: 'center' })
  })
}
function addReviewDraft(question: string) {
  return addEntry(Array.from(question.replace(/\s+/gu, ' ').trim()).slice(0, 120).join(''))
}
function addEntry(title = '') {
  if (entries.value.length >= maxEntries) return false
  const id = 'knowledge_' + crypto.randomUUID().replace(/-/g, '')
  value.value.entries = [...entries.value, { id, title, category: '', content: '', url: '', keywords: [], enabled: false, updated_at: '' }]
  focusEntry(entries.value.length - 1, title ? 'content' : 'title')
  return true
}
function removeEntry(index: number) {
  const entry = entries.value[index]
  if (!entry) return
  if (removed.value) delete keywordDrafts.value[removed.value.entry.id]
  removed.value = { index, entry }
  if (entry.id === expanded.value) expanded.value = ''
  value.value.entries = entries.value.filter((_, i) => i !== index)
}
function undoRemoval() {
  if (!removed.value || entries.value.length >= maxEntries) return
  const { index, entry } = removed.value
  entries.value.splice(index, 0, entry)
  removed.value = undefined
  focusEntry(index, 'title')
}
function setKeywords(index: number, text: string) {
  const entry = entries.value[index]
  if (entry) {
    keywordDrafts.value[entry.id] = text
    entry.keywords = text.split(/[,，]/).map(word => word.trim()).filter(Boolean)
  }
}
function hasControl(text: string) {
  return Array.from(text).some(char => { const code = char.codePointAt(0)!; return code < 32 || (code >= 127 && code <= 159) })
}
function validSourceURL(text: string) {
  try { const url = new URL(text); return ['http:', 'https:'].includes(url.protocol) && !!url.hostname && !url.username && !url.password && !/\s/u.test(text) && !hasControl(text) } catch { return false }
}
function entryIssue(entry: QQSiteKnowledgeEntry) {
  const invalid = (field: string, message: string) => ({ field, message: t('qqbot.knowledge.' + message) })
  if (hasControl(entry.title)) return invalid('title', 'entryControl')
  if (hasControl(entry.category)) return invalid('category', 'entryControl')
  if (entry.keywords.some(hasControl)) return invalid('keywords', 'entryControl')
  if (entry.enabled && !entry.title.trim()) return invalid('title', 'entryRequired')
  if (entry.enabled && !entry.content.trim()) return invalid('content', 'entryRequired')
  if (Array.from(entry.title).length > 120) return invalid('title', 'entryTooLong')
  if (Array.from(entry.category).length > 60) return invalid('category', 'entryTooLong')
  if (Array.from(entry.content).length > 8000) return invalid('content', 'entryTooLong')
  if (entry.keywords.length > 12 || entry.keywords.some(word => !word.trim() || Array.from(word).length > 60)) return invalid('keywords', 'entryTooLong')
  if (entry.url && (byteLength(entry.url) > 2048 || !validSourceURL(entry.url))) return invalid('url', 'invalidURL')
}
const generalError = computed(() => {
  if (introCount.value > introLimit) return t('qqbot.assistant.introTooLong', { max: introLimit })
  if (characterCount.value > maxCharacters) return t('qqbot.knowledge.tooLong', { max: maxCharacters })
  if (entries.value.length > maxEntries) return t('qqbot.knowledge.tooMany')
  return ''
})
const problem = computed(() => generalError.value ? undefined : rows.value.find(row => row.issue))
const validationError = computed(() => {
  if (generalError.value) return generalError.value
  if (problem.value?.issue) return problem.value.issue.message
  if (value.value.enabled && !value.value.content.trim() && !enabledCount.value) return t('qqbot.knowledge.required')
  return ''
})
function revealInvalid() {
  if (!problem.value?.issue) return false
  focusEntry(problem.value.index, problem.value.issue.field)
  return true
}
defineExpose({ revealInvalid, addReviewDraft })
watch([textarea, validationError], ([field, error]) => field?.setCustomValidity(error), { flush: 'post', immediate: true })
</script>
