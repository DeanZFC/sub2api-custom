import { apiClient } from '../client'
import type { UserTag } from '@/types'

export type { UserTag } from '@/types'

export interface UserTagConfig extends UserTag {
  members: number
  rates: Record<number, number>
}

const path = '/admin/user-tags'

export async function listTags(): Promise<UserTagConfig[]> {
  return (await apiClient.get<UserTagConfig[]>(path)).data
}

export async function saveTag(id: number | null, name: string, color: string): Promise<UserTag> {
  const payload = { name, color }
  if (id === null) return (await apiClient.post<UserTag>(path, payload)).data
  return (await apiClient.put<UserTag>(`${path}/${id}`, payload)).data
}

export async function deleteTag(id: number) {
  await apiClient.delete(`${path}/${id}`)
}

export async function setTagMembers(id: number, userIds: number[], action: 'add' | 'remove') {
  await apiClient.post(`${path}/${id}/members`, { user_ids: userIds, action })
}

export async function setTagRate(id: number, groupId: number, rate: number | null) {
  const url = `${path}/${id}/groups/${groupId}`
  if (rate === null) await apiClient.delete(url)
  else await apiClient.put(url, { rate })
}

export function lowestTagRate(tags: UserTagConfig[], userTags: UserTag[], groupId: number) {
  const ids = new Set(userTags.map(tag => tag.id))
  return tags.filter(tag => ids.has(tag.id) && tag.rates[groupId] != null)
    .sort((a, b) => a.rates[groupId] - b.rates[groupId] || a.id - b.id)[0]
}
