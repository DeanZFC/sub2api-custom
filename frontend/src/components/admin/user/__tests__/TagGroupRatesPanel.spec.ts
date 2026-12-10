import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AdminGroup } from '@/types'
import TagGroupRatesPanel from '../TagGroupRatesPanel.vue'

const api = vi.hoisted(() => ({ setTagRate: vi.fn(), showError: vi.fn(), showSuccess: vi.fn() }))
vi.mock('@/api/admin/userTags', () => api)
vi.mock('@/stores/app', () => ({ useAppStore: () => api }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({
  t: (key: string, params?: { rate: number }) => params ? `${key} ${params.rate}` : key,
}) }))
enableAutoUnmount(afterEach)
beforeEach(() => vi.resetAllMocks())

function open() {
  const confirmDiscard = vi.fn().mockResolvedValue(false)
  const panel = mount(TagGroupRatesPanel, {
    props: {
      tag: { id: 4, name: '元老', members: 1, color: '#b45309', rates: { 6: 0.1532, 8: 0.99 } },
      groups: [{ id: 6, name: 'GPT-ProMax', rate_multiplier: 0.1678 }, { id: 8, name: 'GPT', rate_multiplier: 1 }] as AdminGroup[],
      disabled: false,
      confirmDiscard,
    },
    global: { stubs: { Icon: true, Teleport: true } },
  })
  return { panel, confirmDiscard }
}

describe('tag group rate drafts', () => {
  it('keeps an unsaved draft when switching or clearing a group is cancelled', async () => {
    const { panel, confirmDiscard } = open()
    const [first, second] = panel.findAll('li')
    expect(first.text()).toContain('0.1678')
    await first.get('button').trigger('click')
    await flushPromises()
    const input = panel.get<HTMLInputElement>('input[type="number"]')
    await input.setValue('0.1321')
    await second.get('button').trigger('click')
    await flushPromises()
    expect(confirmDiscard).toHaveBeenCalledTimes(1)
    expect(input.element.value).toBe('0.1321')
    expect(panel.emitted('dirty')?.at(-1)).toEqual([true])

    await panel.get('.select-clear').trigger('click')
    await flushPromises()
    expect(confirmDiscard).toHaveBeenCalledTimes(2)
    expect(input.element.value).toBe('0.1321')
    expect(api.setTagRate).not.toHaveBeenCalled()

    confirmDiscard.mockResolvedValueOnce(true)
    await second.get('button').trigger('click')
    await flushPromises()
    expect(input.element.value).toBe('0.99')
    expect(panel.emitted('dirty')?.at(-1)).toEqual([false])
  })

  it('guards removal of the currently edited rate and keeps the draft if the write fails', async () => {
    const { panel, confirmDiscard } = open()
    const row = panel.get('li')
    await row.get('button').trigger('click')
    await flushPromises()
    const input = panel.get<HTMLInputElement>('input[type="number"]')
    await input.setValue('')
    expect(panel.get('[type="submit"]').attributes('disabled')).toBeDefined()
    expect(panel.emitted('dirty')?.at(-1)).toEqual([true])
    const remove = row.findAll('button')[1]
    await remove.trigger('click')
    await flushPromises()
    expect(api.setTagRate).not.toHaveBeenCalled()

    api.setTagRate.mockRejectedValueOnce(new Error('offline'))
    confirmDiscard.mockResolvedValueOnce(true)
    await remove.trigger('click')
    await flushPromises()
    expect(api.setTagRate).toHaveBeenCalledWith(4, 6, null)
    expect(api.showError).toHaveBeenCalledWith('offline')
    expect(panel.emitted('saved')).toBeUndefined()
    expect(input.element.value).toBe('')
    expect(panel.emitted('dirty')?.at(-1)).toEqual([true])
    expect(panel.emitted('pending')).toEqual([[true], [false]])
  })
})
