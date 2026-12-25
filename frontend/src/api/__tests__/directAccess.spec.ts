import { AxiosError } from 'axios'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '@/api/client'
import {
  adminDirectAccessAPI, directAccessAPI, isPublicDirectIPv4,
  type DirectAccessConfig, type DirectAccessRequest, type DirectAccessState,
} from '@/api/directAccess'

vi.mock('@/i18n', () => ({ getLocale: () => 'zh-CN' }))

const config: DirectAccessConfig = {
  enabled: true, endpoint: 'https://direct.example.org', instructions: 'Static IP only', max_ips: 5
}
const request: DirectAccessRequest = {
  id: 7, user_id: 2, user_email: 'demo@example.org', status: 'pending',
  ips: ['1.1.1.1', '8.8.8.8'], previous_ips: [], reason: 'Streaming', note: '',
  created_at: '2026-12-25T04:00:00Z', reviewed_at: null, reviewer_id: null,
  revoked_at: null, revoked_by: null, revoke_reason: ''
}

// Exercise the same request and response interceptors used by both pages, without network I/O.
const originalAdapter = apiClient.defaults.adapter
function respond(data?: unknown) {
  apiClient.defaults.adapter = async config => ({
    config, status: 200, statusText: 'OK', headers: {},
    data: JSON.stringify({ code: 0, message: 'success', data })
  })
}

afterEach(() => { apiClient.defaults.adapter = originalAdapter })

describe('direct access API contracts', () => {
  it('unwraps user state once, including an active grant with a pending replacement', async () => {
    const active: DirectAccessRequest = { ...request, id: 6, status: 'approved', ips: ['9.9.9.9'] }
    const state: DirectAccessState = { ...config, active, latest: { ...request, previous_ips: active.ips } }
    respond(state)
    const response = await directAccessAPI.getState()
    expect(response.config).toMatchObject({ method: 'get', url: '/user/direct-access' })
    expect(response.config.headers.get('X-User-UI-Request')).toBe('1')
    expect(response.config.headers.get('X-Admin-UI-Request')).toBeFalsy()
    expect(response.data).toEqual(state)
    respond({ enabled: false, max_ips: 5, instructions: '' })
    expect((await directAccessAPI.getState()).data).not.toHaveProperty('endpoint')
  })

  it('submits only IPs and purpose, then withdraws by request ID without a body', async () => {
    respond()
    const payload = { ips: request.ips, reason: request.reason }
    const submit = await directAccessAPI.submit(payload)
    expect(submit.config).toMatchObject({ method: 'post', url: '/user/direct-access' })
    expect(JSON.parse(submit.config.data)).toEqual(payload)
    expect(submit.data).toBeUndefined()
    const withdrawn = await directAccessAPI.withdraw(request.id)
    expect(withdrawn.config).toMatchObject({ method: 'post', url: '/user/direct-access/7/withdraw' })
    expect(withdrawn.config.data).toBeUndefined()
  })

  it('reads and updates the private endpoint configuration using admin routes', async () => {
    respond(config)
    const current = await adminDirectAccessAPI.getConfig()
    expect(current.config).toMatchObject({ method: 'get', url: '/admin/direct-access/config' })
    expect(current.data).toEqual(config)
    const updated = await adminDirectAccessAPI.updateConfig(config)
    expect(updated.config).toMatchObject({ method: 'put', url: '/admin/direct-access/config' })
    expect(JSON.parse(updated.config.data)).toEqual(config)
    expect(updated.config.headers.get('X-Admin-UI-Request')).toBe('1')
    expect(updated.data).toEqual(config)
  })

  it.each(['pending', 'active', 'history'] as const)('passes search and pagination for the %s view', async view => {
    const params = { view, search: '1.1.1.1', page: 2, page_size: 10 }
    const payload = { items: [{ ...request, shared_ip_counts: { '1.1.1.1': 2 } }], page: 2, page_size: 10, total: 11, pages: 2 }
    respond(payload)
    const result = await adminDirectAccessAPI.list(params)
    expect(result.config).toMatchObject({ method: 'get', url: '/admin/direct-access', params })
    expect(result.data).toEqual(payload)
  })

  it('sends no approval body and sends a public note for rejection and revocation', async () => {
    respond()
    const approved = await adminDirectAccessAPI.approve(7)
    expect(approved.config).toMatchObject({ method: 'post', url: '/admin/direct-access/7/approve' })
    expect(approved.config.data).toBeUndefined()
    for (const action of ['reject', 'revoke'] as const) {
      const result = await adminDirectAccessAPI[action](7, 'Retired server')
      expect(result.config).toMatchObject({ method: 'post', url: '/admin/direct-access/7/' + action })
      expect(JSON.parse(result.config.data)).toEqual({ note: 'Retired server' })
      expect(result.data).toBeUndefined()
    }
  })

  it('preserves conflict reasons for stale review dialogs', async () => {
    const data = { code: 409, message: 'Already processed', reason: 'DIRECT_ACCESS_CONFLICT' }
    apiClient.defaults.adapter = async config => {
      throw new AxiosError('Conflict', 'ERR_BAD_REQUEST', config, undefined, {
        config, status: 409, statusText: 'Conflict', headers: {}, data
      })
    }
    await expect(adminDirectAccessAPI.approve(7)).rejects.toMatchObject({ ...data, status: 409 })
  })
})

describe('isPublicDirectIPv4', () => {
  it.each(['1.1.1.1', ' 8.8.8.8 ', '100.63.255.255', '100.128.0.0', '172.15.1.1', '172.32.1.1', '223.2.3.4'])(
    'allows a single public IPv4 address %s', value => expect(isPublicDirectIPv4(value)).toBe(true)
  )
  it.each([
    '', '1.2.3', '1.2.3.4.5', '1.2.3.256', '01.2.3.4', '1.2.3.-1', '0x7f.1.2.3',
    '1.2.3.4:443', '1.2.3.4/32', '*.1.2.3', 'example.org', '::ffff:1.2.3.4', '1.2.3.4\n8.8.8.8',
    '0.1.2.3', '10.1.2.3', '100.64.0.0', '100.127.255.255', '127.0.0.1', '169.254.1.1',
    '172.16.0.0', '172.31.255.255', '192.168.0.1', '192.0.0.1', '192.0.2.1', '192.88.99.1',
    '198.18.0.1', '198.19.255.255', '198.51.100.1', '203.0.113.1', '224.0.0.1', '240.0.0.1', '255.255.255.255'
  ])('rejects malformed, local or reserved input %s', value => expect(isPublicDirectIPv4(value)).toBe(false))
})
