<template>
  <div class="space-y-4 text-sm">
    <div class="grid gap-4 sm:grid-cols-2">
      <label class="block min-w-0 space-y-1">{{ t('qqbot.simple.aiSource') }}
        <select :value="model.ai_connection || 'external'" class="input" data-testid="ai-source" @change="changeSource">
          <option value="site">{{ t('qqbot.simple.siteAI') }}</option>
          <option value="external">{{ t('qqbot.simple.externalAI') }}</option>
        </select>
      </label>
      <label class="block min-w-0 space-y-1">{{ t('qqbot.protocol') }}
        <select v-model="model.chat_protocol" class="input" data-testid="chat-protocol">
          <option v-if="!protocols.includes(model.chat_protocol)" :value="model.chat_protocol" disabled>{{ model.chat_protocol }} — {{ t('qqbot.simple.unsupportedProtocol') }}</option>
          <option v-for="protocol in protocols" :key="protocol" :value="protocol">{{ protocol === 'responses' ? 'Responses' : 'Chat Completions' }}</option>
        </select>
      </label>
    </div>
    <div v-if="model.ai_connection === 'site'" class="space-y-3">
      <div v-if="error" role="alert" class="flex flex-wrap items-center gap-2 text-sm text-red-600 dark:text-red-400">
        {{ error }} <button type="button" class="underline" :disabled="loading" @click="load">{{ t('common.retry') }}</button>
      </div>
      <label class="block space-y-1">{{ t('qqbot.simple.siteGroup') }}
        <select :value="model.site_group_id || 0" class="input" data-testid="site-group" :aria-invalid="!!groupError" @change="changeGroup">
          <option :value="0" disabled>{{ t('qqbot.simple.chooseGroup') }}</option>
          <option v-if="model.site_group_id && !selectedGroup" :value="model.site_group_id" disabled>#{{ model.site_group_id }} · {{ t(loading ? 'common.loading' : 'qqbot.editor.groupUnavailable') }}</option>
          <option v-for="group in options?.groups || []" :key="group.id" :value="group.id">{{ group.name }} · {{ group.platform }} · #{{ group.id }}</option>
        </select>
      </label>
      <p v-if="groupError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ groupError }}</p>
      <p v-else-if="options && !options.groups.length" class="text-sm text-amber-700 dark:text-amber-300">{{ t('qqbot.simple.noSiteGroups') }}</p>
      <p v-if="!protocols.includes(model.chat_protocol)" class="text-xs text-amber-700 dark:text-amber-300">{{ t('qqbot.simple.unsupportedProtocol') }}</p>
    </div>
    <div v-else class="grid gap-4 sm:grid-cols-2">
      <label class="space-y-1">Base URL
        <input v-model.trim="model.base_url" v-validity="validServiceURL(model.base_url) ? '' : t('qqbot.editor.badAddress')" :required="!!saved?.enabled && !model.chat_disabled" class="input" type="url" placeholder="https://api.example.com/v1" data-testid="qq-chat-url" />
        <span class="block text-xs leading-5 text-gray-500">{{ t('qqbot.baseHelp') }}</span>
      </label>
      <div class="space-y-2">
        <label class="block space-y-1">API Key
          <input v-model="model.api_key" type="password" :required="needsKey" data-testid="qq-chat-key" autocomplete="new-password" class="input" :disabled="model.clear_api_key" :placeholder="t(model.api_key_set ? 'qqbot.secretStored' : 'qqbot.secretEmpty')" />
        </label>
        <p v-if="needsKey" class="text-xs text-amber-700 dark:text-amber-300">{{ t('qqbot.editor.reenterKey') }}</p>
        <label v-if="model.api_key_set" class="flex items-center gap-2 text-xs"><input v-model="model.clear_api_key" type="checkbox" :disabled="!!model.api_key" />{{ t('qqbot.clearSecret') }}</label>
      </div>
    </div>
    <div class="min-w-0 space-y-1">
      <label :for="modelId" class="block">{{ t('qqbot.chatModel') }}</label>
      <Select v-if="model.ai_connection === 'site'" :id="modelId" :model-value="model.chat_model" :options="models" :aria-label="t('qqbot.chatModel')" :placeholder="t('qqbot.simple.chooseModel')" :search-placeholder="t('qqbot.simple.searchModel')" :creatable-prefix="t('qqbot.simple.useModel')" :error="!!modelError" :loading="loading" searchable creatable clearable data-testid="setup-chat-model" @update:model-value="selectModel" />
      <input v-else :id="modelId" v-model.trim="model.chat_model" class="input" maxlength="200" :required="!model.chat_disabled" data-testid="setup-chat-model" :aria-invalid="!!modelError" />
      <p v-if="modelError" role="alert" class="text-sm text-red-600">{{ modelError }}</p>
    </div>
    <template v-if="model.ai_connection === 'site'">
      <p class="text-xs leading-5 text-gray-500">{{ t('qqbot.simple.candidates') }}</p>
      <div class="space-y-3 rounded-xl bg-gray-50 p-4 dark:bg-dark-800">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h3 class="font-semibold">{{ t('qqbot.editor.chatKey') }}</h3>
          <span class="rounded-full bg-primary-50 px-2.5 py-1 text-xs font-medium text-primary-700 dark:bg-primary-950 dark:text-primary-200">{{ t('qqbot.simple.managedBadge') }}</span>
        </div>
        <p v-if="existingKey && options?.chat_key_status" :role="options.chat_key_status === 'ready' ? 'status' : 'alert'" data-testid="qq-chat-key-status"
          :class="options.chat_key_status === 'ready' ? 'text-emerald-700 dark:text-emerald-300' : 'rounded-lg bg-amber-50 p-3 text-amber-800 dark:bg-amber-950/50 dark:text-amber-200'">
          {{ t(te('qqbot.assistant.key.' + options.chat_key_status) ? 'qqbot.assistant.key.' + options.chat_key_status : 'qqbot.assistant.key.unknown') }}
          {{ options.chat_key_status === 'ready' ? '' : t('qqbot.assistant.keyAdvice') }}
        </p>
        <div v-if="existingKey && options && !['missing', 'mismatch', 'unknown'].includes(options.chat_key_status || '')" class="space-y-2">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-sm font-medium tabular-nums">
              {{ t('qqbot.simple.keyUsage', { used: options.current_used, quota: options.current_quota ? options.current_quota + ' USD' : t('qqbot.editor.unlimited') }) }}
            </span>
            <button v-if="options.can_edit_quota && !regenerate" type="button" class="text-xs font-semibold text-primary-700 dark:text-primary-300" data-testid="edit-site-quota" @click="toggleBudget">
              {{ t(quotaBefore === undefined ? 'qqbot.simple.editBudget' : 'qqbot.simple.cancelBudget') }}
            </button>
          </div>
          <div v-if="options.current_quota > 0" class="h-1.5 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700" aria-hidden="true">
            <div class="h-full rounded-full" :class="usagePercent >= 90 ? 'bg-amber-500' : 'bg-primary-500'" :style="{ width: usagePercent + '%' }" />
          </div>
        </div>
        <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('qqbot.simple.managedHelp') }}</p>
        <p v-if="model.site_api_key_id && !existingKey" class="text-xs leading-5 text-amber-700 dark:text-amber-300">{{ t('qqbot.editor.newGroupKey') }}</p>
        <details v-if="existingKey || savedGroupWithoutKey" class="rounded-lg border p-3 text-xs dark:border-dark-700"
          :open="regenerate || savedGroupWithoutKey || (!!options?.chat_key_status && !['ready', 'exhausted'].includes(options.chat_key_status))">
          <summary class="cursor-pointer font-medium">{{ t('qqbot.simple.maintain') }}</summary>
          <label class="mt-3 flex items-start gap-2 leading-5">
            <input v-model="regenerate" type="checkbox" class="mt-0.5" :disabled="loading" />{{ t('qqbot.simple.regenerateKey') }}
          </label>
        </details>
        <div v-show="(!existingKey && !savedGroupWithoutKey) || regenerate || quotaBefore !== undefined" class="grid items-center gap-3 sm:grid-cols-2">
          <label class="block space-y-1">{{ t('qqbot.simple.keyQuota') }}
            <input :value="Number.isFinite(quota) ? quota : ''" type="number" @input="quota = ($event.target as HTMLInputElement).valueAsNumber" class="input" min="0" max="1000000" required :disabled="(existingKey || savedGroupWithoutKey) && !regenerate && quotaBefore === undefined" step="0.00000001"
              :aria-invalid="!!budgetError" v-validity="budgetError" data-testid="site-quota" />
          </label>
          <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('qqbot.simple.quotaHelp') }}</p>
        </div>
        <p v-if="budgetError" role="alert" class="text-xs text-red-600">{{ budgetError }}</p>
        <p v-if="((!existingKey && !savedGroupWithoutKey) || regenerate || quotaBefore !== undefined) && quota === 0" class="text-xs font-medium text-amber-700 dark:text-amber-300" data-testid="qq-unlimited-warning">{{ t('qqbot.editor.unlimitedWarning') }}</p>
      </div>
    </template>
  </div>
