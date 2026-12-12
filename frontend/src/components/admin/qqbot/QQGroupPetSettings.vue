<template>
  <div class="space-y-5">
    <section class="card space-y-4 p-5 sm:p-6">
      <h2 class="text-lg font-semibold">{{ t('qqbot.pet.title') }}</h2>
      <div v-if="config.allowed_groups.length" class="flex flex-wrap items-end gap-4">
        <label class="min-w-0 flex-1 space-y-1 text-sm">{{ t('qqbot.group') }}
          <select v-model="group" class="input">
            <option value="" disabled>{{ t('qqbot.workspace.chooseGroup') }}</option>
            <option v-for="id in config.allowed_groups" :key="id" :value="id">{{ groupCaption(id, config.group_policies?.find(p => p.group_id === id)?.label, names[id]) }}</option>
          </select>
        </label>
        <label v-if="group" class="flex min-h-10 items-center gap-2 text-sm">
          <input type="checkbox" :checked="interactionEnabled" :disabled="busy" @change="toggleInteraction" />
          {{ t('qqbot.workspace.disable_pet') }}
        </label>
      </div>
      <div v-else class="flex flex-wrap items-center gap-3 text-sm">
        <p>{{ t('qqbot.pet.noGroups') }}</p>
        <button type="button" class="btn btn-secondary" @click="emit('manageGroups')">{{ t('qqbot.workspace.groups') }}</button>
      </div>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      <button v-if="group && error && !ready" type="button" class="btn btn-secondary" :disabled="busy" @click="load">{{ t('common.refresh') }}</button>
      <p v-if="busy" role="status" class="text-sm text-gray-500">{{ t(generating ? 'qqbot.pet.generating' : 'common.loading') }}</p>
    </section>
    <template v-if="group && ready">
      <section v-if="pet?.adopted" class="card flex flex-wrap items-center gap-5 p-5 sm:p-6">
        <img :src="portrait" :alt="pet.profile.name" class="w-32 rounded-lg border dark:border-dark-700 sm:w-40" />
        <div class="min-w-0 flex-1 space-y-3">
          <h3 class="text-lg font-semibold">{{ pet.profile.name }}</h3>
          <p v-if="pet.profile.personality" class="break-words text-sm">{{ pet.profile.personality }}</p>
          <p v-if="interactionEnabled" class="text-sm text-gray-500">{{ t('qqbot.pet.adopted', {name: pet.profile.name}) }}</p>
          <button v-if="!editingPortrait" type="button" class="btn btn-primary" :disabled="busy" @click="openEditor">{{ t('qqbot.pet.editPortrait') }}</button>
        </div>
      </section>
      <div v-if="pet?.adopted && !editingPortrait && pet.cues?.length" class="card space-y-3 p-5 sm:p-6">
        <h3 class="font-semibold">{{ t('qqbot.pet.cues') }}</h3>
        <div class="flex flex-wrap gap-2">
          <button v-for="cue in pet.cues" :key="cue" type="button" class="btn btn-secondary" :disabled="busy" @click="forget(cue)">{{ t('qqbot.pet.forget', {cue}) }}</button>
        </div>
      </div>
      <section v-if="!pet?.adopted || editingPortrait" class="card space-y-5 p-5 sm:p-6">
        <fieldset v-if="!pet?.adopted" :disabled="busy" @keydown.enter="preventSettingsSubmit" class="grid gap-3 text-sm sm:grid-cols-2">
          <legend class="mb-3 text-base font-semibold">{{ t('qqbot.pet.profile') }}</legend>
          <label>{{ t('qqbot.pet.name') }}<input v-model.trim="form.name" class="input" maxlength="12" :placeholder="t('qqbot.pet.nameHint')" :aria-invalid="!!form.name && !validName" /></label>
          <label>{{ t('qqbot.pet.alias') }}<input v-model.trim="form.alias" class="input" maxlength="12" :placeholder="t('qqbot.pet.nameHint')" :aria-invalid="!validAlias" /></label>
          <p v-if="(form.name && !validName) || !validAlias" class="text-sm text-red-600 sm:col-span-2" role="status">{{ t('qqbot.pet.invalidName') }}</p>
          <label>{{ t('qqbot.pet.food') }}<input v-model.trim="form.food" class="input" maxlength="20" /></label>
          <label>{{ t('qqbot.pet.personality') }}<input v-model.trim="form.personality" class="input" maxlength="80" /></label>
        </fieldset>
        <fieldset :disabled="busy" class="space-y-3 text-sm">
          <legend class="mb-2 text-base font-semibold">{{ t(editingPortrait ? 'qqbot.pet.editPortrait' : 'qqbot.pet.original') }}</legend>
          <div v-if="!editingPortrait" class="flex flex-wrap gap-x-6 gap-y-2">
            <label class="flex items-center gap-2"><input v-model="portraitMode" type="radio" name="qq-pet-portrait-mode" value="preset" />{{ t('qqbot.pet.presetMode') }}</label>
            <label class="flex items-center gap-2"><input v-model="portraitMode" type="radio" name="qq-pet-portrait-mode" value="custom" />{{ t('qqbot.pet.customMode') }}</label>
          </div>
          <template v-if="!presetPreview">
            <label class="block">{{ t('qqbot.pet.appearance') }}
              <textarea v-model="form.appearance" class="input" rows="3" maxlength="400" :placeholder="t('qqbot.pet.describePortrait')" />
            </label>
            <label class="block">{{ t('qqbot.pet.reference') }}
              <input ref="fileInput" type="file" class="input" accept="image/jpeg,image/png,image/webp" @change="chooseReference" />
            </label>
            <button v-if="reference" type="button" class="btn btn-secondary btn-sm" @click="clearReference">{{ t('common.remove') }}</button>
            <p class="text-xs text-gray-500">{{ t('qqbot.pet.referenceHint') }}</p>
          </template>
        </fieldset>
        <div class="flex flex-wrap gap-2">
          <button type="button" class="btn btn-secondary" :disabled="busy || (!editingPortrait && !validIdentity) || (!presetPreview && !hasPrompt)" @click="generate">{{ t(presetPreview ? 'qqbot.pet.previewPreset' : 'qqbot.pet.generate') }}</button>
          <button v-if="editingPortrait" type="button" class="btn btn-secondary" :disabled="busy" @click="closeEditor">{{ t('common.cancel') }}</button>
        </div>
        <div v-if="previewImage" class="space-y-3 border-t pt-4 dark:border-dark-700">
          <h3 class="font-semibold">{{ t('qqbot.pet.preview') }}</h3>
          <img :src="'data:image/jpeg;base64,' + previewImage" :alt="t('qqbot.pet.preview')" class="w-56 max-w-full rounded-lg" />
          <p v-if="edited" class="text-sm text-amber-700">{{ t('qqbot.pet.edited') }}</p>
          <p v-else-if="editingPortrait" class="text-sm">{{ t('qqbot.pet.replaceHint') }}</p>
          <button v-if="editingPortrait" type="button" class="btn btn-primary" :disabled="busy || edited" @click="confirmPortrait">{{ t('qqbot.pet.confirmPortrait') }}</button>
          <button v-else type="button" class="btn btn-primary" :disabled="busy || edited || !validIdentity" @click="adopt">{{ t('qqbot.pet.adopt') }}</button>
        </div>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { qqbotAPI, type QQBotConfig, type QQGroupPet, type QQPetFit, type QQPetProfile } from '@/api/qqbot'
