import { mount, flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
vi.mock('vue-router', async importOriginal => ({
  ...await importOriginal<typeof import('vue-router')>(), onBeforeRouteLeave: vi.fn()
}))
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import UserTagsView from '../UserTagsView.vue'
import TagGroupRatesPanel from '@/components/admin/user/TagGroupRatesPanel.vue'
import Select from '@/components/common/Select.vue'

const api = vi.hoisted(() => ({
  listTags: vi.fn(), saveTag: vi.fn(), deleteTag: vi.fn(), setTagRate: vi.fn(), setTagMembers: vi.fn()
}))
const userList = vi.hoisted(() => vi.fn())
vi.mock('@/api/admin/userTags', () => api)
vi.mock('@/api/admin/users', () => ({ list: userList }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/api/admin/groups', () => ({ getAllIncludingInactive: async () => [{ id: 6, name: 'GPT', rate_multiplier: 1.5 }] }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => key })
}))

const veteran = { id: 4, name: '元老', members: 2, rates: { 6: 0.8 }, color: '#b45309' }
const open = () => mount(UserTagsView, {
  global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, Icon: true, Teleport: true } }
})
beforeEach(() => {
  vi.resetAllMocks()
  api.listTags.mockImplementation(async () => [structuredClone(veteran)])
  userList.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 0 })
})

describe('User tag directory', () => {
  it('shows the member panel and edits or removes an existing rate', async () => {
    const wrapper = open()
    await flushPromises()
    expect(wrapper.text()).toContain('admin.userTags.memberList')
    expect(wrapper.text()).toContain('admin.userTags.addMembers')
    const editor = wrapper.getComponent(TagGroupRatesPanel)
    await editor.get('li button').trigger('click')
    await flushPromises()
    const rate = editor.get('input[type="number"]')
    expect((rate.element as HTMLInputElement).value).toBe('0.8')
    await rate.setValue('0.75')
    await wrapper.findAll('form')[1].trigger('submit')
    await flushPromises()
    expect(api.setTagRate).toHaveBeenLastCalledWith(4, 6, 0.75)
    await editor.get('li').findAll('button').find(button => button.text() === 'common.remove')!.trigger('click')
    await flushPromises()
    expect(api.setTagRate).toHaveBeenLastCalledWith(4, 6, null)
  })

  it('preserves the tag draft on cancel and switches after an explicit discard', async () => {
    api.listTags.mockResolvedValue([structuredClone(veteran), { ...veteran, id: 5, name: '内测' }])
    const wrapper = open()
    await flushPromises()
    const name = wrapper.get('input[maxlength]')
    await name.setValue('未保存')
    const other = wrapper.get('aside ul').findAll('button')[1]
    await other.trigger('click')
    wrapper.getComponent(ConfirmDialog).vm.$emit('cancel')
    await flushPromises()
    expect((name.element as HTMLInputElement).value).toBe('未保存')
    wrapper.get('aside').getComponent(Select).vm.$emit('change', 5)
    await flushPromises()
    wrapper.getComponent(ConfirmDialog).vm.$emit('confirm')
    await flushPromises()
    expect((name.element as HTMLInputElement).value).toBe('内测')
    expect(api.saveTag).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('protects a changed rate when starting a new tag', async () => {
    const wrapper = open()
    await flushPromises()
    const editor = wrapper.getComponent(TagGroupRatesPanel)
    await editor.get('li button').trigger('click')
    await flushPromises()
    const rate = editor.get('input[type="number"]')
    await rate.setValue('0.7123')
    await wrapper.get('aside button.btn-primary').trigger('click')
    wrapper.getComponent(ConfirmDialog).vm.$emit('cancel')
    await flushPromises()
    expect((rate.element as HTMLInputElement).value).toBe('0.7123')
    expect(api.setTagRate).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('creates and edits a tag and asks for confirmation before deleting it', async () => {
    api.listTags.mockResolvedValue([])
    api.saveTag.mockResolvedValue(veteran)
    const wrapper = open()
    await flushPromises()
    await wrapper.get('input[maxlength]').setValue('元老')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.saveTag).toHaveBeenCalledWith(null, '元老', '#b45309')
    await wrapper.get('input[maxlength]').setValue('资深')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.saveTag).toHaveBeenLastCalledWith(4, '资深', '#b45309')
    await wrapper.findAll('button').find(button => button.text() === 'common.delete')!.trigger('click')
    expect(api.deleteTag).not.toHaveBeenCalled()
    wrapper.getComponent(ConfirmDialog).vm.$emit('confirm')
    await flushPromises()
    expect(api.deleteTag).toHaveBeenCalledWith(4)
    expect(wrapper.find('li').exists()).toBe(false)
  })
})
