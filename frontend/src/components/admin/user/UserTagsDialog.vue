<template>
  <BaseDialog :show="true" :title="group ? t('admin.userTags.groupRates', { name: group.name }) : t('admin.userTags.title')" width="wide" @close="!mutating && emit('close')">
    <div v-if="loading" role="status">{{ t('common.loading') }}</div>
    <div v-else-if="error" role="alert">{{ error }} <button class="btn btn-secondary" @click="load">{{ t('admin.userTags.retry') }}</button></div>
    <div v-else class="space-y-5">
      <template v-if="!group">
        <label class="block space-y-1">
          <span class="text-sm font-medium">{{ t('admin.userTags.tag') }}</span>
          <select v-model="selectedId" class="input" :disabled="mutating">
            <option :value="null">{{ t('admin.userTags.new') }}</option>
            <option v-for="tag in tags" :key="tag.id" :value="tag.id">{{ tag.name }} · {{ t('admin.userTags.members', { count: tag.members }) }}</option>
          </select>
        </label>
        <form class="flex flex-wrap items-end gap-3" @submit.prevent="saveDefinition">
          <label class="flex-1 text-sm">{{ t('admin.userTags.name') }}
            <input v-model.trim="name" class="input mt-1" required maxlength="64" :disabled="mutating" />
          </label>
          <label class="text-sm">{{ t('admin.userTags.color') }}
            <input v-model="color" type="color" class="mt-1 block h-10 w-14" :disabled="mutating" />
          </label>
          <button v-if="selected" type="button" class="btn btn-secondary text-red-600" :disabled="mutating" @click="deleting = selected">
            {{ t('common.delete') }}
          </button>
          <button class="btn btn-secondary" :disabled="mutating || !name || (selected?.name === name && selected.color === color)">{{ selected ? t('common.save') : t('common.create') }}</button>
        </form>
        <div v-if="selected" class="flex flex-wrap items-center gap-2">
          <button class="btn btn-secondary btn-sm" :disabled="mutating" @click="emit('members', selected.id)">{{ t('admin.userTags.viewMembers', { count: selected.members }) }}</button>
          <template v-if="userIds.length">
            <button class="btn btn-primary btn-sm" :disabled="mutating" @click="changeMembers('add')">{{ t('admin.userTags.addSelected', { count: userIds.length }) }}</button>
            <button class="btn btn-secondary btn-sm" :disabled="mutating" @click="changeMembers('remove')">{{ t('admin.userTags.removeSelected', { count: userIds.length }) }}</button>
          </template>
        </div>
      </template>
      <section v-if="group || selected" class="space-y-2">
        <h4 class="font-medium">{{ t('admin.userTags.rates') }}</h4>
        <p class="text-sm text-gray-500">{{ t('admin.userTags.rateHint') }}</p>
        <p v-if="group && !tags.length" class="text-sm">{{ t('admin.userTags.empty') }}</p>
        <UserTagRateField v-for="row in rows" :key="`${row.tag.id}-${row.group.id}`"
          :tag-id="row.tag.id" :group-id="row.group.id" :label="row.label" :default-rate="row.group.rate_multiplier"
          :rate="row.tag.rates[row.group.id]" @pending="updatePendingRates" @saved="rateSaved" />
      </section>
    </div>
  </BaseDialog>
  <ConfirmDialog v-if="deleting" :show="true" danger :title="t('admin.userTags.deleteTitle', { name: deleting.name })"
    :message="t('admin.userTags.deleteImpact', { members: deleting.members, rates: Object.keys(deleting.rates).length })"
    :confirm-text="t('common.delete')" @cancel="deleting = null" @confirm="removeTag" />
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import UserTagRateField from './UserTagRateField.vue'
import { deleteTag, listTags, saveTag, setTagMembers, type UserTagConfig } from '@/api/admin/userTags'
import { getAllIncludingInactive } from '@/api/admin/groups'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { AdminGroup } from '@/types'

