<template>
  <section class="card overflow-hidden" :aria-busy="busy">
    <header class="card-header flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="font-semibold">{{ tr('workflow') }}</h2>
        <p class="input-hint">{{ tr('workflowHint') }}</p>
      </div>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="!draft || busy || questionCount >= 100" @click="edit()">
        <Icon name="plus" size="sm" />{{ tr('addQuestion') }}
      </button>
    </header>
    <p v-if="error" role="alert" class="px-5 pt-4 text-sm text-red-600">
      {{ error }} <button class="underline" :disabled="busy" @click="load">{{ t('common.refresh') }}</button>
    </p>
    <p v-if="!draft && busy" role="status" class="p-5 text-sm">{{ t('common.loading') }}</p>
    <template v-if="draft">
      <ol class="divide-y divide-gray-100 dark:divide-dark-700">
        <li v-for="(q, index) in draft.questions" :key="q.id" class="flex flex-wrap items-center gap-3 px-5 py-3" :data-question="q.id">
          <label class="flex min-w-0 flex-1 cursor-pointer items-center gap-3">
            <input v-model="q.enabled" type="checkbox" class="accent-primary-600" :disabled="busy" />
            <span class="min-w-0 break-words">
              <span class="block font-medium">{{ q.name }}</span>
              <span class="text-xs text-gray-500 dark:text-gray-400">{{ tr(kindLabels[q.kind]) }}</span>
            </span>
          </label>
          <button type="button" class="btn btn-secondary btn-sm" :aria-label="tr('moveUp') + ' · ' + q.name" :disabled="busy || index === 0" @click="move(index, -1)"><Icon name="arrowUp" size="sm" /></button>
          <button type="button" class="btn btn-secondary btn-sm" :aria-label="tr('moveDown') + ' · ' + q.name" :disabled="busy || index === draft.questions.length - 1" @click="move(index, 1)"><Icon name="arrowDown" size="sm" /></button>
          <span v-if="isProbeKind(q.kind)" class="w-14 text-center text-xs text-gray-500 dark:text-gray-400">{{ tr('builtInStep') }}</span>
          <button v-else type="button" class="btn btn-secondary btn-sm w-14" :disabled="busy" @click="edit(q)">{{ t('common.edit') }}</button>
        </li>
      </ol>
      <div v-if="selected.some(q => isProbeKind(q.kind))" class="space-y-1 border-t border-gray-100 px-5 py-3 text-xs text-gray-600 dark:border-dark-700 dark:text-gray-300">
        <p>{{ tr('workflowProbeHint') }}</p>
        <p>{{ tr('probeRetryHint') }}</p>
      </div>
      <footer class="flex flex-wrap items-center justify-between gap-3 border-t border-gray-100 px-5 py-4 dark:border-dark-700">
        <p v-if="!selected.length" class="text-sm text-amber-700">{{ tr('selectQuestion') }}</p>
        <p v-else-if="selected.length > 32" class="text-sm text-amber-700">{{ tr('tooManySelected') }}</p>
        <p v-else class="min-w-0 break-words text-sm">{{ selected.map(q => q.name).join(' → ') }}</p>
        <div class="flex items-center gap-3">
          <span v-if="saved && !dirty" role="status" class="text-sm text-green-700">{{ tr('workflowSaved') }}</span>
          <button type="button" data-save-workflow class="btn btn-primary" :disabled="busy || !dirty || !selected.length || selected.length > 32" @click="save">{{ t('common.save') }}</button>
        </div>
      </footer>
    </template>

    <BaseDialog :show="!!editing" :title="tr(isNew ? 'addQuestion' : 'editQuestion')" width="wide" @close="editing = undefined">
      <form v-if="editing" id="question-form" class="space-y-4" @submit.prevent="apply">
        <label class="input-label block">{{ tr('questionName') }}<input v-model.trim="editing.name" required maxlength="100" class="input mt-1 w-full" /></label>
        <label class="input-label block">{{ tr('questionKind') }}
          <select v-model="editing.kind" class="input mt-1 w-full">
            <option value="number">{{ tr('numberQuestion') }}</option>
            <option value="html">{{ tr('artQuestion') }}</option>
          </select>
        </label>
        <label class="input-label block">{{ tr('questionPrompt') }}<textarea v-model="editing.prompt" required maxlength="32000" rows="6" class="input mt-1 w-full" /></label>
        <label v-if="editing.kind === 'number'" class="input-label block">{{ tr('questionAnswer') }}<input v-model.number="editing.answer" required type="number" step="any" class="input mt-1 w-full" /></label>
      </form>
      <template #footer>
        <button type="button" class="btn btn-secondary" @click="editing = undefined">{{ t('common.cancel') }}</button>
        <button type="submit" form="question-form" class="btn btn-primary" :disabled="!valid">{{ tr('applyQuestion') }}</button>
      </template>
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { requestConfirmation } from '@/composables/useDialogRequest'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { getIntelligenceWorkflow, setIntelligenceWorkflow } from '@/api/admin/intelligence'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import type { IntelligenceQuestion, IntelligenceWorkflow } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'

