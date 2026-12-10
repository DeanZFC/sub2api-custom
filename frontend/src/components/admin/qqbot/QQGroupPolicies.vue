<template>
  <div class="space-y-4">
    <p class="text-sm text-gray-500">{{ t('qqbot.workspace.groupPolicyHelp') }}</p>
    <p class="text-xs text-gray-500">{{ t('qqbot.simplified.configPreview') }}</p>
    <article v-for="group in groups" :key="group" class="space-y-3 rounded-lg border p-4 dark:border-dark-700">
      <p class="break-all font-medium">{{ groupName(group, policy(group).label, names?.[group]) }}</p>
      <code class="block break-all text-xs">{{ group }}</code>
      <label class="block text-sm">{{ t('qqbot.workspace.groupLabel') }}<input class="input" :value="policy(group).label" :placeholder="names?.[group]" maxlength="60" @input="update(group, { label: ($event.target as HTMLInputElement).value })" /></label>
      <dl class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3" data-testid="group-effective-config">
        <div v-for="feature in features(group)" :key="feature.key" class="rounded-lg bg-gray-50 p-3 dark:bg-dark-800">
          <dt class="text-sm font-medium">{{ t(`qqbot.simplified.${feature.key}`) }}</dt>
          <dd class="mt-1 text-sm" :class="!['allowed', 'activityRules', 'notificationScope'].includes(feature.reason) ? 'text-amber-700 dark:text-amber-300' : 'text-gray-600 dark:text-gray-300'">{{ t(`qqbot.simplified.${feature.reason}`) }}</dd>
          <dd v-if="feature.key === 'notifications'" class="mt-2 space-y-1 text-xs text-gray-500"><p v-for="notice in notifications(group)" :key="notice.label">{{ notice.label }} · {{ notice.status }}</p></dd>
          <dd v-if="feature.key === 'autonomous' && feature.reason === 'allowed'" class="mt-2 text-xs text-gray-500">{{ activeHours }}</dd>
        </div>
      </dl>
      <p v-for="key in quotas" :key="key" class="text-xs text-gray-500" :data-testid="`effective-${key}`">
        {{ t(`qqbot.workspace.${key}`) }} · {{ quotaSummary(group, key) }} · {{ t('qqbot.simplified.memberLimit', { limit: key === 'chat_daily_limit' ? config.daily_chat_limit : config.daily_image_limit }) }}
      </p>
      <div class="flex flex-wrap gap-x-4 gap-y-2 text-xs">
        <RouterLink to="/admin/qqbot/config?tab=limits" class="text-primary-600 dark:text-primary-400">{{ t('qqbot.simplified.globalLimits') }}</RouterLink>
        <RouterLink to="/admin/qqbot/config?tab=notifications" class="text-primary-600 dark:text-primary-400">{{ t('qqbot.simplified.notificationRules') }}</RouterLink>
        <RouterLink :to="{ path: '/admin/qqbot/overview', query: { group } }" class="text-primary-600 dark:text-primary-400">{{ t('qqbot.workspace.diagnose') }}</RouterLink>
      </div>
      <details :open="hasOverrides(group)"><summary class="cursor-pointer text-sm">{{ t(hasOverrides(group) ? 'qqbot.simple.groupCustom' : 'qqbot.simple.groupInherited') }}</summary>
      <button type="button" class="btn btn-secondary my-3" @click="restore(group)">{{ t('qqbot.simple.restoreInheritance') }}</button>
      <div class="flex flex-wrap gap-4">
        <label v-for="key in switches" :key="key" class="flex items-center gap-2 text-sm"><input type="checkbox" :checked="!policy(group)[key]" @change="update(group, { [key]: !($event.target as HTMLInputElement).checked })" />{{ t(key === 'disable_autonomous' || key === 'disable_moderation' ? `qqbot.simple.${key}` : `qqbot.workspace.${key}`) }}</label>
      </div>
      <div class="grid gap-3 sm:grid-cols-2">
        <QQQuotaInput v-for="key in quotas" :key="key" :label="t(`qqbot.workspace.${key}`)" :model-value="policy(group)[key]" inherit :max="100000" :default-value="globalLimit(key)" @update:model-value="update(group, { [key]: $event })" />
      </div>
      </details>
    </article>
  </div>
