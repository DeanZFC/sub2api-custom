import { apiClient } from './client'
function versions(headers: Record<string, unknown>) {
 const extra: { _version?: string; _sections?: Record<string, string> } = { _version: (headers?.['x-qqbot-config-version'] || headers?.etag) as string | undefined }
 if (headers?.['x-qqbot-checkin-version']) extra._sections = Object.fromEntries(['checkin', 'tasks', 'periodic_tasks'].map(key => [key, headers[`x-qqbot-${key}-version`] as string]))
 return extra
}
async function versionedGet<T>(path: string): Promise<T> { const r = await apiClient.get<T>(path); return { ...r.data, ...versions(r.headers) } }
async function versionedPut<T extends { _version?: string; _section?: string }>(path: string, value: T): Promise<T> { const r = await apiClient.put<T>(path, value, { headers: { 'If-Match': value._version || '', 'X-QQBot-Section': value._section || '' } }); return { ...r.data, ...versions(r.headers) } }


export interface QQBotCustomCommand { command: string; reply: string; enabled: boolean }
export interface QQSiteKnowledgeEntry { id: string; title: string; category: string; content: string; url: string; keywords: string[]; enabled: boolean; updated_at: string }
export interface QQSiteKnowledgeConfig { enabled: boolean; content: string; entries?: QQSiteKnowledgeEntry[] }
export function defaultSiteKnowledgeConfig(): QQSiteKnowledgeConfig {
  return { enabled: false, content: '' }
}
export interface QQModerationConfig {
  inherit_groups?: boolean; enabled: boolean; groups: string[]; repeat_window_seconds: number; repeat_count: number
  burst_window_seconds: number; burst_count: number; mute_minutes: number
  repeat_offense_minutes: number; escalated_mute_minutes: number
  report_enabled: boolean; report_mute_minutes: number
  exemptions: { group_id: string; member_id: string; nickname?: string }[]
}
export function defaultModerationConfig(): QQModerationConfig {
  return { enabled: false, groups: [], repeat_window_seconds: 15, repeat_count: 4,
    burst_window_seconds: 10, burst_count: 10, mute_minutes: 5,
    repeat_offense_minutes: 30, escalated_mute_minutes: 30,
    report_enabled: false, report_mute_minutes: 5, exemptions: [] }
}
export interface QQModerationPage { group_context?: QQGroupDisplayContext; items: QQModerationRecord[]; total: number; page: number; page_size: number }
export interface QQModerationRecord {
  member_name?: string
  id: string; group_id: string; member_id: string; reason: string; mute_seconds: number
  created_at: string; mute_status: string; recall_total: number; recall_succeeded: number; pending: number; error: string
}
export interface QQAutonomousConfig {
  name_policy?: '' | 'direct' | 'any'
  reply_mode?: 'quiet' | 'assistant' | 'natural' | 'active' | 'always'; merge_seconds?: number; input_token_budget?: number
  inherit_groups?: boolean; enabled: boolean; groups: string[]; names: string[]; topics: string[]
  sample_percent: number; cooldown_seconds: number; min_messages: number
  member_cooldown_seconds: number; hourly_replies: number; daily_replies: number; daily_calls: number
  start_hour: number; end_hour: number; followup_seconds: number; max_chars: number; mention_user: boolean
}
export function defaultAutonomousConfig(): QQAutonomousConfig {
  return { reply_mode: 'natural', merge_seconds: 0, input_token_budget: 8192, enabled: false, groups: [], names: ['CTAV'], topics: [], sample_percent: 25, cooldown_seconds: 60,
    min_messages: 2, member_cooldown_seconds: 120, hourly_replies: 12, daily_replies: 80, daily_calls: 160,
    start_hour: 0, end_hour: 0, followup_seconds: 90, max_chars: 100, mention_user: false }
}
export interface QQHealthNotificationConfig {
  enabled: boolean; mention_all?: boolean; groups: string[]; minimum_samples: number; error_percent: number
  recovery_percent: number; ttft_seconds: number; failure_minutes: number; recovery_minutes: number; cooldown_minutes: number
}
export function defaultHealthNotificationConfig(): QQHealthNotificationConfig {
  return { enabled: false, mention_all: false, groups: [], minimum_samples: 50, error_percent: 20, recovery_percent: 5,
    ttft_seconds: 10, failure_minutes: 3, recovery_minutes: 2, cooldown_minutes: 30 }
}
export interface QQGroupPolicy {
  persona?: string
  emoji_style?: '' | 'none' | 'casual'
  reply_mode?: '' | QQAutonomousConfig['reply_mode']
  name_policy?: QQAutonomousConfig['name_policy']
  reply_length?: '' | 'short' | 'detailed'
  knowledge_scope?: '' | 'off' | 'categories'
  knowledge_categories?: string[]
  disable_pet?: boolean; disable_autonomous?: boolean; disable_moderation?: boolean; group_id: string; label: string; disable_chat: boolean; disable_images: boolean
  disable_activities: boolean; disable_notifications: boolean; chat_daily_limit: number | null; image_daily_limit: number | null
}
export interface QQAssistantConfig {
  direct_merge_seconds?: number
  general_model: string
  code_model: string
  reasoning_model: string
  vision_model: string
  ambient_model: string
  fallback_model: string
  fallback_url: string
  fallback_protocol: '' | 'chat_completions' | 'responses'
  history_tokens: number
  member_memory: boolean
  group_summary: boolean
  web_search: boolean
  web_read: boolean
  embedding_model: string
}
export function defaultAssistantConfig(): QQAssistantConfig {
  return { direct_merge_seconds: 1, general_model: '', code_model: '', reasoning_model: '', vision_model: '', ambient_model: '',
    fallback_model: '', fallback_url: '', fallback_protocol: '', history_tokens: 0,
    member_memory: false, group_summary: false, web_search: false, web_read: false, embedding_model: '' }
}
export interface QQBotConfig {
  assistant?: QQAssistantConfig
  fallback_api_key?: string
  fallback_api_key_set?: boolean
  clear_fallback_api_key?: boolean
  setup_warning?: string
  _version?: string
  notification_quiet_hours?: { enabled: boolean; start_hour: number; end_hour: number }
  section_versions?: Record<string, string>
  chat_disabled?: boolean
  group_policies?: QQGroupPolicy[]
  reward_budget_daily?: number | null
  ai_connection?: 'site' | 'external' | ''
  site_api_key_id?: number; site_group_id?: number; site_owner_id?: number
  image_ai_connection?: '' | 'reuse_chat' | 'external' | 'site'
  image_site_api_key_id?: number; image_site_group_id?: number; image_site_owner_id?: number
  reward_alert_daily?: number
  moderation?: QQModerationConfig
  health_notifications?: QQHealthNotificationConfig
  autonomous?: QQAutonomousConfig
  enabled: boolean; app_id: string; app_secret: string; app_secret_set: boolean; sandbox: boolean
  allowed_groups: string[]; base_url: string; api_key: string; api_key_set: boolean
  custom_commands: QQBotCustomCommand[]
  site_knowledge?: QQSiteKnowledgeConfig
  price_notifications?: { enabled: boolean; scheduled: boolean; mention_all?: boolean; groups: string[] }
  chat_model: string; chat_protocol: 'chat_completions' | 'responses'
  image_enabled: boolean; image_base_url: string; image_api_key: string; image_api_key_set: boolean
  image_model: string; image_size: string; system_prompt: string; max_output_tokens: number
  image_output_format?: '' | 'png' | 'jpeg' | 'webp' | 'gif'
  history_messages: number; daily_chat_limit: number; daily_image_limit: number
  total_daily_chat_limit: number; total_daily_image_limit: number; cooldown_seconds: number
  checkin_reward: number; invite_enabled: boolean; invite_reward: number; invite_daily_limit: number
  invite_min_recharge_total?: number; invite_min_recharge_30d?: number; invite_recharge_window_days?: number
  clear_app_secret?: boolean; clear_api_key?: boolean; clear_image_api_key?: boolean
}
export interface QQAnnouncementRequest {
  app_id: string; sandbox: boolean; groups: string[]; text: string; mention_all: boolean; request_id: string
}
export interface QQAnnouncementResult {
  batch_id: string; jobs: { id: string; group_id: string }[]; duplicate: boolean
}
export interface QQRecentMember {
  group_id: string; member_id: string; nickname: string; email: string
  message_preview: string; last_seen_at: string
}
export interface QQMemberOption extends QQRecentMember { group_label: string }
export interface QQMemberPage { group_context?: QQGroupDisplayContext; app_id: string; items: QQMemberOption[]; total: number; page: number; page_size: number }
export type QQSiteQueryKind = 'model_price' | 'channel_status' | 'activity_rules' | 'account_balance' | 'today_usage' | 'lottery_chances' | 'checkin_status' | 'binding_status' | 'recent_orders' | 'cost_analysis' | 'reward_summary' | 'invite_progress' | 'growth_progress' | 'stable_models' | 'coding_options'
export type QQSiteQueryStatus = 'succeeded' | 'not_found' | 'unavailable' | 'failed'
export interface QQSiteQueryDecision {
  kind: QQSiteQueryKind; model: string; activity: string; page: number
  status: QQSiteQueryStatus; error_code: string; duration_ms: number
}
export interface QQChatExecution {
  route?: string
  model?: string
  fallback?: boolean
  primary_error?: string
  source_count?: number
  web_status?: string
  retrieval?: string
  knowledge_hits?: number
  attempts: number
  retries: number
  usage_complete: boolean
  last_error_code?: string
}
export interface QQAutonomousExecution {
  mode?: string; batch_messages?: number; model_started?: boolean; model_ms?: number
  input_estimate?: { system: number; knowledge: number; history: number; current: number; images: number; total: number; removed: number }
}
export interface QQChatPreviewRequest { group_id: string; member_id?: string; question: string; history?: { question: string; answer: string }[] }
export interface QQChatPreviewResult {
  actual_cost?: number
  can_continue?: boolean
  route?: string
  private?: boolean
  web_sources?: { title: string; url: string; age?: string }[]
  text: string; action: string; input_tokens: number; output_tokens: number; duration_ms: number
  knowledge_sources: { id: string; title: string; url: string; updated_at: string }[]
  query?: QQSiteQueryDecision
  chat_execution?: QQChatExecution
}
export type QQLabScene = 'direct' | 'ambient' | 'image'
export type QQLabAction = 'chat' | 'silence' | 'command' | 'query' | 'confirm' | 'guide' | 'web' | 'ambient' | 'memory' | 'summary'
export interface QQReviewScope { app_id: string; sandbox: boolean; group_id: string }
export interface QQReviewCase {
  id?: string; question: string; scene: QQLabScene; expected?: QQLabAction | ''; expected_text?: string
  history?: QQChatPreviewRequest['history']
}
export interface QQLabDraft {
  system_prompt?: string; chat_model?: string; max_output_tokens?: number; history_messages?: number
  routing?: Pick<QQAssistantConfig, 'general_model' | 'code_model' | 'reasoning_model' | 'vision_model' | 'ambient_model' | 'history_tokens'>
  site_knowledge?: QQSiteKnowledgeConfig; policy?: QQGroupPolicy; autonomous?: QQAutonomousConfig; custom_commands?: QQBotCustomCommand[]
}
export interface QQLabRequest extends QQReviewScope {
  cases: QQReviewCase[]; draft?: QQLabDraft; versions?: Record<string, string>; confirm_live?: boolean
}
export interface QQLabTrace {
  action: QQLabAction; reason?: string; route?: string; command?: string; model?: string; knowledge?: string[]
  history_turns: number; match?: boolean; text_match?: boolean; answer?: QQChatPreviewResult; error?: string
}
export interface QQLabComparison { saved: QQLabTrace; draft?: QQLabTrace }
export interface QQAnswerReview {
  id: string; reason: string; question: string; answer: string; model: string; route: string; knowledge?: string[]; at: string
}
export interface QQAnswerQuality {
  counts: Record<string, number>; answers: number; reviews: QQAnswerReview[]; failures: QQAnswerReview[]; cases: QQReviewCase[]
}
export interface QQBotRuntime {
  recent_members?: QQRecentMember[]
  moderation_records?: QQModerationRecord[]
  autonomous_stats?: { group_id: string; reason: string; count: number }[]
  encryption_ready: boolean; bindings: number
  groups: { id: string; last_event: string; last_seen_at: string }[]
  jobs: { member_name?: string; autonomous_data?: QQAutonomousExecution; site_query?: QQSiteQueryDecision; chat_execution?: QQChatExecution; image_decision?: { tool?: string; review?: string; basis?: string; reason?: string; execution?: string; message_ref?: string; plan_ref?: string }; trigger_reason?: string; decision_reason?: string; id: string; group_id: string; member_id: string; kind: string; status: string; error: string; input_tokens: number; output_tokens: number; created_at: string }[]
}
export interface QQBindingRequest { group_name?: string; code?: string; member_id: string; group_id: string; nickname: string; expires_at: string }
export interface QQEmailBindingPreview { group_name?: string; member_id: string; group_id: string; nickname: string; expires_at: string }
export interface QQAdminBinding {
  app_id: string; member_id: string; user_id: number; nickname: string; group_id: string
  created_at: string; email: string; user_status: string; user_deleted: boolean
}
export interface QQAdminBindingsPage { group_context?: QQGroupDisplayContext; items: QQAdminBinding[]; total: number; page: number; page_size: number }
export interface QQBindingState {
  enabled: boolean
  binding: { member_id: string; group_id: string; nickname: string; created_at: string } | null
  pending: QQBindingRequest | null
}
export type QQGrowthTaskKind = 'binding' | 'usage_count' | 'checkin_total' | 'checkin_streak' | 'recharge_total' | 'usage_tokens' | 'usage_amount' | 'usage_days' | 'model_count' | 'invite_count' | 'usage_amount_days' | 'usage_amount_streak' | 'recharge_days' | 'recharge_streak'
export type QQGrowthTaskPeriod = 'once' | 'daily' | 'weekly'
export interface QQGrowthReward {
  coupon_template_id?: number
  type: QQRewardType; amount: number; quantity: number; prize_name: string; claim_instructions: string
}
export interface QQGrowthTask {
  readonly progress_from?: string
  period?: QQGrowthTaskPeriod
  daily_amount?: number
  reward: QQGrowthReward
  id: string; name: string; kind: QQGrowthTaskKind; target: number; chances: number; enabled: boolean
}
export interface QQRankingPrize { rank: number; reward: QQGrowthReward }
export interface QQRankingConfig {
  _version?: string
  rewards_enabled: boolean; effective_day: string
  token_rewards: QQRankingPrize[]; amount_rewards: QQRankingPrize[]
}
export interface QQCheckinRewardBand {
  end_bps: number
  probability_bps: number
}
export interface QQCheckinRewardDistribution {
  bands: QQCheckinRewardBand[]
}
export interface QQCheckinMilestone {
  readonly progress_from?: string
  id: string; name: string; kind: 'checkin_total' | 'checkin_streak'; days: number; repeat?: boolean; reward: QQGrowthReward; enabled: boolean
}
export type QQCheckinConditionKind = 'usage_count_24h' | 'usage_amount_24h' | 'usage_tokens_24h' | 'usage_amount' | 'usage_tokens' | 'usage_count' | 'recharge_total' | 'recharge_recent' | 'usage_amount_days' | 'usage_amount_streak' | 'recharge_days' | 'recharge_streak'
export type QQCheckinOperator = 'and' | 'or'
export interface QQCheckinCondition {
  kind: QQCheckinConditionKind; target: number; daily_amount?: number; window_days?: number
}
export interface QQCheckinEligibility {
  operator: QQCheckinOperator
  groups: { operator: QQCheckinOperator; conditions: QQCheckinCondition[] }[]
}
export interface QQCheckinRewardTier {
  min_amount: number
  max_amount: number
  eligibility: QQCheckinEligibility
}
export interface QQCheckinConfig {
  readonly growth_history_cutoff?: string
  counting_eligibility?: QQCheckinEligibility
  eligibility?: QQCheckinEligibility
 coupon_template_id?: number; coupon_quantity?: number
  milestones: QQCheckinMilestone[]
  reward_tiers?: QQCheckinRewardTier[]
  reward_distribution?: QQCheckinRewardDistribution
  _sections?: Record<string, string>
  _section?: string
  _version?: string
  streak_reward: QQGrowthReward
  streak_days: number
  streak_chances: number
  growth: {
    binding_chances: number
    first_usage_chances: number
    checkin_30_chances: number
    tasks: QQGrowthTask[]
    periodic_tasks: QQGrowthTask[]
  }
  enabled: boolean; min_amount: number; max_amount: number
  min_recharge_total: number; min_recharge_30d: number; recharge_window_days: number
}
export interface QQInviteConfig {
 coupon_template_id?: number; coupon_quantity?: number
  _version?: string
  enabled: boolean
  invite_reward: number; invite_daily_limit: number
  min_recharge_total: number; min_recharge_30d: number; recharge_window_days: number
}
export interface QQTransferConfig {
  _version?: string
  transfer_enabled: boolean; transfer_fee_percent: number
  transfer_min_amount: number; transfer_max_amount: number
}
export interface QQTransferPreview {
  from_email: string; to_email: string; amount: string; fee: string
  net_amount: string; expires_at: string
}
export interface QQLotteryPrize { coupon_template_id?: number; coupon_quantity?: number; name: string; amount: number; chances?: number; probability_bps: number }
export interface QQLotteryConfig {
  _version?: string
  enabled: boolean; title: string; prizes: QQLotteryPrize[]
  guarantee_enabled: boolean; guarantee_every: number; guarantee_prizes: QQLotteryPrize[]
}
export interface QQLotteryState { user_id: number; earned: number; bonus_chances?: number; used: number; remaining: number; guarantee_every: number; draws_until_guarantee: number }
export interface QQRecommendationItem {
  id: string
  scenario: string
  model: string
  note: string
  enabled: boolean
}
export interface QQRecommendationConfig {
  _version?: string
  enabled: boolean
  intro: string
  items: QQRecommendationItem[]
}
export interface QQLotteryDraw { coupon_template_id?: number; coupon_quantity?: number; id: number; user_id: number; email: string; member_id: string; prize_name: string; amount: number; chances?: number; remaining: number; created_at: string; is_guaranteed: boolean }
export interface QQLotteryDrawsPage { items: QQLotteryDraw[]; total: number; page: number; page_size: number }
export type QQActivityKind = 'checkin' | 'lottery' | 'invite'
export interface QQActivityParticipant {
  member_id: string; user_id: number; email: string; nickname: string
  bound: boolean; user_status: string; user_deleted: boolean
}
export interface QQActivityRecord {
  id: string; group_id: string; participant: QQActivityParticipant; inviter?: QQActivityParticipant
  status: string; amount: number; chances?: number; coupon_template_id?: number; coupon_quantity?: number; prize_name: string; is_guaranteed?: boolean; remaining?: number; created_at: string
  invited_at?: string; joined_at?: string; left_at?: string; rewarded_at?: string
  reward_user_id: number; reward_email: string
}
export interface QQActivityRecordsPage { group_context?: QQGroupDisplayContext; items: QQActivityRecord[]; total: number; page: number; page_size: number }
export type QQRewardType = 'balance' | 'chances' | 'physical' | 'other' | 'coupon'
export interface QQRewardCode {
  nickname?: string; target_name?: string
  batch_name: string; reward_type: QQRewardType; amount: number; quantity: number
  prize_name: string; claim_instructions: string; target_user_id: number | null; expires_at: string | null
  source_kind?: 'code' | 'growth' | 'streak' | 'ranking'
  id: number; app_id: string; code_hint: string; status: 'unused' | 'disabled' | 'expired' | 'pending' | 'fulfilled'
  user_id: number | null; email: string; member_id: string; redeemed_at: string | null
  fulfilled_at: string | null; fulfillment_note: string; created_at: string
}
export interface QQRewardCodesPage { items: QQRewardCode[]; total: number; page: number; page_size: number }
export interface QQDiagnosticCheck { code: string; ok: boolean; message: string }
export interface QQOverview {
  day: string; last_event: string | null; queued: number; running: number; failed: number
  chat_used: number; image_used: number; chat_remaining: number; image_remaining: number
  checks: QQDiagnosticCheck[]
}
export interface QQJobPage { group_context?: QQGroupDisplayContext; items: QQBotRuntime['jobs']; total: number; page: number; page_size: number }
export interface QQConfigChange { at: string; section: string; before: Partial<QQBotConfig>; after: Partial<QQBotConfig> }
export interface QQCommandInfo { command: string; description: string; usage: string; builtin: boolean; enabled: boolean; reply: string }
export interface QQActivityPreview {
 checkin_total?: number; checkin_milestones?: { id: string; name: string; progress: string; eligible: boolean; status: string; reward: string }[]
 user_id: number; bound: boolean; checkin_eligible: boolean; checkin_rule: string; checkin_done: boolean
 invite_eligible: boolean; invite_rule: string; lottery: QQLotteryState
 checkin_expected: number; lottery_expected: number; lottery_next_expected: number
 tasks: { id: string; name: string; progress: string; eligible: boolean; status: string; reward: string }[]
}
export interface QQTransferHistory { items: { from_name?: string; to_name?: string; id: number; from_user_id: number; to_user_id: number; from_email: string; to_email: string; amount: string; fee: string; net_amount: string; created_at: string }[]; total: number; page: number; page_size: number }
export type QQRewardReportKind = 'checkin' | 'invite' | 'lottery' | 'redemption' | 'growth' | 'streak' | 'ranking'
export type QQRewardReportType = 'balance' | 'chances' | 'coupon' | 'physical' | 'other'
export interface QQRewardReportMetrics {
  reward_count: number; user_count: number; balance_amount: number; chances_quantity: number
  coupon_quantity: number; pending_quantity: number; fulfilled_quantity: number
}
export interface QQRewardReportFilter {
  start_date: string; end_date: string; group_id: string; kind: QQRewardReportKind | ''
  reward_type: QQRewardReportType | ''; search: string; page?: number; page_size?: number
}
export interface QQRewardReportRecord {
  historical_qq?: boolean
  id: string; kind: QQRewardReportKind; reward_type: QQRewardReportType; amount: number; quantity: number
  prize_name: string; status: 'fulfilled' | 'pending'; user_id: number; email: string; nickname: string
  member_id: string; group_id: string; created_at: string; fulfilled_at?: string | null
}
export interface QQRewardReport {
  group_context?: QQGroupDisplayContext
  start_date: string; end_date: string; timezone: string; summary: QQRewardReportMetrics
  daily: (QQRewardReportMetrics & { date: string })[]
  by_kind: (QQRewardReportMetrics & { kind: QQRewardReportKind })[]
  top_users: (QQRewardReportMetrics & { user_id: number; email: string; nickname: string })[]
  items: QQRewardReportRecord[]; total: number; page: number; page_size: number
}
export interface QQGroupDisplayContext { app_id: string; sandbox: boolean; labels: Record<string, string> }
export interface QQGroupInfo { app_id: string; sandbox: boolean; group_id: string; name: string; status: 'available' | 'permission_required' | 'unavailable' | 'unconfigured' | 'rate_limited'; retry_after_seconds?: number }
export interface QQSetupOptions {
  can_edit_quota?: boolean
  chat_key_status?: string
  groups: { id: number; name: string; models: string[]; platform?: string; chat_protocols?: ('chat_completions' | 'responses')[] }[]
  image_groups?: QQSetupOptions['groups']
  frontend_url: string; email_configured: boolean; current_quota: number; current_used: number
}
export interface QQSetupCheck { code: string; status: 'ready' | 'blocked' | 'warning' | 'pending'; message: string; action: string }
export interface QQSetupReadiness { checks: QQSetupCheck[]; ready: boolean; version: string }
export interface QQSetupProbe { kind: string; status: 'ready' | 'blocked'; message: string; at: string }
export interface QQActivityBundle { version: string; checkin: QQCheckinConfig; lottery: QQLotteryConfig; invite: QQInviteConfig; ranking: QQRankingConfig; budget: number | null }
export interface QQSetupRequest { config: QQBotConfig; versions: Record<string, string>; sections: string[]; site_quota: number; expected_site_quota?: number; regenerate_site_key?: boolean }
export interface QQPetFit { x: number; y: number; scale: number }
export interface QQPetProfile { name: string; alias: string; appearance: string; personality: string; food: string }
export interface QQGroupPet { preview_id: string; adopted: boolean; profile: QQPetProfile & { fit: QQPetFit }; image: string; cues?: string[]; portrait_preview?: { id: string; image: string; appearance: string } }
function petPath(group: string) { return `/admin/qqbot/groups/${encodeURIComponent(group)}/pet` }
export const qqbotAPI = {
  forgetPetCue: async (app: string, sandbox: boolean, group: string, cue: string) => (await apiClient.delete<{pet: QQGroupPet}>(petPath(group) + `/cues/${encodeURIComponent(cue)}`, {params: {app_id: app, sandbox}})).data.pet,
  groupPet: async (app: string, sandbox: boolean, group: string) => (await apiClient.get<{pet: QQGroupPet | null}>(petPath(group), {params: {app_id: app, sandbox}})).data.pet,
  usePetPreset: async (app: string, sandbox: boolean, group: string, preview: string) => (await apiClient.put<{pet: QQGroupPet}>(petPath(group) + '/tuanzi', {preview_id: preview}, {params: {app_id: app, sandbox}})).data.pet,
  previewPet: async (app: string, sandbox: boolean, group: string, profile: QQPetProfile, previous: string, options?: { reference?: File; replacePortrait?: boolean }) => {
    let reference: string | undefined
    if (options?.reference) {
      const file = options.reference
      reference = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(String(reader.result).split(',')[1])
        reader.onerror = () => reject(reader.error)
        reader.readAsDataURL(file)
      })
    }
    const body = { profile, preview_id: previous, reference_image: reference, replace_portrait: options?.replacePortrait }
    return (await apiClient.post<{pet: QQGroupPet}>(petPath(group) + '/preview', body, {params: {app_id: app, sandbox}, timeout: 230000})).data.pet
  },
  confirmPetPortrait: async (app: string, sandbox: boolean, group: string, previous: string, draft: string) => (
    await apiClient.put<{pet: QQGroupPet}>(petPath(group) + '/portrait', {preview_id: previous, draft_id: draft}, {params: {app_id: app, sandbox}})
  ).data.pet,
  adoptPet: async (app: string, sandbox: boolean, group: string, preview: string, profile: QQPetProfile, fit: QQPetFit) => (await apiClient.put<{pet: QQGroupPet}>(petPath(group), {preview_id: preview, profile, fit}, {params: {app_id: app, sandbox}})).data.pet,
  reports: async (params: QQRewardReportFilter) => (await apiClient.get<QQRewardReport>('/admin/activities/reports', { params })).data,
  sendAnnouncement: async (request: QQAnnouncementRequest) => (await apiClient.post<QQAnnouncementResult>('/admin/qqbot/announcements', request)).data,
  setupOptions: async () => (await apiClient.get<QQSetupOptions>('/admin/qqbot/setup/options')).data,
  setupChecks: async () => (await apiClient.get<QQSetupReadiness>('/admin/qqbot/setup/checks')).data,
  saveSetup: async (request: QQSetupRequest) => (await apiClient.put<QQBotConfig>('/admin/qqbot/setup', request)).data,
  setupProbe: async (kind: string) => (await apiClient.post<QQSetupProbe>('/admin/qqbot/setup/probe/' + kind, {}, { timeout: 230000 })).data,
  activityTemplates: async () => (await apiClient.get<Record<'current' | 'light' | 'active', QQActivityBundle>>('/admin/activities/activity-templates')).data,
  applyActivityTemplate: async (request: { version: string; template: 'light' | 'active'; budget: number; confirmed: boolean }) => (await apiClient.post<{ saved: boolean }>('/admin/activities/activity-templates', request)).data,

 groupInfo: async (appID: string, groupID: string, signal?: AbortSignal) => (await apiClient.get<QQGroupInfo>(`/admin/qqbot/groups/${encodeURIComponent(groupID)}/info`, { params: { app_id: appID }, signal, timeout: 10000 })).data,
 assistantLab: async (params: QQLabRequest, signal?: AbortSignal) => (await apiClient.post<QQLabComparison[]>('/admin/qqbot/assistant-lab', params, { timeout: 200000, signal })).data,
 answerQuality: async (params: QQReviewScope) => (await apiClient.get<QQAnswerQuality>('/admin/qqbot/answer-quality', { params })).data,
 saveReviewCase: async (scope: QQReviewScope, item: QQReviewCase) => (await apiClient.post('/admin/qqbot/review-cases', { ...scope, case: item })).data,
 deleteReviewCase: async (params: QQReviewScope, id: string) => (await apiClient.delete('/admin/qqbot/review-cases/' + encodeURIComponent(id), { params })).data,
 chatPreview: async (params: QQChatPreviewRequest) => (await apiClient.post<QQChatPreviewResult>('/admin/qqbot/chat-preview', params, { timeout: 180000 })).data,
 members: async (params: { app_id?: string; group_id?: string; member_id?: string; search?: string; page?: number; page_size?: number }) => (await apiClient.get<QQMemberPage>('/admin/qqbot/members', { params })).data,
 moderationRecords: async (params: Record<string, string | number>) => (await apiClient.get<QQModerationPage>('/admin/qqbot/moderation-records', { params })).data,
 transferHistory: async (search: string, page: number) => (await apiClient.get<QQTransferHistory>('/admin/qqbot/transfers', { params: { search, page } })).data,
 activityPreview: async (user_id: number) => (await apiClient.get<QQActivityPreview>('/admin/activities/activity-preview', { params: { user_id } })).data,
  saveSection: async (section: string, version: string, config: Partial<QQBotConfig>) => (await apiClient.put<QQBotConfig>(`/admin/qqbot/config/${section}`, { version, config })).data,
  configHistory: async () => (await apiClient.get<QQConfigChange[]>('/admin/qqbot/config-history')).data,
  overview: async () => (await apiClient.get<QQOverview>('/admin/qqbot/overview')).data,
  jobs: async (params: Record<string, string | number>) => (await apiClient.get<QQJobPage>('/admin/qqbot/jobs', { params })).data,
  diagnose: async (group_id: string, member_id: string) => (await apiClient.get<{ checks: QQDiagnosticCheck[]; jobs: QQBotRuntime['jobs'] }>('/admin/qqbot/diagnosis', { params: { group_id, member_id } })).data,
  commands: async () => (await apiClient.get<QQCommandInfo[]>('/admin/qqbot/commands')).data,
  rankingConfig: async () => versionedGet<QQRankingConfig>('/admin/activities/rankings'),
  saveRankings: async (config: QQRankingConfig) => versionedPut('/admin/activities/rankings', config),
  rewardCodes: async (search: string, status: string, page: number) => (await apiClient.get<QQRewardCodesPage>('/admin/activities/reward-codes', { params: { search, status, page } })).data,
  updateRewardCode: async (id: number, action: 'disable' | 'fulfill', note = '') => (await apiClient.patch(`/admin/activities/reward-codes/${id}`, { action, note })).data,
  activityRecords: async (kind: QQActivityKind, search: string, page: number) => (await apiClient.get<QQActivityRecordsPage>(`/admin/activities/records/${kind}`, { params: { search, page, page_size: 20 } })).data,
  inviteConfig: async () => versionedGet<QQInviteConfig>('/admin/activities/invite'),
  saveInvite: async (config: QQInviteConfig) => versionedPut('/admin/activities/invite', config),
  checkinConfig: async () => versionedGet<QQCheckinConfig>('/admin/activities/checkin'),
  saveCheckin: async (config: QQCheckinConfig) => versionedPut('/admin/activities/checkin', config),
  transferConfig: async () => versionedGet<QQTransferConfig>('/admin/qqbot/transfer'),
  saveTransfer: async (config: QQTransferConfig) => versionedPut('/admin/qqbot/transfer', config),
  lotteryConfig: async () => versionedGet<QQLotteryConfig>('/admin/activities/lottery'),
  saveLottery: async (config: QQLotteryConfig) => versionedPut('/admin/activities/lottery', config),
  recommendationConfig: async () => versionedGet<QQRecommendationConfig>('/admin/qqbot/recommendations'),
  saveRecommendations: async (config: QQRecommendationConfig) => versionedPut('/admin/qqbot/recommendations', config),
  lotteryState: async (userID: number) => (await apiClient.get<QQLotteryState>(`/admin/activities/lottery/users/${userID}`)).data,
  lotteryDraws: async (search: string, page: number) => (await apiClient.get<QQLotteryDrawsPage>('/admin/activities/lottery/draws', { params: { search, page } })).data,
  config: async () => versionedGet<QQBotConfig>('/admin/qqbot/config'),
  save: async (config: QQBotConfig) => versionedPut('/admin/qqbot/config', config),
  runtime: async () => (await apiClient.get<QQBotRuntime>('/admin/qqbot/runtime')).data,
  deleteDiscoveredGroup: async (groupID: string) => (await apiClient.delete('/admin/qqbot/groups', { data: { group_id: groupID } })).data,
  bindings: async (search: string, page: number) => (await apiClient.get<QQAdminBindingsPage>('/admin/qqbot/bindings', { params: { search, page, page_size: 20 } })).data,
  unbind: async (binding: QQAdminBinding) => (await apiClient.delete(`/admin/qqbot/bindings/${binding.user_id}`, { data: { app_id: binding.app_id, member_id: binding.member_id, created_at: binding.created_at } })).data,
  probe: async (kind: 'qq' | 'fallback' | 'chat' | 'image' | 'vision' | 'tools' | 'image_edit') => (await apiClient.post<{message: string}>(`/admin/qqbot/test/${kind}`, {}, { timeout: 230000 })).data,
  binding: async () => (await apiClient.get<QQBindingState>('/user/qqbot/binding')).data,
  createCode: async () => (await apiClient.post<QQBindingRequest>('/user/qqbot/binding-code')).data,
  confirm: async (member_id: string) => (await apiClient.post('/user/qqbot/binding-confirm', { member_id })).data,
  previewEmail: async (token: string) => (await apiClient.post<QQEmailBindingPreview>('/qqbot/email-binding/preview', { token })).data,
  confirmEmail: async (token: string, member_id: string) => (await apiClient.post('/qqbot/email-binding/confirm', { token, member_id })).data,
  previewTransfer: async (token: string) => (await apiClient.post<QQTransferPreview>('/qqbot/transfer/preview', { token })).data,
  confirmTransfer: async (token: string) => (await apiClient.post('/qqbot/transfer/confirm', { token })).data
}
