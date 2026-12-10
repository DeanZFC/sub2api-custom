<template>
  <BaseDialog :show="true" :title="t('admin.userTags.selectedTitle', { count: userIds.length })" @close="!busy && emit('close')">
    <div v-if="assignmentTag" class="flex items-center gap-2">
      <span class="text-sm font-medium">{{ t('admin.userTags.tag') }}</span>
      <span class="inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-sm dark:border-dark-600">
        <span aria-hidden="true" class="h-2 w-2 shrink-0 rounded-full" :style="{ backgroundColor: assignmentTag.color }" />
        {{ assignmentTag.name }}
      </span>
    </div>
    <div v-else-if="loading" role="status">{{ t('common.loading') }}</div>
    <div v-else-if="error" role="alert" class="flex items-center gap-3">
      {{ error }} <button class="btn btn-secondary" @click="load">{{ t('admin.userTags.retry') }}</button>
    </div>
    <div v-else-if="tags.length">
      <label for="user-tags-target" class="input-label">{{ t('admin.userTags.tag') }}</label>
      <Select id="user-tags-target" v-model="selectedId" :options="tagOptions" searchable
        :aria-label="t('admin.userTags.tag')" :search-placeholder="t('admin.userTags.groupRateSearch')" :disabled="busy" />
    </div>
    <RouterLink v-else class="btn btn-secondary" :to="{ name: 'AdminUserTags' }">{{ t('admin.userTags.new') }}</RouterLink>
    <template #footer>
      <button v-if="assignmentTag" type="button" class="btn btn-secondary" :disabled="busy" @click="emit('close')">{{ t('common.cancel') }}</button>
      <button v-else type="button" class="btn btn-secondary" :disabled="busy || !selectedId" @click="changeMembers('remove')">
        {{ t('admin.userTags.removeSelected', { count: userIds.length }) }}
      </button>
      <button type="button" class="btn btn-primary" :disabled="busy || !targetId" @click="changeMembers('add')">
        {{ t('admin.userTags.addSelected', { count: userIds.length }) }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import { listTags, setTagMembers, type UserTag, type UserTagConfig } from '@/api/admin/userTags'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ userIds: number[]; initialTagId?: number | null; assignmentTag?: UserTag }>()
const emit = defineEmits<{ close: []; updated: [] }>()
const { t } = useI18n()
const app = useAppStore()
const tags = ref<UserTagConfig[]>([])
const selectedId = ref<number | null>(null)
const targetId = computed(() => props.assignmentTag?.id ?? selectedId.value)
const tagOptions = computed(() => tags.value.map(tag => ({
  value: tag.id,
  label: `${tag.name} · ${t('admin.userTags.members', { count: tag.members })}`
})))
const loading = ref(true)
const error = ref('')
const busy = ref(false)

async function load() {
  loading.value = true
  error.value = ''
  try {
    tags.value = await listTags()
    selectedId.value = tags.value.find(tag => tag.id === props.initialTagId)?.id ?? tags.value[0]?.id ?? null
  } catch (err) {
    error.value = extractApiErrorMessage(err, t('admin.userTags.failed'))
  } finally {
    loading.value = false
  }
}
async function changeMembers(action: 'add' | 'remove') {
  if (!targetId.value || !props.userIds.length || busy.value || (props.assignmentTag && action === 'remove')) return
  busy.value = true
  try {
    await setTagMembers(targetId.value, props.userIds, action)
    app.showSuccess(t('admin.userTags.saved'))
    emit('updated')
  } catch (err) {
    app.showError(extractApiErrorMessage(err, t('admin.userTags.failed')))
  } finally {
    busy.value = false
  }
}
onMounted(() => { if (!props.assignmentTag) void load() })
</script>
