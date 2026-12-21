import { apiClient } from '../client'

export interface ChannelTag {
  id: number
  name: string
  color: string
  archived: boolean
  deleted?: boolean
  account_count: number
}

export interface ChannelTagAssignment {
  account_ids: number[]
  channel_tag_id: number
  only_untagged: boolean
  preview: boolean
}

export interface ChannelTagAssignmentResult {
  matched: number
  changed: number
  overwritten: number
}

interface BackfillScope {
  account_ids: number[]
  channel_tag_id: number
  start_date: string
  end_date: string
  timezone: string
}

export interface ChannelTagBackfill extends BackfillScope {
  id: number
  requests: number
  created_at: string
}

export interface ChannelTagBackfillResult {
  id?: number
  requests: number
  actual_cost: number
  account_cost: number
}

const path = '/admin/channel-tags'
const backfillPath = '/admin/usage/channel-tag-backfills'

export async function listChannelTags({ includeDeleted = false } = {}): Promise<ChannelTag[]> {
  const params = includeDeleted ? { include_deleted: true } : undefined
  return (await apiClient.get<ChannelTag[]>(path, { params })).data
}

export async function createChannelTag(name: string, color: string): Promise<ChannelTag> {
  return (await apiClient.post<ChannelTag>(path, { name: name.trim(), color })).data
}

export async function updateChannelTag({ id, name, color, archived }: ChannelTag): Promise<ChannelTag> {
  return (await apiClient.put<ChannelTag>(`${path}/${id}`, { name: name.trim(), color, archived })).data
}

export async function deleteChannelTag(id: number, expectedCount: number): Promise<void> {
  await apiClient.delete(`${path}/${id}`, { params: { expected_count: expectedCount } })
}

export async function assignChannelTag(payload: ChannelTagAssignment): Promise<ChannelTagAssignmentResult> {
  return (await apiClient.post<ChannelTagAssignmentResult>(`${path}/assign`, payload)).data
}

export async function backfillChannelTag(payload: BackfillScope & (
  { preview: true } | { preview: false; expected_count: number }
)): Promise<ChannelTagBackfillResult> {
  return (await apiClient.post<ChannelTagBackfillResult>(backfillPath, payload)).data
}

export async function listChannelTagBackfills(beforeId?: number): Promise<ChannelTagBackfill[]> {
  if (beforeId === undefined) return (await apiClient.get<ChannelTagBackfill[]>(backfillPath)).data
  return (await apiClient.get<ChannelTagBackfill[]>(backfillPath, { params: { before_id: beforeId } })).data
}

export async function revokeChannelTagBackfill(id: number): Promise<void> {
  await apiClient.post(`${backfillPath}/${id}/revoke`)
}