const props = withDefaults(defineProps<{ group?: AdminGroup; userIds?: number[]; initialTagId?: number | null }>(), { userIds: () => [] })
const emit = defineEmits<{ close: []; members: [id: number]; refreshUsers: []; updated: [tags: UserTagConfig[]] }>()
const { t } = useI18n()
const app = useAppStore()
const tags = ref<UserTagConfig[]>([])
const groups = ref<AdminGroup[]>([])
const selectedId = ref<number | null>(null)
const selected = computed(() => tags.value.find(tag => tag.id === selectedId.value))
const loading = ref(true)
const error = ref('')
const deleting = ref<UserTagConfig | null>(null)
const busy = ref(false)
const pendingRates = ref(0)
const mutating = computed(() => busy.value || pendingRates.value > 0)
function updatePendingRates(pending: boolean) {
  pendingRates.value += pending ? 1 : -1
}
const name = ref('')
const color = ref('#b45309')
const rows = computed(() => {
  const group = props.group
  if (group) return tags.value.map(tag => ({ tag, group, label: tag.name }))
  const tag = selected.value
  return tag ? groups.value.map(group => ({ tag, group, label: group.name })) : []
})
watch(selected, tag => { name.value = tag?.name ?? ''; color.value = tag?.color ?? '#b45309' })
async function load() {
  error.value = ''
  loading.value = true
  try {
    const [items, allGroups] = await Promise.all([listTags(), props.group ? Promise.resolve([]) : getAllIncludingInactive()])
    tags.value = items
    groups.value = allGroups
    selectedId.value = items.find(tag => tag.id === props.initialTagId)?.id ?? items[0]?.id ?? null
  } catch (err) {
    error.value = extractApiErrorMessage(err, t('admin.userTags.failed'))
  } finally {
    loading.value = false
  }
}
async function saveDefinition() {
  if (mutating.value || !name.value) return
  busy.value = true
  try {
    const saved = await saveTag(selectedId.value, name.value, color.value)
    if (selected.value) Object.assign(selected.value, saved)
    else tags.value.push({ ...saved, members: 0, rates: {} })
    selectedId.value = saved.id
    emit('updated', tags.value)
    app.showSuccess(t('admin.userTags.saved'))
  } catch (err) {
    app.showError(extractApiErrorMessage(err, t('admin.userTags.failed')))
  } finally {
    busy.value = false
  }
}
async function removeTag() {
  const tag = deleting.value
  if (!tag || mutating.value) return
  busy.value = true
  deleting.value = null
  try {
    await deleteTag(tag.id)
    tags.value = tags.value.filter(item => item.id !== tag.id)
    selectedId.value = tags.value[0]?.id ?? null
    emit('updated', tags.value)
    app.showSuccess(t('admin.userTags.deleted'))
  } catch (err) {
    app.showError(extractApiErrorMessage(err, t('admin.userTags.failed')))
  } finally {
    busy.value = false
  }
}
async function changeMembers(action: 'add' | 'remove') {
  if (!selected.value || mutating.value) return
  busy.value = true
  try {
    await setTagMembers(selected.value.id, props.userIds, action)
    app.showSuccess(t('admin.userTags.saved'))
    try {
      tags.value = await listTags()
      emit('updated', tags.value)
    } catch (err) {
      emit('refreshUsers')
      error.value = extractApiErrorMessage(err, t('admin.userTags.failed'))
    }
  } catch (err) {
    app.showError(extractApiErrorMessage(err, t('admin.userTags.failed')))
  } finally {
    busy.value = false
  }
}
function rateSaved(tagId: number, groupId: number, rate: number | null) {
  const tag = tags.value.find(tag => tag.id === tagId)
  if (!tag) return
  if (rate === null) delete tag.rates[groupId]
  else tag.rates[groupId] = rate
  emit('updated', tags.value)
}
onMounted(load)
</script>
