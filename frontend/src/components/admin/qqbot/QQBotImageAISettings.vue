<template>
  <div class="space-y-4">
    <label class="block space-y-1">{{ t('qqbot.imageAI.source') }}
      <select :value="source" class="input" data-testid="image-ai-source" @change="changeSource">
        <option value="reuse_chat">{{ t('qqbot.imageAI.reuseChat') }}</option>
        <option value="site">{{ t('qqbot.simple.siteAI') }}</option>
        <option value="external">{{ t('qqbot.simple.externalAI') }}</option>
      </select>
    </label>
    <p v-if="error && source === 'site'" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <template v-if="source === 'site'">
      <p class="rounded-lg bg-primary-50 p-3 text-sm text-primary-800 dark:bg-primary-900/20 dark:text-primary-200">{{ t('qqbot.imageAI.managedHelp') }}</p>
      <p v-if="usesLegacySiteImageKey(model)" class="rounded-lg bg-amber-50 p-3 text-sm text-amber-800 dark:bg-amber-900/20 dark:text-amber-200" data-testid="image-key-migration">{{ t('qqbot.imageAI.migrationHelp') }}</p>
      <button v-if="!options" type="button" class="btn btn-secondary" :disabled="loading" @click="load">{{ t('common.refresh') }}</button>
      <label class="block space-y-1">{{ t('qqbot.imageAI.siteGroup') }}<select v-model.number="model.image_site_group_id" :aria-invalid="groupError" required class="input" data-testid="image-site-group"><option :value="0" disabled>{{ t('qqbot.simple.chooseGroup') }}</option><option v-if="model.image_site_group_id && !selectedGroup" :value="model.image_site_group_id" disabled>#{{ model.image_site_group_id }} · {{ t(loading ? 'common.loading' : 'qqbot.editor.groupUnavailable') }}</option><option v-for="group in options?.image_groups || []" :key="group.id" :value="group.id">{{ group.name }}</option></select></label>
      <p v-if="groupError" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t(model.image_site_group_id ? 'qqbot.editor.inactiveGroup' : 'qqbot.simple.chooseGroup') }}</p>
      <p v-else-if="options && !options.image_groups?.length" class="text-sm text-amber-700">{{ t('qqbot.imageAI.noSiteGroups') }}</p>
    </template>
    <div v-else-if="source === 'external'" class="grid gap-4 md:grid-cols-2">
      <label class="space-y-1">{{ t('qqbot.imageBase') }}<input v-model.trim="model.image_base_url" v-validity="validServiceURL(model.image_base_url) ? '' : t('qqbot.editor.badAddress')" type="url" class="input" :placeholder="t('qqbot.reuseChat')" data-testid="image-base-url" /></label>
      <div class="space-y-2">
        <label class="block space-y-1">{{ t('qqbot.imageKey') }}
          <input v-model="model.image_api_key" type="password" class="input" autocomplete="new-password" :required="needsKey" :disabled="model.clear_image_api_key" :placeholder="t(model.image_api_key_set ? 'qqbot.secretStored' : 'qqbot.secretEmpty')" data-testid="image-api-key" />
        </label>
        <p v-if="needsKey" class="text-xs text-amber-700 dark:text-amber-300">{{ t('qqbot.editor.reenterKey') }}</p>
        <label v-if="model.image_api_key_set" class="flex items-center gap-2 text-xs"><input v-model="model.clear_image_api_key" type="checkbox" :disabled="!!model.image_api_key" />{{ t('qqbot.clearSecret') }}</label>
      </div>
    </div>
    <p v-else class="text-sm text-gray-500">{{ t('qqbot.imageAI.reuseHelp') }}</p>
    <div class="space-y-1">
      <label :for="modelId" class="block">{{ t('qqbot.imageModel') }}</label>
      <Select v-if="source === 'site'" :id="modelId" :model-value="model.image_model" :options="models" :aria-label="t('qqbot.imageModel')" :placeholder="t('qqbot.simple.chooseModel')" :search-placeholder="t('qqbot.simple.searchModel')" :creatable-prefix="t('qqbot.simple.useModel')" :error="!!modelError" :loading="loading" searchable creatable clearable data-testid="image-model" @update:model-value="selectModel" />
      <input v-else :id="modelId" v-model.trim="model.image_model" :aria-invalid="!!modelError" class="input" maxlength="200" :required="model.image_enabled" data-testid="image-model" />
      <p v-if="modelError" role="alert" class="text-sm text-red-600">{{ modelError }}</p>
    </div>
    <p v-if="source === 'site'" class="text-xs text-gray-500">{{ t('qqbot.simple.candidates') }}</p>
  </div>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import { usesLegacySiteImageKey } from './configSections'
