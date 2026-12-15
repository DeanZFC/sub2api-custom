<template>
  <div class="space-y-6">
    <p class="text-sm text-gray-500">{{ t('qqbot.recommendations.help') }}</p>
    <p v-if="error" role="alert" class="rounded-lg bg-red-50 p-4 text-red-700 dark:bg-red-950 dark:text-red-300">
      {{ error }}
      <button v-if="!form" type="button" class="ml-2 underline" @click="load">{{ t('common.retry') }}</button>
    </p>
    <p v-if="notice" role="status" class="rounded-lg bg-green-50 p-4 text-green-700 dark:bg-green-950">{{ notice }}</p>
    <p v-if="dirty" class="text-sm text-amber-700">{{ t('qqbot.workspace.unsaved') }}</p>
    <fieldset v-if="form" class="card min-w-0 space-y-5 p-4 sm:p-5" :disabled="saving">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h2 class="text-lg font-semibold">{{ t('qqbot.recommendations.title') }}</h2>
        <label class="flex items-center gap-2"><input v-model="form.enabled" data-testid="recommendations-enabled" type="checkbox" />{{ t('common.enabled') }}</label>
      </div>
      <label class="block space-y-1">{{ t('qqbot.recommendations.intro') }}<textarea v-model="form.intro" class="input" rows="3" maxlength="300" :placeholder="t('qqbot.recommendations.introPlaceholder')" /></label>
      <p v-if="!form.items.length" class="rounded-lg bg-gray-50 p-4 text-sm text-gray-500 dark:bg-dark-800">{{ t('qqbot.recommendations.empty') }}</p>
      <section v-for="(item, index) in form.items" :key="item.id" class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-700" :data-testid="`recommendation-item-${index}`">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="text-sm font-medium">{{ t('qqbot.recommendations.itemLabel', { index: index + 1 }) }}</span>
          <button type="button" class="btn btn-secondary" :data-testid="`remove-recommendation-${index}`" @click="removeItem(item.id)">{{ t('common.delete') }}</button>
        </div>
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="block space-y-1">{{ t('qqbot.recommendations.scenario') }}<input v-model.trim="item.scenario" class="input" maxlength="40" required :data-testid="`recommendation-scenario-${index}`" /></label>
          <label class="block space-y-1">{{ t('qqbot.recommendations.model') }}<input v-model.trim="item.model" class="input" maxlength="200" required :data-testid="`recommendation-model-${index}`" /></label>
        </div>
        <label class="block space-y-1">{{ t('qqbot.recommendations.note') }}<input v-model.trim="item.note" class="input" maxlength="200" :data-testid="`recommendation-note-${index}`" /></label>
        <label class="flex items-center gap-2"><input v-model="item.enabled" type="checkbox" :data-testid="`recommendation-item-enabled-${index}`" />{{ t('common.enabled') }}</label>
      </section>
      <button type="button" class="btn btn-secondary" data-testid="add-recommendation" :disabled="form.items.length >= maxItems" @click="addItem">{{ t('qqbot.recommendations.add') }}</button>
      <p class="text-sm text-gray-500">{{ t('qqbot.recommendations.usage') }}</p>
      <button type="button" data-testid="save-recommendations" class="btn btn-primary" :disabled="saving || !dirty" @click="save">{{ t(saving ? 'common.saving' : 'common.save') }}</button>
    </fieldset>
    <p v-else-if="!error">{{ t('common.loading') }}</p>
  </div>
</template>
<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { qqbotAPI, type QQRecommendationConfig, type QQRecommendationItem } from '@/api/qqbot'
import { useQQDraft } from './useQQDraft'

const { t } = useI18n()
const maxItems = 30
const form = ref<QQRecommendationConfig | null>(null)
const { dirty, markSaved } = useQQDraft(form)
const emit = defineEmits<{ dirty: [value: boolean] }>()
watch(dirty, value => emit('dirty', value))
const saving = ref(false)
const error = ref('')
const notice = ref('')
let sequence = 0
function newID() {
  sequence += 1
  return `rec_${Date.now().toString(36)}_${sequence}`
}
function message(e: unknown) { return (e as Error).message || t('common.error') }
function normalize(config: QQRecommendationConfig): QQRecommendationConfig {
  return { ...config, enabled: config.enabled ?? false, intro: config.intro ?? '', items: (config.items ?? []).map(item => ({ ...item, note: item.note ?? '' })) }
}
function addItem() {
  form.value?.items.push({ id: newID(), scenario: '', model: '', note: '', enabled: true })
}
function removeItem(id: string) {
  if (form.value) form.value.items = form.value.items.filter(item => item.id !== id)
}
function validItem(item: QQRecommendationItem) {
  return Boolean(item.scenario.trim()) && [...item.scenario.trim()].length <= 40
    && Boolean(item.model.trim()) && [...item.model.trim()].length <= 200
    && [...item.note.trim()].length <= 200
    && /^[A-Za-z0-9_-]{1,64}$/.test(item.id)
}
async function save() {
  if (!form.value || saving.value) return
  error.value = ''; notice.value = ''
  if (form.value.items.length > maxItems) { error.value = t('qqbot.recommendations.tooMany'); return }
  if (!form.value.items.every(validItem)) { error.value = t('qqbot.recommendations.invalid'); return }
  if (form.value.enabled && !form.value.items.some(item => item.enabled)) { error.value = t('qqbot.recommendations.needEnabled'); return }
  saving.value = true
  try {
    const saved = await qqbotAPI.saveRecommendations({
      ...form.value,
      intro: form.value.intro.trim(),
      items: form.value.items.map(item => ({ ...item, scenario: item.scenario.trim(), model: item.model.trim(), note: item.note.trim() }))
    })
    form.value = normalize(saved)
    markSaved()
    notice.value = t('common.saved')
  } catch (e) {
    error.value = message(e)
  } finally {
    saving.value = false
  }
}
async function load() {
  error.value = ''
  try { form.value = normalize(await qqbotAPI.recommendationConfig()) }
  catch (e) { error.value = message(e) }
}
onMounted(load)
</script>
