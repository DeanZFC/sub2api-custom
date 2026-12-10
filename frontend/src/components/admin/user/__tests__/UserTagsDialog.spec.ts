import { mount, flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import UserTagsDialog from '../UserTagsDialog.vue'
import Select from '@/components/common/Select.vue'

const api = vi.hoisted(() => ({ listTags: vi.fn(), setTagMembers: vi.fn() }))
vi.mock('@/api/admin/userTags', () => api)
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const veteran = { id: 4, name: '元老', members: 2, rates: {}, color: '#b45309' }
const open = () => mount(UserTagsDialog, {
  props: { userIds: [1, 3], initialTagId: 4 },
  global: { stubs: { BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' }, RouterLink: true } }
})

beforeEach(() => {
  vi.resetAllMocks()
  api.listTags.mockResolvedValue([{ ...veteran, id: 2, name: 'A' }, veteran])
})

describe('User tag membership', () => {
  it.each(['add', 'remove'] as const)('applies %s to the selected tag and users', async action => {
    const wrapper = open()
    await flushPromises()
    expect(wrapper.getComponent(Select).props('modelValue')).toBe(4)
    await wrapper.findAll('button').find(button => button.text() === `admin.userTags.${action}Selected`)!.trigger('click')
    await flushPromises()
    expect(api.setTagMembers).toHaveBeenCalledWith(4, [1, 3], action)
    expect(wrapper.emitted('updated')).toHaveLength(1)
  })

  it('links to tag management when no tags exist', async () => {
    api.listTags.mockResolvedValue([])
    const wrapper = open()
    await flushPromises()
    expect(wrapper.getComponent({ name: 'RouterLink' }).props('to')).toEqual({ name: 'AdminUserTags' })
    expect(wrapper.findAll('button').every(button => button.attributes('disabled') !== undefined)).toBe(true)
  })
})
