<template>
  <section v-show="active" class="card min-w-0 space-y-4 p-4 sm:p-5" data-testid="qq-lab">
    <header class="flex flex-wrap items-end justify-between gap-3">
      <div>
        <h2 class="text-lg font-semibold">{{ t(qualityView ? 'qqbot.editor.views.quality' : 'qqbot.editor.views.lab') }}</h2>
        <p class="mt-1 text-xs text-gray-500">{{ t(qualityView ? 'qqbot.lab.qualityHelp' : 'qqbot.lab.help') }}</p>
      </div>
      <div v-if="!fixedGroup" class="flex min-w-0 max-w-full items-end gap-2">
        <label class="min-w-0 space-y-1 text-sm">{{ t('qqbot.group') }}
          <select v-model="group" class="input max-w-full" data-testid="qq-lab-group">
            <option v-for="id in saved.allowed_groups" :key="id" :value="id">{{ groupCaption(id, saved.group_policies?.find(policy => policy.group_id === id)?.label, names?.[id]) }}</option>
          </select>
        </label>
        <button type="button" class="btn btn-secondary shrink-0" :disabled="!validScope || busy" @click="refresh">{{ t('common.refresh') }}</button>
      </div>
    </header>
    <p v-if="!validScope" role="status" class="text-sm text-amber-700 dark:text-amber-300">{{ t('qqbot.lab.noGroup') }}</p>
    <p v-if="error" role="alert" class="break-words text-sm text-red-600">{{ error }}</p>
    <p v-if="notice" role="status" class="text-sm text-primary-700 dark:text-primary-300">{{ notice }}</p>
    <template v-if="validScope && active">
      <template v-if="qualityView">
        <p v-if="loading" class="text-sm text-gray-500" role="status">{{ t('common.loading') }}</p>
        <QQAnswerQuality v-else-if="quality" :data="quality" @lab="emit('view', 'lab')" @replay="replay" @knowledge="emit('knowledge', $event)" />
      </template>
      <template v-else>
        <div class="rounded-xl bg-gray-50 p-3 text-xs leading-5 dark:bg-dark-800">
          <label v-if="changes" class="mb-1 flex items-center gap-2 text-sm font-medium">
            <input v-model="compare" data-testid="qq-lab-compare" type="checkbox" />{{ t('qqbot.lab.compare') }}
          </label>
          <p>{{ t(changes ? 'qqbot.lab.draftHelp' : 'qqbot.lab.noDraft') }}</p>
          <p v-if="connectionChanged" class="mt-1 font-medium text-amber-700 dark:text-amber-300">{{ t('qqbot.lab.connectionHelp') }}</p>
        </div>
        <div class="grid gap-3 text-sm sm:grid-cols-2">
          <label class="min-w-0 space-y-1">{{ t('qqbot.lab.scene') }}
            <select v-model="item.scene" data-testid="qq-lab-scene" class="input">
              <option v-for="scene in scenarios" :key="scene" :value="scene">{{ t('qqbot.lab.scenes.' + scene) }}</option>
            </select>
          </label>
          <label class="min-w-0 space-y-1">{{ t('qqbot.lab.expected') }}
            <select v-model="item.expected" class="input" data-testid="qq-lab-expected">
              <option value="">{{ t('qqbot.lab.noExpected') }}</option>
              <option v-for="action in actions" :key="action" :value="action">{{ t('qqbot.lab.actions.' + action) }}</option>
            </select>
          </label>
        </div>
        <label class="block space-y-1 text-sm">{{ t('qqbot.chatPreview.question') }}
          <textarea ref="question" v-model="item.question" rows="3" class="input" data-testid="qq-lab-question" :placeholder="t('qqbot.lab.placeholder')" />
        </label>
        <p v-if="item.scene === 'image'" class="text-xs text-gray-500">{{ t('qqbot.lab.imageHint') }}</p>
        <div class="flex flex-wrap gap-2">
          <button v-for="example in examples" :key="example.question" type="button" class="rounded-full border px-3 py-1 text-xs hover:border-primary-500 dark:border-dark-700" @click="load(example)">{{ example.question }}</button>
        </div>
        <div v-for="(turn, index) in item.history" :key="index" class="space-y-2 rounded-lg border p-3 text-xs dark:border-dark-700">
          <div class="flex items-center justify-between">
            <span>{{ t('qqbot.lab.previous', { n: index + 1 }) }}</span>
            <button type="button" class="text-primary-600" @click="item.history?.splice(index, 1)">{{ t('common.delete') }}</button>
          </div>
          <label class="block">{{ t('qqbot.chatPreview.question') }}<textarea v-model="turn.question" rows="2" class="input" maxlength="1000" /></label>
          <label class="block">{{ t('qqbot.lab.answer') }}<textarea v-model="turn.answer" rows="2" class="input" maxlength="1500" /></label>
        </div>
        <div class="flex flex-wrap items-center gap-4">
          <button type="button" class="text-xs font-medium text-primary-700 disabled:text-gray-400 dark:text-primary-300" :disabled="(item.history?.length || 0) >= 4" @click="addHistory">+ {{ t('qqbot.lab.addHistory') }}</button>
          <label class="min-w-0 grow text-xs">{{ t('qqbot.lab.contains') }}
            <input v-model="item.expected_text" maxlength="120" class="input mt-1" data-testid="qq-lab-contains" />
          </label>
        </div>
        <div class="flex flex-wrap items-center gap-3">
          <button type="button" class="btn btn-primary" data-testid="qq-lab-check" :disabled="!canRun" @click="run()">{{ t('qqbot.lab.check') }}</button>
          <button v-if="item.scene === 'direct'" type="button" class="btn btn-secondary" data-testid="qq-lab-live" :disabled="!canRun || !saved.enabled" @click="run(undefined, true)">{{ t(usingDraft ? 'qqbot.lab.liveCompare' : 'qqbot.lab.live') }}</button>
          <button v-if="!fixedGroup" type="button" class="text-sm text-primary-700 dark:text-primary-300" data-testid="qq-lab-enroll" :aria-expanded="enroll" @click="enroll = !enroll">{{ t('qqbot.lab.toCase') }}</button>
          <button v-if="running" type="button" class="text-sm text-red-600" @click="stop">{{ t('qqbot.lab.stop') }}</button>
        </div>
        <p v-if="running" role="status" class="text-xs text-gray-500">{{ t('qqbot.chatPreview.running') }}</p>
        <p v-else-if="item.scene === 'direct' && !saved.enabled" class="text-xs text-amber-700 dark:text-amber-300">{{ t('qqbot.editor.trialDisabled') }}</p>
        <div v-if="enroll" class="space-y-2 rounded-lg bg-amber-50 p-3 text-xs leading-5 text-amber-800 dark:bg-amber-950/40 dark:text-amber-200">
          <p>{{ t('qqbot.lab.enrollHelp') }}</p>
          <button type="button" class="btn btn-secondary text-xs" data-testid="qq-lab-save-case" :disabled="!canAdd" @click="changeCase()">{{ t('qqbot.lab.addCase') }}</button>
        </div>
        <div v-if="result" ref="resultPanel" data-testid="qq-lab-result" class="grid min-w-0 gap-3" :class="result.draft ? 'xl:grid-cols-2' : ''">
          <QQLabTrace :trace="result.saved" />
          <QQLabTrace v-if="result.draft" :trace="result.draft" draft />
        </div>
        <QQRegressionSuite v-if="!fixedGroup" :custom="quality?.cases || []" :results="suite" :busy="busy" @run="run" @load="load" @remove="changeCase" />
      </template>
    </template>
  </section>
