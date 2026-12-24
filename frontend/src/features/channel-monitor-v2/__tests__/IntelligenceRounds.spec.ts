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
  intelligenceProbes: vi.fn(),
}))

const round: api.IntelligenceRound = {
  id: '9',
  started_at: '2026-10-25T12:00:00Z',
  finished_at: '2026-10-25T12:01:00Z',
  state: 'pass',
  types: [{ key: 'candy' }, { key: 'pelican' }],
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
const probeSample = {
  model: 'm1', status: 'pass', started_at: '2026-10-27T12:00:00Z', finished_at: '2026-10-27T12:00:10Z',
} as const
const fingerprint: api.IntelligenceProbe = {
  kind: 'fingerprint', day: '2026-10-27',
  samples: [{
    ...probeSample,
    fingerprint: {
      conclusion: 'match', used: 3, confidence: 0.91,
      sequences: [
        { expected: 180, parsed: 173, minimum: 150, accepted: true },
        { expected: 220, parsed: 216, minimum: 190, accepted: true },
        { expected: 260, parsed: 254, minimum: 230, accepted: true },
      ],
    },
  }],
}
const capability: api.IntelligenceProbe = {
  kind: 'capability', day: '2026-10-27',
  samples: [{
    ...probeSample,
    capability: { questions: [
      { family: 'candy', verdict: 'pass', prompt: '最初有多少颗糖？', expected: '48', answer: '48' },
      { family: 'state', verdict: 'fail', prompt: '求最后两个变量的差。', expected: '-16', answer: '27' },
      { family: 'instructions', verdict: 'pass', prompt: '按倒序给出筛选结果。', expected: '9,6,3', answer: '9,6,3' },
    ] },
  }],
}
const probeSelector = '[data-testid=intelligence-probe-sample]'
const rowSelector = '[data-testid=intelligence-round-row]'
const sampleSelector = '[data-testid=intelligence-sample]'
const onIntersect = new Map<Element, () => void>()

function render() {
  return mount(IntelligenceRounds, {
    props: { group },
    attachTo: document.body,
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false, messages: { zh: { ...zh, ...common } } })],
    },
  })
}

