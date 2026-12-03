import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import IntelligenceRounds from '../IntelligenceRounds.vue'
import zh from '@/i18n/locales/zh/channelMonitorV2'
import common from '@/i18n/locales/zh/common'
import * as api from '@/api/intelligence'

vi.mock('@/api/intelligence', () => ({
  intelligenceRounds: vi.fn(),
  intelligenceRound: vi.fn(),
}))

const round: api.IntelligenceRound = {
  id: '9',
  started_at: '2026-10-25T12:00:00Z',
  finished_at: '2026-10-25T12:01:00Z',
  state: 'pass',
}
const newer: api.IntelligenceRound = {
  ...round,
  id: '10',
  started_at: '2026-10-26T12:00:00Z',
  finished_at: '2026-10-26T12:01:00Z',
}
const sample: api.IntelligenceSample = {
  model: 'm1',
  effort: 'high',
  verdict: 'pass',
  checks: [{ key: 'candy', status: 'pass', detail: '21' }],
  artwork_status: 'default',
  output_html: '<svg><title>First pelican</title></svg>',
}
const group: api.IntelligenceGroup = { id: 7, name: 'Pro', models: ['m1', 'm2'] }
const rowSelector = '[data-testid=intelligence-round-row]'
const sampleSelector = '[data-testid=intelligence-sample]'
const onIntersect = new Map<Element, () => void>()
const scrolledRows: Element[] = []

