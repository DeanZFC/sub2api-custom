<template>
  <dl v-if="rows.length" class="divide-y text-sm dark:divide-dark-700" data-testid="qq-safe-changes">
    <div v-for="row in rows" :key="row.key" class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2">
      <dt class="font-medium">{{ row.label }}</dt>
      <dd class="text-gray-500 dark:text-gray-400">{{ row.detail }}</dd>
    </div>
  </dl>
  <p v-else class="py-2 text-xs text-gray-500">{{ t('qqbot.editor.noChanges') }}</p>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QQAssistantConfig, QQBotConfig } from '@/api/qqbot'
import { defaultAssistantConfig } from '@/api/qqbot'
import { configSections, type ConfigSection } from './configSections'

const props = defineProps<{
  before: Partial<QQBotConfig>
  after: Partial<QQBotConfig>
  sections: ConfigSection[]
  regenerate?: boolean
  quota?: number
}>()
const { t } = useI18n()
type Field = typeof configSections[ConfigSection][number]
const labels: Record<Field, string> = {
  enabled: 'title', app_id: 'editor.appId', app_secret: 'editor.appSecret', clear_app_secret: 'editor.appSecret', sandbox: 'sandbox',
  allowed_groups: 'allowedGroups', group_policies: 'editor.policies',
  ai_connection: 'simple.aiSource', site_api_key_id: 'editor.chatKey', site_group_id: 'simple.siteGroup', site_owner_id: 'editor.billingOwner',
  chat_disabled: 'simple.chatCapability', base_url: 'editor.chatAddress', api_key: 'editor.chatKey', clear_api_key: 'editor.chatKey',
  chat_model: 'chatModel', chat_protocol: 'protocol', system_prompt: 'systemPrompt', max_output_tokens: 'maxTokens', history_messages: 'history',
  assistant: 'assistant.title', fallback_api_key: 'assistant.backupKey', clear_fallback_api_key: 'assistant.backupKey',
  site_knowledge: 'knowledge.title', image_ai_connection: 'imageAI.source', image_site_api_key_id: 'imageKey', image_site_group_id: 'imageAI.siteGroup',
  image_site_owner_id: 'editor.billingOwner', image_enabled: 'images', image_base_url: 'imageBase', image_api_key: 'imageKey', clear_image_api_key: 'imageKey',
  image_model: 'imageModel', image_size: 'imageSize', image_output_format: 'imageOutputFormat',
  moderation: 'moderation.title', autonomous: 'autonomous.title', custom_commands: 'customCommands',
  price_notifications: 'simplified.priceNotice', health_notifications: 'health.title', notification_quiet_hours: 'workspace.quietHours',
  daily_chat_limit: 'dailyChat', daily_image_limit: 'dailyImage', total_daily_chat_limit: 'totalChat',
  total_daily_image_limit: 'totalImage', cooldown_seconds: 'cooldown', reward_alert_daily: 'workspace.rewardAlert', reward_budget_daily: 'editor.rewardBudget'
}
const assistantLabels: Partial<Record<keyof QQAssistantConfig, string>> = {
  history_tokens: 'historyTokens', fallback_protocol: 'protocol', fallback_url: 'address', fallback_model: 'backupModel', embedding_model: 'embedding'
}
const state = (value: boolean) => t(value ? 'common.enabled' : 'common.disabled')
// Only allow counts, numeric limits and switches through. Configuration strings,
// identifiers, free text, nested objects and credentials never become preview text.
function describe(key: string, before: unknown, after: unknown) {
  if (/secret|api_key/.test(key)) return t(key.startsWith('clear_') && after ? 'qqbot.editor.clearKey' : 'qqbot.workspace.secretChanged')
  if (typeof before === 'boolean' && typeof after === 'boolean') {
    return key === 'chat_disabled' ? state(!before) + ' → ' + state(!after) : state(before) + ' → ' + state(after)
  }
  if (typeof before === 'number' && typeof after === 'number' && !key.endsWith('_id')) return before + ' → ' + after
  if (Array.isArray(before) && Array.isArray(after) && before.length !== after.length) {
    return t('qqbot.editor.countChange', { before: before.length, after: after.length })
  }
  if (typeof before === 'object' && before && 'enabled' in before && typeof before.enabled === 'boolean'
      && typeof after === 'object' && after && 'enabled' in after && typeof after.enabled === 'boolean'
      && before.enabled !== after.enabled) return state(before.enabled) + ' → ' + state(after.enabled)
  return t('qqbot.editor.contentChanged')
}
const rows = computed(() => {
  const entries: { key: string; label: string; detail: string }[] = []
  for (const section of props.sections) {
    for (const key of configSections[section]) {
      if (key === 'assistant') {
        const before = { ...defaultAssistantConfig(), ...props.before.assistant }
        const after = { ...defaultAssistantConfig(), ...props.after.assistant }
        for (const field of Object.keys(defaultAssistantConfig()) as (keyof QQAssistantConfig)[]) {
          if (before[field] !== after[field]) entries.push({
            key: 'assistant.' + field,
            label: t('qqbot.assistant.' + (assistantLabels[field] || field)),
            detail: describe(field, before[field], after[field])
          })
        }
        continue
      }
      const before = props.before[key], after = props.after[key]
      if (JSON.stringify(before) === JSON.stringify(after)) continue
      entries.push({ key, label: t('qqbot.' + labels[key]), detail: describe(key, before, after) })
    }
  }
  if (props.regenerate) entries.push({ key: 'regenerate', label: t('qqbot.editor.chatKey'), detail: t('qqbot.editor.reissue') })
  if (props.quota != null && Number.isFinite(props.quota)) entries.push({ key: 'quota', label: t('qqbot.simple.keyQuota'), detail: props.quota === 0 ? t('qqbot.editor.unlimited') : String(props.quota) })
  return entries
})
</script>
