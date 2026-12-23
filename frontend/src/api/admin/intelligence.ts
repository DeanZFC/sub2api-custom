import type { IntelligenceWorkflow } from '@/types'
import { apiClient } from '../client'

export interface IntelligenceCheck {
  key: string
  name?: string
  status: 'pass' | 'fail' | 'unknown' | 'skipped'
  detail: string
}

export interface IntelligenceHoldRound {
  result_id: number
  finished_at: string
  checks: IntelligenceCheck[] | null
  artwork_veto: boolean
  review_reason?: string
}

export interface IntelligenceObservation {
  result_id: number
  account_id: number
  account_name: string
  model: string
  verdict: 'pass' | 'suspect' | 'confirmed' | 'unknown'
  artwork: 'default' | 'missing' | 'skipped' | 'not_selected'
  reviewed: '' | 'pass' | 'fail'
  review_reason?: string
  evidence?: {
    ordered?: boolean
    responses?: Record<string, string>
    artwork_names?: string[]
    auto_verdict: IntelligenceObservation['verdict']
    checks: IntelligenceCheck[] | null
    candy_http_status?: number
    candy_response_text?: string
    candy_error_message?: string
  }
  error_message?: string
  retryable_artwork?: boolean
  finished_at: string
}
export interface IntelligenceAccountState {
  hold_round?: IntelligenceHoldRound
  account_id: number
  account_name: string
  model: string
  blocked: boolean
  passes: number
  verdict: IntelligenceObservation['verdict']
  next_check?: string
}
export interface IntelligenceOverview {
  results: IntelligenceObservation[]
  states: IntelligenceAccountState[]
  probes?: IntelligenceProbeObservation[]
  capability_comparisons?: Record<string, IntelligenceCapabilityComparison>
}
interface CapabilityCounts {
  passed: number
  failed: number
  unknown: number
}
export interface IntelligenceCapabilityComparison extends CapabilityCounts {
  source: 'workflow' | 'independent'
  platform: string
  protocol: string
  mapped_model: string
  reasoning_effort: string
  channels: Array<CapabilityCounts & { channel_tag_id?: number; channel_tag_name?: string }>
}
export interface IntelligenceProbeObservation {
  id: number
  comparison_id?: string
  account_id: number
  account_name: string
  group_id: number
  group_name: string
  model: string
  kind: 'fingerprint' | 'capability'
  status: 'pass' | 'fail' | 'unknown' | 'match' | 'deviation'
  reason?: string
  started_at: string
  finished_at: string
  detail?: Record<string, unknown>
}

export async function policyOverview(id: number, signal?: AbortSignal) {
  return (await apiClient.get<IntelligenceOverview>(`/admin/test-plans/${id}/intelligence`, { signal })).data
}
export async function policyArtwork(id: number, signal?: AbortSignal, index?: number) {
  return (await apiClient.get<{ html: string }>(`/admin/test-results/${id}/intelligence-artwork`, { signal, params: { index } })).data.html
}
export async function reviewPolicyArtwork(id: number, verdict: 'pass' | 'fail', reason: string) {
  await apiClient.post(`/admin/test-results/${id}/intelligence-review`, { verdict, reason })
}

export interface IntelligenceScope {
  targets: number
  reasoning_efforts?: string[]
  account_ids: number[]
  group_counts: Record<string, number>
}
export async function intelligenceScope(
  group_ids: number[],
  model_ids: string[],
  excluded_account_ids: number[],
  signal?: AbortSignal,
) {
  return (
    await apiClient.post<IntelligenceScope>(
      '/admin/intelligence/scope',
      { group_ids, model_ids, excluded_account_ids },
      { signal },
    )
  ).data
}

export async function releaseIntelligenceHold(planId: number, accountId: number, model: string) {
  await apiClient.post(`/admin/test-plans/${planId}/intelligence-release`, { account_id: accountId, model })
}

const visibilityURL = '/admin/settings/intelligence-visibility'
export async function getIntelligenceVisibility() {
  return (await apiClient.get<{ enabled: boolean }>(visibilityURL)).data.enabled
}
export async function setIntelligenceVisibility(enabled: boolean) {
  return (await apiClient.put<{ enabled: boolean }>(visibilityURL, { enabled })).data.enabled
}

const workflowURL = '/admin/intelligence/workflow'
export async function getIntelligenceWorkflow() {
  return (await apiClient.get<IntelligenceWorkflow>(workflowURL)).data
}
export async function setIntelligenceWorkflow(config: IntelligenceWorkflow) {
  return (await apiClient.put<IntelligenceWorkflow>(workflowURL, config)).data
}