function render() {
  return mount(IntelligenceRounds, {
    props: { group },
    attachTo: document.body,
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false, messages: { zh: { ...zh, ...common } } })],
    },
  })
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(api.intelligenceRounds).mockResolvedValue([round])
  vi.mocked(api.intelligenceRound).mockResolvedValue({ samples: [sample] })
  onIntersect.clear()
  scrolledRows.length = 0
  vi.stubGlobal('IntersectionObserver', class {
    constructor(private callback: IntersectionObserverCallback) {}
    observe(target: Element) {
      onIntersect.set(target, () => this.callback([{ isIntersecting: true, target }] as IntersectionObserverEntry[], this as unknown as IntersectionObserver))
    }
    unobserve(target: Element) { onIntersect.delete(target) }
    disconnect() {}
  })
  HTMLElement.prototype.scrollIntoView = function () { scrolledRows.push(this) }
  HTMLDialogElement.prototype.showModal = function () { this.open = true }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event('close'))
  }
})
afterEach(() => {
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

describe('intelligence history', () => {
  it.each([
    ['pass', 'health-score10', '全部模型达标'],
    ['partial', 'health-score6', '部分模型达标'],
    ['degraded', 'health-critical', '全部模型未达标'],
    ['unknown', 'health-unknown', '暂无法判定'],
  ] as const)('announces the %s round state without an account breakdown', async (state, color, label) => {
    vi.mocked(api.intelligenceRounds).mockResolvedValue([{ ...round, state }])
    const wrapper = render()
    await flushPromises()
    const cell = wrapper.get('.round-cell')
    expect(cell.get('.monitor-status-mark').classes()).toContain(color)
    expect(cell.attributes('aria-label')).toContain(label)
    expect(cell.attributes('aria-label')).not.toContain('账号')
  })

  it.each([0, 1, 20, 24])('renders twenty slots with the latest real rounds on the right (%i received)', async (count) => {
    const rows = Array.from({ length: count }, (_, i) => ({ ...round, id: String(i + 1) }))
    vi.mocked(api.intelligenceRounds).mockResolvedValue(rows)
    const wrapper = render()
    await flushPromises()
    const strip = wrapper.get('.monitor-status-strip')
    expect(strip.element.children).toHaveLength(20)
    expect(strip.findAll(':scope > span[aria-hidden="true"]')).toHaveLength(Math.max(20 - count, 0))
    const buttons = strip.findAll('button')
    expect(buttons).toHaveLength(Math.min(count, 20))
    if (buttons.length) {
      expect(strip.element.lastElementChild).toBe(buttons[buttons.length - 1].element)
      await buttons[0].trigger('click')
      await flushPromises()
      expect(api.intelligenceRound).toHaveBeenCalledTimes(1)
      expect(api.intelligenceRound).toHaveBeenCalledWith(7, rows.slice(-20)[0].id, undefined, expect.any(AbortSignal))
    }
  })

  it('shows newest-first rows with their own times and only loads artwork as rows enter view', async () => {
    vi.mocked(api.intelligenceRounds).mockResolvedValue([round, newer])
    const wrapper = render()
    await flushPromises()
    expect(wrapper.find('dialog').exists()).toBe(false)
    expect(api.intelligenceRound).not.toHaveBeenCalled()
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    await flushPromises()
    const dialog = wrapper.get('dialog')
    expect(dialog.attributes('open')).toBeDefined()
    const rows = dialog.findAll(rowSelector)
    expect(rows.map(row => row.get('time').attributes('datetime'))).toEqual([newer.started_at, round.started_at])
    for (const row of rows) expect(row.get('time').text()).toBeTruthy()
    expect(dialog.find('select').exists()).toBe(false)
    expect(dialog.text()).not.toContain('账号')
    expect(api.intelligenceRound).toHaveBeenCalledTimes(1)
    expect(api.intelligenceRound).toHaveBeenCalledWith(7, newer.id, undefined, expect.any(AbortSignal))
    expect(rows[1].find('iframe').exists()).toBe(false)
    onIntersect.get(rows[1].element)!()
    await flushPromises()
    expect(api.intelligenceRound).toHaveBeenCalledTimes(2)
    expect(api.intelligenceRound).toHaveBeenLastCalledWith(7, round.id, undefined, expect.any(AbortSignal))
    expect(rows[1].get('iframe').attributes('srcdoc')).toContain('First pelican')
  })

  it('opens the round that was clicked in the history strip and cancels its request when closed', async () => {
    vi.mocked(api.intelligenceRounds).mockResolvedValue([round, newer])
    let finish!: (value: { samples: api.IntelligenceSample[] }) => void
    vi.mocked(api.intelligenceRound).mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = render()
    await flushPromises()
    await wrapper.get('.round-cell').trigger('click')
    await flushPromises()
    expect(scrolledRows).toContain(wrapper.get('[data-round-id="9"]').element)
    expect(api.intelligenceRound).toHaveBeenCalledTimes(1)
    const signal = vi.mocked(api.intelligenceRound).mock.calls[0][3]
    await wrapper.get('dialog button').trigger('click')
    await flushPromises()
    expect(signal?.aborted).toBe(true)
    finish({ samples: [sample] })
    await flushPromises()
    expect(wrapper.find('dialog').exists()).toBe(false)
  })

  it('previews both pelicans for the same test in adjacent columns with their model labels', async () => {
    vi.mocked(api.intelligenceRound).mockResolvedValue({ samples: [sample, {
      ...sample, model: 'm2', output_html: '<svg><title>Second pelican</title></svg>',
    }] })
    const wrapper = render()
    await flushPromises()
    await wrapper.get('.round-cell').trigger('click')
    await flushPromises()
    const grid = wrapper.get('[data-testid=intelligence-artworks]')
    expect(grid.classes()).toContain('sm:grid-cols-2')
    const cards = grid.findAll(sampleSelector)
    expect(cards).toHaveLength(2)
    for (const [index, title] of ['First pelican', 'Second pelican'].entries()) {
      expect(cards[index].text()).toContain(group.models[index])
      const frame = cards[index].get('iframe')
      expect(frame.attributes('sandbox')).toBe('allow-scripts')
      expect(frame.attributes('srcdoc')).toContain(title)
    }
    expect(wrapper.findAll(rowSelector)).toHaveLength(1)
  })

  it('keeps the test time when a completed round has no passing artwork', async () => {
    vi.mocked(api.intelligenceRounds).mockResolvedValue([{ ...round, state: 'degraded' }])
    vi.mocked(api.intelligenceRound).mockResolvedValue({ samples: [] })
    const wrapper = render()
    await flushPromises()
    await wrapper.get('.round-cell').trigger('click')
    await flushPromises()
    const row = wrapper.get(rowSelector)
    expect(row.get('time').attributes('datetime')).toBe(round.started_at)
    expect(row.text()).toContain('本轮暂无通过的检测样本')
    expect(row.find(sampleSelector).exists()).toBe(false)
    expect(row.find('iframe').exists()).toBe(false)
  })

  it.each([false, true])('preserves the recorded checks for a passing artwork (historical: %s)', async historical => {
    const checks: api.IntelligenceSample['checks'] = [
      { key: 'candy', status: 'pass', detail: '21' },
      { key: 'rate_limit', status: 'pass', detail: '0/3' },
    ]
    if (historical) checks.unshift(
      { key: 'fingerprint', status: 'pass', detail: '' },
      { key: 'codex_state', status: 'pass', detail: '' },
    )
    vi.mocked(api.intelligenceRound).mockResolvedValue({
      samples: [{ ...sample, checks }],
    })
    const wrapper = render()
    await flushPromises()
    await wrapper.get('.round-cell').trigger('click')
    await flushPromises()
    const dialog = wrapper.get('dialog')
    expect(dialog.findAll(sampleSelector)).toHaveLength(1)
    expect(dialog.get('iframe').attributes('srcdoc')).toContain('First pelican')
    expect(dialog.findAll('dt').map(label => label.text())).toEqual(historical
      ? ['行为指纹', 'Codex 状态探针', '糖果题', '连续三轮 HTTP 429']
      : ['糖果题', '连续三轮 HTTP 429'])
  })

  it('discards the previous model filter response when it arrives after a newer one', async () => {
    const wrapper = render()
    await flushPromises()
    let resolve!: (rows: api.IntelligenceRound[]) => void
    vi.mocked(api.intelligenceRounds)
      .mockImplementationOnce(() => new Promise(done => { resolve = done }))
      .mockResolvedValueOnce([])
    await wrapper.setProps({ model: 'm1' })
    await wrapper.setProps({ model: 'm2' })
    await flushPromises()
    resolve([round])
    await flushPromises()
    expect(wrapper.find('.round-cell').exists()).toBe(false)
    expect(wrapper.text()).toContain('暂无已完成')
    expect(api.intelligenceRounds).toHaveBeenLastCalledWith(7, 'm2', expect.any(AbortSignal))
  })

  it('refreshes the open row and ignores artwork from a superseded request', async () => {
    let finish!: (value: { samples: api.IntelligenceSample[] }) => void
    vi.mocked(api.intelligenceRound).mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = render()
    await wrapper.setProps({ model: 'm1' })
    await flushPromises()
    await wrapper.get('.round-cell').trigger('click')
    await flushPromises()
    const firstSignal = vi.mocked(api.intelligenceRound).mock.calls[0][3]
    await wrapper.setProps({ refreshKey: 1 })
    await flushPromises()
    expect(firstSignal?.aborted).toBe(true)
    expect(api.intelligenceRound).toHaveBeenLastCalledWith(7, round.id, 'm1', expect.any(AbortSignal))
    finish({ samples: [{ ...sample, output_html: '<svg><title>Stale pelican</title></svg>' }] })
    await flushPromises()
    const preview = wrapper.get('dialog iframe').attributes('srcdoc')
    expect(preview).toContain('First pelican')
    expect(preview).not.toContain('Stale pelican')
  })
})
