import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh/channelMonitorV2'
import common from '@/i18n/locales/zh/common'
import IntelligenceWorkflowPanel from '../IntelligenceWorkflowPanel.vue'

const api = vi.hoisted(() => ({ get: vi.fn(), set: vi.fn() }))
vi.mock('@/api/admin/intelligence', () => ({
  getIntelligenceWorkflow: api.get,
  setIntelligenceWorkflow: api.set,
}))
const base = {
  revision: 'r1',
  questions: [
    { id: 'candy', name: '糖果数字测试', kind: 'number', prompt: '糖果题', answer: 21, enabled: true },
    { id: 'pelican', name: '鹈鹕动画测试', kind: 'html', prompt: '鹈鹕题', enabled: true },
  ],
}
function render() {
  return mount(IntelligenceWorkflowPanel, {
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false, messages: { zh: { ...zh, ...common } } })],
      stubs: { Icon: true, BaseDialog: true },
    },
  })
}
beforeEach(() => {
  vi.resetAllMocks()
  api.get.mockResolvedValue(structuredClone(base))
  api.set.mockImplementation(async value => ({ ...value, revision: 'r2' }))
})

describe('intelligence workflow panel', () => {
  it('offers both built-ins on a legacy workflow without changing its active steps until selected', async () => {
    const wrapper = render()
    await flushPromises()
    const save = wrapper.get('[data-save-workflow]')
    expect(save.attributes('disabled')).toBeDefined()
    expect(wrapper.findAll('ol li').map(item => item.attributes('data-question'))).toEqual(['candy', 'fingerprint', 'capability', 'pelican'])
    expect(wrapper.get('footer p').text()).toBe('糖果数字测试 → 鹈鹕动画测试')
    for (const kind of ['fingerprint', 'capability']) {
      const checkbox = wrapper.get<HTMLInputElement>(`[data-question="${kind}"] input`)
      expect(checkbox.element.checked).toBe(false)
      await checkbox.setValue(true)
    }
    expect(wrapper.get('footer p').text()).toBe('糖果数字测试 → 模型行为指纹 → 随机能力检测 → 鹈鹕动画测试')
    expect(wrapper.text()).toContain('最多重试 3 次')
    expect(save.attributes('disabled')).toBeUndefined()
    await save.trigger('click')
    await flushPromises()
    expect(api.set).toHaveBeenCalledOnce()
    expect(api.set).toHaveBeenCalledWith({
      revision: 'r1',
      questions: [
        base.questions[0],
        { id: 'fingerprint', kind: 'fingerprint', name: '模型行为指纹', prompt: '', enabled: true },
        { id: 'capability', kind: 'capability', name: '随机能力检测', prompt: '', enabled: true },
        base.questions[1],
      ],
    })
    expect(save.attributes('disabled')).toBeDefined()
    expect(wrapper.get('[role=status]').text()).toBe('全站流程已保存')
    wrapper.unmount()
  })

  it('shows built-in steps in the configured order and allows moving them', async () => {
    api.get.mockResolvedValue({
      revision: 'r1',
      questions: [
        ...base.questions.slice(0, 1),
        { id: 'fingerprint', name: '模型行为指纹', kind: 'fingerprint', prompt: '', enabled: true },
        { id: 'capability', name: '随机能力检测', kind: 'capability', prompt: '', enabled: true },
        ...base.questions.slice(1),
      ],
    })
    const wrapper = render()
    await flushPromises()
    const items = wrapper.findAll('ol li')
    expect(items.map(item => item.attributes('data-question'))).toEqual(['candy', 'fingerprint', 'capability', 'pelican'])
    expect(items[1].findAll('button')).toHaveLength(2)
    await items[1].findAll('button')[1].trigger('click')
    expect(wrapper.findAll('ol li').map(item => item.attributes('data-question'))).toEqual(['candy', 'capability', 'fingerprint', 'pelican'])
    wrapper.unmount()
  })
})