async function renderProbeHistory(probes: api.IntelligenceProbe[]) {
  vi.mocked(api.intelligenceRounds).mockResolvedValue([])
  vi.mocked(api.intelligenceProbes).mockResolvedValue(probes)
  const wrapper = render()
  await flushPromises()
  await wrapper.get('[data-testid=intelligence-details]').trigger('click')
  return wrapper
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(api.intelligenceRounds).mockResolvedValue([round])
  vi.mocked(api.intelligenceProbes).mockResolvedValue([])
  vi.mocked(api.intelligenceRound).mockResolvedValue({ samples: [sample] })
  onIntersect.clear()
  vi.stubGlobal('IntersectionObserver', class {
    constructor(private callback: IntersectionObserverCallback) {}
    observe(target: Element) {
      onIntersect.set(target, () => this.callback([{ isIntersecting: true, target }] as IntersectionObserverEntry[], this as unknown as IntersectionObserver))
    }
    unobserve(target: Element) { onIntersect.delete(target) }
    disconnect() {}
  })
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
    expect(dialog.get('header h3').text()).toBe(dialog.attributes('aria-label'))
    expect(dialog.get('header button').attributes('aria-label')).toBe('关闭')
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
    expect(wrapper.findAll(rowSelector).map(row => row.attributes('data-round-id'))).toEqual([round.id])
    expect(api.intelligenceRound).toHaveBeenCalledTimes(1)
    const signal = vi.mocked(api.intelligenceRound).mock.calls[0][3]
    await wrapper.get('dialog button').trigger('click')
    await flushPromises()
    expect(signal?.aborted).toBe(true)
    finish({ samples: [sample] })
    await flushPromises()
    expect(wrapper.find('dialog').exists()).toBe(false)
  })

  it('shows each same-day round newest first in both diagnostic tabs with one shared request', async () => {
    const morning = { ...round, started_at: '2026-10-27T09:00:00Z', finished_at: '2026-10-27T09:01:00Z' }
    const afternoon = { ...newer, started_at: '2026-10-27T13:00:00Z', finished_at: '2026-10-27T13:01:00Z' }
    vi.mocked(api.intelligenceRounds).mockResolvedValue([morning, afternoon])
    // Deliberately return older evidence first, for the same model in both rounds.
    vi.mocked(api.intelligenceProbes).mockResolvedValue([morning, afternoon].flatMap(run =>
      [fingerprint, capability].map(probe => ({
        ...probe, run_id: run.id,
        samples: [{
          ...probe.samples[0],
          started_at: run.started_at.replace(':00Z', ':10Z'),
          finished_at: run.started_at.replace(':00Z', ':30Z'),
        }],
      }))))
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    await flushPromises()
    expect(api.intelligenceProbes).not.toHaveBeenCalled()
    const panel = wrapper.get('[role=tabpanel]')
    for (const [label, evidence] of [['模型行为指纹', '明确匹配'], ['随机能力检测', '最初有多少颗糖']]) {
      await wrapper.findAll('[role=tab]').find(tab => tab.text() === label)!.trigger('click')
      await flushPromises()
      const rows = panel.findAll(rowSelector)
      expect(rows.map(row => row.attributes('data-round-id'))).toEqual([afternoon.id, morning.id])
      expect(rows.map(row => row.get('time').attributes('datetime'))).toEqual([afternoon.started_at, morning.started_at])
      expect(rows.map(row => row.get(probeSelector).get('time').attributes('datetime')))
        .toEqual(['2026-10-27T13:00:10Z', '2026-10-27T09:00:10Z'])
      expect(panel.findAll(probeSelector)).toHaveLength(2)
      for (const row of rows) expect(row.get(probeSelector).text()).toContain(evidence)
      expect(panel.find('[role=group] button').exists()).toBe(false)
    }
    expect(api.intelligenceProbes).toHaveBeenCalledTimes(1)
    expect(api.intelligenceProbes).toHaveBeenCalledWith(7, undefined, expect.any(AbortSignal), { view: 'rounds' })
  })

  it('keeps daily samples without round IDs inside their own tabs even with regular rounds', async () => {
    vi.mocked(api.intelligenceProbes).mockResolvedValue([fingerprint, capability, { ...fingerprint, day: '2026-10-26' }])
    const wrapper = render()
    await flushPromises()
    expect(wrapper.find(probeSelector).exists()).toBe(false)
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    await flushPromises()
    const tabs = wrapper.findAll('[role=tab]')
    expect(api.intelligenceProbes).not.toHaveBeenCalled()
    await tabs.find(tab => tab.text() === '模型行为指纹')!.trigger('click')
    await flushPromises()
    const panel = wrapper.get('[role=tabpanel]')
    expect(panel.findAll('[role=group] button')).toHaveLength(2)
    expect(panel.findAll(probeSelector)).toHaveLength(1)
    expect(panel.get(probeSelector).text()).toContain('明确匹配')
    expect(panel.find('iframe').exists()).toBe(false)
    expect(panel.text()).not.toContain('最初有多少颗糖')
    await tabs.find(tab => tab.text() === '随机能力检测')!.trigger('click')
    expect(panel.get(probeSelector).text()).toContain('最初有多少颗糖')
    expect(panel.text()).not.toContain('明确匹配')
    expect(api.intelligenceProbes).toHaveBeenCalledTimes(1)
  })

  it('keeps a skipped round in place without copying the preceding fingerprint', async () => {
    vi.mocked(api.intelligenceRounds).mockResolvedValue([round, { ...newer, state: 'degraded', types: [] }])
    vi.mocked(api.intelligenceProbes).mockResolvedValue([{ ...fingerprint, run_id: round.id }, capability])
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    const tabs = wrapper.findAll('[role=tab]')
    await tabs.find(tab => tab.text() === '模型行为指纹')!.trigger('click')
    await flushPromises()
    const rows = wrapper.findAll(rowSelector)
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('全部模型未达标')
    expect(rows[0].text()).toContain('本轮暂无此类型的检测结果')
    expect(rows[0].find(probeSelector).exists()).toBe(false)
    expect(rows[1].get(probeSelector).text()).toContain('明确匹配')
    await tabs.find(tab => tab.text() === '随机能力检测')!.trigger('click')
    expect(wrapper.find(rowSelector).exists()).toBe(false)
    expect(wrapper.get(probeSelector).text()).toContain('最初有多少颗糖')
  })

  it('requests only the clicked round and never substitutes a daily sample for missing evidence', async () => {
    vi.mocked(api.intelligenceRounds).mockResolvedValue([round, newer])
    vi.mocked(api.intelligenceProbes).mockImplementation(async (_id, _model, _signal, scope) =>
      scope && 'run' in scope && scope.run === round.id ? [capability] : [fingerprint])
    const wrapper = render()
    await wrapper.setProps({ model: 'm1' })
    await flushPromises()
    await wrapper.get('.round-cell').trigger('click')
    await flushPromises()
    expect(api.intelligenceProbes).not.toHaveBeenCalled()
    const tabs = wrapper.findAll('[role=tab]')
    await tabs.find(tab => tab.text() === '模型行为指纹')!.trigger('click')
    await flushPromises()
    expect(api.intelligenceProbes).toHaveBeenCalledWith(7, 'm1', expect.any(AbortSignal), { run: round.id })
    expect(wrapper.get('[role=tabpanel]').text()).toContain('暂无此类检测记录')
    expect(wrapper.find(probeSelector).exists()).toBe(false)
    await tabs.find(tab => tab.text() === '随机能力检测')!.trigger('click')
    expect(wrapper.get(probeSelector).text()).toContain('最初有多少颗糖')
    expect(api.intelligenceProbes).toHaveBeenCalledTimes(1)
  })

  it('cancels the selected round probe on close and ignores late results', async () => {
    let finish!: (value: api.IntelligenceProbe[]) => void
    vi.mocked(api.intelligenceProbes).mockImplementationOnce(() => new Promise(done => { finish = done }))
    const wrapper = render()
    await flushPromises()
    await wrapper.get('.round-cell').trigger('click')
    await wrapper.findAll('[role=tab]').find(tab => tab.text() === '模型行为指纹')!.trigger('click')
    await flushPromises()
    const signal = vi.mocked(api.intelligenceProbes).mock.calls[0][2]
    await wrapper.get('dialog button').trigger('click')
    expect(signal?.aborted).toBe(true)
    finish([fingerprint])
    await flushPromises()
    expect(wrapper.find('dialog').exists()).toBe(false)
  })

  it('keeps a sub-threshold result below 75% after formatting', async () => {
    const wrapper = await renderProbeHistory([{
      ...fingerprint, samples: [{ ...probeSample, fingerprint: { conclusion: 'inconclusive', used: 3, confidence: 0.749999 } }],
    }])
    const card = wrapper.get(probeSelector)
    expect(card.text()).toContain('未明确匹配')
    expect(card.text()).toContain('<75%')
    expect(card.text()).toContain('相对置信度低于 75%')
  })

  it('shows the actual fingerprint checks and verdict for each sampled model', async () => {
    const wrapper = await renderProbeHistory([{
      ...fingerprint, samples: [
        fingerprint.samples[0],
        { ...probeSample, model: 'm2', status: 'fail', fingerprint: { conclusion: 'deviation', used: 3, confidence: 0.82 } },
      ],
    }])
    const panel = wrapper.get('[role=tabpanel]')
    const cards = panel.findAll(probeSelector)
    expect(panel.get('article header').text()).toContain('优先展示通过的样本')
    expect(cards).toHaveLength(2)
    const match = cards[0].text()
    for (const value of ['m1', '正常', '明确匹配', '有效回答', '相对置信度', '173', '216', '254']) {
      expect(match).toContain(value)
    }
    expect(match).toMatch(/91(?:\.0+)?%/)
    expect(match).not.toContain('未明确匹配')
    expect(cards[1].text()).toContain('m2')
    expect(cards[1].text()).toContain('发现偏差')
    expect(cards[1].text()).toMatch(/82(?:\.0+)?%/)
    expect(cards[1].text()).not.toContain('173')
    expect(panel.text()).toContain('75%')
    expect(api.intelligenceRound).not.toHaveBeenCalled()
  })

  it.each([fingerprint, capability])('ignores private and legacy $kind totals even in tooltips and accessible text', async probe => {
    const legacy = {
      ...probe, pass_count: 47831, fail_count: 12000, unknown_count: 20000,
      fingerprint: { matched_count: 47831, inconclusive_count: 0 },
      capability: { graded_count: 47831, perfect_count: 12000 },
      samples: [{ ...probe.samples[0], account_id: 97432, account_name: 'private-name' }],
    }
    const wrapper = await renderProbeHistory([legacy, { ...legacy, day: '2026-10-26' }])
    const panel = wrapper.get('[role=tabpanel]')
    expect(panel.findAll('[role=group] button')).toHaveLength(2)
    expect(panel.findAll(probeSelector)).toHaveLength(1)
    // Includes title, aria-label, hidden text and the contents of closed details.
    expect(panel.html()).not.toMatch(/47831|12000|20000|79831|97432|private-name|account_id|pass_count/)
    expect(panel.html()).not.toMatch(/检测账号|个账号|检测结果分布|正常记录分析|题型正确率|条正常|条通过|份全对|匿名展示要求/)
    expect(panel.find('[data-measure]').exists()).toBe(false)
  })

  it('keeps the selected reporting day across refreshes and replaces its previous sample', async () => {
    const older: api.IntelligenceProbe = {
      kind: 'fingerprint', day: '2026-10-26', samples: [{
        ...probeSample, started_at: newer.started_at, finished_at: newer.finished_at,
        fingerprint: { conclusion: 'inconclusive', used: 2 },
      }],
    }
    vi.mocked(api.intelligenceRounds).mockResolvedValue([])
    vi.mocked(api.intelligenceProbes).mockResolvedValue([fingerprint, older])
    const wrapper = render()
    await wrapper.setProps({ model: 'm1' })
    await flushPromises()
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    const panel = wrapper.get('[role=tabpanel]')
    const dates = panel.findAll('[role=group] button')
    expect(dates.map(button => button.get('time').attributes('datetime'))).toEqual([older.day, fingerprint.day])
    expect(dates[1].attributes('aria-pressed')).toBe('true')
    expect(panel.get('article header h4').text()).toBe(fingerprint.day)
    expect(panel.get(probeSelector).text()).not.toContain('未明确匹配')
    await dates[0].trigger('click')
    expect(panel.get('article header h4').text()).toBe(older.day)
    expect(panel.get(probeSelector).text()).toContain('正常')
    expect(panel.get(probeSelector).text()).toContain('未明确匹配')
    expect(panel.get(probeSelector).text()).not.toContain('91%')
    expect(panel.get(probeSelector).text()).toContain('有效回答不足 3 份')

    vi.mocked(api.intelligenceProbes).mockResolvedValue([fingerprint, {
      ...older, samples: [{
        ...older.samples[0], finished_at: '2026-10-26T17:00:00Z', status: 'fail', fingerprint: { conclusion: 'deviation' },
      }],
    }])
    await wrapper.setProps({ refreshKey: 2 })
    await flushPromises()
    expect(panel.get('article header h4').text()).toBe(older.day)
    expect(panel.get(probeSelector).text()).toContain('发现偏差')
    expect(panel.get(probeSelector).text()).not.toContain('未明确匹配')
    expect(api.intelligenceRound).not.toHaveBeenCalled()
  })

  it('shows the individual capability questions, model answers and reference answers', async () => {
    const wrapper = await renderProbeHistory([capability])
    const panel = wrapper.get('[role=tabpanel]')
    expect(panel.find('[role=group]').exists()).toBe(false)
    const card = panel.get(probeSelector)
    expect(card.text()).toContain('m1')
    for (const family of ['糖果逆推', '状态推演', '指令遵循']) expect(card.text()).toContain(family)
    const details = card.findAll('details').map(detail => detail.text()).join(' ')
    for (const value of ['最初有多少颗糖', '48', '求最后两个变量的差', '-16', '27', '按倒序给出筛选结果', '9,6,3']) {
      expect(details).toContain(value)
    }
    expect(panel.text()).toContain('至少答对 2')
    expect(card.text()).not.toContain('相对置信度')
  })

  it('preserves older capability verdicts without manufacturing questions or answers', async () => {
    const wrapper = await renderProbeHistory([{
      ...capability, samples: [{
        ...probeSample, status: 'fail', capability: { questions: [
          { family: 'state', verdict: 'fail' }, { family: 'instructions', verdict: 'pass' }, { family: 'candy', verdict: 'fail' },
        ] },
      }],
    }])
    const card = wrapper.get(probeSelector)
    for (const value of ['未通过', '状态推演', '指令遵循', '糖果逆推']) expect(card.text()).toContain(value)
    expect(card.text()).not.toMatch(/最初有多少颗糖|求最后两个变量的差|9,6,3|undefined|NaN/)
  })

  it.each(['fingerprint', 'capability'] as const)('renders an unscored %s sample without inventing evidence', async kind => {
    const wrapper = await renderProbeHistory([{
      kind, day: fingerprint.day, samples: [{ ...probeSample, status: 'unknown' }],
    }])
    const card = wrapper.get(probeSelector)
    expect(card.text()).toContain('m1')
    expect(card.text()).toContain('未判定')
    expect(card.text()).not.toMatch(/明确匹配|发现偏差|正常|未通过|\d+%|NaN|undefined/)
    expect(card.find('details').exists()).toBe(false)
  })

  it('keeps regular history when a diagnostic tab fails and retries inside the dialog', async () => {
    vi.mocked(api.intelligenceProbes).mockRejectedValueOnce(new Error('unavailable')).mockResolvedValueOnce([fingerprint])
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    await wrapper.findAll('[role=tab]').find(tab => tab.text() === '模型行为指纹')!.trigger('click')
    await flushPromises()
    expect(wrapper.get('.round-cell').attributes('data-state')).toBe('pass')
    expect(wrapper.get('[role=alert]').text()).toContain('检测明细暂时无法读取')
    await wrapper.get('[role=alert] button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).not.toContain('暂时无法读取')
    expect(wrapper.get(probeSelector).text()).toContain('明确匹配')
  })

  it('keeps independent history when regular checks fail and does not invent missing results', async () => {
    vi.mocked(api.intelligenceRounds).mockRejectedValueOnce(new Error('unavailable'))
    vi.mocked(api.intelligenceProbes).mockResolvedValue([capability])
    const wrapper = render()
    await flushPromises()
    expect(wrapper.text()).toContain('检测记录暂时无法读取')
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    const capabilityTab = wrapper.findAll('[role=tab]').find(tab => tab.text().includes('随机能力检测'))!
    await capabilityTab.trigger('click')
    expect(wrapper.get(probeSelector).text()).toContain('最初有多少颗糖')
    const fingerprintTab = wrapper.findAll('[role=tab]').find(tab => tab.text().includes('模型行为指纹'))!
    await fingerprintTab.trigger('click')
    expect(wrapper.get('[role=tabpanel]').text()).toContain('暂无此类检测记录')
    expect(wrapper.find('[role=tabpanel] article').exists()).toBe(false)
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
    vi.mocked(api.intelligenceRounds).mockResolvedValue([{ ...round, state: 'degraded', types: [] }])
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
    vi.mocked(api.intelligenceRounds).mockResolvedValue([{ ...round, types: [...checks, { key: 'pelican' }] }])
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
    const tabs = dialog.findAll('[role="tab"]')
    expect(tabs.map(tab => tab.text())).toEqual(historical
      ? ['鹈鹕', '模型行为指纹', 'Codex 状态探针', '糖果题', '连续三轮 HTTP 429', '随机能力检测']
      : ['鹈鹕', '糖果题', '连续三轮 HTTP 429', '模型行为指纹', '随机能力检测'])
    expect(tabs[0].attributes('aria-selected')).toBe('true')
    await tabs.find(tab => tab.text().includes('糖果题'))!.trigger('click')
    expect(dialog.get('[role="tabpanel"]').text()).toContain('21')
    expect(dialog.find('iframe').exists()).toBe(false)
    expect(dialog.get('[role="tabpanel"]').text()).not.toContain('0/3')
    await tabs.find(tab => tab.text().includes('连续三轮 HTTP 429'))!.trigger('click')
    expect(dialog.get('[role="tabpanel"]').text()).toContain('0/3')
    expect(tabs.find(tab => tab.text().includes('连续三轮 HTTP 429'))?.attributes('aria-selected')).toBe('true')
    expect(api.intelligenceRound).toHaveBeenCalledTimes(1)
  })

  it('shows the built-in candy example once and keeps sample grading separate from the round result', async () => {
    vi.mocked(api.intelligenceRounds).mockResolvedValue([round, { ...newer, state: 'partial' }])
    vi.mocked(api.intelligenceRound).mockResolvedValue({ samples: [
      sample, { ...sample, model: 'm2', effort: 'xhigh', checks: [
        { key: 'candy', name: '糖果数字测试', status: 'pass', detail: '答案为 21' },
      ] },
    ] })
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    await flushPromises()
    await wrapper.findAll('[role=tab]').find(tab => tab.text() === '糖果题')!.trigger('click')
    const rows = wrapper.findAll(rowSelector)
    expect(rows[0].get('summary').text()).toContain('内置题示例')
    expect(rows[0].get('table').findAll('td').map(cell => cell.text())).toEqual(['7', '9', '8', '7', '6', '4'])
    expect(rows[0].get('header').text()).toContain('部分模型达标')
    const cards = rows[0].findAll(sampleSelector)
    expect(cards).toHaveLength(2)
    expect(cards[1].text()).toContain('xhigh')
    for (const card of cards) {
      expect(card.get('strong').text()).toBe('21')
      expect(card.text()).toContain('通过')
    }
    onIntersect.get(rows[1].element)!()
    await flushPromises()
    expect(rows[1].find('summary').exists()).toBe(false)
    expect(rows[1].findAll(sampleSelector)).toHaveLength(2)
    expect(wrapper.find('iframe').exists()).toBe(false)
  })

  it('preserves edited candy answers and historical text without inferring a score or showing the default example', async () => {
    vi.mocked(api.intelligenceRounds).mockResolvedValue([{ ...round, types: [{ key: 'candy', name: '自定义数字题' }] }])
    vi.mocked(api.intelligenceRound).mockResolvedValue({ samples: [
      { ...sample, checks: [{ key: 'candy', status: 'pass', detail: '答案为 -1.25e+06' }] },
      { ...sample, model: 'm2', checks: [{ key: 'candy', status: 'unknown', detail: '经历 3 次请求，未取得可判定的答案' }] },
    ] })
    const wrapper = render()
    await flushPromises()
    await wrapper.get('.round-cell').trigger('click')
    await flushPromises()
    expect(wrapper.find('details').exists()).toBe(false)
    const cards = wrapper.findAll(sampleSelector)
    expect(cards[0].get('strong').text()).toBe('-1.25e+06')
    expect(cards[1].find('strong').exists()).toBe(false)
    expect(cards[1].text()).toContain('未能判定')
    expect(cards[1].text()).toContain('经历 3 次请求，未取得可判定的答案')
  })

  it('continues to preview artwork if the candy workflow step was changed to HTML', async () => {
    const type = { key: 'candy', name: '新作品' }
    vi.mocked(api.intelligenceRounds).mockResolvedValue([{ ...round, types: [type] }])
    vi.mocked(api.intelligenceRound).mockResolvedValue({ samples: [{
      ...sample, artworks: [{ ...type, html: '<svg><title>New artwork</title></svg>' }],
    }] })
    const wrapper = render()
    await flushPromises()
    await wrapper.get('.round-cell').trigger('click')
    await flushPromises()
    expect(wrapper.get('iframe').attributes('srcdoc')).toContain('New artwork')
    expect(wrapper.text()).not.toContain('内置题示例')
    expect(wrapper.text()).not.toContain('模型答案')
  })

  it('lists types from the full history immediately and shows only the matching round and artwork', async () => {
    const sketch = { key: 'q-sketch', name: '桥梁绘图' }
    const older = { ...round, types: [sketch, { key: 'pelican', name: '鹈鹕' }] }
    vi.mocked(api.intelligenceRounds).mockResolvedValue([older, newer])
    vi.mocked(api.intelligenceRound).mockImplementation(async (_group, id) => ({ samples: [id === older.id ? {
      ...sample,
      artworks: [
        { ...sketch, html: '<svg><title>Bridge sketch</title></svg>' },
        { key: 'pelican', name: '鹈鹕', html: '<svg><title>Older pelican</title></svg>' },
      ],
    } : sample] }))
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    await flushPromises()
    const tabs = wrapper.findAll('[role="tab"]')
    expect(tabs.map(tab => tab.text())).toEqual(['鹈鹕', '糖果题', sketch.name, '模型行为指纹', '随机能力检测'])
    expect(api.intelligenceRound).toHaveBeenCalledTimes(1)
    await tabs[2].trigger('click')
    await flushPromises()
    expect(wrapper.findAll(rowSelector).map(row => row.attributes('data-round-id'))).toEqual([older.id])
    const frames = wrapper.findAll('iframe')
    expect(frames).toHaveLength(1)
    expect(frames[0].attributes('srcdoc')).toContain('Bridge sketch')
    await wrapper.get('dialog button').trigger('click')
    await wrapper.findAll('.round-cell')[1].trigger('click')
    await flushPromises()
    expect(wrapper.findAll('[role="tab"]').map(tab => tab.text())).toEqual(['鹈鹕', '糖果题', '模型行为指纹', '随机能力检测'])
    expect(wrapper.get('[role="tab"][aria-selected="true"]').text()).toBe('鹈鹕')
  })

  it('defaults to the first recorded question when the round only tested numeric questions', async () => {
    const check = { key: 'q-count', name: '计数', status: 'pass' as const, detail: '答案为 18' }
    vi.mocked(api.intelligenceRounds).mockResolvedValue([{ ...round, types: [check] }])
    vi.mocked(api.intelligenceRound).mockResolvedValue({ samples: [{
      ...sample, output_html: '', artwork_status: 'not_selected', checks: [check],
    }] })
    const wrapper = render()
    await flushPromises()
    await wrapper.get('.round-cell').trigger('click')
    await flushPromises()
    expect(wrapper.findAll('[role="tab"]').map(tab => tab.text())).toEqual(['计数', '模型行为指纹', '随机能力检测'])
    expect(wrapper.get('[role="tabpanel"]').text()).toContain(check.detail)
    expect(wrapper.find('iframe').exists()).toBe(false)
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
