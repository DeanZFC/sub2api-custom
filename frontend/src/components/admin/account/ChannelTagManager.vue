<template>
  <BaseDialog :show="true" :title="t('admin.accounts.channelTag.manage')" width="wide" @close="!saving && emit('close')">
    <div class="flex flex-wrap items-center gap-3">
      <input v-model="search" class="input min-w-36 flex-1" type="search" :placeholder="t('admin.accounts.channelTag.search')"
        :aria-label="t('admin.accounts.channelTag.search')" />
      <button type="button" class="btn btn-primary" :disabled="saving" @click="editing = null">
        + {{ t('admin.accounts.channelTag.create') }}
      </button>
      <button type="button" class="btn btn-secondary" :disabled="saving" @click="emit('history')">
        {{ t('admin.accounts.channelTag.history') }}
      </button>
    </div>
    <p class="my-3 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.channelTag.archiveHint') }}</p>
    <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    <ul class="divide-y divide-gray-100 dark:divide-dark-700">
      <li v-for="tag in filtered" :key="tag.id" class="flex flex-wrap items-center gap-3 py-3 text-sm">
        <span class="h-3 w-3 shrink-0 rounded-full" :style="{ backgroundColor: tag.color }"></span>
        <span class="min-w-24 flex-1 break-all font-medium">{{ tag.name }}</span>
        <span class="text-gray-500 dark:text-gray-400">
          {{ tag.archived ? t('admin.accounts.channelTag.archived') : t('admin.accounts.channelTag.accounts', { count: tag.account_count }) }}
        </span>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="saving" @click="editing = tag">{{ t('common.edit') }}</button>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="saving || (!tag.archived && tag.account_count > 0)"
          :title="tag.account_count ? t('admin.accounts.channelTag.archiveHint') : undefined"
          @click="toggleArchive(tag)">
          {{ t(tag.archived ? 'admin.accounts.channelTag.restore' : 'admin.accounts.channelTag.archive') }}
        </button>
        <button type="button" class="btn btn-danger btn-sm" :disabled="saving" @click="pendingDelete = tag">
          {{ t('common.delete') }}
        </button>
      </li>
    </ul>
    <p v-if="!filtered.length" class="py-6 text-center text-sm text-gray-500">{{ t('admin.accounts.channelTag.empty') }}</p>
    <ChannelTagEditor v-if="editing !== undefined" :tags="tags" :tag="editing ?? undefined"
      @saved="emit('saved', $event)" @close="editing = undefined" />
    <ConfirmDialog v-if="pendingDelete" :show="true" danger :title="t('admin.accounts.channelTag.delete')"
      :message="t('admin.accounts.channelTag.deleteHint', { name: pendingDelete.name, count: pendingDelete.account_count })"
      :confirm-text="t('common.delete')" @cancel="pendingDelete = undefined" @confirm="confirmDelete" />
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { deleteChannelTag, updateChannelTag, type ChannelTag } from '@/api/admin/channelTags'
import { extractApiErrorMessage } from '@/utils/apiError'
import ChannelTagEditor from './ChannelTagEditor.vue'

const props = defineProps<{ tags: ChannelTag[] }>()
const emit = defineEmits<{ close: []; saved: [tag: ChannelTag]; deleted: [id: number]; history: [] }>()
const { t } = useI18n()
const editing = ref<ChannelTag | null>()
const pendingDelete = ref<ChannelTag>()
const saving = ref(false)
const error = ref('')
const search = ref('')
const filtered = computed(() => props.tags
  .filter(tag => tag.name.toLowerCase().includes(search.value.trim().toLowerCase()))
  .sort((a, b) => Number(a.archived) - Number(b.archived)))

async function saveChange(action: () => Promise<void>) {
  if (saving.value) return
  saving.value = true
  error.value = ''
  try {
    await action()
  } catch (err) {
    error.value = extractApiErrorMessage(err, t('admin.accounts.channelTag.failed'))
  } finally {
    saving.value = false
  }
}

function toggleArchive(tag: ChannelTag) {
  if (!tag.archived && tag.account_count > 0) return
  return saveChange(async () => {
    emit('saved', await updateChannelTag({ ...tag, archived: !tag.archived }))
  })
}

function confirmDelete() {
  const tag = pendingDelete.value
  if (!tag) return
  pendingDelete.value = undefined
  return saveChange(async () => {
    await deleteChannelTag(tag.id, tag.account_count)
    emit('deleted', tag.id)
  })
}
</script>
