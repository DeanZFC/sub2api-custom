import { mount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh'
import en from '@/i18n/locales/en'
import type { QQAnswerQuality, QQBotConfig, QQLabComparison, QQLabRequest } from '@/api/qqbot'
import QQAssistantLab from '../QQAssistantLab.vue'
import { comparisonDraft, regressionExamples } from '../assistantLab'

const api = vi.hoisted(() => ({ assistantLab: vi.fn(), answerQuality: vi.fn(), saveReviewCase: vi.fn(), deleteReviewCase: vi.fn() }))
const confirm = vi.hoisted(() => vi.fn())
vi.mock('@/composables/useDialogRequest', () => ({ requestConfirmation: confirm }))
vi.mock('@/api/qqbot', async source => ({ ...await source<typeof import('@/api/qqbot')>(), qqbotAPI: api }))
const wrappers: VueWrapper[] = []
const saved = {
  app_id: 'bot', enabled: true, allowed_groups: ['a', 'b'], sandbox: false,
  system_prompt: 'Friendly', section_versions: { chat: 'v1' }, ai_connection: 'site', site_group_id: 5,
  api_key: '', app_secret: '', custom_commands: [], base_url: 'https://site.invalid'
} as unknown as QQBotConfig
const empty: QQAnswerQuality = { counts: {}, answers: 0, failures: [], reviews: [], cases: [] }
const trace = { action: 'chat' as const, history_turns: 0, model: 'example' }
async function open(view = 'lab', draft = saved, locale = 'zh') {
  const wrapper = mount(QQAssistantLab, { props: { view, saved, draft }, global: { plugins: [createI18n({ legacy: false, locale, messages: { zh, en } })] } })
  wrappers.push(wrapper)
  await flushPromises()
  return wrapper
}
describe('QQ assistant lab', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    api.answerQuality.mockResolvedValue(empty)
    api.assistantLab.mockImplementation(async (req: QQLabRequest) => req.cases.map(() => ({ saved: trace, ...(req.draft ? { draft: trace } : {}) })))
    confirm.mockResolvedValue(false)
  })
  afterEach(() => wrappers.splice(0).forEach(w => w.unmount()))
  it('excludes credentials and connection changes and compares only permitted fields', async () => {
    const draft = { ...saved, app_secret: 'draft-secret', api_key: 'draft-api-key', site_group_id: 802, fallback_api_key: 'hidden', base_url: 'https://new.invalid', system_prompt: 'Explain briefly' }
    expect(comparisonDraft(saved, draft, 'a')).toEqual({ system_prompt: draft.system_prompt })
    const w = await open('lab', draft)
    await w.get('[data-testid="qq-lab-question"]').setValue('为什么会下雨')
    await w.get('[data-testid="qq-lab-check"]').trigger('click'); await flushPromises()
    expect(api.assistantLab.mock.calls[0]![0]).toEqual({
      group_id: 'a', app_id: 'bot', sandbox: false, cases: [{ scene: 'direct', question: '为什么会下雨', expected: '', expected_text: '' }],
      versions: { chat: 'v1' }, draft: { system_prompt: draft.system_prompt }
    })
    expect(w.get('[data-testid="qq-lab-result"]').findAll('article')).toHaveLength(2)
    expect(confirm).not.toHaveBeenCalled()
    await w.get('[data-testid="qq-lab-compare"]').setValue(false)
    expect(w.find('[data-testid="qq-lab-result"]').exists()).toBe(false)
    await w.get('[data-testid="qq-lab-check"]').trigger('click'); await flushPromises()
    expect(api.assistantLab.mock.calls[1]![0]).not.toHaveProperty('draft')
  })
  it('requires separate confirmation for a single real trial and never offers one for ambient or simulated images', async () => {
    const w = await open('lab', { ...saved, chat_model: 'new-model' })
    await w.get('[data-testid="qq-lab-question"]').setValue('简短回答')
    await w.get('[data-testid="qq-lab-live"]').trigger('click'); await flushPromises()
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining('2 个版本'))
    expect(api.assistantLab).not.toHaveBeenCalled()
    confirm.mockResolvedValue(true)
    api.assistantLab.mockResolvedValue([{ saved: { ...trace, text_match: true, answer: { text: '已回复', actual_cost: 0.12, input_tokens: 2, output_tokens: 3, duration_ms: 22, knowledge_sources: [] } } }])
    await w.get('[data-testid="qq-lab-live"]').trigger('click'); await flushPromises()
    expect(api.assistantLab.mock.calls[0]![0]).toMatchObject({ confirm_live: true, cases: [{ question: '简短回答' }] })
    expect(w.get('[data-testid="qq-lab-result"]').text()).toContain('$0.12')
    for (const scene of ['ambient', 'image']) {
      await w.get('[data-testid="qq-lab-scene"]').setValue(scene)
      expect(w.find('[data-testid="qq-lab-live"]').exists()).toBe(false)
    }
  })
  it.each(['zh', 'en'])('runs all synthetic and reviewed cases locally and allows filtering in %s', async locale => {
    api.answerQuality.mockResolvedValue({ ...empty, cases: [{ id: 'custom', question: 'my question', scene: 'ambient', expected: 'silence' }] })
    const w = await open('lab', saved, locale)
    api.assistantLab.mockImplementation(async (req: QQLabRequest) => req.cases.map((_, i) => ({ saved: { ...trace, match: i !== 0 } })))
    await w.get('[data-testid="qq-run-suite"]').trigger('click'); await flushPromises()
    expect(regressionExamples).toHaveLength(25)
    const request = api.assistantLab.mock.calls[0]![0]
    expect(request.cases).toHaveLength(26)
    expect(request.cases.some((c: { history?: unknown }) => c.history)).toBe(true)
    expect(request).not.toHaveProperty('confirm_live')
    const suite = w.get('[data-testid="qq-lab-suite"]')
    expect(suite.text()).toContain('25 / 26')
    expect(suite.text()).not.toContain('qqbot.lab.')
    await suite.get('input[type="checkbox"]').setValue(true)
    expect(suite.findAll('details')).toHaveLength(1)
    expect(suite.get('details').text()).toContain('my question')
    await suite.get('[data-testid="qq-remove-case"]').trigger('click'); await flushPromises()
    expect(api.deleteReviewCase).not.toHaveBeenCalled()
    confirm.mockResolvedValue(true)
    await suite.get('[data-testid="qq-remove-case"]').trigger('click'); await flushPromises()
    expect(api.deleteReviewCase).toHaveBeenCalledWith({ app_id: 'bot', sandbox: false, group_id: 'a' }, 'custom')
  })
  it('requires review before saving and never copies a reply into the question bank', async () => {
    api.answerQuality.mockResolvedValue({ ...empty, reviews: [{ id: 'feedback', question: '请问怎么设置', reason: 'wrong', answer: 'bad advice', at: '2026-12-01T00:00:00Z' }] })
    const w = await open('quality')
    await w.get('[data-testid="qq-review-add"]').trigger('click')
    await w.setProps({ view: 'lab' }); await flushPromises()
    const save = w.get('[data-testid="qq-lab-save-case"]')
    expect(save.attributes('disabled')).toBeDefined()
    expect(api.saveReviewCase).not.toHaveBeenCalled()
    await w.get('[data-testid="qq-lab-expected"]').setValue('chat')
    await save.trigger('click'); await flushPromises()
    expect(api.saveReviewCase).toHaveBeenCalledWith({ app_id: 'bot', sandbox: false, group_id: 'a' }, { question: '请问怎么设置', expected: 'chat', scene: 'direct', expected_text: '' })
    expect(api.assistantLab).not.toHaveBeenCalled()
  })
  it('cancels stale trials and avoids cross-group results or loading data on unrelated pages', async () => {
    const w = await open('preview')
    expect(api.answerQuality).not.toHaveBeenCalled()
    await w.setProps({ view: 'lab' }); await flushPromises()
    let resolve!: (value: QQLabComparison[]) => void
    api.assistantLab.mockImplementation(() => new Promise(done => { resolve = done }))
    await w.get('[data-testid="qq-lab-question"]').setValue('group A text')
    await w.get('[data-testid="qq-lab-check"]').trigger('click')
    await w.get('[data-testid="qq-lab-group"]').setValue('b')
    expect(api.assistantLab.mock.calls[0]![1].aborted).toBe(true)
    resolve([{ saved: trace }]); await flushPromises()
    expect(w.find('[data-testid="qq-lab-result"]').exists()).toBe(false)
    expect(w.get<HTMLTextAreaElement>('[data-testid="qq-lab-question"]').element.value).toBe('')
    await w.setProps({ draft: { ...saved, sandbox: true } })
    expect(w.find('[data-testid="qq-lab-check"]').exists()).toBe(false)
  })
})