</template>
<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { qqbotAPI, type QQBotConfig, type QQSetupOptions } from '@/api/qqbot'
import Select from '@/components/common/Select.vue'
import { byteLength, validServiceURL, vValidity } from './fieldValidity'
import { needsChatSetup } from './configSections'
const model = defineModel<QQBotConfig>({ required: true })
const quota = defineModel<number>('quota', { required: true })
const quotaBefore = defineModel<number | undefined>('quotaBefore')
const regenerate = defineModel<boolean>('regenerate', { default: false })
const props = defineProps<{ saved?: QQBotConfig; loadOptions?: () => Promise<QQSetupOptions> }>()
const emit = defineEmits<{ keyStatus: [status: string] }>()
const { t, te } = useI18n()
const options = ref<QQSetupOptions>(), error = ref(''), modelError = ref(''), groupError = ref(''), loading = ref(false)
const original = { source: model.value.ai_connection, base: model.value.base_url, keySet: model.value.api_key_set }
const originalGroup = ref(model.value.site_api_key_id ? model.value.site_group_id : 0)
const existingKey = computed(() => !!model.value.site_api_key_id && (props.saved?.site_group_id ?? originalGroup.value) === model.value.site_group_id)
const savedGroupWithoutKey = computed(() => !model.value.site_api_key_id && props.saved?.ai_connection === 'site'
  && props.saved.site_group_id === model.value.site_group_id && !!model.value.site_group_id)
