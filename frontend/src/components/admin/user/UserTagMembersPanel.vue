<template>
  <section class="card space-y-4 p-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-lg font-semibold">{{ t('admin.userTags.memberList') }}</h2>
      <button type="button" class="btn btn-primary" @click="showAddDialog = true">
        <Icon name="plus" size="sm" class="mr-2" />{{ t('admin.userTags.addMembers') }}
      </button>
    </div>

    <div v-if="membersError" role="alert" class="flex items-center justify-between gap-3 text-sm text-red-600">
      <span>{{ membersError }}</span>
      <button type="button" class="btn btn-secondary btn-sm" @click="loadMembers">
        {{ t('admin.userTags.retry') }}
      </button>
    </div>

    <DataTable v-else :columns="memberColumns" :data="members" :loading="membersLoading" row-key="id" />
    <Pagination v-if="memberPagination.total > 0" :page="memberPagination.page" :total="memberPagination.total"
      :page-size="memberPagination.pageSize" @update:page="memberPagination.page = $event"
      @update:pageSize="resizeMembers" />

    <BaseDialog :show="showAddDialog" :title="t('admin.userTags.addMembers')" width="wide" @close="closeAddDialog">
      <div class="space-y-4">
        <input v-model="search" class="input" type="search" :aria-label="t('admin.userTags.searchMembers')"
          :placeholder="t('admin.userTags.searchMembers')" @input="searchPagination.page = 1" />

        <div v-if="searchLoading" role="status" class="py-6 text-center text-sm text-gray-500">
          {{ t('common.loading') }}
        </div>
        <div v-else-if="searchError" role="alert" class="flex items-center justify-between gap-3 text-sm text-red-600">
          <span>{{ searchError }}</span>
          <button type="button" class="btn btn-secondary btn-sm" @click="loadSearchResults">
            {{ t('admin.userTags.retry') }}
          </button>
        </div>
        <div v-else-if="search.trim() && !searchResults.length" class="py-6 text-center text-sm text-gray-500">
          {{ t('admin.userTags.noSearchResults') }}
        </div>
        <div v-else class="divide-y divide-gray-200 dark:divide-dark-700">
          <div v-for="user in searchResults" :key="user.id" class="flex items-center justify-between gap-4 py-3">
            <div class="min-w-0">
              <div class="truncate font-medium text-gray-900 dark:text-white">{{ user.email }}</div>
              <div v-if="user.username" class="truncate text-sm text-gray-500">{{ user.username }}</div>
            </div>
            <button type="button" class="btn btn-secondary btn-sm shrink-0"
              :disabled="addingUserId !== null || isMember(user)" @click="addMember(user)">
              {{ isMember(user) ? t('admin.userTags.alreadyMember') : t('common.add') }}
            </button>
          </div>
        </div>

        <Pagination v-if="searchPagination.total > searchPagination.pageSize" :page="searchPagination.page"
          :total="searchPagination.total" :page-size="searchPagination.pageSize"
          :show-page-size-selector="false" @update:page="searchPagination.page = $event" />
      </div>
      <template #footer>
        <div class="flex justify-end">
          <button type="button" class="btn btn-secondary" :disabled="addingUserId !== null" @click="closeAddDialog">
            {{ t('common.close') }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </section>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { list as listUsers } from '@/api/admin/users'
import { setTagMembers, type UserTag } from '@/api/admin/userTags'
import BaseDialog from '@/components/common/BaseDialog.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { AdminUser } from '@/types'
import type { Column } from '@/components/common/types'

const props = defineProps<{ tag: UserTag }>()
const emit = defineEmits<{ count: [total: number] }>()
const { t } = useI18n()
const app = useAppStore()

const memberColumns = computed<Column[]>(() => [
  { key: 'id', label: t('admin.users.columns.id') },
  { key: 'email', label: t('common.email') },
  { key: 'username', label: t('admin.users.columns.username'), formatter: value => value || '—' }
])

// A null filter suspends the search while the dialog is closed or its input is empty.
function useUserPage(filters: () => { tag_id: number } | { search: string } | null, pageSize: number) {
  const pagination = reactive({ page: 1, pageSize, total: 0 })
  const items = ref<AdminUser[]>([])
  const loading = ref(false)
  const error = ref('')
  const revision = ref(0)

  watch([filters, () => pagination.page, () => pagination.pageSize, revision], ([filter, page, size], _, onCleanup) => {
    items.value = []
    error.value = ''
    loading.value = filter !== null
    if (!filter) {
      pagination.total = 0
      return
    }

    const controller = new AbortController()
    const load = async () => {
      try {
        const response = await listUsers(page, size, {
          ...filter, include_subscriptions: false, sort_by: 'email', sort_order: 'asc'
        }, { signal: controller.signal })
        if (controller.signal.aborted) return
        items.value = response.items
        pagination.total = response.total
        pagination.page = Math.min(page, Math.max(1, response.pages))
      } catch (err) {
        if (!controller.signal.aborted) error.value = extractApiErrorMessage(err, t('admin.userTags.failed'))
      } finally {
        if (!controller.signal.aborted) loading.value = false
      }
    }

    // Invalidate old results immediately, including during the typing delay.
    const timer = 'search' in filter ? setTimeout(load, 250) : undefined
    onCleanup(() => {
      clearTimeout(timer)
      controller.abort()
    })
    if (timer === undefined) void load()
  }, { immediate: true })

  return { items, loading, error, pagination, refresh: () => { revision.value++ } }
}

const { items: members, loading: membersLoading, error: membersError, pagination: memberPagination,
  refresh: loadMembers } = useUserPage(() => ({ tag_id: props.tag.id }), getPersistedPageSize())
watch(() => memberPagination.total, total => emit('count', total))

function resizeMembers(size: number) {
  memberPagination.pageSize = size
  memberPagination.page = 1
}

const showAddDialog = ref(false)
const search = ref('')
const addingUserId = ref<number | null>(null)
const { items: searchResults, loading: searchLoading, error: searchError, pagination: searchPagination,
  refresh: loadSearchResults } = useUserPage(() => {
    const keyword = search.value.trim()
    return showAddDialog.value && keyword ? { search: keyword } : null
  }, 10)

function closeAddDialog() {
  if (addingUserId.value !== null) return
  showAddDialog.value = false
  search.value = ''
  searchPagination.page = 1
}

function isMember(user: AdminUser) {
  return user.tags?.some(tag => tag.id === props.tag.id) ?? false
}

async function addMember(user: AdminUser) {
  if (addingUserId.value !== null || isMember(user)) return
  addingUserId.value = user.id
  try {
    await setTagMembers(props.tag.id, [user.id], 'add')
    app.showSuccess(t('admin.userTags.memberAdded'))
    loadMembers()
    loadSearchResults()
  } catch (error) {
    app.showError(extractApiErrorMessage(error, t('admin.userTags.failed')))
  } finally {
    addingUserId.value = null
  }
}
</script>
