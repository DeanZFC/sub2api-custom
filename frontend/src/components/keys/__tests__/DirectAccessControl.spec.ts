import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import type { DirectAccessRequest, DirectAccessState } from '@/api/directAccess'
import DirectAccessControl from '../DirectAccessControl.vue'

const { get, post, copy, showSuccess, showError } = vi.hoisted(() => ({
  get: vi.fn(), post: vi.fn(), copy: vi.fn(), showSuccess: vi.fn(), showError: vi.fn()
}))
vi.mock('@/api/client', () => ({ apiClient: { get, post } }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: copy }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess, showError }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/utils/format', () => ({ formatDateTime: (value: string) => value }))

const url = 'https://direct.example.org'
const request: DirectAccessRequest = {
  id: 8, user_id: 12, user_email: 'demo@example.org', status: 'pending',
  ips: ['8.8.8.8', '1.1.1.1'], previous_ips: [], reason: 'Streaming', note: '',
  created_at: '2026-12-25T04:00:00Z', reviewed_at: null, reviewer_id: null,
  revoked_at: null, revoked_by: null, revoke_reason: ''
}
const active: DirectAccessRequest = { ...request, id: 7, ips: ['9.9.9.9'], status: 'approved' }
const enabled: DirectAccessState = { enabled: true, instructions: 'Fixed IPs only', max_ips: 2 }
const grant = { ...enabled, active, endpoint: url, latest: active }

async function render(state: DirectAccessState = enabled) {
  get.mockResolvedValue({ data: state })
  const wrapper = mount(DirectAccessControl, { global: { stubs: { teleport: true } } })
  await flushPromises()
  expect(get).toHaveBeenCalledWith('/user/direct-access')
  return wrapper
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  post.mockResolvedValue({})
})
afterEach(() => vi.useRealTimers())