</template>
<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { qqbotAPI, type QQAnswerQuality as QualityData, type QQAnswerReview, type QQBotConfig, type QQLabComparison, type QQReviewCase, type QQReviewScope } from '@/api/qqbot'
import { requestConfirmation } from '@/composables/useDialogRequest'
import { useQQIdentityLabels } from '@/composables/useQQIdentityLabels'
import { actions, comparisonDraft, regressionExamples, scenarios } from './assistantLab'
import QQLabTrace from './QQLabTrace.vue'
import QQAnswerQuality from './QQAnswerQuality.vue'
import QQRegressionSuite from './QQRegressionSuite.vue'

const props = defineProps<{
  saved: QQBotConfig; draft: QQBotConfig; names?: Record<string, string>
  view?: string; preferredGroup?: unknown; fixedGroup?: string
}>()
const emit = defineEmits<{ view: [view: 'lab' | 'quality']; knowledge: [question: string] }>()
const { t } = useI18n()
const { groupCaption } = useQQIdentityLabels()
const qualityView = computed(() => props.view === 'quality')
const active = computed(() => props.view === 'lab' || qualityView.value)
const group = ref('')
const scope = computed<QQReviewScope>(() => ({ app_id: props.saved.app_id, sandbox: props.saved.sandbox, group_id: group.value }))
const validScope = computed(() => !!scope.value.app_id && props.saved.allowed_groups.includes(group.value) && props.draft.app_id === props.saved.app_id && props.draft.sandbox === props.saved.sandbox)
const quality = ref<QualityData>()
const compare = ref(true), enroll = ref(false)
const changes = computed(() => validScope.value && active.value ? comparisonDraft(props.saved, props.draft, group.value) : undefined)
const usingDraft = computed(() => compare.value && !!changes.value)
const connectionChanged = computed(() => props.draft.ai_connection !== props.saved.ai_connection || props.draft.site_group_id !== props.saved.site_group_id || !!props.draft.api_key || props.draft.base_url !== props.saved.base_url || !!props.draft.clear_api_key || !!props.draft.fallback_api_key)
const item = ref<QQReviewCase>(emptyCase())
const question = ref<HTMLTextAreaElement>(), resultPanel = ref<HTMLElement>()
const examples = regressionExamples.filter((_, index) => [4, 6, 8, 11, 13, 24].includes(index))
const result = ref<QQLabComparison>(), suite = ref<QQLabComparison[]>([])
const loading = ref(false), running = ref(false), updating = ref(false)
const busy = computed(() => loading.value || running.value || updating.value)
const error = ref(''), notice = ref('')
const length = computed(() => Array.from(item.value.question.trim()).length)
const canRun = computed(() => !busy.value && validScope.value && length.value > 0 && length.value <= 6000 && !item.value.history?.some(h => !h.question.trim() || !h.answer.trim()))
const canAdd = computed(() => canRun.value && length.value <= 600 && !!item.value.expected && !item.value.history?.length && !!quality.value && quality.value.cases.length < 30)
let current = 0, read = 0, runID = 0
let pending: AbortController | undefined
function emptyCase(): QQReviewCase { return { scene: 'direct', question: '', expected: '', expected_text: '' } }
function stop() {
  runID++
  pending?.abort()
  pending = undefined
  running.value = false
}
function clear() {
  stop()
  current++
  read++
  loading.value = false
  updating.value = false
  quality.value = undefined
  result.value = undefined
  suite.value = []
  error.value = ''
  notice.value = ''
}
watch([() => props.fixedGroup, () => props.preferredGroup, () => props.saved.allowed_groups], ([fixed, preferred, groups]) => {
  group.value = fixed || (typeof preferred === 'string' && groups.includes(preferred) ? preferred : groups.includes(group.value) ? group.value : groups[0] || '')
}, { immediate: true, deep: true })
watch([group, () => props.saved.app_id, () => props.saved.sandbox, validScope], () => {
  item.value = emptyCase()
  enroll.value = false
})
watch([() => props.view, group, validScope, () => props.saved], () => {
  clear()
  if (active.value && validScope.value && !props.fixedGroup) void refresh()
}, { immediate: true })
watch([compare, () => JSON.stringify(changes.value)], () => { stop(); result.value = undefined; suite.value = [] })
watch(item, () => { stop(); result.value = undefined; notice.value = ''; error.value = '' }, { deep: true, flush: 'sync' })
onBeforeUnmount(clear)

