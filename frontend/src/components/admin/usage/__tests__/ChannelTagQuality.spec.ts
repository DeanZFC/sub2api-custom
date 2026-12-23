import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import type { ChannelTagQualityReport, ChannelTagQualityRow } from '@/api/admin/usage'
import en from '@/i18n/locales/en'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import ChannelTagQuality from '../ChannelTagQuality.vue'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ apiClient: { get } }))
vi.mock('vue-chartjs', () => ({
  Line: { name: 'Line', props: ['data', 'options'], template: '<div class="line" />' },
}))

const row: ChannelTagQualityRow = {
  channel_tag_id: 8, account_count: 4, graded: 5, passed: 4, perfect: 3,
  matched_graded: 2, matched_passed: 1, matched_perfect: 0, matched_batches: 1,
  fingerprint_decided: 3, fingerprint_deviated: 1, requests: 10, failed_requests: 1,
}
const untagged = { ...row, channel_tag_id: 0, matched_graded: 0, matched_passed: 0, matched_batches: 0 }
const report: ChannelTagQualityReport = {
  models: ['gpt-a', 'gpt-b'], items: [untagged, row], unattributed: 7,
  trend: [
    { ...row, day: '2026-03-10' },
    { ...row, day: '2026-03-08', matched_graded: 0, matched_passed: 0 },
    { ...row, day: '2026-03-07', matched_passed: 2 },
    { ...untagged, day: '2026-03-10', failed_requests: 3 },
  ],
}
const endpoint = '/admin/usage/channel-tag-quality'
const params = { start_date: '2026-03-04', end_date: '2026-03-10', timezone: Intl.DateTimeFormat().resolvedOptions().timeZone }
const tags = new Map([
  [0, { name: 'Untagged', color: '#aaa' }],
  [8, { name: 'Relay (deleted #8)', color: '#077' }],
])
async function open() {
  const w = mount(ChannelTagQuality, {
    props: { tags },
    global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } })], stubs: { Icon: true } },
  })
  await flushPromises()
  return w
}
enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 2, 10, 12))
  get.mockReset().mockResolvedValue({ data: report })
})
afterEach(() => { vi.useRealTimers() })

