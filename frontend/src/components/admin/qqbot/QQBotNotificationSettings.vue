<template>
  <div class="card p-4 sm:p-5">
    <div v-show="view === 'delivery'" data-qq-view="delivery" class="space-y-4">
      <h2 class="text-lg font-semibold">{{ t('qqbot.simplified.priceNotice') }}</h2>
      <p class="text-sm text-gray-500">{{ t('qqbot.priceNotifications.help') }}</p>
      <label class="flex items-center gap-2"><input v-model="priceNotifications.enabled" data-testid="price-notifications-enabled" type="checkbox" />{{ t('qqbot.priceNotifications.enabled') }}</label>
      <label class="flex items-center gap-2"><input v-model="priceNotifications.scheduled" data-testid="price-notifications-scheduled" type="checkbox" />{{ t('qqbot.priceNotifications.scheduled') }}</label>
      <label class="flex items-center gap-2"><input v-model="priceNotifications.mention_all" data-testid="price-notifications-mention-all" type="checkbox" />{{ t('qqbot.priceNotifications.mentionAll') }}</label>
      <p class="text-xs text-gray-500">{{ t('qqbot.announcement.mentionHelp') }}</p>
      <QQGroupPicker v-model="priceNotifications.groups" :groups="allowedGroups" :policies="groupPolicies" :names="groupNames" :label="t('qqbot.priceNotifications.groups')" allow-all />
      <p class="text-xs text-gray-500">{{ t('qqbot.priceNotifications.permission') }}</p>
      <fieldset v-if="form.notification_quiet_hours" class="min-w-0 space-y-3 border-t pt-3">
        <legend class="pr-2 font-medium">{{ t('qqbot.workspace.quietHours') }}</legend>
        <label class="flex items-center gap-2"><input v-model="form.notification_quiet_hours.enabled" data-testid="quiet-enabled" type="checkbox" />{{ t('common.enabled') }}</label>
        <div class="grid grid-cols-2 gap-3">
          <label>{{ t('qqbot.workspace.startHour') }}<input v-model.number="form.notification_quiet_hours.start_hour" data-testid="quiet-start" class="input mt-1" type="number" min="0" max="23" required /></label>
          <label>{{ t('qqbot.workspace.endHour') }}<input v-validity="hoursOverlap ? t('qqbot.editor.invalidQuietHours') : ''" data-testid="quiet-end" v-model.number="form.notification_quiet_hours.end_hour" class="input mt-1" type="number" min="0" max="23" required /></label>
        </div>
        <p class="text-xs" :class="hoursOverlap ? 'text-red-600 dark:text-red-400' : 'text-gray-500'">{{ t('qqbot.workspace.quietHoursHelp') }}</p>
      </fieldset>
    </div>
    <fieldset v-show="view === 'health'" data-qq-view="health" class="min-w-0 space-y-3">
      <legend class="text-base font-semibold">{{ t('qqbot.health.title') }}</legend>
      <p class="text-sm text-gray-500">{{ t('qqbot.health.help') }}</p>
      <label class="flex items-center gap-2"><input v-model="healthNotifications.enabled" data-testid="health-enabled" type="checkbox" />{{ t('qqbot.health.enabled') }}</label>
      <label class="flex items-center gap-2"><input v-model="healthNotifications.mention_all" data-testid="health-mention-all" type="checkbox" />{{ t('qqbot.health.mentionAll') }}</label>
      <p class="text-xs text-gray-500">{{ t('qqbot.announcement.mentionHelp') }}</p>
      <QQGroupPicker v-model="healthNotifications.groups" :groups="allowedGroups" :policies="groupPolicies" :names="groupNames" :label="t('qqbot.health.groups')" allow-all />
      <div class="grid gap-4 md:grid-cols-2">
        <label v-for="field in healthFields" :key="field.key" class="space-y-1">{{ t(`qqbot.health.${field.key}`) }}<input v-validity="field.key === 'recovery_percent' && invalidRecovery ? t('qqbot.editor.invalidRecovery') : ''" v-model.number="healthNotifications[field.key]" :data-testid="`health-${field.key}`" type="number" :min="field.min" :max="field.max" :step="field.step" required class="input" /></label>
      </div>
      <p v-if="invalidRecovery" class="text-xs text-red-600 dark:text-red-400">{{ t('qqbot.editor.invalidRecovery') }}</p>
      <p class="text-xs text-gray-500">{{ t('qqbot.health.recoveryHelp') }}</p>
    </fieldset>
    <QQBotAnnouncement
      v-show="view === 'announcement'" :config="baseline" :names="groupNames"
      :disabled="busy" @queued="emit('refresh')"
    />
    <section v-show="view === 'records'" class="space-y-2">
      <h2 class="text-base font-semibold">{{ t('qqbot.priceNotifications.records') }}</h2>
      <p v-if="!notificationJobs.length" class="mt-3 text-sm text-gray-500">{{ t('qqbot.priceNotifications.empty') }}</p>
      <div v-for="job in notificationJobs" :key="job.id" class="mt-3 space-y-1 rounded-lg border p-3 text-sm dark:border-dark-700">
        <p class="break-all">{{ groupCaption(job.group_id, groupLabels[job.group_id]) }}</p>
        <p>{{ new Date(job.created_at).toLocaleString() }} · {{ t(`qqbot.priceNotifications.status.${job.status}`, job.status) }}</p>
        <p v-if="job.error" class="text-red-600 dark:text-red-400">{{ job.error }}</p>
      </div>
    </section>
  </div>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { vValidity } from './fieldValidity'