async function refresh() {
  if (!validScope.value || !active.value || props.fixedGroup) return
  const id = ++read
  loading.value = true
  error.value = ''
  try {
    const data = await qqbotAPI.answerQuality(scope.value)
    if (id !== read) return
    if (JSON.stringify(data.cases) !== JSON.stringify(quality.value?.cases)) suite.value = []
    quality.value = data
  } catch (e) {
    if (id === read) error.value = (e as Error).message || t('common.error')
  } finally { if (id === read) loading.value = false }
}
function addHistory() {
  item.value.history = [...item.value.history || [], { question: '', answer: '' }]
}
function load(value: QQReviewCase, add = false) {
  item.value = { ...emptyCase(), ...value, history: value.history?.map(h => ({ ...h })) }
  enroll.value = add
  void nextTick(() => { question.value?.focus(); question.value?.scrollIntoView?.({ block: 'center' }) })
}
function replay(review: QQAnswerReview, add: boolean) {
  emit('view', 'lab')
  load({ scene: review.route === 'ambient' ? 'ambient' : 'direct', question: review.question, expected: review.reason === 'interruption' ? 'silence' : '' }, add)
}
async function changeCase(removeID?: string) {
  if (busy.value || (!removeID && !canAdd.value)) return
  const id = current
  updating.value = true
  error.value = ''; notice.value = ''
  try {
    if (removeID) {
      if (!await requestConfirmation(t('qqbot.lab.confirmRemove'), { danger: true }) || current !== id) return
      await qqbotAPI.deleteReviewCase(scope.value, removeID)
    } else {
      const { scene, question, expected, expected_text } = item.value
      await qqbotAPI.saveReviewCase(scope.value, { scene, question: question.trim(), expected, expected_text: expected_text?.trim() })
    }
    if (current !== id) return
    enroll.value = false
    notice.value = t(removeID ? 'qqbot.lab.removed' : 'qqbot.lab.added')
    await refresh()
  } catch (e) {
    if (current === id) error.value = (e as Error).message || t('common.error')
  } finally { if (current === id) updating.value = false }
}

