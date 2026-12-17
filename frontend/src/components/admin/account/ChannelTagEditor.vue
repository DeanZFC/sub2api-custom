<template>
  <BaseDialog :show="true" :title="t(tag ? 'admin.accounts.channelTag.edit' : 'admin.accounts.channelTag.create')"
    width="narrow" :z-index="60" @close="!saving && emit('close')">
    <form class="space-y-4" @submit.stop.prevent="save">
      <div class="flex items-end gap-3">
        <label class="min-w-0 flex-1">
          <span class="input-label">{{ t('admin.accounts.channelTag.name') }}</span>
          <input v-model="name" class="input" maxlength="64" required :disabled="saving" />
        </label>
        <label>
          <span class="input-label">{{ t('admin.accounts.channelTag.color') }}</span>
          <input v-model="color" class="h-10 w-14 cursor-pointer rounded-lg" type="color" :disabled="saving" />
        </label>
      </div>
      <p v-if="duplicate" class="text-sm text-amber-600">{{ t('admin.accounts.channelTag.duplicate') }}</p>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      <div class="flex justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button class="btn btn-primary" :disabled="saving || !name.trim() || duplicate">{{ t('common.save') }}</button>
      </div>
    </form>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { createChannelTag, updateChannelTag, type ChannelTag } from '@/api/admin/channelTags'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ tags: ChannelTag[]; tag?: ChannelTag }>()
const emit = defineEmits<{ close: []; saved: [tag: ChannelTag] }>()
const { t } = useI18n()
const palette = ['#2563eb', '#059669', '#d97706', '#7c3aed', '#db2777', '#0891b2', '#4f46e5', '#e11d48']
const name = ref(props.tag?.name ?? '')
const color = ref(props.tag?.color ?? palette[props.tags.length % palette.length])
const saving = ref(false)
const error = ref('')
const duplicate = computed(() => props.tags.some(tag =>
  tag.id !== props.tag?.id && tag.name.toLowerCase() === name.value.trim().toLowerCase()
))

async function save() {
  if (saving.value || !name.value.trim() || duplicate.value) return
  saving.value = true
  error.value = ''
  try {
    const saved = props.tag
      ? await updateChannelTag({ ...props.tag, name: name.value, color: color.value })
      : await createChannelTag(name.value, color.value)
    emit('saved', saved)
    emit('close')
  } catch (err) {
    error.value = extractApiErrorMessage(err, t('admin.accounts.channelTag.failed'))
  } finally {
    saving.value = false
  }
}
</script>
