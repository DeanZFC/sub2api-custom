/**
 * User Groups API endpoints (non-admin)
 * Handles group-related operations for regular users
 */

import { apiClient } from './client'
import type { Group } from '@/types'

/**
 * Get available groups that the current user can bind to API keys
 * This returns groups based on user's permissions:
 * - Standard groups: public (non-exclusive) or explicitly allowed
 * - Subscription groups: user has active subscription
 * @returns List of available groups
 */
export async function getAvailable(): Promise<Group[]> {
  const { data } = await apiClient.get<Group[]>('/groups/available')
  return data
}

/**
 * Get current user's custom group rate multipliers
 * @returns Map of group_id to custom rate_multiplier
 */
export async function getUserGroupRates(): Promise<Record<number, number>> {
  const { data } = await apiClient.get<Record<number, number> | null>('/groups/rates')
  return data || {}
}

export interface UserGroupPrice {
  rate: number
  source?: 'group' | 'personal' | 'tag'
  tag_id?: number
  tag_name?: string
}

export async function getUserGroupPrices(): Promise<Record<number, UserGroupPrice>> {
  const { data } = await apiClient.get<Record<number, UserGroupPrice | number> | null>('/groups/rates', {
    params: { include_source: true }
  })
  // An older server returns the numeric rate without attribution.
  return Object.fromEntries(Object.entries(data ?? {}).map(([id, price]) => [
    id, typeof price === 'number' ? { rate: price } : price
  ]))
}

export const userGroupsAPI = {
  getAvailable,
  getUserGroupRates,
  getUserGroupPrices
}

export default userGroupsAPI
