<template>
  <BaseDialog :show="true" :title="t('admin.accounts.channelTag.history')" width="wide" @close="!busy && emit('close')">
    <p class="input-hint">{{ t('admin.accounts.channelTag.historyHint') }}</p>
    <p v-if="!batches.length && !error && !beforeId" class="py-6 text-center text-sm text-gray-500">
      {{ t(busy ? 'common.loading' : 'admin.accounts.channelTag.noHistory') }}
    </p>
    <ul class="divide-y divide-gray-100 dark:divide-dark-700">
      <li v-for="batch in batches" :key="batch.id" class="flex flex-wrap items-center gap-3 py-3 text-sm">
        <div class="min-w-48 flex-1 space-y-1">
          <p class="break-words font-medium">#{{ batch.id }} · {{ tagName(batch.channel_tag_id) }}</p>
          <p>{{ batch.start_date }} – {{ batch.end_date }} · {{ batch.timezone }}</p>
          <p class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.channelTag.historyCount', { count: batch.requests, time: formatDateTime(batch.created_at) }) }}
          </p>
          <details class="text-xs">
            <summary class="cursor-pointer">{{ t('admin.accounts.channelTag.accounts', { count: batch.account_ids.length }) }}</summary>
            <p class="max-h-24 overflow-auto break-all">{{ batch.account_ids.map(id => '#' + id).join(', ') }}</p>
          </details>
        </div>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="pending = batch">
          {{ t('admin.accounts.channelTag.revoke') }}
        </button>
      </li>
    </ul>
    <p v-if="error" role="alert" class="my-3 text-sm text-red-600">{{ error }}</p>
    <div v-if="beforeId || (error && !batches.length)" class="mt-3 flex justify-center">
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="loadPage">
        {{ t(busy ? 'common.loading' : beforeId ? 'admin.accounts.channelTag.loadMore' : 'common.retry') }}
      </button>
    </div>
    <ConfirmDialog v-if="pending" :show="true" :title="t('admin.accounts.channelTag.revoke')" danger
      :message="t('admin.accounts.channelTag.revokeHint', { id: pending.id, count: pending.requests })"
      @cancel="pending = undefined" @confirm="revoke" />
  </BaseDialog>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { listChannelTagBackfills, revokeChannelTagBackfill, type ChannelTag, type ChannelTagBackfill } from '@/api/admin/channelTags'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import { useAppStore } from '@/stores/app'

const props = defineProps<{ tags: ChannelTag[] }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const app = useAppStore()
const pageSize = 50
const batches = ref<ChannelTagBackfill[]>([])
const beforeId = ref<number>()
const pending = ref<ChannelTagBackfill>()
const busy = ref(false)
const error = ref('')

function tagName(id: number) {
  const tag = props.tags.find(item => item.id === id)
  if (!tag) return '#' + id
  return tag.deleted ? t('admin.usage.channelTags.deleted', { name: tag.name, id }) : tag.name
}

async function loadPage() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const page = await listChannelTagBackfills(beforeId.value)
    batches.value.push(...page)
    beforeId.value = page.length === pageSize ? page[page.length - 1].id : undefined
  } catch (err) {
    error.value = extractApiErrorMessage(err, t('admin.accounts.channelTag.failed'))
  } finally {
    busy.value = false
  }
}

async function revoke() {
  if (!pending.value || busy.value) return
  const id = pending.value.id
  pending.value = undefined
  busy.value = true
  error.value = ''
  try {
    await revokeChannelTagBackfill(id)
    // Keep the cursor even when the last row on this page is undone.
    batches.value = batches.value.filter(row => row.id !== id)
    app.showSuccess(t('admin.accounts.channelTag.revoked'))
  } catch (err) {
    error.value = extractApiErrorMessage(err, t('admin.accounts.channelTag.failed'))
  } finally {
    busy.value = false
  }
}

onMounted(loadPage)
</script>