async function run(batch?: QQReviewCase[], live = false) {
  if (busy.value || !validScope.value || (!batch && !canRun.value) || (live && (batch || !props.saved.enabled || item.value.scene !== 'direct'))) return
  const id = ++runID
  running.value = true
  error.value = ''; notice.value = ''
  try {
    if (live && (!await requestConfirmation(t('qqbot.lab.confirmLive', { count: usingDraft.value ? 2 : 1 })) || runID !== id)) return
    if (batch) suite.value = []
    else result.value = undefined
    pending = new AbortController()
    const results = await qqbotAPI.assistantLab({
      ...scope.value, cases: batch || [{ ...item.value, question: item.value.question.trim(), expected_text: item.value.expected_text?.trim() }],
      versions: props.saved.section_versions, ...(usingDraft.value ? { draft: changes.value } : {}), ...(live ? { confirm_live: true } : {})
    }, pending.signal)
    if (runID !== id) return
    if (batch) suite.value = results
    else {
      result.value = results[0]
      void nextTick(() => resultPanel.value?.scrollIntoView?.({ block: 'nearest' }))
    }
  } catch (e) {
    if (runID === id) error.value = (e as Error).message || t('common.error')
  } finally { if (runID === id) { running.value = false; pending = undefined } }
}
</script>
