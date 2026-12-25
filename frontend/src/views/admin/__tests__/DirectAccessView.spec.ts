import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import type { DirectAccessRequest } from '@/api/directAccess'
import common from '@/i18n/locales/zh/common'
import directAccess from '@/i18n/locales/zh/admin/directAccess'
import SearchInput from '@/components/common/SearchInput.vue'
import DirectAccessView from '../DirectAccessView.vue'

const api = vi.hoisted(() => ({
  list: vi.fn(), approve: vi.fn(), reject: vi.fn(), revoke: vi.fn(),
  getConfig: vi.fn(), updateConfig: vi.fn()
}))
const route = vi.hoisted(() => ({ query: { configure: '' } }))
const app = vi.hoisted(() => ({ showSuccess: vi.fn(), showError: vi.fn() }))
vi.mock('@/api/directAccess', () => ({ adminDirectAccessAPI: api }))
vi.mock('vue-router', () => ({ useRoute: () => route }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/components/auth/TotpStepUpDialog.vue', () => ({
  default: {
    props: ['controller'],
    template: '<div v-if="controller.visible.value"><button data-verify @click="controller.onVerified()">Verify</button><button data-cancel @click="controller.onCancel()">Cancel</button></div>'
  }
}))
vi.mock('@/utils/format', () => ({
  formatDateTime: (s: string) => s, formatDateTimeToMinute: (s: string) => s
}))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

const config = { enabled: true, max_ips: 5, instructions: '', endpoint: 'https://direct.example.com' }
const request: DirectAccessRequest = {
  id: 79, user_id: 41, user_email: 'mock@example.org', status: 'pending',
  previous_ips: ['1.1.1.1', '8.8.8.8'], ips: ['1.1.1.1', '8.8.4.4'],
  shared_ip_counts: { '8.8.4.4': 2 }, reason: '更换备用出口', note: '',
  created_at: '2026-11-01T00:00:00Z', reviewed_at: null, reviewer_id: null,
  revoked_at: null, revoked_by: null, revoke_reason: ''
}
const result = (item: Partial<DirectAccessRequest> = {}) => ({
  data: { items: [{ ...request, ...item }], total: 1, page: 1, page_size: 20, pages: 1 }
})

async function open() {
  const i18n = createI18n({
    legacy: false, locale: 'zh', messages: { zh: { ...common, admin: { directAccess } } }
  })
  const wrapper = mount(DirectAccessView, {
    global: { plugins: [i18n], stubs: { Teleport: true, Icon: true, Pagination: true } }
  })
  await flushPromises()
  return wrapper
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  route.query.configure = ''
  api.getConfig.mockResolvedValue({ data: config })
  api.list.mockResolvedValue(result())
  api.approve.mockResolvedValue({})
  api.reject.mockResolvedValue({})
  api.revoke.mockResolvedValue({})
})