import { useQQIdentityLabels } from '@/composables/useQQIdentityLabels'

const props = defineProps<{ config: QQBotConfig; names: Record<string, string> }>()
const emit = defineEmits<{
  setInteraction: [group: string, enabled: boolean]
  manageGroups: []
}>()
const { t } = useI18n()
const { groupCaption } = useQQIdentityLabels()
const group = ref('')
const interactionEnabled = computed(() => !props.config.group_policies?.find(p => p.group_id === group.value)?.disable_pet)
function toggleInteraction(event: Event) {
  const input = event.target as HTMLInputElement
  const enabled = input.checked
  input.checked = interactionEnabled.value
  emit('setInteraction', group.value, enabled)
}
const formDefaults = (): QQPetProfile => ({ name: '', alias: '', food: '', appearance: '', personality: '' })
const form = ref(formDefaults())
const fit = ref<QQPetFit>({ x: 0, y: 0, scale: 100 })
const pet = ref<QQGroupPet | null>(null)
const portrait = computed(() => pet.value ? 'data:image/jpeg;base64,' + pet.value.image : '')
const editingPortrait = ref(false)
const fileInput = ref<HTMLInputElement | null>(null)
const reference = ref<File>()
const previewReference = ref<File>()
const previewAppearance = ref('')
const portraitMode = ref<'preset' | 'custom'>('preset')
const namePattern = /^[\p{L}\p{N}]{2,12}$/u
const validName = computed(() => namePattern.test(form.value.name))
const validAlias = computed(() => !form.value.alias || namePattern.test(form.value.alias))
const validIdentity = computed(() => validName.value && validAlias.value)
const hasPrompt = computed(() => !!form.value.appearance.trim())
const presetPreview = computed(() => !editingPortrait.value && portraitMode.value === 'preset')
const previewImage = computed(() => pet.value?.adopted ? pet.value.portrait_preview?.image : pet.value?.image)
const prompt = computed(() => presetPreview.value ? '' : form.value.appearance)
const edited = computed(() => {
  if (presetPreview.value) return !!previewAppearance.value || !!previewReference.value
  if (!editingPortrait.value && !hasPrompt.value) return true
  return prompt.value !== previewAppearance.value || reference.value !== previewReference.value
})
const ready = ref(false), busy = ref(false), generating = ref(false), error = ref('')
let revision = 0
function show(value: QQGroupPet | null) {
  pet.value = value
  if (editingPortrait.value && value?.portrait_preview) {
    previewAppearance.value = value.portrait_preview.appearance
    previewReference.value = reference.value
  } else if (value) {
    const { fit: savedFit, ...profile } = value.profile
    form.value = profile
    fit.value = { ...savedFit }
    previewAppearance.value = profile.appearance
    previewReference.value = presetPreview.value ? undefined : reference.value
    if (!value.adopted && profile.appearance) portraitMode.value = 'custom'
    if (value.adopted) closeEditor()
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
  if (event.target instanceof HTMLInputElement && event.target.type === 'text') event.preventDefault()
}
function load() {
  revision++
  ready.value = false; busy.value = false; generating.value = false; error.value = ''
  closeEditor()
  pet.value = null; form.value = formDefaults(); portraitMode.value = 'preset'
  if (group.value && props.config.allowed_groups.includes(group.value)) {
    return request(() => qqbotAPI.groupPet(props.config.app_id, props.config.sandbox, group.value))
  }
}
function clearReference() {
  reference.value = undefined
  if (fileInput.value) fileInput.value.value = ''
}
function chooseReference(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0]
  error.value = ''
  if (file && (!['image/jpeg', 'image/png', 'image/webp'].includes(file.type) || !file.size || file.size > 10 * 1024 * 1024)) {
    clearReference()
    error.value = t('qqbot.pet.invalidReference')
    return
  }
  reference.value = file
}
watch(portraitMode, mode => { if (mode === 'preset') clearReference() })
function openEditor() {
  previewAppearance.value = pet.value?.portrait_preview?.appearance ?? ''
  form.value.appearance = previewAppearance.value
  editingPortrait.value = true
}
function closeEditor() {
  editingPortrait.value = false
  clearReference()
  previewReference.value = undefined
}
function confirmPortrait() {
  const current = pet.value
  const draft = current?.portrait_preview
  if (current && draft && !edited.value) {
    return request(() => qqbotAPI.confirmPetPortrait(props.config.app_id, props.config.sandbox, group.value, current.preview_id, draft.id))
  }
}
function forget(cue: string) {
  return request(() => qqbotAPI.forgetPetCue(props.config.app_id, props.config.sandbox, group.value, cue))
}
function generate() {
  return request(() => qqbotAPI.previewPet(props.config.app_id, props.config.sandbox, group.value, { ...form.value, appearance: prompt.value }, pet.value?.preview_id || '', {
    reference: reference.value, replacePortrait: editingPortrait.value,
  }), !presetPreview.value)
}
function adopt() {
  if (pet.value && !edited.value) return request(() => qqbotAPI.adoptPet(props.config.app_id, props.config.sandbox, group.value, pet.value!.preview_id, { ...form.value, appearance: prompt.value }, fit.value))
}
watch(() => props.config.allowed_groups, groups => {
  if (!groups.includes(group.value)) group.value = groups.length === 1 ? groups[0]! : ''
}, { immediate: true })
watch([() => props.config.app_id, () => props.config.sandbox, group], load, { immediate: true })
</script>
