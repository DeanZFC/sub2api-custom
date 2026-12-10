<template>
  <section class="space-y-4 rounded-xl border p-4 dark:border-dark-700" :aria-label="t('qqbot.pet.title')">
    <h2 class="font-semibold">{{ t('qqbot.pet.title') }}</h2>
    <label class="block text-sm">{{ t('qqbot.group') }}
      <select v-model="group" class="input">
        <option value="">{{ t('qqbot.workspace.chooseGroup') }}</option>
        <option v-for="id in config.allowed_groups" :key="id" :value="id">{{ groupCaption(id, config.group_policies?.find(p => p.group_id === id)?.label, names[id]) }}</option>
      </select>
    </label>
    <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    <button v-if="group && error" type="button" class="btn btn-secondary" :disabled="busy" @click="load">{{ t('common.refresh') }}</button>
    <p v-if="busy" role="status" class="text-sm text-gray-500">{{ t(generating ? 'qqbot.pet.generating' : 'common.loading') }}</p>
    <div v-if="group && ready" class="space-y-4">
      <div v-if="pet?.adopted" class="flex flex-wrap items-center gap-4">
        <img :src="portrait" :alt="pet.profile.name" class="w-40 rounded-lg border dark:border-dark-700" />
        <div><h3 class="font-semibold">{{ pet.profile.name }}</h3><button type="button" class="btn btn-secondary" :disabled="busy" @click="usePreset">{{ t('qqbot.pet.usePreset') }}</button><p class="text-sm">{{ t('qqbot.pet.adopted', {name: pet.profile.name}) }}</p></div>
      </div>
      <div v-if="pet?.adopted && pet.cues?.length" class="flex flex-wrap items-center gap-2">
        <span class="text-sm">{{ t('qqbot.pet.cues') }}</span>
        <button v-for="cue in pet.cues" :key="cue" type="button" class="btn btn-secondary" :disabled="busy" @click="forget(cue)">{{ t('qqbot.pet.forget', {cue}) }}</button>
      </div>
      <template v-if="!pet?.adopted">
        <fieldset :disabled="busy" @keydown.enter="preventSettingsSubmit" class="grid gap-3 text-sm sm:grid-cols-2">
          <label>{{ t('qqbot.pet.name') }}<input v-model.trim="form.name" class="input" maxlength="12" /></label>
          <label>{{ t('qqbot.pet.alias') }}<input v-model.trim="form.alias" class="input" maxlength="12" /></label>
          <label>{{ t('qqbot.pet.food') }}<input v-model.trim="form.food" class="input" maxlength="20" /></label>
          <label>{{ t('qqbot.pet.personality') }}<input v-model.trim="form.personality" class="input" maxlength="80" /></label>
          <label class="sm:col-span-2">{{ t('qqbot.pet.appearance') }}<textarea v-model.trim="form.appearance" class="input" rows="2" maxlength="400" :placeholder="t('qqbot.pet.appearanceHint')" /></label>
        </fieldset>
        <button type="button" class="btn btn-secondary" :disabled="busy || !form.name" @click="generate">{{ t(form.appearance ? 'qqbot.pet.generate' : 'qqbot.pet.previewPreset') }}</button>
        <div v-if="pet" class="space-y-3">
          <img :src="portrait" :alt="t('qqbot.pet.original')" class="w-56 rounded-lg" />
          <p v-if="edited" class="text-sm text-amber-700">{{ t('qqbot.pet.edited') }}</p>
          <button type="button" class="btn btn-primary" :disabled="busy || edited || !form.name" @click="adopt">{{ t('qqbot.pet.adopt') }}</button>
        </div>
      </template>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { qqbotAPI, type QQBotConfig, type QQGroupPet, type QQPetFit, type QQPetProfile } from '@/api/qqbot'
import { useQQIdentityLabels } from '@/composables/useQQIdentityLabels'

const props = defineProps<{ config: QQBotConfig; names: Record<string, string> }>()
const { t } = useI18n()
const { groupCaption } = useQQIdentityLabels()
const group = ref('')
const formDefaults = (): QQPetProfile => ({ name: '', alias: '', food: '', appearance: '', personality: '' })
const form = ref(formDefaults())
const fit = ref<QQPetFit>({ x: 0, y: 0, scale: 100 })
const pet = ref<QQGroupPet | null>(null)
const portrait = computed(() => pet.value ? 'data:image/jpeg;base64,' + pet.value.image : '')
const edited = computed(() => !!pet.value && form.value.appearance !== pet.value.profile.appearance)
const ready = ref(false), busy = ref(false), generating = ref(false), error = ref('')
let revision = 0
function show(value: QQGroupPet | null) {
  pet.value = value
  if (value) {
    const { fit: savedFit, ...profile } = value.profile
    form.value = profile
    fit.value = { ...savedFit }
  }
}
async function request(fn: () => Promise<QQGroupPet | null>, generate = false) {
  const current = ++revision
  busy.value = true
  generating.value = generate
  error.value = ''
  try {
    const result = await fn()
    if (current === revision) { show(result); ready.value = true }
  } catch (e) {
    if (current === revision) error.value = (e as {message?: string})?.message || t('qqbot.pet.failed')
  } finally {
    if (current === revision) { busy.value = false; generating.value = false }
  }
}
function preventSettingsSubmit(event: KeyboardEvent) {
  if (event.target instanceof HTMLInputElement) event.preventDefault()
}
function load() {
  revision++
  ready.value = false; busy.value = false; generating.value = false; error.value = ''
  pet.value = null; form.value = formDefaults()
  if (group.value && props.config.allowed_groups.includes(group.value)) {
    return request(() => qqbotAPI.groupPet(props.config.app_id, props.config.sandbox, group.value))
  }
}
function forget(cue: string) {
  return request(() => qqbotAPI.forgetPetCue(props.config.app_id, props.config.sandbox, group.value, cue))
}
function usePreset() {
  if (pet.value) return request(() => qqbotAPI.usePetPreset(props.config.app_id, props.config.sandbox, group.value, pet.value!.preview_id))
}
function generate() {
  return request(() => qqbotAPI.previewPet(props.config.app_id, props.config.sandbox, group.value, form.value, pet.value?.preview_id || ''), true)
}
function adopt() {
  if (pet.value && !edited.value) return request(() => qqbotAPI.adoptPet(props.config.app_id, props.config.sandbox, group.value, pet.value!.preview_id, form.value, fit.value))
}
watch(() => [props.config.app_id, props.config.sandbox, props.config.allowed_groups.includes(group.value), group.value], load)
</script>
