<template>
  <AppLayout>
    <div class="min-w-0 space-y-6">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('qqbot.workspace.records') }}</h2>
          <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('qqbot.workspace.recordsHelp') }}</p>
        </div>
        <button class="btn btn-secondary" :disabled="appLoading" data-testid="qq-records-refresh-app" @click="loadApp">{{ t('common.refresh') }}</button>
      </div>
      <nav class="flex flex-wrap gap-2" :aria-label="t('qqbot.workspace.records')">
        <RouterLink v-for="mode in recordModes" :key="mode" :to="{ query: { tab: mode } }" class="btn" :class="recordMode === mode ? 'btn-primary' : 'btn-secondary'">{{ t(`qqbot.workspace.${mode}`) }}</RouterLink>
      </nav>
      <p v-if="appError" role="alert" class="text-red-600">{{ appError }}</p>
      <QQBotDiagnostics v-if="recordMode === 'diagnostics'" />
      <QQBotConfigHistory v-else-if="recordMode === 'history'" />
      <QQJobRecords v-else-if="recordMode === 'tasks' || recordMode === 'notifications'" :notifications="recordMode === 'notifications'" :app-id="appId" />
      <QQModerationRecords v-else-if="recordMode === 'moderation'" :app-id="appId" />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import QQBotDiagnostics from '@/components/admin/qqbot/QQBotDiagnostics.vue'
import QQBotConfigHistory from '@/components/admin/qqbot/QQBotConfigHistory.vue'
import QQJobRecords from '@/components/admin/qqbot/QQJobRecords.vue'
import QQModerationRecords from '@/components/admin/qqbot/QQModerationRecords.vue'
import { qqbotAPI } from '@/api/qqbot'

const { t } = useI18n()
const route = useRoute()
const recordModes = ['diagnostics', 'history', 'tasks', 'notifications', 'moderation'] as const
const recordMode = computed(() => recordModes.find(mode => mode === route.query.tab) ?? 'tasks')
const appId = ref(''), appLoading = ref(false), appError = ref('')
let appRequest = 0
async function loadApp() {
  const seq = ++appRequest
  // Reload both the identity scope and its records, even when AppID is unchanged.
  appId.value = ''
  appLoading.value = true; appError.value = ''
  try { const config = await qqbotAPI.config(); if (seq === appRequest) appId.value = config.app_id }
  catch (e) { if (seq === appRequest) { appId.value = ''; appError.value = (e as Error).message } }
  finally { if (seq === appRequest) appLoading.value = false }
}
watch(recordMode, loadApp, { immediate: true })
onBeforeUnmount(() => { ++appRequest })
</script>
