<template>
  <AppLayout>
    <section class="card min-w-0 overflow-hidden text-sm text-gray-900 dark:text-gray-100">
      <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 p-4 dark:border-dark-700">
        <div class="flex flex-wrap gap-1 rounded-lg bg-gray-100 p-1 dark:bg-dark-800">
          <button
            v-for="tab in views" :key="tab" type="button" :data-view="tab"
            class="rounded-md px-3 py-1.5 font-medium"
            :class="view === tab
              ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-700 dark:text-primary-300'
              : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-white'"
            :aria-pressed="view === tab" @click="switchView(tab)"
          >
            {{ t('admin.directAccess.tabs.' + tab) }}
          </button>
        </div>
        <div class="flex items-center gap-3">
          <span v-if="config" class="badge" :class="config.enabled ? 'badge-success' : 'badge-gray'">
            {{ t(config.enabled ? 'admin.directAccess.enabled' : 'admin.directAccess.disabled') }}
          </span>
          <button
            type="button" class="btn btn-secondary btn-sm" :disabled="!config || configLoading"
            data-testid="configure" @click="configOpen = true"
          >
            <Icon name="cog" size="sm" />{{ t('admin.directAccess.configure') }}
          </button>
        </div>
      </div>
      <div v-if="configError" role="alert" class="flex flex-wrap items-center gap-2 px-4 pt-4 text-red-600 dark:text-red-400">
        {{ configError }}
        <button type="button" class="btn btn-secondary btn-sm" @click="loadConfig">{{ t('common.retry') }}</button>
      </div>
      <p v-else-if="config && !config.enabled" class="px-4 pt-4 text-sm text-amber-700 dark:text-amber-400">
        {{ t('admin.directAccess.disabledHint') }}
      </p>
      <div class="flex items-center gap-2 p-4">
        <SearchInput
          v-model="search" class="min-w-0 max-w-sm" :placeholder="t('admin.directAccess.search')"
          @search="goToPage(1)"
        />
        <button
          type="button" class="btn btn-secondary" :disabled="loading || configLoading"
          :aria-label="t('common.refresh')" @click="refresh"
        >
          <Icon name="refresh" :class="{ 'animate-spin': loading || configLoading }" />
        </button>
      </div>
      <div v-if="loading" role="status" class="p-10 text-center text-gray-500 dark:text-gray-400">{{ t('common.loading') }}</div>
      <div v-else-if="listError" role="alert" class="flex flex-wrap items-center justify-center gap-3 p-8">
        {{ listError }}
        <button type="button" class="btn btn-secondary" @click="loadList">{{ t('common.retry') }}</button>
      </div>
      <div v-else-if="!items.length" class="px-4 py-12 text-center text-gray-500 dark:text-gray-400">
        {{ search.trim() ? t('common.noData') : t('admin.directAccess.empty.' + view) }}
      </div>
      <div v-else class="overflow-x-auto">
        <table class="table md:min-w-[780px]">
          <thead class="max-md:sr-only">
            <tr>
              <th>{{ t('admin.directAccess.applicant') }}</th>
              <th>{{ t('admin.directAccess.ips') }}</th>
              <th>{{ t('admin.directAccess.reason') }}</th>
              <th>{{ t('common.status') }}</th>
              <th>{{ t('admin.directAccess.submitted') }}</th>
              <th>{{ t('common.actions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in items" :key="item.id" class="max-md:grid max-md:grid-cols-[minmax(0,1fr)_auto] max-md:items-center">
              <td class="break-all md:max-w-56">
                <span class="font-medium">{{ item.user_email }}</span>
                <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">#{{ item.user_id }}</p>
              </td>
              <td class="max-md:col-span-2">
                <div class="flex flex-wrap items-center gap-1">
                  <span class="font-mono text-xs">{{ item.ips[0] }}</span>
                  <span v-if="item.ips.length > 1" class="badge badge-gray">+{{ item.ips.length - 1 }}</span>
                </div>
                <span v-if="item.shared_ip_counts && Object.keys(item.shared_ip_counts).length" class="text-xs text-amber-700 dark:text-amber-400">
                  {{ t('admin.directAccess.shared') }}
                </span>
              </td>
              <td class="max-md:col-span-2 md:max-w-64">
                <p class="mb-1 text-xs text-gray-500 dark:text-gray-400">
                  {{ t(item.previous_ips?.length ? 'admin.directAccess.change' : 'admin.directAccess.first') }}
                </p>
                <p class="line-clamp-2 break-all">{{ item.reason }}</p>
              </td>
              <td class="max-md:col-start-2 max-md:row-start-1 max-md:text-right">
                <span class="badge whitespace-nowrap" :class="statusStyles[item.status]">
                  {{ t('admin.directAccess.status.' + item.status) }}
                </span>
              </td>
              <td class="whitespace-nowrap text-xs">{{ formatDateTimeToMinute(item.created_at) }}</td>
              <td class="max-md:text-right">
                <button type="button" class="btn btn-sm whitespace-nowrap" :class="view === 'pending' ? 'btn-primary' : 'btn-secondary'" @click="selected = item">
                  {{ view === 'pending' ? t('admin.directAccess.review') : t('common.view') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <Pagination
        v-if="total > 0 && !listError" :page="page" :page-size="pageSize" :total="total"
        @update:page="goToPage" @update:page-size="changePageSize"
      />
    </section>
    <DirectAccessReviewDialog
      v-if="selected" :request="selected" :config="config" :history="view === 'history'"
      @close="selected = null" @changed="selected = null; refresh()"
    />
    <DirectAccessConfigDialog
      v-if="config && configOpen" :config="config" @close="configOpen = false"
      @saved="onConfigSaved"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { adminDirectAccessAPI, type DirectAccessConfig, type DirectAccessRequest } from '@/api/directAccess'
import AppLayout from '@/components/layout/AppLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import Icon from '@/components/icons/Icon.vue'
import DirectAccessReviewDialog from '@/components/admin/directAccess/DirectAccessReviewDialog.vue'
import DirectAccessConfigDialog from '@/components/admin/directAccess/DirectAccessConfigDialog.vue'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatDateTimeToMinute } from '@/utils/format'

const { t } = useI18n()
const views = ['pending', 'active', 'history'] as const
type View = typeof views[number]
const view = ref<View>('pending')
const statusStyles: Record<DirectAccessRequest['status'], string> = {
  pending: 'badge-warning', approved: 'badge-success', rejected: 'badge-danger',
  withdrawn: 'badge-gray', revoked: 'badge-danger', superseded: 'badge-gray'
}
const configOpen = ref(useRoute().query.configure === '1')
const config = ref<DirectAccessConfig | null>(null)
const configLoading = ref(false)
const configError = ref('')
const selected = ref<DirectAccessRequest | null>(null)
const items = ref<DirectAccessRequest[]>([])
const search = ref('')
const page = ref(1)
const pageSize = ref(getPersistedPageSize())
const total = ref(0)
const listError = ref('')
const loading = ref(true)
let requestVersion = 0

async function loadConfig() {
  if (configLoading.value) return
  configLoading.value = true
  configError.value = ''
  try {
    config.value = (await adminDirectAccessAPI.getConfig()).data
  } catch (error) {
    config.value = null
    configError.value = extractI18nErrorMessage(error, t, 'admin.directAccess.errors', t('admin.directAccess.errors.loadConfig'))
  } finally {
    configLoading.value = false
  }
}

function onConfigSaved(next: DirectAccessConfig) {
  config.value = next
  configOpen.value = false
  loadList()
}

async function loadList() {
  const version = ++requestVersion
  loading.value = true
  listError.value = ''
  try {
    const { data } = await adminDirectAccessAPI.list({
      view: view.value, search: search.value.trim() || undefined, page: page.value, page_size: pageSize.value
    })
    if (version !== requestVersion) return
    const lastPage = Math.max(1, Math.ceil(data.total / pageSize.value))
    if (page.value > lastPage) return goToPage(lastPage)
    items.value = data.items ?? []
    total.value = data.total
  } catch (error) {
    if (version === requestVersion) listError.value = extractI18nErrorMessage(error, t, 'admin.directAccess.errors', t('admin.directAccess.errors.list'))
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

function refresh() {
  loadConfig()
  loadList()
}
function goToPage(next: number) {
  page.value = next
  loadList()
}
function changePageSize(size: number) {
  pageSize.value = size
  goToPage(1)
}
function switchView(next: View) {
  if (view.value === next) return
  view.value = next
  goToPage(1)
}
onMounted(refresh)
</script>

<style scoped>
@media (max-width: 767px) {
  .table tbody tr {
    @apply gap-y-2 border-t border-gray-100 px-4 py-3 dark:border-dark-700;
  }
  .table td {
    @apply min-w-0 border-0 p-0;
  }
}
</style>
