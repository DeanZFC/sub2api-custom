<template>
  <BaseDialog :show="true" :title="t('admin.accounts.channelTag.assign')" @close="!busy && emit('close')">
    <div class="space-y-4 text-sm">
      <p>{{ t('admin.accounts.channelTag.selected', { count: accountIds.length }) }}</p>
      <div class="flex flex-wrap items-center gap-4">
        <label v-for="option in modes" :key="option.value" class="inline-flex items-center gap-1.5">
          <input v-model="mode" type="radio" :value="option.value" :disabled="busy" />
          {{ option.label }}
        </label>
      </div>
      <template v-if="mode === 'set'">
        <ChannelTagPicker v-model="tagId" :tags="tags" required :disabled="busy" @created="emit('saved', $event)" />
        <label class="flex items-center gap-2">
          <input v-model="onlyUntagged" type="checkbox" :disabled="busy" />
          {{ t('admin.accounts.channelTag.onlyUntagged') }}
        </label>
      </template>
      <p class="input-hint">{{ t('admin.accounts.channelTag.future') }}</p>
      <p v-if="preview" role="status" class="rounded-lg bg-primary-50 p-3 text-primary-800 dark:bg-primary-900/20 dark:text-primary-200">
        {{ t('admin.accounts.channelTag.assignmentPreview', { ...preview }) }}
      </p>
      <p v-if="error" role="alert" class="text-red-600">{{ error }}</p>
    </div>
    <template #footer>
      <div class="flex justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button type="button" class="btn btn-primary" :disabled="busy || !valid || preview?.changed === 0"
          @click="submit">
          {{ t(preview ? 'common.save' : 'admin.accounts.channelTag.preview') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { assignChannelTag, type ChannelTag, type ChannelTagAssignmentResult } from '@/api/admin/channelTags'
import { extractApiErrorMessage } from '@/utils/apiError'
import ChannelTagPicker from './ChannelTagPicker.vue'

const props = defineProps<{ tags: ChannelTag[]; accountIds: number[] }>()
const emit = defineEmits<{ close: []; saved: [tag: ChannelTag]; assigned: [count: number] }>()
const { t } = useI18n()
const modes = computed(() => [
  { value: 'keep', label: t('admin.accounts.channelTag.keep') },
  { value: 'set', label: t('admin.accounts.channelTag.set') },
  { value: 'clear', label: t('admin.accounts.channelTag.clear') }
])
const mode = ref('keep')
const tagId = ref(0)
const onlyUntagged = ref(false)
const busy = ref(false)
const error = ref('')
const preview = ref<ChannelTagAssignmentResult>()
const valid = computed(() => props.accountIds.length > 0 &&
  (mode.value === 'clear' || (mode.value === 'set' && tagId.value > 0)))

watch([mode, tagId, onlyUntagged, () => props.accountIds], () => {
  preview.value = undefined
  error.value = ''
})

async function submit() {
  if (busy.value || !valid.value || preview.value?.changed === 0) return
  busy.value = true
  error.value = ''
  try {
    const isPreview = !preview.value
    const result = await assignChannelTag({
      account_ids: props.accountIds,
      channel_tag_id: mode.value === 'clear' ? 0 : tagId.value,
      only_untagged: mode.value === 'set' && onlyUntagged.value,
      preview: isPreview
    })
    if (isPreview) preview.value = result
    else emit('assigned', result.changed)
  } catch (err) {
    preview.value = undefined
    error.value = extractApiErrorMessage(err, t('admin.accounts.channelTag.failed'))
  } finally {
    busy.value = false
  }
}
</script>
