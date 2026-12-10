<template>
  <form class="flex flex-wrap items-center gap-3 border-t border-gray-200 py-2 text-sm dark:border-dark-700" @submit.prevent="save">
    <label :for="inputId" class="min-w-32 flex-1 font-medium">{{ label }}</label>
    <span class="text-gray-500">{{ t('admin.userTags.defaultRate', { rate: defaultRate }) }}</span>
    <input :id="inputId" v-model="draft" type="number" step="0.0001" min="0.0001" max="999999.9999"
      class="input w-28" :placeholder="t('admin.userTags.inherit')" :disabled="busy" />
    <button class="btn btn-secondary btn-sm" :disabled="busy || !dirty">{{ t('common.save') }}</button>
  </form>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { setTagRate } from '@/api/admin/userTags'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ tagId: number; groupId: number; label: string; defaultRate: number; rate?: number }>()
const emit = defineEmits<{ pending: [busy: boolean]; saved: [id: number, groupId: number, rate: number | null] }>()
const { t } = useI18n()
const app = useAppStore()
const draft = ref<string | number>('')
const busy = ref(false)
const inputId = computed(() => `tag-rate-${props.tagId}-${props.groupId}`)
watch(() => props.rate, rate => { draft.value = rate ?? '' }, { immediate: true })
const value = computed(() => draft.value === '' ? null : Number(draft.value))
const dirty = computed(() => value.value !== (props.rate ?? null))
async function save() {
  if (busy.value || !dirty.value) return
  const rate = value.value
  busy.value = true
  emit('pending', true)
  try {
    await setTagRate(props.tagId, props.groupId, rate)
    emit('saved', props.tagId, props.groupId, rate)
    app.showSuccess(t('admin.userTags.saved'))
  } catch (err) {
    app.showError(extractApiErrorMessage(err, t('admin.userTags.failed')))
  } finally {
    busy.value = false
    emit('pending', false)
  }
}
</script>