describe('Direct API access admin', () => {
  it('shows the IP diff and shared exits, then approves the immutable request once', async () => {
    const wrapper = await open()
    expect(api.list).toHaveBeenCalledWith(expect.objectContaining({ view: 'pending', page: 1 }))
    await wrapper.get('tbody button').trigger('click')
    const details = wrapper.get('[role="dialog"]')
    expect(details.text()).toContain('另有 2 个账号')
    expect(details.text()).toContain('8.8.4.4新增')
    expect(details.text()).toContain('移除项8.8.8.8')
    await details.get('[data-action="approve"]').trigger('click')
    expect(api.approve).not.toHaveBeenCalled()
    api.list.mockResolvedValue({ data: { items: [], total: 0 } })
    const form = details.get('form')
    await Promise.all([form.trigger('submit'), form.trigger('submit')])
    await flushPromises()
    expect(api.approve).toHaveBeenCalledWith(79)
    expect(api.approve).toHaveBeenCalledTimes(1)
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('暂无待审批的申请')
  })

  it('requires a public rejection reason and keeps the dialog open on a failed operation', async () => {
    const wrapper = await open()
    await wrapper.get('tbody button').trigger('click')
    await wrapper.get('[data-action="reject"]').trigger('click')
    await wrapper.get('textarea').setValue('   ')
    await wrapper.get('form').trigger('submit')
    expect(api.reject).not.toHaveBeenCalled()
    await wrapper.get('textarea').setValue('  请补充用途  ')
    api.reject.mockRejectedValueOnce({ message: '暂时不可用' })
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('暂时不可用')
    expect(api.reject).toHaveBeenCalledWith(79, '请补充用途')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('requires confirmation to revoke the current grant and keeps history read-only', async () => {
    const wrapper = await open()
    api.list.mockResolvedValue(result({ status: 'approved', reviewer_id: 8, reviewed_at: '2026-11-02' }))
    await wrapper.get('[data-view="active"]').trigger('click')
    await flushPromises()
    await wrapper.get('tbody button').trigger('click')
    await wrapper.get('[data-action="revoke"]').trigger('click')
    expect(wrapper.text()).toContain('待审变更同时取消')
    expect(api.revoke).not.toHaveBeenCalled()
    await wrapper.get('textarea').setValue('服务器已停用')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.revoke).toHaveBeenCalledWith(79, '服务器已停用')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    await wrapper.get('[data-view="history"]').trigger('click')
    await flushPromises()
    await wrapper.get('tbody button').trigger('click')
    expect(wrapper.text()).toContain('管理员 #8')
    expect(wrapper.find('[data-action="revoke"]').exists()).toBe(false)
  })

  it('refreshes the list when another administrator processed the application first', async () => {
    const wrapper = await open()
    api.approve.mockRejectedValueOnce({ reason: 'DIRECT_ACCESS_CONFLICT' })
    await wrapper.get('tbody button').trigger('click')
    await wrapper.get('[data-action="approve"]').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(app.showError).toHaveBeenCalledWith(directAccess.errors.DIRECT_ACCESS_CONFLICT)
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
    expect(api.list).toHaveBeenCalledTimes(2)
  })

  it('attributes self-withdrawal to the applicant in history', async () => {
    const wrapper = await open()
    api.list.mockResolvedValue(result({ status: 'withdrawn', reviewer_id: request.user_id, reviewed_at: '2026-11-03' }))
    await wrapper.get('[data-view="history"]').trigger('click')
    await flushPromises()
    await wrapper.get('tbody button').trigger('click')
    expect(wrapper.text()).toContain('申请人 #41')
    expect(wrapper.text()).not.toContain('管理员 #41')
    expect(wrapper.find('[data-action]').exists()).toBe(false)
  })

  it('ignores late list results after switching views while searching', async () => {
    const wrapper = await open()
    let resolveSearch!: (data: ReturnType<typeof result>) => void
    api.list.mockImplementationOnce(() => new Promise(resolve => { resolveSearch = resolve }))
    const input = wrapper.getComponent(SearchInput)
    input.vm.$emit('update:modelValue', ' 8.8.4.4 ')
    input.vm.$emit('search', ' 8.8.4.4 ')
    expect(api.list).toHaveBeenLastCalledWith(expect.objectContaining({ view: 'pending', search: '8.8.4.4', page: 1 }))
    api.list.mockResolvedValue(result({ status: 'approved', user_email: 'active@example.org' }))
    await wrapper.get('[data-view="active"]').trigger('click')
    await flushPromises()
    resolveSearch(result())
    await flushPromises()
    expect(wrapper.text()).toContain('active@example.org')
    expect(wrapper.text()).not.toContain(request.user_email)
  })

  it('opens settings from the site link, validates the dedicated endpoint and saves a separate config', async () => {
    route.query.configure = '1'
    api.getConfig.mockResolvedValue({ data: { ...config, enabled: false, endpoint: '' } })
    api.updateConfig.mockResolvedValue({ data: config })
    const wrapper = await open()
    await wrapper.get('[role="switch"]').trigger('click')
    for (const invalid of ['http://example.org', 'https://example.org:8080', 'https://example.org/v1']) {
      await wrapper.get('input[type="url"]').setValue(invalid)
      await wrapper.get('form').trigger('submit')
      expect(wrapper.get('[role="alert"]').text()).toContain('HTTPS')
    }
    expect(api.updateConfig).not.toHaveBeenCalled()
    await wrapper.get('input[type="url"]').setValue('https://direct.example.com/')
    await wrapper.get('input[type="number"]').setValue(4)
    await wrapper.get('textarea').setValue(' 请填写公网出口 ')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.updateConfig).toHaveBeenCalledWith({ ...config, max_ips: 4, instructions: '请填写公网出口' })
    expect(wrapper.text()).toContain('直连已启用')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it.each([{ ...config, enabled: false }, { ...config, max_ips: 1 }])('blocks invalid approvals without blocking rejection', async cfg => {
    api.getConfig.mockResolvedValue({ data: cfg })
    const wrapper = await open()
    await wrapper.get('tbody button').trigger('click')
    expect(wrapper.get('[data-action="approve"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-action="reject"]').attributes('disabled')).toBeUndefined()
  })

  it('retries a verified approval once with the same request ID', async () => {
    const wrapper = await open()
    api.approve.mockRejectedValueOnce({ reason: 'STEP_UP_REQUIRED' }).mockResolvedValueOnce({})
    await wrapper.get('tbody button').trigger('click')
    await wrapper.get('[data-action="approve"]').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.approve).toHaveBeenCalledTimes(1)
    await wrapper.get('[data-verify]').trigger('click')
    await flushPromises()
    expect(api.approve.mock.calls).toEqual([[79], [79]])
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('retains configuration edits after cancelling verification and explains blocked access', async () => {
    const wrapper = await open()
    api.updateConfig.mockRejectedValueOnce({ code: 'STEP_UP_REQUIRED' })
      .mockRejectedValueOnce({ reason: 'STEP_UP_TOTP_NOT_ENABLED' })
    await wrapper.get('[data-testid="configure"]').trigger('click')
    await wrapper.get('textarea').setValue('保留说明')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    await wrapper.get('[data-cancel]').trigger('click')
    await flushPromises()
    expect(api.updateConfig).toHaveBeenCalledTimes(1)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(wrapper.get('textarea').element.value).toBe('保留说明')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe(common.stepUp.notEnabled)
  })
})
