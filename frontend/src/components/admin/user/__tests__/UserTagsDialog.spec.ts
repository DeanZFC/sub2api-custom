import { mount, flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AdminGroup } from '@/types'
import UserTagsDialog from '../UserTagsDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'

const api = vi.hoisted(() => ({
  listTags: vi.fn(), saveTag: vi.fn(), setTagMembers: vi.fn(), setTagRate: vi.fn(), deleteTag: vi.fn()
}))
vi.mock('@/api/admin/userTags', () => api)
vi.mock('@/api/admin/groups', () => ({ getAllIncludingInactive: async () => [{ id: 6, name: 'GPT', rate_multiplier: 1.5 }] }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const veteran = { id: 4, name: '元老', members: 2, rates: { 6: 0.8 }, color: '#b45309' }

function open(group?: AdminGroup) {
  return mount(UserTagsDialog, {
    props: { group, userIds: [1, 3] },
    global: { stubs: { BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' } } }
  })
}

beforeEach(() => {
  vi.resetAllMocks()
  api.listTags.mockImplementation(async () => [structuredClone(veteran)])
})

describe('User tag management', () => {
  it('sets and clears one group rule from the group editor', async () => {
    const wrapper = open({ id: 6, name: 'GPT', rate_multiplier: 1.5 } as AdminGroup)
    await flushPromises()
    expect(wrapper.find('select').exists()).toBe(false)
    const rate = wrapper.get('input[type="number"]')
    expect((rate.element as HTMLInputElement).value).toBe('0.8')
    await rate.setValue('0.75')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.setTagRate).toHaveBeenLastCalledWith(4, 6, 0.75)
    await rate.setValue('')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.setTagRate).toHaveBeenLastCalledWith(4, 6, null)
  })

  it('creates a tag and adds only the selected IDs', async () => {
    api.listTags.mockResolvedValueOnce([])
    api.saveTag.mockResolvedValue({ id: 4, name: '元老', color: '#b45309' })
    const wrapper = open()
    await flushPromises()
    await wrapper.get('input[maxlength]').setValue('元老')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.saveTag).toHaveBeenCalledWith(null, '元老', '#b45309')
    await wrapper.findAll('button').find(button => button.text() === 'admin.userTags.addSelected')!.trigger('click')
    await flushPromises()
    expect(api.setTagMembers).toHaveBeenCalledWith(4, [1, 3], 'add')
    await wrapper.findAll('button').find(button => button.text() === 'admin.userTags.removeSelected')!.trigger('click')
    await flushPromises()
    expect(api.setTagMembers).toHaveBeenCalledWith(4, [1, 3], 'remove')
  })

  it('deletes only after confirmation and allows creation again', async () => {
    const wrapper = open()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'common.delete')!.trigger('click')
    expect(api.deleteTag).not.toHaveBeenCalled()
    wrapper.getComponent(ConfirmDialog).vm.$emit('confirm')
    await flushPromises()
    expect(api.deleteTag).toHaveBeenCalledWith(4)
    expect(wrapper.findAll('option')).toHaveLength(1)
    expect(wrapper.emitted('updated')?.at(-1)).toEqual([[]])
  })
})
