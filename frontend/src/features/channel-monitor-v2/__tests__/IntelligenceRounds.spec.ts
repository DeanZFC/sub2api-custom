import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import IntelligenceRounds from '../IntelligenceRounds.vue'
import zh from '@/i18n/locales/zh/channelMonitorV2'
import common from '@/i18n/locales/zh/common'
import * as api from '@/api/intelligence'
vi.mock('@/api/intelligence', () => ({
  intelligenceRounds: vi.fn(),
  intelligenceRound: vi.fn(),
  intelligenceSummary: vi.fn(),
  intelligenceArtwork: vi.fn(),
}))

const counts = { pass: 1, suspect: 0, degraded: 0, unknown: 0 }
const round: api.IntelligenceRound = {
  id: '9',
  started_at: '2026-10-25T12:00:00Z',
  finished_at: '2026-10-25T12:01:00Z',
  accounts: 1,
  targets: 1,
  passed_targets: 1,
  counts,
  model_counts: [{ model: 'm1', pass: 1, degraded: 0 }],
  verdict: 'pass',
}
const result: api.IntelligenceModel = {
  model: 'm1',
  effort: 'high',
  verdict: 'pass',
  finished_at: round.finished_at,
  checks: [{ key: 'candy', status: 'pass', detail: '21' }],
  artwork_status: 'default',
  artwork_id: 20,
}
const account = { alias: 'A', targets: 1, passed_targets: 1, verdict: 'pass' as const, models: [result] }
const detail: api.RoundDetail = { round, accounts: [account], page: 1, page_size: 20, total: 1 }
const group: api.IntelligenceGroup = { id: 7, name: 'Pro', models: ['m1', 'm2'] }
function render() {
  return mount(IntelligenceRounds, {
    props: { group },
    attachTo: document.body,
    global: {
      stubs: { TestResultOutput: true },
      plugins: [createI18n({ legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false, messages: { zh: { ...zh, ...common } } })],
    },
  })
}
beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.intelligenceRound).mockResolvedValue(detail)
  vi.mocked(api.intelligenceRounds).mockResolvedValue([round])
  vi.mocked(api.intelligenceArtwork).mockResolvedValue('<svg/>')
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event('close'))
  }
})
afterEach(() => {
  document.body.innerHTML = ''
})
describe('intelligence history', () => {
  it.each([false, true])('shows the recorded check set for the selected round (historical: %s)', async historical => {
    const checks: api.IntelligenceModel['checks'] = [
      { key: 'candy', status: 'pass', detail: '21' },
      { key: 'rate_limit', status: 'pass', detail: '0/3' },
    ]
    if (historical) checks.unshift(
      { key: 'fingerprint', status: 'unknown', detail: '' },
      { key: 'codex_state', status: 'unknown', detail: '' },
    )
    vi.mocked(api.intelligenceRound).mockResolvedValue({
      ...detail, accounts: [{ ...account, models: [{ ...result, checks }] }],
    })
    const w = render()
    await flushPromises()
    await w.get('.round-cell').trigger('click')
    await flushPromises()
    const labels = w.get('dialog').findAll('dt').map(item => item.text())
    expect(labels).toEqual(historical
      ? ['行为指纹', 'Codex 状态探针', '糖果题', '连续三轮 HTTP 429']
      : ['糖果题', '连续三轮 HTTP 429'])
    w.unmount()
  })

  it.each([
    { models: [[1, 3], [1, 3]], color: 'health-score10', label: '全部模型达标' },
    { models: [[1, 3], [0, 4]], color: 'health-score6', label: '部分模型达标' },
    { models: [[0, 4], [4, 0]], color: 'health-score6', label: '部分模型达标' },
    { models: [[0, 4], [0, 4]], color: 'health-critical', label: '全部模型未达标' },
    { models: [[1, 0], [0, 0]], color: 'health-unknown', label: '暂无法判定' },
    { models: [[0, 0], [0, 0]], color: 'health-unknown', label: '暂无法判定' },
    { models: [[0, 0], [1, 3], [0, 4]], color: 'health-score6', label: '部分模型达标' },
    { models: [[1, 0]], color: 'health-score10', label: '全部模型达标' },
    { models: [[2, 2]], color: 'health-score10', label: '全部模型达标' },
    { models: [[0, 4]], color: 'health-critical', label: '全部模型未达标' },
  ] as const)('checks for at least one passing account per model ($models)', async ({ models, color, label }) => {
    const model_counts = models.map(([pass, degraded], i) => ({ model: 'm' + (i + 1), pass, degraded }))
    const selected = { ...round, model_counts }
    vi.mocked(api.intelligenceRounds).mockResolvedValue([selected])
    vi.mocked(api.intelligenceRound).mockResolvedValue({ ...detail, round: selected })
    const w = render()
    await flushPromises()
    const cell = w.get('.round-cell')
    expect(cell.get('.monitor-status-mark').classes()).toContain(color)
    expect(cell.attributes('aria-label')).toContain(label)
    await cell.trigger('click')
    await flushPromises()
    const details = w.get('dialog')
    for (const m of model_counts) {
      const total = m.pass + m.degraded
      expect(details.text()).toContain(m.model + ' · ' + (total ? `已判定账号中 ${m.pass}/${total} 正常` : '暂无已判定账号'))
    }
    w.unmount()
  })

  it('keeps inconclusive accounts visible alongside the model denominator', async () => {
    const selected: api.IntelligenceRound = {
      ...round, accounts: 4, targets: 4, verdict: 'suspect',
      counts: { pass: 1, suspect: 1, degraded: 0, unknown: 2 },
    }
    vi.mocked(api.intelligenceRounds).mockResolvedValue([selected])
    vi.mocked(api.intelligenceRound).mockResolvedValue({ ...detail, round: selected })
    const w = render()
    await flushPromises()
    const cell = w.get('.round-cell')
    const breakdown = '1/4 个账号通过 · 1/4 个账号疑似降智 · 2/4 个账号未能判定'
    expect(cell.attributes('aria-label')).toContain(breakdown)
    await cell.trigger('click')
    await flushPromises()
    expect(w.get('dialog').text()).toContain(breakdown)
    expect(w.get('dialog').text()).toContain('m1 · 已判定账号中 1/1 正常')
    w.unmount()
  })

  it.each([0, 1, 20, 24])('renders twenty slots with the latest real rounds on the right (%i received)', async (count) => {
    const rows = Array.from({ length: count }, (_, i) => ({ ...round, id: String(i + 1), verdict: 'unknown' as const }))
    vi.mocked(api.intelligenceRounds).mockResolvedValue(rows)
    const w = render()
    await flushPromises()
    const strip = w.get('.monitor-status-strip')
    expect(strip.element.children).toHaveLength(20)
    expect(strip.findAll(':scope > span[aria-hidden="true"]')).toHaveLength(Math.max(20 - count, 0))
    const buttons = strip.findAll('button')
    expect(buttons).toHaveLength(Math.min(count, 20))
    if (buttons.length) {
      expect(strip.element.lastElementChild).toBe(buttons[buttons.length - 1].element)
      await buttons[0].trigger('click')
      await flushPromises()
      expect(api.intelligenceRound).toHaveBeenCalledWith(7, rows.slice(-20)[0].id, undefined, 1, expect.any(AbortSignal))
    }
    w.unmount()
  })

  it('opens the latest round from View details with test times in descending order', async () => {
    const newer = { ...round, id: '10', started_at: '2026-10-26T12:00:00Z', finished_at: '2026-10-26T12:01:00Z' }
    vi.mocked(api.intelligenceRounds).mockResolvedValue([round, newer])
    const w = render()
    await flushPromises()
    expect(w.get('[data-testid=intelligence-details]').text()).toContain('查看详情')
    expect(w.find('dialog').exists()).toBe(false)
    expect(api.intelligenceArtwork).not.toHaveBeenCalled()
    await w.get('[data-testid=intelligence-details]').trigger('click')
    await flushPromises()
    const select = w.get<HTMLSelectElement>('[data-testid=intelligence-round-select]')
    expect(select.findAll('option').map(option => option.attributes('value'))).toEqual(['10', '9'])
    expect(select.element.value).toBe('10')
    expect(api.intelligenceRound).toHaveBeenLastCalledWith(7, '10', undefined, 1, expect.any(AbortSignal))
    await select.setValue('9')
    await flushPromises()
    expect(api.intelligenceRound).toHaveBeenLastCalledWith(7, '9', undefined, 1, expect.any(AbortSignal))
    expect(w.findAll('.round-cell').map(cell => cell.attributes('aria-expanded'))).toEqual(['true', 'false'])
    await w.get('dialog button').trigger('click')
    await flushPromises()
    expect(w.find('dialog').exists()).toBe(false)
    w.unmount()
  })

  it('shows accounts, switches models and previews only the selected artwork', async () => {
    const second = { ...result, model: 'm2', artwork_id: 21 }
    vi.mocked(api.intelligenceRound).mockResolvedValue({
      ...detail,
      accounts: [account, { ...account, alias: 'B', models: [result, second] }],
    })
    const w = render()
    await flushPromises()
    await w.get('.round-cell').trigger('click')
    await flushPromises()
    expect(w.get('dialog').attributes('open')).toBeDefined()
    expect(api.intelligenceArtwork).toHaveBeenCalledTimes(1)
    expect(api.intelligenceArtwork).toHaveBeenLastCalledWith(7, 20, expect.any(AbortSignal))
    expect(w.get('[data-testid=intelligence-account-result]').text()).toContain('账号 A')
    expect(w.get('[data-testid=intelligence-checks]').text()).toContain('糖果题')
    await w.get('[data-testid=intelligence-accounts]').findAll('button')[1].trigger('click')
    await flushPromises()
    expect(w.get('[data-testid=intelligence-account-result]').text()).toContain('账号 B')
    await w.get('[data-testid=intelligence-models]').findAll('button')[1].trigger('click')
    await flushPromises()
    expect(api.intelligenceArtwork).toHaveBeenLastCalledWith(7, 21, expect.any(AbortSignal))
    expect(w.getComponent({ name: 'TestResultOutput' }).props('result').id).toBe(21)
    expect(w.findAll('dialog')).toHaveLength(1)
    w.unmount()
  })

  it('recomputes the last twenty completed rounds for the selected model, ignoring stale responses', async () => {
    const w = render()
    await flushPromises()
    let resolve!: (rows: api.IntelligenceRound[]) => void
    vi.mocked(api.intelligenceRounds)
      .mockImplementationOnce(
        () =>
          new Promise((done) => {
            resolve = done
          }),
      )
      .mockResolvedValueOnce([])
    await w.setProps({ model: 'm1' })
    await w.setProps({ model: 'm2' })
    await flushPromises()
    resolve([round])
    await flushPromises()
    expect(w.find('.round-cell').exists()).toBe(false)
    expect(w.text()).toContain('暂无已完成')
    expect(api.intelligenceRounds).toHaveBeenLastCalledWith(7, 'm2', expect.any(AbortSignal))
    w.unmount()
  })
  it('resets account pagination when the selected round changes', async () => {
    vi.mocked(api.intelligenceRounds).mockResolvedValue([round, { ...round, id: '10' }])
    vi.mocked(api.intelligenceRound).mockImplementation(async (_, id, __, page) => ({
      ...detail, round: { ...round, id }, page: page || 1, total: 21,
      accounts: [{ ...account, alias: page === 2 ? 'Page 2' : 'Page 1' }],
    }))
    const w = render()
    await flushPromises()
    await w.get('.round-cell').trigger('click')
    await flushPromises()
    await w.get('[data-testid=intelligence-account-pages]').findAll('button')[1].trigger('click')
    await flushPromises()
    expect(api.intelligenceRound).toHaveBeenLastCalledWith(7, '9', undefined, 2, expect.any(AbortSignal))
    expect(w.get('[data-testid=intelligence-accounts]').text()).toContain('Page 2')
    await w.get('[data-testid=intelligence-round-select]').setValue('10')
    await flushPromises()
    expect(api.intelligenceRound).toHaveBeenLastCalledWith(7, '10', undefined, 1, expect.any(AbortSignal))
    expect(w.get('[data-testid=intelligence-accounts]').text()).toContain('Page 1')
    w.unmount()
  })

  it('ignores stale round details and artwork after changing test time', async () => {
    vi.mocked(api.intelligenceRounds).mockResolvedValue([round, { ...round, id: '10' }, { ...round, id: '11' }])
    let resolveDetail!: (value: api.RoundDetail) => void
    vi.mocked(api.intelligenceRound).mockImplementationOnce(() => new Promise(done => { resolveDetail = done }))
    const w = render()
    await flushPromises()
    await w.get('.round-cell').trigger('click')
    await flushPromises()
    const firstSignal = vi.mocked(api.intelligenceRound).mock.calls[0][4]!
    await w.get('[data-testid=intelligence-round-select]').setValue('10')
    await flushPromises()
    resolveDetail({ ...detail, accounts: [{ ...account, alias: 'Stale' }] })
    await flushPromises()
    expect(firstSignal.aborted).toBe(true)
    expect(w.get('[data-testid=intelligence-accounts]').text()).not.toContain('Stale')

    let resolveArtwork!: (value: string) => void
    vi.mocked(api.intelligenceArtwork).mockImplementationOnce(() => new Promise(done => { resolveArtwork = done }))
    vi.mocked(api.intelligenceRound).mockResolvedValueOnce({
      ...detail, accounts: [{ ...account, models: [{ ...result, artwork_id: 21 }] }],
    })
    await w.get('[data-testid=intelligence-round-select]').setValue('11')
    await flushPromises()
    const artworkSignal = vi.mocked(api.intelligenceArtwork).mock.calls.slice(-1)[0][2]!
    await w.get('[data-testid=intelligence-round-select]').setValue('10')
    await flushPromises()
    resolveArtwork('<svg>stale</svg>')
    await flushPromises()
    expect(artworkSignal.aborted).toBe(true)
    expect(w.getComponent({ name: 'TestResultOutput' }).props('result').id).toBe(20)
    expect(w.getComponent({ name: 'TestResultOutput' }).props('result').output_html).toBe('<svg/>')
    w.unmount()
  })

  it('retains the selected test time during a refresh', async () => {
    const w = render()
    await flushPromises()
    await w.get('.round-cell').trigger('click')
    await flushPromises()
    await w.setProps({ refreshKey: 1 })
    await flushPromises()
    expect(w.get<HTMLSelectElement>('[data-testid=intelligence-round-select]').element.value).toBe('9')
    expect(api.intelligenceRound).toHaveBeenCalledTimes(2)
    expect(api.intelligenceSummary).not.toHaveBeenCalled()
    w.unmount()
  })
})