import { byteLength, validServiceURL, vValidity } from './fieldValidity'
import { qqbotAPI, type QQBotConfig, type QQSetupOptions } from '@/api/qqbot'

const model = defineModel<QQBotConfig>({ required: true })
const { t } = useI18n()
const props = defineProps<{ saved?: QQBotConfig; loadOptions?: () => Promise<QQSetupOptions> }>()
const original = { source: model.value.image_ai_connection, base: model.value.image_base_url, keySet: model.value.image_api_key_set }
const needsKey = computed(() => {
  if (model.value.clear_image_api_key) return false
  const address = model.value.image_base_url?.replace(/\/+$/, '')
  const savedAddress = (props.saved?.image_base_url ?? original.base)?.replace(/\/+$/, '')
  return (props.saved ? props.saved.image_ai_connection : original.source) === 'site'
    || (!!address && !model.value.image_api_key_set)
    || (address ?? '') !== (savedAddress ?? '')
})
const options = ref<QQSetupOptions>()
const error = ref(''), modelError = ref(''), groupError = ref(false), loading = ref(false)
const source = computed(() => model.value.image_ai_connection || (model.value.image_base_url || model.value.image_api_key || model.value.image_api_key_set ? 'external' : 'reuse_chat'))
const selectedGroup = computed(() => options.value?.image_groups?.find(group => group.id === model.value.image_site_group_id))
const models = computed(() => (selectedGroup.value?.models || []).map(name => ({ value: name, label: name })))
const modelId = useId()
let alive = true, request = 0
async function load() {
  const current = ++request
  loading.value = true; error.value = ''
  try {
    const result = await (props.loadOptions ?? qqbotAPI.setupOptions)()
    if (alive && current === request) options.value = result
  } catch (e) {
    if (alive && current === request) {
      options.value = undefined
      error.value = (e as Error).message || t('common.error')
    }
  }
  finally { if (alive && current === request) loading.value = false }
}
function changeSource(event: Event) {
  const next = (event.target as HTMLSelectElement).value as Exclude<QQBotConfig['image_ai_connection'], '' | undefined>
  model.value.image_ai_connection = next
  model.value.image_api_key = ''
  delete model.value.clear_image_api_key
  const previous = props.saved ? props.saved.image_ai_connection : original.source
  const restore = next === 'external' && previous !== 'site' && previous !== 'reuse_chat'
  model.value.image_base_url = restore ? (props.saved?.image_base_url ?? original.base) : ''
  model.value.image_api_key_set = restore && (props.saved?.image_api_key_set ?? original.keySet)
}
function selectModel(value: string | number | boolean | null) { model.value.image_model = typeof value === 'string' ? value.trim() : '' }
function validate() {
  groupError.value = source.value === 'site' && ((model.value.image_site_group_id ?? 0) <= 0 || (!!options.value && !selectedGroup.value))
  modelError.value = model.value.image_enabled && (!model.value.image_model.trim() || byteLength(model.value.image_model) > 200) ? t('qqbot.imageAI.invalidModel') : ''
  return !groupError.value && !modelError.value
}
defineExpose({ validate, reload: load })
watch([source, () => model.value.image_site_group_id, selectedGroup], () => { groupError.value = false })
watch(() => model.value.image_model, () => { modelError.value = '' })
onMounted(load)
onBeforeUnmount(() => { alive = false; request++ })
</script>