describe('ChannelTagQuality', () => {
  it('uses local days and filters by public model without silently broadening empty results', async () => {
    const w = await open()
    expect(get).toHaveBeenCalledWith(endpoint, { params, signal: expect.any(AbortSignal) })
    await w.get('[data-quality-model]').setValue('gpt-b')
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toEqual({ ...params, model: 'gpt-b' })
    const picker = w.getComponent(DateRangePicker)
    await picker.get('.date-picker-trigger').trigger('click')
    const presets = picker.findAll('.date-picker-preset')
    expect(presets).toHaveLength(3)
    expect(presets[1].classes()).toContain('date-picker-preset-active')
    get.mockResolvedValueOnce({ data: { models: ['gpt-a'], items: [], unattributed: 2 } })
    await presets[0].trigger('click')
    await picker.get('.date-picker-apply').trigger('click')
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(3)
    expect(get.mock.lastCall?.[1].params).toEqual({ ...params, start_date: params.end_date, model: 'gpt-b' })
    expect(w.get<HTMLSelectElement>('[data-quality-model]').element.value).toBe('gpt-b')
    expect(w.text()).toContain('No diagnostic data')
    expect(w.text()).toContain('Excluded 2 checks')
    expect(w.find('table').exists()).toBe(false)
  })

  it('uses matched samples for the two capability rates only and keeps missing trend dates as gaps', async () => {
    const w = await open()
    const [first, second] = w.findAll('tbody tr')
    expect(first.text()).toContain('Untagged')
    expect(first.get('[data-rate=passed]').text()).toBe('—')
    expect(second.text()).toContain('Relay (deleted #8)')
    expect(second.text()).toContain('Shared batches (1)')
    const rates = () => second.findAll('[data-rate]').map(cell => cell.text())
    expect(rates()).toEqual(['50.0%*1/2', '0.0%*0/2', '33.3%1/3', '10.0%1/10'])
    const chart = () => w.getComponent({ name: 'Line' }).props('data').datasets[0]
    expect(chart().data.map((point: { y: number }) => point.y)).toEqual([100, 50])
    expect(chart().data[1].x - chart().data[0].x).toBe(3)
    expect(chart().spanGaps).toBe(1)
    const tooltip = w.getComponent({ name: 'Line' }).props('options').plugins.tooltip.callbacks
    expect(tooltip.label({ dataIndex: 1 })).toContain('50.0% (1/2)')
    expect(tooltip.afterLabel({ dataIndex: 1 })).toContain('Fewer than 3')
    await w.get('[data-quality-scope=all]').trigger('click')
    expect(rates()).toEqual(['80.0%4/5', '60.0%3/5', '33.3%1/3', '10.0%1/10'])
    expect(chart().data).toHaveLength(3)
    await w.get('[data-trend-metric]').setValue('failure')
    await w.get('[data-trend-tag]').setValue('0')
    expect(chart().data).toEqual([{ x: expect.any(Number), y: 30 }])
    expect(get).toHaveBeenCalledTimes(1)
  })

  it('falls back to all graded samples when no batches qualify and respects manual selection', async () => {
    get.mockResolvedValue({ data: { ...report, items: [untagged] } })
    const w = await open()
    expect(w.text()).toContain('Showing all samples')
    expect(w.get('[data-rate=passed]').text()).toContain('4/5')
    await w.get('[data-quality-scope=matched]').trigger('click')
    expect(w.text()).not.toContain('Showing all samples')
    expect(w.get('[data-rate=passed]').text()).toBe('—')
    expect(w.text()).toContain('No shared batches for this channel')
    expect(w.find('.line').exists()).toBe(false)
  })

  it('retries failed loads and drill-downs, including channel ID zero and the selected model', async () => {
    get.mockRejectedValueOnce(new Error('offline'))
    const w = await open()
    expect(w.get('[role=alert]').text()).toContain('Could not load')
    await w.findAll('button').find(button => button.text() === 'Retry')!.trigger('click')
    await flushPromises()
    await w.get('[data-quality-model]').setValue('gpt-a')
    await flushPromises()
    get.mockRejectedValueOnce(new Error('network'))
    await w.get('[data-quality-tag="0"]').trigger('click')
    await flushPromises()
    get.mockResolvedValueOnce({ data: { items: [{ ...untagged, account_id: 3, account_name: 'Account C' }] } })
    await w.get('td[colspan] button').trigger('click')
    await flushPromises()
    expect(get.mock.lastCall?.[1].params).toEqual({ ...params, model: 'gpt-a', channel_tag_id: 0, breakdown: 'accounts' })
    expect(w.text()).toContain('Account C')
    await w.get('[data-quality-tag="0"]').trigger('click')
    expect(w.text()).not.toContain('Account C')
  })

  it('ignores stale account and model responses even if the transport completes after cancellation', async () => {
    const w = await open()
    let finishAccount!: (data: unknown) => void
    let finishReport!: (data: unknown) => void
    get.mockImplementationOnce(() => new Promise(resolve => { finishAccount = resolve }))
    await w.get('[data-quality-tag="8"]').trigger('click')
    const accountRequest = get.mock.lastCall?.[1]
    get.mockImplementationOnce(() => new Promise(resolve => { finishReport = resolve }))
    await w.get('[data-quality-model]').setValue('gpt-a')
    const firstRequest = get.mock.lastCall?.[1]
    await w.get('[data-quality-model]').setValue('gpt-b')
    await flushPromises()
    expect(accountRequest.signal.aborted).toBe(true)
    expect(firstRequest.signal.aborted).toBe(true)
    finishReport({ data: { ...report, items: [] } })
    finishAccount({ data: { items: [{ ...row, account_id: 9, account_name: 'Stale' }] } })
    await flushPromises()
    expect(w.get('tbody').text()).not.toContain('Stale')
    expect(w.get('[data-quality-tag="8"]').attributes('aria-expanded')).toBe('false')
    expect(w.findAll('tbody tr')).toHaveLength(2)
  })
})
