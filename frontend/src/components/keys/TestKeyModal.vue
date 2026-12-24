<template>
  <BaseDialog
    :show="show"
    :title="t('keys.test.title')"
    width="normal"
    :close-on-escape="!running"
    :show-close-button="!running"
    @close="close"
  >
    <form id="test-key-form" class="space-y-4" @submit.prevent="run">
      <div
        v-if="apiKey"
        class="flex items-center justify-between gap-3 rounded-xl border border-gray-200 bg-gradient-to-r from-gray-50 to-gray-100 p-3 dark:border-dark-500 dark:from-dark-700 dark:to-dark-600"
        data-test="test-key-info"
      >
        <div class="flex min-w-0 items-center gap-3">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-gradient-to-br from-primary-500 to-primary-600">
            <Icon name="play" size="md" class="text-white" :stroke-width="2" />
          </div>
          <div class="min-w-0">
            <div class="truncate font-semibold text-gray-900 dark:text-gray-100" :title="apiKey.name">{{ apiKey.name }}</div>
            <div class="flex items-center gap-1.5 text-xs text-gray-500 dark:text-gray-400">
              <span class="shrink-0 rounded bg-gray-200 px-1.5 py-0.5 text-[10px] font-medium dark:bg-dark-500">API KEY</span>
              <span class="truncate" :title="apiKey.group?.name">{{ apiKey.group?.name || t('keys.noGroup') }}</span>
            </div>
          </div>
        </div>
        <span
          :class="[
            'shrink-0 rounded-full px-2.5 py-1 text-xs font-semibold',
            apiKey.status === 'active'
              ? 'bg-green-100 text-green-700 dark:bg-green-500/20 dark:text-green-400'
              : 'bg-gray-100 text-gray-600 dark:bg-gray-700 dark:text-gray-400'
          ]"
        >{{ apiKey.status }}</span>
      </div>

      <div v-if="mode !== 'search'" class="space-y-1.5">
        <label for="key-test-model" class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('keys.test.model') }}</label>
        <Select
          id="key-test-model"
          v-model="model"
          :options="modelOptions"
          :disabled="running || loadingModels"
          :searchable="true"
          creatable
          :aria-label="t('keys.test.model')"
          :placeholder="loadingModels ? t('common.loading') : t('keys.test.modelPlaceholder')"
          :search-placeholder="t('keys.test.modelPlaceholder')"
        />
        <p v-if="modelsError" class="text-xs text-amber-700 dark:text-amber-300" role="alert">
          {{ modelsError }}
          <button type="button" class="underline" :disabled="running || loadingModels" @click="loadModels">{{ t('admin.accounts.retryModels') }}</button>
        </p>
      </div>

      <div v-if="modeOptions.length > 1" class="space-y-1.5">
        <label for="key-test-mode" class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('keys.test.mode') }}</label>
        <Select
          id="key-test-mode"
          v-model="selectedMode"
          :options="modeOptions"
          :disabled="running || loadingModels"
          :aria-label="t('keys.test.mode')"
        />
        <p v-if="mode === 'compact'" class="input-hint">{{ t('keys.test.compactHint') }}</p>
      </div>

      <p v-if="imageDisabled" role="alert" class="text-sm text-amber-700 dark:text-amber-300">
        {{ t('keys.test.imageDisabled') }}
      </p>
      <TextArea
        v-else-if="mode === 'image' || mode === 'search'"
        id="key-test-prompt"
        v-model="prompt"
        :label="mode === 'image' ? t('admin.accounts.imagePromptLabel') : t('admin.accounts.grok.searchQueryLabel')"
        :placeholder="mode === 'image' ? t('admin.accounts.imagePromptPlaceholder') : t('admin.accounts.grok.searchQueryPlaceholder')"
        :disabled="running"
        :rows="mode === 'image' ? 3 : 2"
        required
      />

      <div class="rounded-lg bg-amber-50 px-3 py-2 text-xs leading-relaxed text-amber-800 dark:bg-amber-900/20 dark:text-amber-200" data-test="test-billing-notice">
        <p>{{ t('keys.test.billingHint') }}</p>
      </div>

      <div class="relative">
        <div
          ref="terminal"
          class="max-h-[240px] min-h-[120px] space-y-2 overflow-y-auto rounded-xl border border-gray-700 bg-gray-900 p-4 font-mono text-sm dark:border-gray-800 dark:bg-black"
          role="log"
          aria-live="polite"
          :aria-label="t('keys.test.output')"
          data-test="test-console"
        >
          <div v-if="!running && !result && !error" class="flex items-start gap-2 text-gray-400">
            <Icon name="play" size="sm" class="mt-0.5 shrink-0" :stroke-width="2" />
            <span>{{ t('keys.test.ready') }}</span>
          </div>
          <template v-else>
            <p class="break-words pr-8 text-xs text-cyan-300">{{ requestSummary }}</p>
            <div v-if="running" role="status" class="flex items-center gap-2 text-yellow-400">
              <Icon name="refresh" size="sm" class="shrink-0 animate-spin" :stroke-width="2" />
              <span>{{ streamingText ? t('admin.accounts.response') : t('keys.test.connecting') }}</span>
            </div>
            <pre v-if="streamingText && !result" class="whitespace-pre-wrap break-words font-mono text-green-400">{{ streamingText }}<span v-if="running" class="animate-pulse">_</span></pre>
            <div v-if="result" class="space-y-3" data-test="test-result">
              <pre class="whitespace-pre-wrap break-words font-mono text-green-400">{{ responseText }}</pre>
              <p class="break-words text-xs text-gray-400">{{ resultSummary }}</p>
              <div class="flex items-center gap-2 border-t border-gray-700 pt-3 text-green-400">
                <Icon name="check" size="sm" :stroke-width="2" />
                <span>{{ t('keys.test.success') }}</span>
              </div>
            </div>
            <div v-if="error" role="alert" class="flex items-start gap-2 text-red-400" data-test="test-error">
              <Icon name="x" size="sm" class="mt-0.5 shrink-0" :stroke-width="2" />
              <span class="whitespace-pre-wrap break-words">{{ error }}</span>
            </div>
          </template>
        </div>
        <button
          v-if="result || error"
          type="button"
          class="absolute right-2 top-2 rounded-lg bg-gray-800 p-1.5 text-gray-400 hover:text-white"
          :title="t('admin.accounts.copyOutput')"
          :aria-label="t('admin.accounts.copyOutput')"
          data-test="copy-test-output"
          @click="copyOutput"
        >
          <Icon name="copy" size="sm" />
        </button>
      </div>

      <div v-if="result?.images?.length" class="flex flex-wrap justify-center gap-3">
        <button
          v-for="(image, index) in result.images"
          :key="index"
          type="button"
          aria-haspopup="dialog"
          class="overflow-hidden rounded-xl border border-gray-200 dark:border-dark-500"
          @click="previewImage = image"
        >
          <img :src="image" referrerpolicy="no-referrer" :alt="t('admin.accounts.imagePreviewAlt', { index: index + 1 })" class="max-h-[300px] w-full object-contain" />
        </button>
      </div>
      <BaseDialog :show="!!previewImage" :title="t('common.imagePreview')" width="wide" :z-index="60" close-on-click-outside @close="previewImage = ''">
        <img v-if="previewImage" :src="previewImage" referrerpolicy="no-referrer" :alt="t('admin.accounts.imageLightboxAlt')" class="mx-auto block max-h-[68dvh] max-w-full rounded-xl object-contain" />
      </BaseDialog>

      <div v-if="!running && !result && !error" class="flex flex-wrap items-center justify-between gap-2 px-1 text-xs text-gray-500 dark:text-gray-400">
        <span class="flex min-w-0 items-center gap-1">
          <Icon name="grid" size="sm" class="shrink-0" :stroke-width="2" />
          <span class="max-w-[240px] truncate">{{ displayModel }}</span>
        </span>
        <span class="flex min-w-0 items-center gap-1">
          <Icon name="chat" size="sm" class="shrink-0" :stroke-width="2" />
          <span class="max-w-[200px] truncate">{{ modeSummary }}</span>
        </span>
      </div>
      <p v-if="result" class="text-xs text-gray-500 dark:text-gray-400">{{ t('keys.test.usageHint') }}</p>
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" :disabled="running" @click="close">{{ t('common.close') }}</button>
      <button
        class="btn btn-primary"
        type="submit"
        form="test-key-form"
        :disabled="!canStartTest"
        data-test="run-key-test"
      >
        <Icon :name="running || result || error ? 'refresh' : 'play'" size="sm" :class="running && 'animate-spin'" :stroke-width="2" />
        {{ running ? t('keys.test.running') : result || error ? t('keys.test.retry') : t('keys.test.start') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import TextArea from '@/components/common/TextArea.vue'
import { useClipboard } from '@/composables/useClipboard'
import { Icon } from '@/components/icons'
import { getKeyTestModels, KeyTestError, keyTestErrorMessage, runKeyTest, type KeyTestMode, type KeyTestResult } from '@/api/keyTest'
import type { ApiKey } from '@/types'

const props = defineProps<{ show: boolean; apiKey: ApiKey | null }>()
const emit = defineEmits<{ close: []; tested: [] }>()
const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const model = ref('')
const models = ref<string[]>([])
const selectedMode = ref<KeyTestMode>('regular')
const prompt = ref('')
const platform = computed(() => props.apiKey?.group?.platform)
const isGrok = computed(() => platform.value === 'grok')
const isOpenAIOrComposite = computed(() => platform.value === 'openai' || platform.value === 'composite')

function isImageModel(id: string) {
  const name = id.trim().toLowerCase()
  if (name.startsWith('gpt-image-')) return isOpenAIOrComposite.value
  if (/^grok-imagine(?:$|-edit$|-image)/.test(name)) return isGrok.value || isOpenAIOrComposite.value
  return (isOpenAIOrComposite.value || platform.value === 'gemini' || platform.value === 'antigravity') &&
    /^gemini-(?:.*-image|nano-banana-3)(?:-|$)/.test(name)
}

// OpenAI and Gemini select the image probe by model. Grok selects a mode
// separately, since standalone search has no model at all.
const mode = computed<KeyTestMode>(() => !isGrok.value && isImageModel(model.value) ? 'image' : selectedMode.value)
const imageDisabled = computed(() => mode.value === 'image' && props.apiKey?.group?.allow_image_generation === false)
const modeOptions = computed(() => {
  const options = [{ value: 'regular', label: t('keys.test.modeRegular') }]
  if (isGrok.value) {
    options.push(
      { value: 'image', label: t('admin.accounts.grok.testModeImage') },
      { value: 'search', label: t('admin.accounts.grok.testModeSearch') },
    )
  } else if (isOpenAIOrComposite.value && mode.value !== 'image') {
    options.push({ value: 'compact', label: t('admin.accounts.openai.testModeCompact') })
  }
  return options
})
const modelOptions = computed(() => models.value
  .filter(id => !isGrok.value || (!/^grok-(?:imagine-)?video/i.test(id) && isImageModel(id) === (mode.value === 'image')))
  .map(id => ({ value: id, label: id })))
const loadingModels = ref(false)
const running = ref(false)
const canStartTest = computed(() => {
  if (running.value || loadingModels.value || !props.apiKey || imageDisabled.value) return false
  if (mode.value === 'search') return !!prompt.value.trim()
  if (mode.value === 'image') return isImageModel(model.value) && !!prompt.value.trim()
  return !!model.value.trim() && !isImageModel(model.value)
})
const modelsError = ref('')
const error = ref('')
const result = ref<KeyTestResult | null>(null)
const elapsedMs = ref(0)
const terminal = ref<HTMLElement>()
const streamingText = ref('')
const previewImage = ref('')
let modelsController: AbortController | null = null
let testController: AbortController | null = null

const displayModel = computed(() => mode.value === 'search' ? 'grok-web-search' : model.value || t('keys.test.model'))
const modeSummary = computed(() => {
  if (mode.value === 'image') return t('admin.accounts.imageTestMode')
  if (mode.value === 'compact') return t('admin.accounts.openai.testModeCompact')
  if (mode.value === 'search') return t('admin.accounts.grok.testModeSearch')
  return t('keys.test.promptSummary', { prompt: 'hi' })
})
const requestSummary = computed(() => `${displayModel.value} · ${modeSummary.value}`)
const responseText = computed(() => {
  if (mode.value === 'compact') return t('keys.test.compactSuccess')
  if (mode.value === 'image') return t('admin.accounts.imageReceived', { count: result.value?.images?.length })
  return result.value?.text || t(mode.value === 'search' ? 'keys.test.noResults' : 'keys.test.noText')
})
const resultSummary = computed(() => {
  const usage = result.value?.usage
  const parts = [`${elapsedMs.value} ms`]
  if (result.value?.model && result.value.model !== displayModel.value) parts.unshift(result.value.model)
  if (usage) {
    parts.push(`${t('keys.test.inputTokens')}: ${usage.prompt_tokens ?? '—'}`,
      `${t('keys.test.outputTokens')}: ${usage.completion_tokens ?? '—'}`)
  }
  return parts.join(' · ')
})

function copyOutput() {
  const lines = result.value
    ? [requestSummary.value, responseText.value, resultSummary.value, t('keys.test.success')]
    : [requestSummary.value, streamingText.value, error.value]
  copyToClipboard(lines.filter(Boolean).join('\n'), t('admin.accounts.outputCopied'))
}

function resetOutput() {
  streamingText.value = ''
  previewImage.value = ''
  result.value = null
  error.value = ''
}

watch([model, mode, prompt], resetOutput, { flush: 'sync' })
watch(mode, next => {
  if (next === 'image') {
    if (!isGrok.value) selectedMode.value = 'regular'
    prompt.value = t('admin.accounts.imagePromptDefault')
  } else {
    prompt.value = next === 'search' ? t('admin.accounts.grok.searchQueryDefault') : ''
  }
  if (isGrok.value) model.value = next === 'search' ? '' : modelOptions.value[0]?.value || ''
}, { flush: 'sync' })

watch([streamingText, result, error], () => {
  if (terminal.value) terminal.value.scrollTop = terminal.value.scrollHeight
}, { flush: 'post' })

watch([() => props.show, () => props.apiKey?.id, () => props.apiKey?.group_id, platform], ([show, id]) => {
  modelsController?.abort()
  modelsController = null
  testController?.abort()
  testController = null
  running.value = false
  loadingModels.value = false
  models.value = []
  model.value = ''
  selectedMode.value = 'regular'
  prompt.value = ''
  resetOutput()
  if (show && id) loadModels()
}, { immediate: true })

async function loadModels() {
  const id = props.apiKey?.id
  if (!id || loadingModels.value || running.value) return
  modelsError.value = ''
  loadingModels.value = true
  const controller = new AbortController()
  modelsController = controller
  try {
    const available = await getKeyTestModels(id, controller.signal)
    if (controller.signal.aborted) return
    models.value = available
    const options = modelOptions.value
    model.value = options.find(item => !isImageModel(item.value))?.value || options[0]?.value || ''
  } catch (err) {
    if (!controller.signal.aborted) modelsError.value = keyTestErrorMessage(err, t('keys.test.modelsFailed'))
  } finally {
    if (modelsController === controller) loadingModels.value = false
  }
}

async function run() {
  if (!canStartTest.value || !props.apiKey) return
  running.value = true
  resetOutput()
  const started = performance.now()
  const controller = new AbortController()
  testController = controller
  try {
    const response = await runKeyTest(props.apiKey.id, model.value.trim(), controller.signal, {
      mode: mode.value,
      prompt: prompt.value.trim() || undefined,
      onText: text => {
        if (testController === controller) streamingText.value = text
      },
    })
    if (!controller.signal.aborted) {
      result.value = response
      elapsedMs.value = Math.round(performance.now() - started)
    }
  } catch (err) {
    if (!controller.signal.aborted) {
      error.value = err instanceof KeyTestError ? t(err.message) : keyTestErrorMessage(err, t('keys.test.failed'))
    }
  } finally {
    if (testController === controller) {
      running.value = false
      testController = null
      emit('tested')
    }
  }
}

function close() {
  if (!running.value) emit('close')
}

onUnmounted(() => {
  modelsController?.abort()
  testController?.abort()
  testController = null
})
</script>
