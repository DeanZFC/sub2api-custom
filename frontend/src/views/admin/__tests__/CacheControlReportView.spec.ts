import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import type { CacheControlReport } from '@/api/admin/usage'
import zh from '@/i18n/locales/zh'
import Select from '@/components/common/Select.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import CacheControlReportView from '../CacheControlReportView.vue'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ apiClient: { get } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn() }) }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('vue-chartjs', () => ({
  Bar: { name: 'Bar', props: ['data'], template: '<div />' }
}))

const summary = {
  cap_requests: 3, cap_tokens: 2200, cap_amount: 1,
  floor_requests: 5, floor_tokens: 2000, floor_amount: 1.00000001,
  net_amount: -0.00000001, estimated_requests: 2, unpriced_requests: 1
}
const report: CacheControlReport = {
  summary, days: [{ ...summary, key: '2026-03-10' }],
  channels: [{ ...summary, key: '0' }], groups: [{ ...summary, key: '41', name: 'OpenAI' }],
  models: [{ ...summary, key: 'gpt-5.1' }]
}

async function openReport() {
  const wrapper = mount(CacheControlReportView, {
    global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })] }
  })
  await flushPromises()
  return wrapper
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 2, 10, 12))
  get.mockReset().mockResolvedValue({ data: report })
})
afterEach(() => { vi.useRealTimers() })

describe('Cache control report', () => {
  it('distinguishes credits, charges and signed net, and switches dimensions locally', async () => {
    const w = await openReport()
    expect(get).toHaveBeenCalledWith('/admin/usage/cache-control', expect.objectContaining({
      params: expect.objectContaining({ start_date: '2026-03-04', end_date: '2026-03-10', exact_only: false })
    }))
    expect(w.get('[data-amount=net]').text()).toBe('-$0.00000001')
    expect(w.get('[data-amount=cap]').text()).toBe('$1.00')
    expect(w.get('[data-amount=floor]').text()).toBe('$1.00000001')
    expect(w.text()).toContain('5 笔精确 · 2 笔可估算 · 1 笔缺少单价')
    expect(w.text()).toContain('金额含估算')
    for (const [tab, expected] of [['channels', '未分配'], ['groups', 'OpenAI · #41'], ['models', 'gpt-5.1']]) {
      await w.get('[data-dimension=' + tab + ']').trigger('click')
      expect(w.get('tbody th').text()).toBe(expected)
    }
    await w.findAll('button').find(b => b.text() === 'Token')!.trigger('click')
    expect(w.getComponent({ name: 'Bar' }).props('data').datasets[0].data[0].y).toBe(2200)
    expect(get).toHaveBeenCalledTimes(1)
  })

  it('preserves zero filter IDs and distinguishes missing amounts from an exact zero', async () => {
    const w = await openReport()
    const select = (id: string) => w.findAllComponents(Select).find(c => c.props('id') === id)!
    select('channel_id').vm.$emit('update:modelValue', 0)
    select('group_id').vm.$emit('update:modelValue', 41)
    select('model').vm.$emit('update:modelValue', 'gpt-5.1')
    select('cache-billing').vm.$emit('update:modelValue', 0)
    await flushPromises()
    const exact = { ...summary, cap_amount: 0, floor_amount: null, net_amount: 0 }
    get.mockResolvedValueOnce({ data: { ...report, summary: exact, days: [{ ...exact, key: '2026-03-10' }] } })
    await w.get('input[type=checkbox]').setValue(true)
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toMatchObject({
      channel_id: 0, group_id: 41, model: 'gpt-5.1', billing_type: 0, exact_only: true
    })
    expect(w.get('[data-amount=floor]').text()).toBe('—')
    expect(w.get('[data-amount=cap]').text()).toBe('$0.00')
    expect(w.text()).not.toContain('金额含估算')
    expect(w.text()).toContain('部分金额未计入')
  })

  it('keeps token totals visible when no historical amounts are available', async () => {
    const missing = {
      ...summary, cap_amount: null, floor_amount: null, net_amount: null,
      estimated_requests: 0, unpriced_requests: 8
    }
    get.mockResolvedValueOnce({ data: { ...report, summary: missing, days: [{ ...missing, key: '2026-03-10' }] } })
    const w = await openReport()
    expect(w.get('[data-amount=net]').text()).toBe('—')
    expect(w.text()).toContain('当前仅可统计次数和 Token')
    expect(w.getComponent({ name: 'Bar' }).props('data').datasets[1].data[0].y).toBe(2000)
  })

  it('cancels superseded queries, clears stale amounts and allows retry', async () => {
    const w = await openReport()
    let complete!: (result: { data: CacheControlReport }) => void
    get.mockReturnValueOnce(new Promise(resolve => { complete = resolve }))
    const picker = w.getComponent(DateRangePicker)
    picker.vm.$emit('change', { startDate: '2026-03-08', endDate: '2026-03-10' })
    await flushPromises()
    const pending = get.mock.lastCall?.[1]
    get.mockResolvedValueOnce({ data: { ...report, days: [] } })
    picker.vm.$emit('change', { startDate: '2026-03-10', endDate: '2026-03-10' })
    await flushPromises()
    expect(pending.signal.aborted).toBe(true)
    complete({ data: report })
    await flushPromises()
    expect(w.text()).toContain('没有缓存封顶或补偿记录')
    expect(w.find('table').exists()).toBe(false)
    get.mockRejectedValueOnce(new Error('offline'))
    await w.findAll('button').find(b => b.text() === '刷新')!.trigger('click')
    await flushPromises()
    expect(w.get('[role=alert]').text()).toContain('加载失败')
    await w.get('[role=alert] button').trigger('click')
    await flushPromises()
    expect(w.find('table').exists()).toBe(true)
  })
})
