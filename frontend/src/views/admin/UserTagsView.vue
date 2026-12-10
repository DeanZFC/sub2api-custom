<template>
  <AppLayout>
    <div v-if="loading" role="status" class="card p-5">{{ t('common.loading') }}</div>
    <div v-else-if="loadError" role="alert" class="card flex items-center gap-3 p-5">
      {{ loadError }}
      <button type="button" class="btn btn-secondary" @click="load">{{ t('admin.userTags.retry') }}</button>
    </div>
    <div v-else class="grid items-start gap-5 lg:grid-cols-[minmax(14rem,1fr)_minmax(0,3fr)]">
      <aside class="card flex flex-wrap items-center gap-3 p-4 lg:block lg:space-y-3">
        <Select v-if="tags.length" :model-value="selectedId" :options="tagOptions" searchable
          :aria-label="t('admin.userTags.tag')" :placeholder="t('admin.userTags.new')"
          :disabled="mutating" class="min-w-36 flex-1 lg:hidden" @change="onMobileSelect" />
        <button type="button" class="btn btn-primary lg:w-full" :disabled="mutating" @click="selectTag(null)">
          <Icon name="plus" size="sm" class="mr-2" />{{ t('admin.userTags.new') }}
        </button>
        <ul v-if="tags.length" class="hidden space-y-1 lg:block">
          <li v-for="tag in tags" :key="tag.id">
            <button type="button" class="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-left text-sm"
              :class="selectedId === tag.id ? 'bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300' : 'hover:bg-gray-50 dark:hover:bg-dark-700'"
              :aria-pressed="selectedId === tag.id" :disabled="mutating" @click="selectTag(tag.id)">
              <span class="h-2.5 w-2.5 shrink-0 rounded-full" :style="{ backgroundColor: tag.color }"></span>
              <span class="min-w-0 flex-1 break-words font-medium">{{ tag.name }}</span>
              <span class="shrink-0 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.userTags.members', { count: tag.members }) }}</span>
            </button>
          </li>
        </ul>
      </aside>
      <div class="min-w-0 space-y-5">
        <section class="card space-y-4 p-5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h2 class="text-lg font-semibold">{{ selected?.name ?? t('admin.userTags.new') }}</h2>
            <div v-if="selected" class="flex flex-wrap gap-2">
              <RouterLink class="btn btn-secondary btn-sm" :to="{ name: 'AdminUsers', query: { tag: selected.id } }">
                {{ t('admin.userTags.viewMembers', { count: selected.members }) }}
              </RouterLink>
              <RouterLink class="btn btn-secondary btn-sm" :to="{ name: 'AdminUsers', query: { assign_tag: selected.id } }">
                {{ t('admin.userTags.addMembers') }}
              </RouterLink>
            </div>
          </div>
          <form class="flex flex-wrap items-end gap-3" @submit.prevent="saveDefinition">
            <label class="min-w-40 flex-1 text-sm">{{ t('admin.userTags.name') }}
              <input v-model.trim="name" class="input mt-1" required maxlength="64" :disabled="mutating" />
            </label>
            <label class="text-sm">{{ t('admin.userTags.color') }}
              <input v-model="color" type="color" class="mt-1 block h-10 w-14" :disabled="mutating" />
            </label>
            <button class="btn btn-primary" :disabled="mutating || !name || !definitionDirty">
              {{ selected ? t('common.save') : t('common.create') }}
            </button>
            <button v-if="selected" type="button" class="btn btn-secondary text-red-600" :disabled="mutating" @click="deleting = selected">
              {{ t('common.delete') }}
            </button>
          </form>
        </section>
        <section v-if="selected" class="card space-y-3 p-5">
          <h2 class="text-lg font-semibold">{{ t('admin.userTags.rates') }}</h2>
          <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.userTags.rateHint') }}</p>
          <TagGroupRatesPanel :key="selected.id" :tag="selected" :groups="groups" :disabled="busy"
            :confirm-discard="confirmDiscard" @dirty="rateDirty = $event" @pending="ratePending = $event" @saved="rateSaved" />
        </section>
      </div>
    </div>
    <ConfirmDialog v-if="discardDialogOpen" :show="true" danger :title="t('admin.userTags.discardTitle')"
      :message="t('admin.userTags.discardMessage')" :confirm-text="t('admin.userTags.discard')" :cancel-text="t('admin.userTags.keepEditing')"
      @confirm="resolveDiscard(true)" @cancel="resolveDiscard(false)" />
    <ConfirmDialog v-if="deleting" :show="true" danger :title="t('admin.userTags.deleteTitle', { name: deleting.name })"
      :message="t('admin.userTags.deleteImpact', { members: deleting.members, rates: Object.keys(deleting.rates).length })"
      :confirm-text="t('common.delete')" @cancel="deleting = null" @confirm="removeTag" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import TagGroupRatesPanel from '@/components/admin/user/TagGroupRatesPanel.vue'
import Select from '@/components/common/Select.vue'
import { useTagDraftGuard } from '@/composables/useTagDraftGuard'
import { deleteTag, listTags, saveTag, type UserTagConfig } from '@/api/admin/userTags'
import { getAllIncludingInactive } from '@/api/admin/groups'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { AdminGroup } from '@/types'

const { t } = useI18n()
const app = useAppStore()
const tags = ref<UserTagConfig[]>([])
const groups = ref<AdminGroup[]>([])
const selectedId = ref<number | null>(null)
const selected = computed(() => tags.value.find(tag => tag.id === selectedId.value))
const loading = ref(true)
const loadError = ref('')
const deleting = ref<UserTagConfig | null>(null)
const busy = ref(false)
const ratePending = ref(false)
const rateDirty = ref(false)
const mutating = computed(() => busy.value || ratePending.value)
const name = ref('')
const defaultColor = '#b45309'
const color = ref(defaultColor)
const tagOptions = computed(() => tags.value.map(tag => ({
  value: tag.id,
  label: `${tag.name} · ${t('admin.userTags.members', { count: tag.members })}`
})))
const definitionDirty = computed(() => name.value !== (selected.value?.name ?? '') ||
  color.value.toLowerCase() !== (selected.value?.color ?? defaultColor).toLowerCase())
const hasUnsavedChanges = computed(() => definitionDirty.value || rateDirty.value)
const { confirmDiscard, discardDialogOpen, resolveDiscard } = useTagDraftGuard(hasUnsavedChanges, mutating)

async function selectTag(id: number | null) {
  if (id === selectedId.value || !await confirmDiscard()) return
  selectedId.value = id
}
function onMobileSelect(value: string | number | boolean | null) {
  if (typeof value === 'number') void selectTag(value)
}

watch(selected, tag => {
  name.value = tag?.name ?? ''
  color.value = tag?.color ?? defaultColor
  rateDirty.value = false
})
async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const [items, allGroups] = await Promise.all([listTags(), getAllIncludingInactive()])
    tags.value = items
    groups.value = allGroups
    selectedId.value = items[0]?.id ?? null
  } catch (err) {
    loadError.value = extractApiErrorMessage(err, t('admin.userTags.failed'))
  } finally {
    loading.value = false
  }
}
async function saveDefinition() {
  if (mutating.value || !name.value || !definitionDirty.value) return
  busy.value = true
  try {
    const saved = await saveTag(selectedId.value, name.value, color.value)
    if (selected.value) Object.assign(selected.value, saved)
    else tags.value.push({ ...saved, members: 0, rates: {} })
    selectedId.value = saved.id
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
    app.showSuccess(t('admin.userTags.deleted'))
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
}
onMounted(load)
</script>
