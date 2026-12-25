/**
 * Admin Usage API endpoints
 * Handles admin-level usage logs and statistics retrieval
 */

import { apiClient } from '../client'
import type { AdminUsageLog, UsageQueryParams, PaginatedResponse, UsageRequestType } from '@/types'
import type { EndpointStat } from '@/types'

// ==================== Types ====================

export interface AdminUsageStatsResponse {
  cache_hit_rate?: number | null
  total_requests: number
  total_input_tokens: number
  total_output_tokens: number
  total_cache_tokens: number
  total_cache_creation_tokens: number
  total_cache_read_tokens: number
  total_tokens: number
  total_cost: number
  total_actual_cost: number
  total_account_cost: number
  average_duration_ms: number
  endpoints?: EndpointStat[]
  upstream_endpoints?: EndpointStat[]
  endpoint_paths?: EndpointStat[]
}

export interface SimpleUser {
  id: number
  email: string
  deleted: boolean
}

export interface SimpleApiKey {
  id: number
  name: string
  user_id: number
}

export interface UsageCleanupFilters {
  start_time: string
  end_time: string
  user_id?: number
  api_key_id?: number
  account_id?: number
  group_id?: number
  model?: string | null
  request_type?: UsageRequestType | null
  stream?: boolean | null
  billing_type?: number | null
}

export interface UsageCleanupTask {
  id: number
  status: string
  filters: UsageCleanupFilters
  created_by: number
  deleted_rows: number
  error_message?: string | null
  canceled_by?: number | null
  canceled_at?: string | null
  started_at?: string | null
  finished_at?: string | null
  created_at: string
  updated_at: string
}

export interface CreateUsageCleanupTaskRequest {
  start_date: string
  end_date: string
  user_id?: number
  api_key_id?: number
  account_id?: number
  group_id?: number
  model?: string | null
  request_type?: UsageRequestType | null
  stream?: boolean | null
  billing_type?: number | null
  timezone?: string
}

export interface AdminUsageQueryParams extends UsageQueryParams {
  account_tag_id?: number
  channel_tag_id?: number
  user_id?: number
  exact_total?: boolean
  billing_mode?: string
  upstream_model_mismatch?: boolean
  sort_by?: string
  sort_order?: 'asc' | 'desc'
  // 错误请求 tab 专属筛选(仅传给错误列表接口;共用同一 filters 对象)
  error_phase?: string | null
  error_category?: string | null
  status_code?: number | null
}

// ==================== API Functions ====================

/**
 * List all usage logs with optional filters (admin only)
 * @param params - Query parameters for filtering and pagination
 * @returns Paginated list of usage logs
 */
export async function list(
  params: AdminUsageQueryParams,
  options?: { signal?: AbortSignal }
): Promise<PaginatedResponse<AdminUsageLog>> {
  const { data } = await apiClient.get<PaginatedResponse<AdminUsageLog>>('/admin/usage', {
    params,
    signal: options?.signal
  })
  return data
}

export interface CacheDiagnostics {
  version: number
  scope_hash: string
  prompt_cache_key_hash?: string
  prefix_hash?: string
  prefix_bytes: number
  system_hash?: string
  tools_hash?: string
  compaction_trigger: boolean
  cache_usage_reported: boolean
  cache_read_known: boolean
}

export interface CacheDiagnosticRow {
  id: number
  created_at: string
  account_id: number
  model: string
  upstream_model: string
  inbound_endpoint: string
  upstream_endpoint: string
  input_tokens: number
  cache_creation_tokens: number
  cache_read_tokens: number
  output_tokens: number
  duration_ms: number | null
  native_compaction_v2: boolean
  upstream_request_id: string | null
  diagnostics: CacheDiagnostics | null
}

export interface CacheDiagnosticPair {
  current: CacheDiagnosticRow
  previous: CacheDiagnosticRow | null
  comparison_scope: 'session' | 'api_key'
}

export async function getCacheDiagnostics(id: number, signal?: AbortSignal): Promise<CacheDiagnosticPair> {
  const { data } = await apiClient.get<CacheDiagnosticPair>(`/admin/usage/${id}/cache-diagnostics`, { signal })
  return data
}

export interface CacheControlMetrics {
  cap_requests: number
  cap_tokens: number
  cap_amount: number | null
  floor_requests: number
  floor_tokens: number
  floor_amount: number | null
  net_amount: number | null
  estimated_requests: number
  unpriced_requests: number
}

export interface CacheControlRow extends CacheControlMetrics {
  key: string
  name?: string
}

export interface CacheControlReport {
  summary: CacheControlMetrics
  days: CacheControlRow[]
  channels: CacheControlRow[]
  groups: CacheControlRow[]
  models: CacheControlRow[]
}

export interface CacheControlQuery {
  start_date: string
  end_date: string
  timezone: string
  channel_id: number | null
  group_id: number | null
  model: string | null
  user_id: number | null
  billing_type: number | null
  exact_only: boolean
}

