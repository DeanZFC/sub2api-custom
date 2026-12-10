import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AdminGroup } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import GroupRateMultipliersModal from '../GroupRateMultipliersModal.vue'
import GroupTagRatesPanel from '../GroupTagRatesPanel.vue'

const api = vi.hoisted(() => ({
  listTags: vi.fn(), setTagRate: vi.fn(), getGroupRateMultipliers: vi.fn(), batchSetGroupRateMultipliers: vi.fn(),
  showError: vi.fn(), showSuccess: vi.fn(),
}))
vi.mock('@/api/admin', () => ({ adminAPI: { groups: api } }))
vi.mock('@/api/admin/userTags', () => api)
vi.mock('@/stores/app', () => ({ useAppStore: () => api }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
const group = (id: number) => ({ id, name: 'GPT', platform: 'openai', rate_multiplier: 1 } as AdminGroup)
beforeEach(() => {
  vi.resetAllMocks()
  api.listTags.mockImplementation(async () => [
    { id: 4, name: '元老', members: 2, color: '#114411', rates: { 8: 0.75 } },
    { id: 3, name: 'VIP', members: 0, color: '#880000', rates: { 6: 2 } },
  ])
  api.getGroupRateMultipliers.mockResolvedValue([])
})

async function open() {
  const wrapper = mount(GroupRateMultipliersModal, {
    props: { group: group(6), show: true },
    global: { stubs: {
      BaseDialog: { template: '<div><slot /></div>' },
      Icon: true, PlatformIcon: true, Pagination: true, Teleport: true,
    } },
  })
  await flushPromises()
  return wrapper
}

const pickVeteran = async (panel: DOMWrapper<Element> | ReturnType<typeof mount>) => {
  await panel.get('.select-trigger').trigger('click')
  await panel.get('.select-search-input').setValue('元')
  expect(panel.findAll('[role="option"]').map(item => item.text())).toEqual(['元老'])
  await panel.get('[role="option"]').trigger('click')
}

describe('group tag rates', () => {
  it('searches, adds, edits and removes the selected tag rule within the group dialog', async () => {
    const wrapper = await open()
    const panel = wrapper.getComponent(GroupTagRatesPanel)
    expect(wrapper.text()).toContain('admin.groups.addUserRate')
    expect(panel.get('li').text()).toContain('VIP')
    await pickVeteran(panel)
    const rate = panel.get('input[type="number"]')
    await rate.setValue('0.12345')
    expect(panel.get('[type="submit"]').attributes('disabled')).toBeDefined()
    await rate.setValue('0.8')
    await panel.get('form').trigger('submit')
    await flushPromises()
    expect(api.setTagRate).toHaveBeenLastCalledWith(4, 6, 0.8)
    const row = panel.findAll('li').find(item => item.text().includes('元老'))!
    expect(row.text()).toContain('0.8×')
    await row.get('button').trigger('click')
    expect((rate.element as HTMLInputElement).value).toBe('0.8')
    await rate.setValue('0.5555')
    await panel.get('form').trigger('submit')
    await flushPromises()
    expect(api.setTagRate).toHaveBeenLastCalledWith(4, 6, 0.5555)
    await row.findAll('button')[1].trigger('click')
    await flushPromises()
    expect(api.setTagRate).toHaveBeenLastCalledWith(4, 6, null)
    expect(panel.findAll('li').map(item => item.text())).toHaveLength(1)
    expect(api.batchSetGroupRateMultipliers).not.toHaveBeenCalled()
  })

  it('keeps the draft on a failed save and does not reuse it after switching groups', async () => {
    const wrapper = await open()
    const panel = wrapper.getComponent(GroupTagRatesPanel)
    await pickVeteran(panel)
    await panel.get('input[type="number"]').setValue('0.7')
    api.setTagRate.mockRejectedValueOnce({ message: 'offline' })
    await panel.get('form').trigger('submit')
    await flushPromises()
    expect(api.showError).toHaveBeenCalledWith('offline')
    expect(panel.findAll('li')).toHaveLength(1)
    expect(panel.get('[type="submit"]').attributes('disabled')).toBeUndefined()
    let finish!: () => void
    api.setTagRate.mockReturnValueOnce(new Promise<void>(resolve => { finish = resolve }))
    await panel.get('form').trigger('submit')
    expect(panel.get('[type="submit"]').attributes('disabled')).toBeDefined()
    await wrapper.setProps({ group: group(8) })
    await flushPromises()
    finish()
    await flushPromises()
    expect(api.setTagRate).toHaveBeenLastCalledWith(4, 6, 0.7)
    expect(wrapper.getComponent(GroupTagRatesPanel).get('li').text()).toContain('0.75×')
    expect(api.showSuccess).not.toHaveBeenCalled()
    expect(wrapper.emitted('close')).toBeUndefined()
  })

  it('keeps personal edits when switching tag drafts and asks once before closing', async () => {
    api.getGroupRateMultipliers.mockResolvedValue([{ user_id: 42, rate_multiplier: 0.9 }])
    const wrapper = await open()
    const personal = wrapper.get<HTMLInputElement>('tbody input[type="number"]')
    await personal.setValue('0.65')
    const panel = wrapper.getComponent(GroupTagRatesPanel)
    await pickVeteran(panel)
    expect(wrapper.findComponent(ConfirmDialog).exists()).toBe(false)
    const tagRate = panel.get<HTMLInputElement>('input[type="number"]')
    await tagRate.setValue('0.8')
    await panel.get('li button').trigger('click')
    wrapper.getComponent(ConfirmDialog).vm.$emit('cancel')
    await flushPromises()
    expect(tagRate.element.value).toBe('0.8')
    await panel.get('li button').trigger('click')
    wrapper.getComponent(ConfirmDialog).vm.$emit('confirm')
    await flushPromises()
    expect(tagRate.element.value).toBe('2')
    expect(personal.element.value).toBe('0.65')
    await tagRate.setValue('1.5')
    const closeButton = wrapper.findAll('button').find(button => button.text() === 'common.close')!
    await closeButton.trigger('click')
    wrapper.getComponent(ConfirmDialog).vm.$emit('cancel')
    await flushPromises()
    expect(wrapper.emitted('close')).toBeUndefined()
    expect(tagRate.element.value).toBe('1.5')
    wrapper.getComponent(BaseDialog).vm.$emit('close')
    await flushPromises()
    expect(wrapper.findAllComponents(ConfirmDialog)).toHaveLength(1)
    wrapper.getComponent(ConfirmDialog).vm.$emit('confirm')
    await flushPromises()
    expect(wrapper.emitted('close')).toHaveLength(1)
    expect(api.setTagRate).not.toHaveBeenCalled()
    expect(api.batchSetGroupRateMultipliers).not.toHaveBeenCalled()
  })

  it('commits personal changes while retaining a separate unsaved tag draft', async () => {
    api.getGroupRateMultipliers.mockResolvedValue([{ user_id: 42, rate_multiplier: 0.9 }])
    const wrapper = await open()
    await wrapper.get('tbody input[type="number"]').setValue('0.65')
    const panel = wrapper.getComponent(GroupTagRatesPanel)
    await pickVeteran(panel)
    const tagRate = panel.get<HTMLInputElement>('input[type="number"]')
    await tagRate.setValue('0.8')
    const footerSave = wrapper.findAll('button').find(button => button.text() === 'common.save')!
    await footerSave.trigger('click')
    await flushPromises()
    expect(api.batchSetGroupRateMultipliers).toHaveBeenCalledWith(6, [{ user_id: 42, rate_multiplier: 0.65 }])
    expect(api.setTagRate).not.toHaveBeenCalled()
    expect(wrapper.emitted('success')).toHaveLength(1)
    expect(wrapper.emitted('close')).toBeUndefined()
    expect(wrapper.text()).not.toContain('admin.groups.unsavedChanges')
    expect(tagRate.element.value).toBe('0.8')
    await panel.get('form').trigger('submit')
    await flushPromises()
    expect(api.setTagRate).toHaveBeenCalledWith(4, 6, 0.8)
    wrapper.getComponent(BaseDialog).vm.$emit('close')
    expect(wrapper.emitted('close')).toHaveLength(1)
  })
})