import { useI18n } from 'vue-i18n'
import { useQQIdentityLabels } from '@/composables/useQQIdentityLabels'
import type { QQBotConfig, QQBotRuntime, QQGroupPolicy, QQHealthNotificationConfig } from '@/api/qqbot'
import type { SettingsView } from './settingsNavigation'
import QQGroupPicker from './QQGroupPicker.vue'
import QQBotAnnouncement from './QQBotAnnouncement.vue'

const form = defineModel<QQBotConfig>({ required: true })
const priceNotifications = defineModel<NonNullable<QQBotConfig['price_notifications']>>('price', { required: true })
const healthNotifications = defineModel<QQHealthNotificationConfig>('health', { required: true })
const props = defineProps<{
  view?: SettingsView; baseline: QQBotConfig; groupNames: Record<string, string>; groupLabels: Record<string, string>
  groupPolicies: QQGroupPolicy[]; allowedGroups: string[]; runtime: QQBotRuntime | null; busy: boolean
}>()
const emit = defineEmits<{ refresh: [] }>()
const { t } = useI18n()
const { groupCaption } = useQQIdentityLabels()
const invalidRecovery = computed(() => healthNotifications.value.recovery_percent >= healthNotifications.value.error_percent)
const hoursOverlap = computed(() => {
  const hours = form.value.notification_quiet_hours
  return hours?.enabled && hours.start_hour === hours.end_hour
})
const notificationJobs = computed(() => props.runtime?.jobs.filter(job => ['price_notification', 'health_notification', 'ranking_notification', 'announcement'].includes(job.kind)) ?? [])
const healthFields = [
  { key: 'minimum_samples', min: 1, max: 1000000, step: 1 },
  { key: 'error_percent', min: 0.01, max: 100, step: 0.01 },
  { key: 'recovery_percent', min: 0, max: 99.99, step: 0.01 },
  { key: 'ttft_seconds', min: 0, max: 3600, step: 1 },
  { key: 'failure_minutes', min: 1, max: 60, step: 1 },
  { key: 'recovery_minutes', min: 1, max: 60, step: 1 },
  { key: 'cooldown_minutes', min: 0, max: 1440, step: 1 }
] as const
</script>