</template>
<script setup lang="ts">
import { useQQIdentityLabels } from '@/composables/useQQIdentityLabels'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QQBotConfig, QQGroupPolicy } from '@/api/qqbot'
import { defaultGroupPolicy } from './configSections'
import QQQuotaInput from './QQQuotaInput.vue'
const model = defineModel<QQGroupPolicy[]>({ required: true })
const props = defineProps<{ groups: string[]; names?: Record<string, string>; config: QQBotConfig }>()
const { groupName } = useQQIdentityLabels()
const { t } = useI18n()
const switches = ['disable_chat', 'disable_images', 'disable_pet', 'disable_activities', 'disable_notifications', 'disable_autonomous', 'disable_moderation'] as const
const quotas = ['chat_daily_limit', 'image_daily_limit'] as const
type QuotaKey = (typeof quotas)[number]
function globalLimit(key: QuotaKey) { return key === 'chat_daily_limit' ? props.config.total_daily_chat_limit : props.config.total_daily_image_limit }
function quotaSummary(group: string, key: QuotaKey) {
  const value = policy(group)[key]
  if (value === 0) return t('qqbot.simplified.quotaOff')
  const total = globalLimit(key)
  return t(value == null ? 'qqbot.simplified.inheritedLimit' : 'qqbot.simplified.groupLimit', { limit: value ?? total, total })
}
function features(group: string) {
  const c = props.config
  const p = policy(group)
  const chatQuota = (p.chat_daily_limit ?? c.total_daily_chat_limit) === 0 || c.total_daily_chat_limit === 0
  const imageQuota = (p.image_daily_limit ?? c.total_daily_image_limit) === 0 || c.total_daily_image_limit === 0 || c.daily_image_limit === 0
  const a = c.autonomous
  const m = c.moderation
  function feature(key: string, restrictions: [boolean | undefined, string][], fallback = 'allowed') {
    const reason = restrictions.find(([blocked]) => blocked)?.[1] || fallback
    return { key, reason: c.enabled ? reason : 'botOff' }
  }
  return [
    feature('chat', [
      [c.chat_disabled, 'globalOff'], [p.disable_chat, 'groupOff'],
      [chatQuota || c.daily_chat_limit === 0, 'zeroLimit']
    ]),
    feature('images', [
      [!c.image_enabled, 'globalOff'], [p.disable_images, 'groupOff'], [imageQuota, 'zeroLimit']
    ]),
    feature('autonomous', [
      [!a?.enabled || c.chat_disabled, 'globalOff'],
      [p.disable_autonomous || p.disable_chat, 'groupOff'],
      [!a?.inherit_groups && !a?.groups.includes(group), 'outsideScope'],
      [chatQuota || !a?.daily_calls || !a?.daily_replies || !a?.hourly_replies, 'zeroLimit']
    ]),
    feature('moderation', [
      [!m?.enabled, 'globalOff'], [p.disable_moderation, 'groupOff'],
      [!m?.inherit_groups && !m?.groups.includes(group), 'outsideScope']
    ]),
    feature('activities', [[p.disable_activities, 'groupOff']], 'activityRules'),
    feature('notifications', [[p.disable_notifications, 'groupOff']], 'notificationScope')
  ]
}
const activeHours = computed(() => {
  const hours = props.config.autonomous
  if (!hours || hours.start_hour === hours.end_hour) return t('qqbot.simplified.allDay')
  return t('qqbot.simplified.activeHours', { start: hours.start_hour, end: hours.end_hour })
})
function notifications(group: string) {
  const c = props.config
  const allowed = c.enabled && !policy(group).disable_notifications
  const rules = [
    { label: 'priceNotice', config: c.price_notifications },
    { label: 'healthNotice', config: c.health_notifications }
  ]
  const summaries = rules.map(rule => ({
    label: t(`qqbot.simplified.${rule.label}`),
    status: t(allowed && rule.config?.enabled && (!rule.config.groups.length || rule.config.groups.includes(group)) ? 'qqbot.simplified.noticeOn' : 'qqbot.simplified.noticeOff')
  }))
  const quiet = c.notification_quiet_hours
  if (quiet?.enabled) summaries.push({ label: t('qqbot.workspace.quietHours'), status: t('qqbot.simplified.quietHours', { start: quiet.start_hour, end: quiet.end_hour }) })
  return summaries
}
function policy(group: string): QQGroupPolicy { return model.value.find(p => p.group_id === group) || defaultGroupPolicy(group) }
function update(group: string, patch: Partial<QQGroupPolicy>) { const next = { ...policy(group), ...patch }; model.value = [...model.value.filter(p => p.group_id !== group), next] }
function hasOverrides(group: string) { const p = policy(group); return switches.some(key => p[key]) || quotas.some(key => p[key] != null) }
function restore(group: string) { update(group, { disable_chat: false, disable_images: false, disable_pet: false, disable_activities: false, disable_notifications: false, disable_autonomous: false, disable_moderation: false, chat_daily_limit: null, image_daily_limit: null }) }
</script>