const needsKey = computed(() => {
  const saved = props.saved
  if (model.value.clear_api_key) return false
  const base = saved?.base_url ?? original.base
  return (saved ? saved.ai_connection : original.source) === 'site'
    || (!!base && base.replace(/\/+$/, '') !== model.value.base_url.replace(/\/+$/, ''))
    || (!!saved?.enabled && !model.value.chat_disabled && !model.value.api_key_set)
})
const selectedGroup = computed(() => options.value?.groups.find(group => group.id === model.value.site_group_id))
const models = computed(() => (selectedGroup.value?.models || []).map(name => ({ value: name, label: name })))
const protocols = computed(() => model.value.ai_connection === 'site' && selectedGroup.value?.chat_protocols?.length ? selectedGroup.value.chat_protocols : ['chat_completions', 'responses'])
const modelId = useId()
let request = 0
async function load() {
  const seq = ++request
  loading.value = true
  error.value = ''
  try {
    const result = await (props.loadOptions ?? qqbotAPI.setupOptions)()
    if (seq !== request) return
    options.value = result
    emit('keyStatus', result.chat_key_status || '')
    if (existingKey.value && !regenerate.value && quotaBefore.value === undefined) quota.value = result.current_quota
  } catch (e) {
    if (seq === request) {
      options.value = undefined
      error.value = (e as Error).message || t('common.error')
      emit('keyStatus', 'unknown')
    }
  } finally {
    if (seq === request) loading.value = false
  }
}
const usagePercent = computed(() => options.value?.current_quota
  ? Math.min(100, Math.max(0, 100 * options.value.current_used / options.value.current_quota)) : 0)
