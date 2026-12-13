<template>
  <div>
    <button
      type="button"
      class="relative flex h-9 w-9 items-center justify-center rounded-full text-gray-600 transition-colors hover:bg-gray-100 dark:text-gray-400 dark:hover:bg-dark-800"
      :class="{ 'text-primary-600 dark:text-primary-400': unreadCount > 0 }"
      :aria-label="t('announcements.title')"
      @click="openModal"
    >
      <Icon name="bell" size="md" />
      <span v-if="unreadCount > 0" class="absolute right-1 top-1 h-2 w-2 rounded-full bg-red-500" aria-hidden="true"></span>
    </button>

    <BaseDialog :show="isModalOpen" :title="t('announcements.title')" width="wide" :z-index="100" close-on-click-outside @close="closeModal">
      <div v-if="loading" class="flex justify-center py-12" role="status" :aria-label="t('common.loading')">
        <LoadingSpinner />
      </div>
      <ul v-else-if="announcements.length" class="divide-y divide-gray-100 dark:divide-dark-700">
        <li v-for="item in announcements" :key="item.id">
          <button
            type="button"
            class="group relative flex w-full items-center gap-3 rounded-xl px-3 py-3 text-left transition-colors hover:bg-gray-50 dark:hover:bg-dark-800"
            @click="openDetail(item)"
          >
            <span class="flex h-9 w-9 shrink-0 items-center justify-center rounded-full" :class="item.read_at ? 'bg-gray-100 text-gray-500 dark:bg-dark-800 dark:text-dark-300' : 'bg-primary-50 text-primary-600 dark:bg-primary-900/30 dark:text-primary-400'">
              <Icon :name="item.read_at ? 'check' : 'bell'" size="sm" />
            </span>
            <span class="min-w-0 flex-1">
              <span class="block break-words text-sm font-medium text-gray-900 dark:text-white">{{ item.title }}</span>
              <span class="mt-1 flex flex-wrap items-center gap-2">
                <time class="text-xs text-gray-500 dark:text-dark-300" :datetime="item.created_at">{{ formatRelativeTime(item.created_at) }}</time>
                <span v-if="!item.read_at" class="badge badge-primary">{{ t('announcements.unread') }}</span>
              </span>
            </span>
            <Icon name="chevronRight" size="sm" class="shrink-0 text-gray-400" />
          </button>
        </li>
      </ul>
      <EmptyState v-else :title="t('announcements.empty')" :description="t('announcements.emptyDescription')" />
      <template v-if="unreadCount > 0" #footer>
        <span class="mr-auto text-sm text-gray-500 dark:text-dark-300">{{ unreadCount }} {{ t('announcements.unread') }}</span>
        <button type="button" class="btn btn-secondary" :disabled="loading" @click="markAllAsRead">{{ t('announcements.markAllRead') }}</button>
      </template>
    </BaseDialog>

    <BaseDialog
      :show="detailModalOpen && !!selectedAnnouncement"
      :title="selectedAnnouncement?.title || t('announcements.title')"
      width="wide"
      :z-index="110"
      close-on-click-outside
      @close="closeDetail"
    >
      <template v-if="selectedAnnouncement">
        <div class="mb-4 flex flex-wrap items-center gap-2 text-sm text-gray-500 dark:text-dark-300">
          <time :datetime="selectedAnnouncement.created_at">{{ formatRelativeWithDateTime(selectedAnnouncement.created_at) }}</time>
          <span class="badge" :class="selectedAnnouncement.read_at ? 'badge-gray' : 'badge-primary'">
            {{ selectedAnnouncement.read_at ? t('announcements.read') : t('announcements.unread') }}
          </span>
        </div>
        <div class="markdown-body" v-html="renderMarkdown(selectedAnnouncement.content)"></div>
      </template>
      <template #footer>
        <span v-if="selectedAnnouncement" class="mr-auto text-xs text-gray-500 dark:text-dark-300">
          {{ selectedAnnouncement.read_at ? t('announcements.readStatus') : t('announcements.markReadHint') }}
        </span>
        <button type="button" class="btn btn-secondary" @click="closeDetail">{{ t('common.close') }}</button>
        <button v-if="selectedAnnouncement && !selectedAnnouncement.read_at" type="button" class="btn btn-primary" @click="markAsReadAndClose(selectedAnnouncement.id)">
          {{ t('announcements.markRead') }}
        </button>
      </template>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import BaseDialog from './BaseDialog.vue'
import LoadingSpinner from './LoadingSpinner.vue'
import EmptyState from './EmptyState.vue'
import { useI18n } from 'vue-i18n'
import { storeToRefs } from 'pinia'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import { useAppStore } from '@/stores/app'
import { useAnnouncementStore } from '@/stores/announcements'
import { formatRelativeTime, formatRelativeWithDateTime } from '@/utils/format'
import type { UserAnnouncement } from '@/types'
import Icon from '@/components/icons/Icon.vue'
import '@/styles/announcement-markdown.css'

const { t } = useI18n()
const appStore = useAppStore()
const announcementStore = useAnnouncementStore()

// Configure marked
marked.setOptions({
  breaks: true,
  gfm: true,
})

// Use store state (storeToRefs for reactivity)
const { announcements, loading } = storeToRefs(announcementStore)
const unreadCount = computed(() => announcementStore.unreadCount)

// Local modal state
const isModalOpen = ref(false)
const detailModalOpen = ref(false)
const selectedAnnouncement = ref<UserAnnouncement | null>(null)

// Methods
function renderMarkdown(content: string): string {
  if (!content) return ''
  const html = marked.parse(content) as string
  return DOMPurify.sanitize(html)
}

function openModal() {
  isModalOpen.value = true
}

function closeModal() {
  isModalOpen.value = false
}

function openDetail(announcement: UserAnnouncement) {
  selectedAnnouncement.value = announcement
  detailModalOpen.value = true
  if (!announcement.read_at) {
    markAsRead(announcement.id)
  }
}

function closeDetail() {
  detailModalOpen.value = false
  selectedAnnouncement.value = null
}

async function markAsRead(id: number) {
  try {
    const marked = await announcementStore.markAsRead(id)
    if (!marked) appStore.showError(t('common.unknownError'))
    return marked
  } catch (err: any) {
    appStore.showError(err?.message || t('common.unknownError'))
    return false
  }
}

async function markAsReadAndClose(id: number) {
  if (!await markAsRead(id)) return
  appStore.showSuccess(t('announcements.markedAsRead'))
  closeDetail()
}

async function markAllAsRead() {
  try {
    await announcementStore.markAllAsRead()
    appStore.showSuccess(t('announcements.allMarkedAsRead'))
  } catch (err: any) {
    appStore.showError(err?.message || t('common.unknownError'))
  }
}

</script>
