<template>
  <nav class="flex flex-wrap gap-2" :aria-label="t('qqbot.simplified.operations')">
    <RouterLink
      v-for="item in items"
      :key="item.path"
      :to="item.path"
      class="btn"
      :class="route.path === item.path ? 'btn-primary' : 'btn-secondary'"
      :aria-current="route.path === item.path ? 'page' : undefined"
    >{{ t(item.label) }}</RouterLink>
  </nav>
</template>

<script setup lang="ts">
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'

const route = useRoute()
const { t } = useI18n()
const items = [
  { path: '/admin/qqbot/activities', label: 'qqbot.activitiesTitle' },
  { path: '/admin/qqbot/bindings', label: 'qqbot.workspace.members' },
  { path: '/admin/qqbot/reports', label: 'qqbot.reports.title' }
]
</script>
