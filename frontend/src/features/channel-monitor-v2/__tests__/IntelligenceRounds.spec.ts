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
const fingerprint: api.IntelligenceProbe = {
  kind: 'fingerprint', status: 'pass', started_at: '2026-10-27T12:00:00Z', finished_at: '2026-10-27T12:00:10Z',
  pass_count: 3, fail_count: 0, unknown_count: 0,
}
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

  it('keeps fingerprint and capability details available without inline history rows', async () => {
    vi.mocked(api.intelligenceProbes).mockResolvedValue([
      { ...fingerprint, status: 'unknown', pass_count: 2, unknown_count: 1 },
      { kind: 'capability', status: 'pass', started_at: '2026-10-27T13:00:00Z', finished_at: '2026-10-27T13:00:10Z', pass_count: 3, fail_count: 0, unknown_count: 0 },
    ])
    const wrapper = render()
    await flushPromises()
    expect(wrapper.find('[data-testid=intelligence-probe-history]').exists()).toBe(false)
    await wrapper.get('[data-testid="intelligence-details"]').trigger('click')
    await flushPromises()
    const dialog = wrapper.get('dialog')
    const tabs = dialog.findAll('[role="tab"]')
    expect(tabs.map(tab => tab.text())).toContain('模型行为指纹')
    expect(tabs.map(tab => tab.text())).toContain('随机能力检测')
    await tabs.find(tab => tab.text().includes('模型行为指纹'))!.trigger('click')
    expect(dialog.text()).toContain('样本不足或无法判定')
    expect(dialog.text()).toContain('1 条未知记录')
    expect(dialog.text()).not.toContain('account_id')
    await tabs.find(tab => tab.text().includes('随机能力检测'))!.trigger('click')
    expect(dialog.text()).toContain('样本通过')
  })

  it.each([
    ['pass', 'pass', '正常', '3 条正常'],
    ['fail', 'degraded', '发现偏差', '1 条异常'],
  ] as const)('labels a %s fingerprint by its verdict independently of the strip color', async (status, state, label, summary) => {
    vi.mocked(api.intelligenceProbes).mockResolvedValue([{
      ...fingerprint, status, pass_count: status === 'pass' ? 3 : 2, fail_count: status === 'pass' ? 0 : 1,
    }])
    const wrapper = render()
    await flushPromises()
    expect(wrapper.find('[data-testid=intelligence-probe-history]').exists()).toBe(false)
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    await flushPromises()
    const fingerprintTab = wrapper.findAll('[role="tab"]').find(tab => tab.text().includes('模型行为指纹'))!
    await fingerprintTab.trigger('click')
    const panel = wrapper.get('[role=tabpanel]')
    expect(panel.get('article span').text()).toBe(label)
    expect(panel.get('article').text()).toContain(summary)
    expect(panel.text()).toContain('75%')
    expect(panel.text()).toContain('检测出错、无结果')
  })

  it('keeps a privacy-limited fingerprint unknown and hides all counts', async () => {
    vi.mocked(api.intelligenceProbes).mockResolvedValue([{ ...fingerprint, status: 'unknown', pass_count: 0 }])
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    await flushPromises()
    const tab = wrapper.findAll('[role="tab"]').find(item => item.text().includes('模型行为指纹'))!
    await tab.trigger('click')
    const article = wrapper.get('[role=tabpanel] article')
    expect(article.text()).toContain('样本量未达到匿名展示要求')
    expect(article.text()).not.toContain('0 条')
    expect(article.text()).not.toContain('正常')
  })

  it('separates matches from inconclusive normal records and switches between reporting days', async () => {
    const latest: api.IntelligenceProbe = {
      ...fingerprint, day: '2026-10-28', status: 'fail', fail_count: 1, unknown_count: 1,
      fingerprint: { matched_count: 2, inconclusive_count: 1 },
    }
    const older: api.IntelligenceProbe = {
      ...fingerprint, day: '2026-10-26', started_at: newer.started_at, finished_at: newer.finished_at,
      fingerprint: { matched_count: 0, inconclusive_count: 3 },
    }
    vi.mocked(api.intelligenceRounds).mockResolvedValue([])
    vi.mocked(api.intelligenceProbes).mockResolvedValue([latest, older])
    const wrapper = render()
    await wrapper.setProps({ model: 'm2' })
    await flushPromises()
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    const panel = wrapper.get('[role=tabpanel]')
    const dates = panel.findAll('[role=group] button')
    expect(dates.map(button => button.get('time').attributes('datetime'))).toEqual([older.day, latest.day])
    expect(dates[1].attributes('aria-pressed')).toBe('true')
    expect(panel.get('article header').text()).toContain('m2')
    expect(panel.get('article h4').text()).toBe(latest.day)
    expect(panel.get('article dl').text()).toContain('60%')
    const match = panel.get('[data-measure=matched]')
    const inconclusive = panel.get('[data-measure=inconclusive]')
    expect(match.text()).toContain('2/3')
    expect(match.get('strong').text()).toBe('66.7%')
    expect(inconclusive.text()).toContain('1/3')
    expect(inconclusive.get('strong').text()).toBe('33.3%')
    await dates[0].trigger('click')
    expect(panel.get('article h4').text()).toBe(older.day)
    expect(inconclusive.get('strong').text()).toBe('100%')
    expect(panel.get('article').text()).not.toContain('发现偏差')
    expect(api.intelligenceRound).not.toHaveBeenCalled()

    vi.mocked(api.intelligenceProbes).mockResolvedValue([latest, {
      ...older, finished_at: '2026-10-26T17:00:00Z', fingerprint: { matched_count: 1, inconclusive_count: 2 },
    }])
    await wrapper.setProps({ refreshKey: 2 })
    await flushPromises()
    expect(panel.get('article h4').text()).toBe(older.day)
    expect(match.get('strong').text()).toBe('33.3%')
  })

  it('uses complete sets for question accuracy and excludes unknown and incomplete observations', async () => {
    const capability: api.IntelligenceProbe = {
      ...fingerprint, kind: 'capability', status: 'fail', fail_count: 2, unknown_count: 2,
      capability: { graded_count: 4, candy_correct: 4, state_correct: 2, instructions_correct: 3, perfect_count: 2 },
    }
    vi.mocked(api.intelligenceRounds).mockResolvedValue([])
    vi.mocked(api.intelligenceProbes).mockResolvedValue([capability])
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    const panel = wrapper.get('[role=tabpanel]')
    expect(panel.find('[role=group]').exists()).toBe(false)
    expect(panel.get('article').text()).toContain('4 份完整答卷，2 份全对')
    expect(panel.get('[data-measure=candy] strong').text()).toBe('100%')
    expect(panel.get('[data-measure=state] strong').text()).toBe('50%')
    expect(panel.get('[data-measure=instructions] strong').text()).toBe('75%')
    expect(panel.get('article dl').text()).toContain('42.9%')
    expect(panel.get('aside').text()).toContain('至少答对 2 题通过')
    expect(panel.text()).not.toContain('明确匹配')
    expect(panel.html()).not.toContain('NaN')
  })

  it('shows only permitted details on hidden days and on days without enough completed sets', async () => {
    const partial: api.IntelligenceProbe = {
      ...fingerprint, kind: 'capability', status: 'unknown', pass_count: 2, unknown_count: 1,
      capability: { graded_count: 2, candy_correct: 2, state_correct: 1, instructions_correct: 2, perfect_count: 1 },
    }
    vi.mocked(api.intelligenceRounds).mockResolvedValue([])
    vi.mocked(api.intelligenceProbes).mockResolvedValue([partial, {
      ...partial, day: '2026-10-26', unknown_count: 0, status: 'pass',
    }])
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    const panel = wrapper.get('[role=tabpanel]')
    expect(panel.get('article').text()).toContain('至少 3 个账号留有完整答卷')
    expect(panel.find('[data-measure]').exists()).toBe(false)
    const hidden = panel.get('[role=group] button')
    expect(hidden.attributes('aria-label')).toContain('统计已隐藏')
    expect(hidden.attributes('title')).not.toContain('条通过')
    await hidden.trigger('click')
    expect(panel.get('article').text()).toContain('匿名展示要求')
    expect(panel.get('article').text()).not.toContain('样本通过')
    expect(panel.get('article').text()).not.toContain('%')
    expect(panel.find('article circle').exists()).toBe(false)
    expect(panel.get('aside').text()).toContain('糖果逆推')
  })

  it('keeps a fully undetermined day distinct from a hidden day without computing rates over zero', async () => {
    vi.mocked(api.intelligenceRounds).mockResolvedValue([])
    vi.mocked(api.intelligenceProbes).mockResolvedValue([{
      ...fingerprint, status: 'unknown', pass_count: 0, unknown_count: 3,
      fingerprint: { matched_count: 0, inconclusive_count: 0 },
    }])
    const wrapper = render()
    await flushPromises()
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    const article = wrapper.get('[role=tabpanel] article')
    expect(article.get('dl').text()).toContain('100%')
    expect(article.text()).toContain('当天没有判为正常的记录')
    expect(article.text()).not.toContain('匿名展示要求')
    expect(article.find('[data-measure]').exists()).toBe(false)
    expect(article.html()).not.toContain('NaN')
  })

  it('keeps regular history when the independent endpoint fails and offers a retry', async () => {
    vi.mocked(api.intelligenceProbes).mockRejectedValueOnce(new Error('unavailable')).mockResolvedValueOnce([fingerprint])
    const wrapper = render()
    await flushPromises()
    expect(wrapper.get('.round-cell').attributes('data-state')).toBe('pass')
    expect(wrapper.text()).toContain('独立检测记录暂时无法读取')
    expect(wrapper.find('[data-testid=intelligence-probe-history]').exists()).toBe(false)
    await wrapper.get('p button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).not.toContain('暂时无法读取')
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    await flushPromises()
    expect(wrapper.findAll('[role="tab"]').some(tab => tab.text().includes('模型行为指纹'))).toBe(true)
  })

  it('keeps independent history when regular checks fail and does not invent missing results', async () => {
    vi.mocked(api.intelligenceRounds).mockRejectedValueOnce(new Error('unavailable'))
    vi.mocked(api.intelligenceProbes).mockResolvedValue([{ ...fingerprint, kind: 'capability' }])
    const wrapper = render()
    await flushPromises()
    expect(wrapper.text()).toContain('检测记录暂时无法读取')
    await wrapper.get('[data-testid=intelligence-details]').trigger('click')
    const capabilityTab = wrapper.findAll('[role=tab]').find(tab => tab.text().includes('随机能力检测'))!
    await capabilityTab.trigger('click')
    expect(wrapper.get('[role=tabpanel]').text()).toContain('样本通过')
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