const budgetError = computed(() => {
  if (model.value.ai_connection !== 'site' || ((existingKey.value || savedGroupWithoutKey.value) && !regenerate.value && quotaBefore.value === undefined)) return ''
  if (!Number.isFinite(quota.value) || quota.value < 0 || quota.value > 1000000 || Math.round(quota.value * 1e8) / 1e8 !== quota.value) return t('qqbot.simple.invalidBudget')
  if (quotaBefore.value !== undefined && !regenerate.value && quota.value > 0 && quota.value <= (options.value?.current_used ?? 0)) return t('qqbot.simple.budgetTooLow')
  return ''
})
function toggleBudget() {
  if (!options.value?.can_edit_quota) return
  quota.value = options.value.current_quota
  quotaBefore.value = quotaBefore.value === undefined ? quota.value : undefined
}
function matchProtocol() {
  if (!protocols.value.includes(model.value.chat_protocol)) model.value.chat_protocol = protocols.value[0] as QQBotConfig['chat_protocol']
}
function changeGroup(event: Event) {
  model.value.site_group_id = Number((event.target as HTMLSelectElement).value)
  groupError.value = ''
  quotaBefore.value = undefined
  regenerate.value = false
  if (existingKey.value && options.value) quota.value = options.value.current_quota
  matchProtocol()
}
function changeSource(event: Event) {
  model.value.ai_connection = (event.target as HTMLSelectElement).value as 'site' | 'external'
  model.value.api_key = ''
  delete model.value.clear_api_key
  quotaBefore.value = undefined
  regenerate.value = false
  groupError.value = ''
  if (model.value.ai_connection === 'external') {
    const wasExternal = (props.saved ? props.saved.ai_connection : original.source) !== 'site'
    model.value.base_url = wasExternal ? (props.saved?.base_url ?? original.base) : ''
    model.value.api_key_set = wasExternal && (props.saved?.api_key_set ?? original.keySet)
  } else {
    if (props.saved?.ai_connection === 'site') {
      model.value.base_url = props.saved.base_url
      model.value.api_key_set = props.saved.api_key_set
      if (existingKey.value && options.value) quota.value = options.value.current_quota
    }
    matchProtocol()
  }
}
function selectModel(value: string | number | boolean | null) { model.value.chat_model = typeof value === 'string' ? value.trim() : '' }
function validate() {
  groupError.value = ''
  const changingConnection = !props.saved || needsChatSetup(props.saved, model.value, regenerate.value)
  if (model.value.ai_connection === 'site' && changingConnection) {
    if (!model.value.site_group_id) groupError.value = t('qqbot.simple.chooseGroup')
    else if (!regenerate.value && (savedGroupWithoutKey.value || (existingKey.value && options.value?.chat_key_status === 'missing'))) groupError.value = t('qqbot.assistant.key.missing')
    else if (options.value && !selectedGroup.value) groupError.value = t('qqbot.editor.inactiveGroup')
    else if (!protocols.value.includes(model.value.chat_protocol)) groupError.value = t('qqbot.simple.unsupportedProtocol')
  }
  modelError.value = !model.value.chat_disabled && (!model.value.chat_model.trim() || byteLength(model.value.chat_model) > 200) ? t('qqbot.simple.invalidModel') : ''
  return !modelError.value && !groupError.value && !budgetError.value
}
const modelNames = computed(() => model.value.ai_connection === 'site' ? selectedGroup.value?.models ?? [] : [])
defineExpose({ validate, reload: load, modelNames })
watch(() => model.value.chat_model, () => { modelError.value = '' })
watch([() => model.value.site_group_id, () => model.value.chat_protocol, selectedGroup], () => { groupError.value = '' })
watch(regenerate, current => {
  groupError.value = ''
  if (current) quotaBefore.value = undefined
  if (!current && existingKey.value && options.value) quota.value = options.value.current_quota
})
watch(() => model.value.site_api_key_id, (current, previous) => {
  if (current !== previous) {
    originalGroup.value = current ? model.value.site_group_id : 0
    if (!props.saved) void load()
  }
})
onMounted(load)
onBeforeUnmount(() => { request++ })
</script>
