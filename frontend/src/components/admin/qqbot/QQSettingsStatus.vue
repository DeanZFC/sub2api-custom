<template>
  <header class="card overflow-hidden" data-testid="qq-saved-status">
    <div class="flex flex-wrap items-center justify-between gap-3 px-3 py-3 sm:px-5 sm:py-4">
      <div class="grid w-full min-w-0 grid-cols-[minmax(0,1fr)_minmax(0,0.83fr)_minmax(0,1.1fr)] items-center gap-2 sm:flex sm:w-auto sm:gap-4">
        <div>
          <p class="mb-1 text-xs text-gray-500 dark:text-gray-400"><span class="hidden sm:inline">{{ t('qqbot.editor.savedState') }}</span><span class="sm:hidden">{{ t('qqbot.editor.savedShort') }}</span></p>
          <p class="flex flex-wrap items-center gap-1 text-xs font-semibold sm:gap-2 sm:text-sm">
            <span class="h-2 w-2 rounded-full" :class="saved.enabled ? 'bg-emerald-500' : 'bg-gray-400'" />
            {{ t(saved.enabled ? 'common.enabled' : 'common.disabled') }}
            <span v-if="saved.sandbox" class="rounded-md bg-amber-50 px-2 py-0.5 text-xs text-amber-800 dark:bg-amber-950/50 dark:text-amber-300">{{ t('qqbot.editor.sandbox') }}</span>
          </p>
        </div>
        <div class="border-l pl-2 sm:pl-4">
          <p class="mb-1 text-xs text-gray-500 dark:text-gray-400"><span class="hidden sm:inline">{{ t('qqbot.allowedGroups') }}</span><span class="sm:hidden">{{ t('qqbot.editor.groupCount') }}</span></p>
          <span class="text-sm font-semibold tabular-nums">{{ saved.allowed_groups.length }}</span>
        </div>
        <div class="min-w-0 max-w-full border-l pl-2 sm:pl-4">
          <p class="mb-1 text-xs text-gray-500 dark:text-gray-400">{{ t('qqbot.chatModel') }}</p>
          <p :title="saved.chat_disabled ? undefined : saved.chat_model" class="max-w-[min(18rem,55vw)] truncate text-xs font-semibold sm:text-sm">{{ saved.chat_disabled ? t('common.disabled') : saved.chat_model || t('qqbot.secretEmpty') }}</p>
        </div>
      </div>
      <div class="flex w-full flex-wrap items-center justify-between gap-1.5 sm:w-auto sm:justify-start sm:gap-2">
        <RouterLink v-if="groupMode" to="/admin/qqbot/config" class="btn btn-secondary px-3 py-2 text-xs">{{ t('qqbot.basicConfig') }}</RouterLink>
        <RouterLink v-else to="/admin/qqbot/setup" class="btn btn-secondary px-3 py-2 text-xs">{{ t('qqbot.simple.setup') }}</RouterLink>
        <RouterLink to="/admin/qqbot/overview" class="btn btn-secondary p-2 text-xs sm:px-3" :aria-label="t('qqbot.workspace.overview')" :title="t('qqbot.workspace.overview')">
          <Icon name="chart" size="sm" class="sm:hidden" aria-hidden="true" /><span class="hidden sm:inline">{{ t('qqbot.workspace.overview') }}</span>
        </RouterLink>
        <button type="button" class="btn btn-secondary p-2" :disabled="busy || refreshing" :title="t('common.refresh')" :aria-label="t('common.refresh')" @click="emit('refresh')">
          <Icon name="refresh" size="sm" :class="{ 'animate-spin': refreshing }" aria-hidden="true" />
        </button>
        <button v-if="!groupMode" type="button" class="btn btn-primary px-3 py-2 text-xs" data-testid="qq-open-preview" :disabled="busy" @click="emit('select', 'autonomous', 'preview')">
          <Icon name="beaker" size="sm" aria-hidden="true" /><span class="sm:hidden">{{ t('qqbot.editor.shortPreview') }}</span><span class="hidden sm:inline">{{ t('qqbot.editor.views.preview') }}</span>
        </button>
      </div>
    </div>
    <div v-if="issues.length" class="space-y-2 border-t border-amber-200 bg-amber-50/80 px-4 py-2.5 text-sm text-amber-900 dark:border-amber-900 dark:bg-amber-950/30 dark:text-amber-200 sm:px-5" data-testid="qq-settings-issues">
      <div v-for="issue in issues" :key="issue.message" class="flex items-center gap-2">
        <Icon name="exclamationCircle" size="sm" class="shrink-0" aria-hidden="true" />
        <span class="min-w-0 flex-1">{{ issue.message }}</span>
        <RouterLink v-if="groupMode && issue.tab !== 'groups'" :to="{path: '/admin/qqbot/config', query: {tab: issue.tab}}" class="shrink-0 text-xs font-medium underline underline-offset-2">{{ t(tabLabel(issue.tab)) }}</RouterLink>
        <button v-else type="button" :disabled="busy" class="shrink-0 text-xs font-medium underline underline-offset-2" @click="emit('select', issue.tab)">{{ t(tabLabel(issue.tab)) }}</button>
      </div>
    </div>
  </header>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QQBotConfig, QQBotRuntime } from '@/api/qqbot'
import Icon from '@/components/icons/Icon.vue'
import { tabLabel, type SettingsTab, type SettingsView } from './settingsNavigation'

const props = defineProps<{
  saved: QQBotConfig; runtime: QQBotRuntime | null; keyStatus?: string; groupMode: boolean; busy: boolean; refreshing: boolean
}>()
const emit = defineEmits<{ select: [tab: SettingsTab, view?: SettingsView]; refresh: [] }>()
const { t, te } = useI18n()
const issues = computed(() => {
  const c = props.saved
  const list: { message: string; tab: SettingsTab }[] = []
  const add = (label: string, tab: SettingsTab) => list.push({ message: t(label), tab })
  if (!c.app_id || !c.app_secret_set) add('qqbot.editor.credentialsMissing', 'connection')
  else if (!c.allowed_groups.length) add('qqbot.editor.groupsMissing', props.groupMode ? 'groups' : 'connection')
  if (!c.chat_disabled) {
    const last = props.runtime?.jobs?.find(job => job.chat_execution?.attempts)
    const auth = last?.chat_execution?.primary_error || (last?.status === 'failed' ? last.chat_execution?.last_error_code : '')
    const key = 'qqbot.assistant.key.' + props.keyStatus
    if (c.ai_connection === 'site' && props.keyStatus && props.keyStatus !== 'ready') add(te(key) ? key : 'qqbot.assistant.key.unknown', 'chat')
    else if (!c.chat_model || (c.ai_connection === 'site' ? !c.site_api_key_id : !c.api_key_set || !c.base_url)) add('qqbot.editor.chatMissing', 'chat')
    else if (['http_401', 'http_403', 'auth'].includes(auth || '')) add('qqbot.assistant.authFailure', 'chat')
    if (!c.total_daily_chat_limit || !c.daily_chat_limit) add('qqbot.editor.chatBlocked', 'limits')
  }
  if (c.image_enabled && (!c.total_daily_image_limit || !c.daily_image_limit)) add('qqbot.editor.imageBlocked', 'limits')
  return list
})
</script>
