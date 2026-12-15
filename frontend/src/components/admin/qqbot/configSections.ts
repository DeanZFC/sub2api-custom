import type { QQBotConfig, QQGroupPolicy } from '@/api/qqbot'
export const configSections = {
  connection: ['enabled', 'app_id', 'app_secret', 'sandbox', 'clear_app_secret'],
  groups: ['allowed_groups', 'group_policies'],
  chat: ['ai_connection', 'site_api_key_id', 'site_group_id', 'site_owner_id', 'chat_disabled', 'base_url', 'api_key', 'chat_model', 'chat_protocol', 'system_prompt', 'max_output_tokens', 'history_messages', 'clear_api_key', 'assistant', 'fallback_api_key', 'clear_fallback_api_key'],
  knowledge: ['site_knowledge'],
  images: ['image_ai_connection', 'image_site_api_key_id', 'image_site_group_id', 'image_site_owner_id', 'image_enabled', 'image_base_url', 'image_api_key', 'image_model', 'image_size', 'image_output_format', 'clear_image_api_key'],
  moderation: ['moderation'], autonomous: ['autonomous'], commands: ['custom_commands'],
  notifications: ['price_notifications', 'health_notifications', 'notification_quiet_hours'],
  limits: ['daily_chat_limit', 'daily_image_limit', 'total_daily_chat_limit', 'total_daily_image_limit', 'cooldown_seconds', 'reward_alert_daily', 'reward_budget_daily']
} as const satisfies Record<string, readonly (keyof QQBotConfig)[]>
export type ConfigSection = keyof typeof configSections
export function pickSection(config: QQBotConfig, section: ConfigSection): Partial<QQBotConfig> {
  return Object.fromEntries(configSections[section].map(key => [key, config[key]]))
}
export function cloneConfig<T>(value: T): T { return JSON.parse(JSON.stringify(value)) as T }

export function usesLegacySiteImageKey(config: QQBotConfig): boolean {
  return config.image_ai_connection === 'site' && (config.image_site_api_key_id ?? 0) > 0
}

export function defaultGroupPolicy(id: string): QQGroupPolicy {
  return {
    group_id: id, label: '', disable_chat: false, disable_images: false, disable_activities: false,
    disable_notifications: false, chat_daily_limit: null, image_daily_limit: null
  }
}

/** Assistant, persona and history edits use the versioned chat endpoint.
 * Only a connection change or an explicit key request needs site setup. */
export function needsChatSetup(saved: QQBotConfig, draft: QQBotConfig, regenerate: boolean) {
  if (saved.ai_connection !== draft.ai_connection) return true
  if (draft.ai_connection !== 'site') return false
  return regenerate || (saved.chat_disabled && !draft.chat_disabled)
    || saved.site_group_id !== draft.site_group_id
    || saved.chat_protocol !== draft.chat_protocol
    || saved.base_url !== draft.base_url
    || !!draft.api_key || !!draft.clear_api_key
}