export async function getCacheControlReport(params: CacheControlQuery, signal?: AbortSignal): Promise<CacheControlReport> {
  const { data } = await apiClient.get<CacheControlReport>('/admin/usage/cache-control', { params, signal })
  return data
}

export interface AdminUsageStatsParams {
  user_id?: number
  api_key_id?: number
  account_id?: number
  account_tag_id?: number
  channel_tag_id?: number
  group_id?: number
  model?: string
  request_type?: UsageRequestType
  stream?: boolean
  native_compaction_v2?: boolean | null
  billing_type?: number | null
  billing_mode?: string | null
  upstream_model_mismatch?: boolean
  period?: string
  start_date?: string
  end_date?: string
  timezone?: string
  nocache?: number
}

export async function getStats(params: AdminUsageStatsParams): Promise<AdminUsageStatsResponse> {
  const { data } = await apiClient.get<AdminUsageStatsResponse>('/admin/usage/stats', {
    params
  })
  return data
}

export interface ChannelTagUsage {
  channel_tag_id: number
  account_count: number
  requests: number
  input_tokens: number
  output_tokens: number
  cache_tokens: number
  total_tokens: number
  actual_cost: number
  account_cost: number
  account_id?: number
  account_name?: string
}

export async function getChannelTagUsage(
  params: AdminUsageStatsParams & { breakdown?: 'accounts' },
  signal?: AbortSignal
): Promise<{ items: ChannelTagUsage[] }> {
  const { data } = await apiClient.get<{ items: ChannelTagUsage[] }>('/admin/usage/channel-tags', {
    params,
    signal
  })
  return data
}

export interface ChannelTagQualityRow {
  channel_tag_id: number
  account_id?: number
  account_name?: string
  day?: string
  account_count: number
  graded: number
  passed: number
  perfect: number
  matched_graded: number
  matched_passed: number
  matched_perfect: number
  matched_batches: number
  fingerprint_decided: number
  fingerprint_deviated: number
  requests: number
  failed_requests: number
}

export interface ChannelTagQualityReport {
  models: string[]
  items: ChannelTagQualityRow[]
  trend?: ChannelTagQualityRow[]
  unattributed: number
}

export async function getChannelTagQuality(
  params: {
    start_date: string
    end_date: string
    timezone: string
    model?: string
    channel_tag_id?: number
    breakdown?: 'accounts'
  },
  signal?: AbortSignal,
): Promise<ChannelTagQualityReport> {
  const { data } = await apiClient.get<ChannelTagQualityReport>('/admin/usage/channel-tag-quality', { params, signal })
  return data
}

/**
 * Search users by email keyword (admin only)
 * @param keyword - Email keyword to search
 * @returns List of matching users (max 30)
 */
export async function searchUsers(keyword: string): Promise<SimpleUser[]> {
  const { data } = await apiClient.get<SimpleUser[]>('/admin/usage/search-users', {
    params: { q: keyword }
  })
  return data
}

/**
 * Search API keys by user ID and/or keyword (admin only)
 * @param userId - Optional user ID to filter by
 * @param keyword - Optional keyword to search in key name
 * @returns List of matching API keys (max 30)
 */
export async function searchApiKeys(userId?: number, keyword?: string): Promise<SimpleApiKey[]> {
  const params: Record<string, unknown> = {}
  if (userId !== undefined) {
    params.user_id = userId
  }
  if (keyword) {
    params.q = keyword
  }
  const { data } = await apiClient.get<SimpleApiKey[]>('/admin/usage/search-api-keys', {
    params
  })
  return data
}

/**
 * List usage cleanup tasks (admin only)
 * @param params - Query parameters for pagination
 * @returns Paginated list of cleanup tasks
 */
export async function listCleanupTasks(
  params: { page?: number; page_size?: number },
  options?: { signal?: AbortSignal }
): Promise<PaginatedResponse<UsageCleanupTask>> {
  const { data } = await apiClient.get<PaginatedResponse<UsageCleanupTask>>('/admin/usage/cleanup-tasks', {
    params,
    signal: options?.signal
  })
  return data
}

/**
 * Create a usage cleanup task (admin only)
 * @param payload - Cleanup task parameters
 * @returns Created cleanup task
 */
export async function createCleanupTask(payload: CreateUsageCleanupTaskRequest): Promise<UsageCleanupTask> {
  const { data } = await apiClient.post<UsageCleanupTask>('/admin/usage/cleanup-tasks', payload)
  return data
}

/**
 * Cancel a usage cleanup task (admin only)
 * @param taskId - Task ID to cancel
 */
export async function cancelCleanupTask(taskId: number): Promise<{ id: number; status: string }> {
  const { data } = await apiClient.post<{ id: number; status: string }>(
    `/admin/usage/cleanup-tasks/${taskId}/cancel`
  )
  return data
}

export const adminUsageAPI = {
  list,
  getCacheDiagnostics,
  getCacheControlReport,
  getStats,
  getChannelTagUsage,
  getChannelTagQuality,
  searchUsers,
  searchApiKeys,
  listCleanupTasks,
  createCleanupTask,
  cancelCleanupTask
}

export default adminUsageAPI