const { t } = useI18n()
const tr = (key: string) => t('channelMonitorV2.intelligence.' + key)
const draft = ref<IntelligenceWorkflow>()
const baseline = ref('')
const busy = ref(false), saved = ref(false), error = ref('')
const editing = ref<IntelligenceQuestion>()
const isNew = computed(() => !draft.value?.questions.some(q => q.id === editing.value?.id))
const selected = computed(() => draft.value?.questions.filter(q => q.enabled) ?? [])
const valid = computed(() => editing.value?.name.trim() && editing.value.prompt.trim() && (editing.value.kind === 'html' || Number.isFinite(editing.value.answer)))
const dirty = computed(() => !!draft.value && JSON.stringify(draft.value.questions) !== baseline.value)
const questionCount = computed(() => draft.value?.questions.filter(q => !isProbeKind(q.kind)).length ?? 0)
const kindLabels = { number: 'numberQuestion', html: 'artQuestion', fingerprint: 'workflowFingerprint', capability: 'workflowCapability' }
function install(config: IntelligenceWorkflow) {
  // Older workflows have no built-in diagnostics. Offer them without changing the active sequence on load.
  const questions = config.questions.map(q => ({ ...q }))
  for (const kind of ['fingerprint', 'capability'] as const) {
    if (questions.some(q => q.id === kind)) continue
    const other = questions.findIndex(q => q.kind === (kind === 'fingerprint' ? 'capability' : 'fingerprint'))
    const pelican = questions.findIndex(q => q.id === 'pelican')
    const index = other >= 0 ? other + (kind === 'capability' ? 1 : 0) : pelican >= 0 ? pelican : questions.length
    questions.splice(index, 0, { id: kind, name: tr('probeKind.' + kind), kind, prompt: '', enabled: false })
  }
  draft.value = { ...config, questions }
  baseline.value = JSON.stringify(questions)
}
async function load() {
  if (busy.value) return
  if (dirty.value && !(await requestConfirmation(tr('discardQuestions'), { danger: true }))) return
  busy.value = true
  error.value = ''
  saved.value = false
  try { install(await getIntelligenceWorkflow()) }
  catch (e) { error.value = extractApiErrorMessage(e, tr('loadError')) }
  finally { busy.value = false }
}
function edit(question?: IntelligenceQuestion) {
  editing.value = question ? { ...question } : {
    id: 'q-' + Array.from(crypto.getRandomValues(new Uint32Array(4)), n => n.toString(16).padStart(8, '0')).join(''),
    name: '', kind: 'number', prompt: '', enabled: true,
  }
}
function isProbeKind(kind: IntelligenceQuestion['kind']) { return kind === 'fingerprint' || kind === 'capability' }
function apply() {
  if (!editing.value || !draft.value || !valid.value) return
  const q = { ...editing.value }
  if (q.kind === 'html') delete q.answer
  const i = draft.value.questions.findIndex(item => item.id === q.id)
  if (i === -1) draft.value.questions.push(q)
  else draft.value.questions[i] = q
  editing.value = undefined
  saved.value = false
}
function move(index: number, offset: number) {
  if (!draft.value) return
  const list = draft.value.questions
  list.splice(index + offset, 0, ...list.splice(index, 1))
}
async function save() {
  if (!draft.value || !dirty.value || !selected.value.length || selected.value.length > 32 || busy.value) return
  busy.value = true
  error.value = ''
  try {
    install(await setIntelligenceWorkflow(draft.value))
    saved.value = true
  } catch (e) { error.value = extractApiErrorMessage(e, tr('saveError')) }
  finally { busy.value = false }
}
onMounted(load)
defineExpose({ load })
</script>
