import { apiClient } from './client'
import type { BasePaginationResponse } from '@/types'

export interface DirectAccessConfig {
  enabled: boolean
  endpoint: string
  max_ips: number
  instructions: string
}

export type DirectAccessStatus = 'pending' | 'approved' | 'rejected' | 'withdrawn' | 'revoked' | 'superseded'

export interface DirectAccessRequest {
  id: number
  user_id: number
  user_email: string
  ips: string[]
  previous_ips: string[]
  reason: string
  status: DirectAccessStatus
  note: string
  created_at: string
  reviewed_at: string | null
  reviewer_id: number | null
  revoked_at: string | null
  revoked_by: number | null
  revoke_reason: string
  shared_ip_counts?: Record<string, number>
}

export interface DirectAccessState extends Omit<DirectAccessConfig, 'endpoint'> {
  endpoint?: string
  active?: DirectAccessRequest | null
  latest?: DirectAccessRequest | null
}

// Keep aligned with service.IsDirectAccessIP. Only single public IPv4 addresses.
export function isPublicDirectIPv4(value: string): boolean {
  const fields = value.trim().split('.')
  if (fields.length !== 4 || !fields.every(s => /^(0|[1-9][0-9]{0,2})$/.test(s) && Number(s) <= 255)) return false
  const [a, b, c] = fields.map(Number)
  return a !== 0 && a !== 10 && a !== 127 && a < 224 &&
    !(a === 100 && b >= 64 && b <= 127) &&
    !(a === 169 && b === 254) &&
    !(a === 172 && b >= 16 && b <= 31) &&
    !(a === 192 && (b === 168 || (b === 0 && (c === 0 || c === 2)) || (b === 88 && c === 99))) &&
    !(a === 198 && (b === 18 || b === 19 || (b === 51 && c === 100))) &&
    !(a === 203 && b === 0 && c === 113)
}

const userBase = '/user/direct-access'
const adminBase = '/admin/direct-access'

export const directAccessAPI = {
  getState: () => apiClient.get<DirectAccessState>(userBase),
  submit: (data: { ips: string[]; reason: string }) => apiClient.post<void>(userBase, data),
  withdraw: (id: number) => apiClient.post<void>(`${userBase}/${id}/withdraw`)
}

export const adminDirectAccessAPI = {
  getConfig: () => apiClient.get<DirectAccessConfig>(adminBase + '/config'),
  updateConfig: (data: DirectAccessConfig) => apiClient.put<DirectAccessConfig>(adminBase + '/config', data),
  list: (params: { view: 'pending' | 'active' | 'history'; search?: string; page?: number; page_size?: number }) =>
    apiClient.get<BasePaginationResponse<DirectAccessRequest>>(adminBase, { params }),
  approve: (id: number) => apiClient.post<void>(`${adminBase}/${id}/approve`),
  reject: (id: number, note: string) => apiClient.post<void>(`${adminBase}/${id}/reject`, { note }),
  revoke: (id: number, note: string) => apiClient.post<void>(`${adminBase}/${id}/revoke`, { note })
}