describe('DirectAccessControl', () => {
  it('hides the entire control when disabled and never displays an unapproved URL', async () => {
    const wrapper = await render({ ...grant, enabled: false })
    expect(wrapper.find('button').exists()).toBe(false)
    get.mockResolvedValue({ data: { ...enabled, endpoint: url, latest: request } })
    await wrapper.vm.refresh()
    expect(wrapper.text()).toContain('keys.direct.pending')
    expect(wrapper.html()).not.toContain(url)
  })

  it('pastes multiple rows, enforces the configured limit and submits only normalized IPs and purpose once', async () => {
    const wrapper = await render()
    await wrapper.get('[data-test="direct-action"]').trigger('click')
    expect(wrapper.text()).toContain(enabled.instructions)
    const paste = (text: string) => wrapper.get('input').trigger('paste', { clipboardData: { getData: () => text } })
    await paste('8.8.8.8\n1.1.1.1\n9.9.9.9')
    expect(wrapper.get('[role="alert"]').text()).toContain('keys.direct.limit')
    await paste('  8.8.8.8\n1.1.1.1  ')
    expect(wrapper.findAll('input')).toHaveLength(2)
    expect(wrapper.get('[data-test="direct-add"]').attributes('disabled')).toBeDefined()
    await wrapper.get('textarea').setValue('  Streaming ')
    get.mockResolvedValue({ data: { ...enabled, latest: request } })
    await Promise.all([wrapper.get('form').trigger('submit'), wrapper.get('form').trigger('submit')])
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(1)
    expect(post).toHaveBeenCalledWith('/user/direct-access', { ips: request.ips, reason: request.reason })
    expect(wrapper.find('form').exists()).toBe(false)
    expect(wrapper.get('[data-test="direct-action"]').text()).toContain('keys.direct.pending')
  })

  it('rejects invalid, private, documentation and duplicate addresses, and whitespace-only purposes', async () => {
    const wrapper = await render()
    await wrapper.get('[data-test="direct-action"]').trigger('click')
    for (const ip of ['', '10.0.0.1', '127.0.0.1', '192.0.2.1', '8.8.8.8/32', '8.8.8.8:80', '1.2.3.999']) {
      await wrapper.get('input').setValue(ip)
      await wrapper.get('form').trigger('submit')
      expect(wrapper.get('[role="alert"]').text()).toContain('keys.direct.invalid')
    }
    await wrapper.get('input').setValue('8.8.8.8')
    await wrapper.get('[data-test="direct-add"]').trigger('click')
    await wrapper.findAll('input')[1].setValue('8.8.8.8 ')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.get('[role="alert"]').text()).toContain('keys.direct.duplicate')
    await wrapper.findAll('input')[1].setValue('1.1.1.1')
    await wrapper.get('textarea').setValue('  ')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.get('[role="alert"]').text()).toContain('keys.direct.reasonRequired')
    expect(post).not.toHaveBeenCalled()
  })

  it('copies only the authorized endpoint without sending it to a speed test and rejects unchanged IPs', async () => {
    const wrapper = await render(grant)
    expect(wrapper.find('a').exists()).toBe(false)
    await wrapper.get('[data-test="direct-copy"]').trigger('click')
    expect(copy).toHaveBeenCalledWith(url, 'keys.endpoints.copied')
    await wrapper.get('[data-test="direct-action"]').trigger('click')
    await wrapper.get('[data-test="direct-edit"]').trigger('click')
    expect(wrapper.get('input').element.value).toBe('9.9.9.9')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.get('[role="alert"]').text()).toContain('keys.direct.unchanged')
    expect(post).not.toHaveBeenCalled()
    await wrapper.get('input').setValue('8.8.8.8')
    await wrapper.get('textarea').setValue('IP migration')
    get.mockResolvedValue({ data: { ...grant, latest: request } })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(post).toHaveBeenCalledWith('/user/direct-access', { ips: ['8.8.8.8'], reason: 'IP migration' })
    expect(wrapper.text()).toContain(url)
    expect(wrapper.text()).toContain('keys.direct.pendingChange')
  })

  it('withdraws the pending request by ID and keeps the previous authorization', async () => {
    const wrapper = await render({ ...grant, latest: request })
    await wrapper.get('[data-test="direct-action"]').trigger('click')
    expect(wrapper.text()).toContain('9.9.9.9')
    expect(wrapper.text()).toContain('8.8.8.8')
    get.mockResolvedValue({ data: { ...grant, latest: { ...request, status: 'withdrawn' } } })
    await wrapper.get('[data-test="direct-withdraw"]').trigger('click')
    await flushPromises()
    expect(post).toHaveBeenCalledWith('/user/direct-access/8/withdraw')
    expect(wrapper.text()).toContain(url)
    expect(wrapper.text()).toContain('keys.direct.manage')
  })

  it('retains rejected changes for editing without replacing the active IPs', async () => {
    const wrapper = await render({ ...grant, latest: { ...request, status: 'rejected', note: 'Explain both IPs' } })
    expect(wrapper.text()).toContain('keys.direct.changeRejected')
    expect(wrapper.text()).toContain(url)
    await wrapper.get('[data-test="direct-action"]').trigger('click')
    expect(wrapper.text()).toContain('Explain both IPs')
    expect(wrapper.text()).toContain('9.9.9.9')
    await wrapper.get('[data-test="direct-edit"]').trigger('click')
    expect(wrapper.findAll('input').map(i => i.element.value)).toEqual(request.ips)
    expect(wrapper.get('textarea').element.value).toBe(request.reason)
  })

  it('polls only during review, refreshes on focus and removes the URL after revocation', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const wrapper = await render({ ...enabled, latest: request })
    get.mockResolvedValue({ data: grant })
    await vi.advanceTimersByTimeAsync(15_000)
    expect(wrapper.text()).toContain(url)
    await vi.advanceTimersByTimeAsync(45_000)
    expect(get).toHaveBeenCalledTimes(2)
    get.mockResolvedValue({ data: { ...enabled, latest: { ...active, status: 'revoked', revoke_reason: 'Removed IP' } } })
    window.dispatchEvent(new Event('focus'))
    await flushPromises()
    expect(wrapper.html()).not.toContain(url)
    await wrapper.get('[data-test="direct-action"]').trigger('click')
    expect(wrapper.text()).toContain('Removed IP')
    await wrapper.get('[data-test="direct-edit"]').trigger('click')
    expect(wrapper.get('input').element.value).toBe('')
  })

  it('clears the endpoint and dialog after a failed refresh and ignores an older in-flight response', async () => {
    const wrapper = await render(grant)
    await wrapper.get('[data-test="direct-action"]').trigger('click')
    let finish!: (value: unknown) => void
    get.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const older = wrapper.vm.refresh()
    get.mockRejectedValueOnce(new Error('offline'))
    await wrapper.vm.refresh()
    finish({ data: grant })
    await older
    expect(wrapper.html()).not.toContain(url)
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('refreshes after a concurrent approval instead of retaining a stale pending action', async () => {
    const wrapper = await render({ ...enabled, latest: request })
    await wrapper.get('[data-test="direct-action"]').trigger('click')
    get.mockResolvedValue({ data: grant })
    post.mockRejectedValueOnce({ status: 409, message: 'Already reviewed' })
    await wrapper.get('[data-test="direct-withdraw"]').trigger('click')
    await flushPromises()
    expect(showError).toHaveBeenCalledWith('Already reviewed')
    expect(wrapper.text()).toContain(url)
    expect(wrapper.find('[data-test="direct-withdraw"]').exists()).toBe(false)
  })
})
