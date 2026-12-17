<template>
  <BaseDialog :show="true" :title="t('admin.accounts.channelTag.backfill')" @close="!busy && emit('close')">
    <div class="space-y-4 text-sm">
      <p>{{ t('admin.accounts.channelTag.selected', { count: accountIds.length }) }}</p>
      <ChannelTagPicker v-model="tagId" :tags="tags" required :disabled="busy" @created="emit('saved', $event)" />
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <label>{{ t('admin.accounts.channelTag.from') }}
          <input v-model="start" class="input mt-1" type="date" :max="end || yesterday" :disabled="busy" />
        </label>
        <label>{{ t('admin.accounts.channelTag.to') }}
          <input v-model="end" class="input mt-1" type="date" :min="start" :max="yesterday" :disabled="busy" />
        </label>
      </div>
      <p class="input-hint">{{ t('admin.accounts.channelTag.backfillHint', { timezone }) }}</p>
      <div v-if="preview" role="status" class="space-y-2 rounded-lg bg-primary-50 p-3 dark:bg-primary-900/20">
        <p>{{ t('admin.accounts.channelTag.backfillPreview', { count: preview.requests,
          actual: formatCostFixed(preview.actual_cost), cost: formatCostFixed(preview.account_cost) }) }}</p>
        <label v-if="preview.requests" class="flex items-start gap-2">
          <input v-model="confirmed" type="checkbox" class="mt-0.5" :disabled="busy" />
          {{ t('admin.accounts.channelTag.confirmBackfill', { name: tags.find(tag => tag.id === tagId)?.name }) }}
        </label>
      </div>
      <p v-if="error" role="alert" class="text-red-600">{{ error }}</p>
    </div>
    <template #footer>
      <div class="flex justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button type="button" class="btn btn-primary" :disabled="busy || !valid || (!!preview && !confirmed)" @click="submit">
          {{ t(preview ? 'admin.accounts.channelTag.applyBackfill' : 'admin.accounts.channelTag.preview') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { backfillChannelTag, type ChannelTag, type ChannelTagBackfillResult } from '@/api/admin/channelTags'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatCostFixed, formatDateLocalInput, getBrowserTimeZone } from '@/utils/format'
import ChannelTagPicker from './ChannelTagPicker.vue'

const props = defineProps<{ tags: ChannelTag[]; accountIds: number[] }>()
const emit = defineEmits<{ close: []; saved: [tag: ChannelTag]; applied: [count: number] }>()
const { t } = useI18n()
const timezone = getBrowserTimeZone()
const date = new Date()
date.setDate(date.getDate() - 1)
const yesterday = formatDateLocalInput(date)
const start = ref('')
const end = ref(yesterday)
const tagId = ref(0)
const busy = ref(false)
const preview = ref<ChannelTagBackfillResult>()
const confirmed = ref(false)
const error = ref('')
const valid = computed(() => props.accountIds.length > 0 && tagId.value > 0 &&
  !!start.value && start.value <= end.value && end.value <= yesterday)

watch([tagId, start, end, () => props.accountIds], () => {
  preview.value = undefined
  confirmed.value = false
  error.value = ''
})

async function submit() {
  if (busy.value || !valid.value || (preview.value && !confirmed.value)) return
  busy.value = true
  error.value = ''
  const scope = {
    account_ids: props.accountIds,
    channel_tag_id: tagId.value,
    start_date: start.value,
    end_date: end.value,
    timezone
  }
  try {
    if (!preview.value) {
      preview.value = await backfillChannelTag({ ...scope, preview: true })
    } else {
      const result = await backfillChannelTag({ ...scope, preview: false, expected_count: preview.value.requests })
      emit('applied', result.requests)
    }
  } catch (err) {
    preview.value = undefined
    confirmed.value = false
    error.value = extractApiErrorMessage(err, t('admin.accounts.channelTag.failed'))
  } finally {
    busy.value = false
  }
}
</script>
