<template>
  <nav class="flex flex-wrap items-center gap-2" :aria-label="t('nav.activityManagement')">
    <RouterLink
      v-for="item in items"
      :key="item.path"
      :to="destination(item.path)"
      :data-testid="item.path === recordsPath && tab && route.path === settingsPath ? 'qq-activity-records-link' : undefined"
      class="btn"
      :class="route.path === item.path ? 'btn-primary' : 'btn-secondary'"
      :aria-current="route.path === item.path ? 'page' : undefined"
    >{{ t(item.label) }}</RouterLink>
    <RouterLink to="/activities" class="ml-auto inline-flex items-center gap-1 py-2 text-sm font-medium text-primary-600 hover:underline dark:text-primary-400">
      {{ t('qqbot.viewActivities') }} <Icon name="arrowRight" size="sm" aria-hidden="true" />
    </RouterLink>
  </nav>
</template>

<script setup lang="ts">
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import type { QQActivityKind } from '@/api/qqbot'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ tab?: QQActivityKind }>()
const route = useRoute()
const { t } = useI18n()
const settingsPath = '/admin/activities'
const recordsPath = '/admin/activities/records'
const items = [
  { path: settingsPath, label: 'qqbot.activitiesTitle' },
  { path: recordsPath, label: 'qqbot.recordsTitle' },
  { path: '/admin/activities/reports', label: 'qqbot.reports.title' }
]

function destination(path: string) {
  if (route.path === path) return route.fullPath
  if (props.tab && (path === settingsPath || path === recordsPath)) return { path, query: { tab: props.tab } }
  return path
}
</script>
