import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh/channelMonitorV2'
import common from '@/i18n/locales/zh/common'
import resources from '@/i18n/locales/zh/admin/resources'
import type { AdminGroup, AccountListItem, IntelligenceQuestion, TestPlan } from '@/types'
import IntelligencePolicyPanel from '../IntelligencePolicyPanel.vue'
import IntelligencePolicyResults from '../IntelligencePolicyResults.vue'

const api = vi.hoisted(() => ({
  candidates: vi.fn(),
  scope: vi.fn(),
  workflow: vi.fn(),
  create: vi.fn(),
  update: vi.fn(),
  run: vi.fn(),
  overview: vi.fn(),
  art: vi.fn(),
  review: vi.fn(),
  budget: vi.fn(),
  retry: vi.fn(),
  release: vi.fn(),
}))
vi.mock('@/api/admin', () => ({
  adminAPI: {
    groups: { getModelAllowlistCandidates: api.candidates },
    tests: { createPlan: api.create, updatePlan: api.update, runPlan: api.run, retryResult: api.retry },
  },
}))
vi.mock('@/api/admin/intelligence', () => ({
  intelligenceScope: api.scope,
  getIntelligenceWorkflow: api.workflow,
  policyOverview: api.overview,
  policyArtwork: api.art,
  releaseIntelligenceHold: api.release,
  reviewPolicyArtwork: api.review,
}))
vi.mock('@/api/admin/qualityOperations', () => ({ qualityOperationsAPI: { get: api.budget } }))
const i18n = () => createI18n({
  legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false,
  messages: { zh: { ...zh, ...common, admin: resources } },
})
const groups = [
  { id: 1, name: 'Pro', platform: 'openai', status: 'active', model_allowlist: { enabled: true, models: ['gpt-*'] } },
  { id: 2, name: 'Plus', platform: 'openai', status: 'active' },
  { id: 3, name: 'Other', platform: 'anthropic', status: 'active' },
  { id: 4, name: 'Claude Plus', platform: 'anthropic', status: 'active' },
  { id: 5, name: 'Flash', platform: 'gemini', status: 'active' },
  { id: 6, name: 'Disabled', platform: 'gemini', status: 'inactive' },
  { id: 7, name: 'Router', platform: 'composite', status: 'active' },
  { id: 8, name: 'Classifier', platform: 'typesafe', status: 'active' },
  { id: 9, name: 'Unknown', platform: 'unknown', status: 'active' },
] as AdminGroup[]
const accounts = [
  { id: 1, name: 'A', group_ids: [1, 3] },
  { id: 2, name: 'B', group_ids: [1, 2] },
  { id: 3, name: 'C', group_ids: [2] },
  { id: 4, name: 'Image Only', group_ids: [1, 2] },
] as AccountListItem[]
const defaultQuestions: IntelligenceQuestion[] = [
  { id: 'candy', kind: 'number', name: '糖果', prompt: '糖果题', answer: 21, enabled: true },
  { id: 'pelican', kind: 'html', name: '鹈鹕', prompt: '鹈鹕题', enabled: true },
]
const workflowQuestions: IntelligenceQuestion[] = [
  defaultQuestions[0],
  { id: 'fingerprint', kind: 'fingerprint', name: '指纹', prompt: '', enabled: true },
  { id: 'capability', kind: 'capability', name: '随机题', prompt: '', enabled: true },
  defaultQuestions[1],
]
const plan = {
  id: 9,
  name: 'OpenAI',
  enabled: true,
  group_ids: [1],
  model_ids: ['gpt-a'],
  protection: {
    enabled: false,
    rules: [],
    intelligence: { auto_isolate: true, interval_minutes: 60, cooldown_minutes: 30, recovery_passes: 2 },
  },
} as TestPlan
const defaults = {
  results: [
    {
      result_id: 5,
      account_id: 1,
      account_name: 'A',
      model: 'gpt-a',
      verdict: 'pass',
      artwork: 'default',
      reviewed: '',
      evidence: { auto_verdict: 'pass', checks: [{ key: 'http_429', status: 'pass', detail: '0/3' }] },
      finished_at: '2026-11-26T11:00:00Z',
    },
  ],
  states: [
    {
      account_id: 2,
      account_name: 'B',
      model: 'gpt-a',
      blocked: true,
      passes: 1,
      verdict: 'confirmed',
      next_check: '2026-11-26T11:30:00Z',
    },
  ],
}
function mountPanel(plans: TestPlan[] = [], initialPlanId?: number, catalogReady = true) {
  return mount(IntelligencePolicyPanel, {
    attachTo: document.body,
    props: { groups, accounts, plans, initialPlanId, catalogReady },
    global: {
      plugins: [i18n()],
      stubs: {
        IntelligencePolicyResults: true,
        BaseDialog: {
          props: ['show', 'title'],
          template: `<div v-if="show" role="dialog"><h3>{{ title }}</h3><button data-close-dialog @click="$emit('close')">Close</button><slot/><slot name="footer"/></div>`,
        },
      },
    },
  })
}
beforeEach(() => {
  vi.resetAllMocks()
  api.candidates.mockImplementation(async (id: number) => {
    if (id === 3) return ['claude-sonnet', 'claude-opus']
    if (id === 4) return ['claude-sonnet', 'claude-haiku']
    if (id === 5) return ['gemini-flash']
    return id === 1 ? ['gpt-a', 'gpt-b', 'gpt-pro'] : ['gpt-a', 'gpt-b', 'outside']
  })
  api.scope.mockResolvedValue({ targets: 4, account_ids: [1, 2, 3], group_counts: { 1: 2, 2: 2 } })
  api.workflow.mockResolvedValue({ revision: '', questions: defaultQuestions })
  api.create.mockResolvedValue(plan)
  api.budget.mockResolvedValue({ config: { budget_enabled: false } })
  api.overview.mockResolvedValue(defaults)
  api.art.mockResolvedValue('<svg/>')
})
describe('intelligence monitoring policy', () => {
  it('ignores saved limits when the budget is disabled and shows configured limits when enabled', async () => {
    const limits = { daily_requests: 500, daily_tokens: 20000000, account_daily_requests: 50, account_daily_tokens: 0 }
    api.budget.mockResolvedValueOnce({ config: { ...limits, budget_enabled: false } })
    const w = mountPanel()
    await w.get('[data-new-policy]').trigger('click')
    await flushPromises()
    const summary = w.get('aside')
    expect(summary.text()).toContain('当前未限制质量检测预算')
    expect(summary.text()).not.toContain('每日预算')

    api.budget.mockResolvedValueOnce({ config: { ...limits, budget_enabled: true } })
    w.vm.refresh()
    await flushPromises()
    expect(summary.text()).toContain('全站 500 次 / 20,000,000 tokens，每账号 50 次 / 不限 tokens')
    expect(summary.text()).not.toContain('当前未限制质量检测预算')
    w.unmount()
  })
  it('distinguishes a pending or failed budget lookup from an unlimited budget', async () => {
    let fail!: () => void
    api.budget.mockImplementationOnce(() => new Promise((_, reject) => { fail = () => reject(new Error('offline')) }))
    const w = mountPanel()
    await w.get('[data-new-policy]').trigger('click')
    const summary = w.get('aside')
    expect(summary.text()).toContain('加载中')
    expect(summary.text()).not.toContain('当前未限制质量检测预算')
    fail()
    await flushPromises()
    expect(summary.text()).toContain('检测预算暂时无法读取')
    expect(summary.text()).not.toContain('当前未限制质量检测预算')
    w.unmount()
  })
  it('offers active text platforms, restricts selection to one platform and saves only shared models', async () => {
    const w = mountPanel()
    await w.get('[data-new-policy]').trigger('click')
    for (const id of [6, 7, 8, 9]) expect(w.find(`input[value="${id}"]`).exists()).toBe(false)
    expect(w.text()).toContain('Anthropic')
    expect(w.text()).toContain('Gemini')
    await w.get('input[value="3"]').setValue(true)
    await flushPromises()
    expect(api.candidates).toHaveBeenCalledWith(3, 'anthropic', { intelligence: true })
    for (const id of [1, 5]) expect(w.get(`input[value="${id}"]`).attributes('disabled')).toBeDefined()
    await w.get('input[value="claude-opus"]').setValue(true)
    await flushPromises()
    await w.get('input[value="4"]').setValue(true)
    await flushPromises()
    expect(w.find('input[value="claude-opus"]').exists()).toBe(false)
    expect(w.find('input[value="claude-haiku"]').exists()).toBe(false)
    expect(api.scope).toHaveBeenLastCalledWith([3, 4], ['claude-sonnet'], [], expect.any(AbortSignal))
    expect(api.scope).not.toHaveBeenCalledWith([3, 4], ['claude-opus'], [], expect.any(AbortSignal))
    const select = w.get<HTMLSelectElement>('[data-intelligence-effort]').element
    expect(select.disabled).toBe(true)
    expect(Array.from(select.options, o => o.value)).toEqual(['default'])
    expect(w.find('[role=status]').exists()).toBe(false)
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(api.create).toHaveBeenCalledWith(expect.objectContaining({
      group_ids: [3, 4], model_ids: ['claude-sonnet'], reasoning_effort: 'default',
      protection: expect.objectContaining({ intelligence: expect.objectContaining({ model_default_effort: true }) }),
    }))
    w.unmount()
  })
  it('clears stale scope and models when switching platforms in an existing policy', async () => {
    const w = mountPanel([{ ...plan, reasoning_effort: 'medium' }])
    await w.get('[data-edit-policy]').trigger('click')
    await flushPromises()
    expect(w.get<HTMLSelectElement>('[data-intelligence-effort]').element.value).toBe('medium')
    const gemini = w.get('input[value="5"]')
    expect(gemini.attributes('disabled')).toBeDefined()
    await w.get('input[value="1"]').setValue(false)
    expect(gemini.attributes('disabled')).toBeUndefined()
    expect(w.find('input[value="gpt-a"]').exists()).toBe(false)
    expect(w.get('[data-save-policy]').attributes('disabled')).toBeDefined()
    expect(w.find('aside dl').exists()).toBe(false)
    await gemini.setValue(true)
    await flushPromises()
    expect(api.candidates).toHaveBeenLastCalledWith(5, 'gemini', { intelligence: true })
    expect(api.scope).toHaveBeenLastCalledWith([5], ['gemini-flash'], [], expect.any(AbortSignal))
    const saved = { ...plan, group_ids: [5], model_ids: ['gemini-flash'], reasoning_effort: '' }
    api.update.mockResolvedValue(saved)
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(api.update).toHaveBeenCalledWith(9, expect.objectContaining({
      group_ids: [5], model_ids: ['gemini-flash'], reasoning_effort: 'default',
    }))
    await w.get('[data-edit-policy]').trigger('click')
    await flushPromises()
    expect(w.get<HTMLInputElement>('input[value="5"]').element.checked).toBe(true)
    expect(w.get<HTMLInputElement>('input[value="gemini-flash"]').element.checked).toBe(true)
    expect(w.get<HTMLSelectElement>('[data-intelligence-effort]').element.value).toBe('default')
    w.unmount()
  })
  it('previews the server-supported account-model pairs across multiple groups and saves the selected policy', async () => {
    const w = mountPanel()
    await flushPromises()
    expect(w.findAll('[data-policy-id]')).toHaveLength(0)
    expect(w.find('[data-save-policy]').exists()).toBe(false)
    expect(api.scope).not.toHaveBeenCalled()
    await w.get('[data-new-policy]').trigger('click')
    for (const id of [1, 2]) await w.get('input[value="' + id + '"]').setValue(true)
    await flushPromises()
    expect(w.find('input[value="gpt-pro"]').exists()).toBe(false)
    expect(w.find('input[value="outside"]').exists()).toBe(false)
    expect(w.find('input[type=search], [data-plan-exclusions]').exists()).toBe(false)
    for (const model of ['gpt-a', 'gpt-b']) await w.get('input[value="' + model + '"]').setValue(true)
    await flushPromises()
    expect(api.scope).toHaveBeenLastCalledWith([1, 2], ['gpt-a', 'gpt-b'], [], expect.any(AbortSignal))
    expect(w.text()).toContain('3 个去重账号，2 个所选模型，共 4 个支持')
    expect(w.text()).toContain('1 个跨所选分组共享的账号')
    expect(w.text()).toContain('预计每天约 192 次请求')
    expect(w.get('aside ul').findAll('li')).toHaveLength(3)
    expect(w.get('aside ul').text()).not.toContain('Image Only')
    await w.get('[data-intelligence-effort]').setValue('medium')
    await flushPromises()
    expect(w.text()).toContain('答错一次或连续三轮返回 HTTP 429')
    expect(w.text()).toContain('行为指纹')
    expect(w.text()).not.toContain('Codex 状态')
    await w.get('#intelligence-auto-isolate').trigger('click')
    expect(w.text()).toContain('也会影响 Other')
    expect(w.get<HTMLInputElement>('[data-pause-on-any]').element.checked).toBe(false)
    await w.get('[data-pause-on-any]').setValue(true)
    expect(w.text()).toContain('原触发模型全部恢复后')
    const save = w.get('[data-save-policy]')
    expect(save.attributes('disabled')).toBeUndefined()
    const interval = w.get('input[type="number"]')
    await interval.setValue('0')
    expect(save.attributes('disabled')).toBeDefined()
    await interval.setValue('120')
    expect(w.text()).toContain('预计每天约 96 次请求')
    await save.trigger('click')
    await flushPromises()
    expect(api.create).toHaveBeenCalledWith(
      expect.objectContaining({
        group_ids: [1, 2],
        model_ids: ['gpt-a', 'gpt-b'],
        reasoning_effort: 'medium',
        protection: {
          enabled: false,
          rules: [],
          intelligence: {
            auto_isolate: true,
            pause_on_any: true,
            model_default_effort: false,
            interval_minutes: 120,
            cooldown_minutes: 30,
            recovery_passes: 2,
          },
        },
      }),
    )
    expect(api.create.mock.calls[0][0]).not.toHaveProperty('excluded_account_ids')
    expect(w.emitted('changed')).toHaveLength(1)
    expect(w.find('[role="dialog"]').exists()).toBe(false)
    w.unmount()
  })
  it('configures independent diagnostic probes, estimates their traffic and validates enabled intervals', async () => {
    const w = mountPanel()
    await w.get('[data-new-policy]').trigger('click')
    await w.get('input[value="1"]').setValue(true)
    await flushPromises()
    await w.get('input[value="gpt-a"]').setValue(true)
    await flushPromises()
    const fingerprint = w.get('#intelligence-fingerprint-probe')
    const capability = w.get('#intelligence-capability-probe')
    expect(w.text()).toContain('3 份有效样本')
    expect(w.text()).toContain('相对置信度达到 75%')
    expect(fingerprint.attributes('aria-checked')).toBe('false')
    expect(w.get<HTMLInputElement>('[data-fingerprint-interval]').element.disabled).toBe(true)
    expect(w.get<HTMLInputElement>('[data-capability-interval]').element.disabled).toBe(true)
    await fingerprint.trigger('click')
    await capability.trigger('click')
    await flushPromises()
    expect(w.text()).toContain('新增诊断请求约 13.7 次 / 天')
    const invalid = w.get<HTMLInputElement>('[data-fingerprint-interval]')
    await invalid.setValue('0')
    expect(w.get('[data-save-policy]').attributes('disabled')).toBeDefined()
    await invalid.setValue('24')
    await w.get('[data-capability-interval]').setValue('168')
    api.create.mockResolvedValue({
      ...plan,
      protection: { ...plan.protection!, intelligence: {
        ...plan.protection!.intelligence,
        fingerprint_probe_enabled: true,
        fingerprint_interval_hours: 24,
        capability_probe_enabled: true,
        capability_interval_hours: 168,
      } },
    })
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(api.create).toHaveBeenCalledWith(expect.objectContaining({
      protection: expect.objectContaining({ intelligence: expect.objectContaining({
        fingerprint_probe_enabled: true,
        fingerprint_interval_hours: 24,
        capability_probe_enabled: true,
        capability_interval_hours: 168,
      }) }),
    }))
    w.unmount()
  })
  it('offers each enabled step in order, starts with all on and saves only disabled IDs for the chosen groups', async () => {
    api.workflow.mockResolvedValue({ revision: 'v1', questions: [
      ...workflowQuestions, { ...defaultQuestions[0], id: 'q-hidden', enabled: false },
    ] })
    const w = mountPanel()
    await w.get('[data-new-policy]').trigger('click')
    for (const id of [1, 2]) await w.get(`input[value="${id}"]`).setValue(true)
    await flushPromises()
    await w.get('input[value="gpt-a"]').setValue(true)
    await flushPromises()
    const steps = w.findAll('ol [role="switch"]')
    expect(steps.map(step => step.attributes('id'))).toEqual(workflowQuestions.map(q => 'intelligence-step-' + q.id))
    expect(steps.every(step => step.attributes('aria-checked') === 'true')).toBe(true)
    expect(w.text()).toContain('已开启 4/4 项')
    expect(w.get('aside').text()).toContain('糖果 → 指纹 → 随机题 → 鹈鹕')
    expect(w.get('aside').text()).toContain('预计每天约 768 次请求')
    await steps[1].trigger('click')
    expect(w.get('aside').text()).toContain('糖果 → 随机题 → 鹈鹕')
    expect(w.get('aside').text()).toContain('预计每天约 480 次请求')
    expect(w.text()).not.toContain('独立诊断检测')
    for (const index of [2, 3, 0]) await steps[index].trigger('click')
    const save = w.get('[data-save-policy]')
    expect(save.attributes('disabled')).toBeDefined()
    expect(w.get('[role="alert"]').text()).toContain('请至少开启一项检测')
    expect(w.get('aside').text()).not.toContain('预计每天约')
    await steps[2].trigger('click')
    expect(save.attributes('disabled')).toBeUndefined()
    expect(w.get('aside').text()).toContain('预计每天约 288 次请求')
    await save.trigger('click')
    await flushPromises()
    expect(api.create.mock.calls[0][0]).toMatchObject({
      group_ids: [1, 2],
      protection: { intelligence: { disabled_question_ids: ['candy', 'fingerprint', 'pelican'] } },
    })
    w.unmount()
  })
  it('counts workflow probes once and clears a paused independent schedule only when its step is disabled', async () => {
    const schedules = {
      fingerprint_probe_enabled: true, fingerprint_interval_hours: 48,
      capability_probe_enabled: true, capability_interval_hours: 72,
    }
    const inline: TestPlan = {
      ...plan,
      protection: { ...plan.protection!, intelligence: {
        ...plan.protection!.intelligence!, ...schedules,
        questions: workflowQuestions,
      } },
    }
    api.workflow.mockResolvedValue({ revision: 'v1', questions: workflowQuestions })
    const w = mountPanel([inline])
    await w.get('[data-edit-policy]').trigger('click')
    await flushPromises()
    for (const kind of ['fingerprint', 'capability']) {
      expect(w.find(`#intelligence-${kind}-probe`).exists()).toBe(false)
      expect(w.find(`[data-${kind}-interval]`).exists()).toBe(false)
    }
    expect(w.text()).not.toContain('独立诊断检测')
    expect(w.text()).toContain('糖果 → 指纹 → 随机题 → 鹈鹕')
    expect(w.text()).toContain('预计每天约 768 次请求')
    expect(w.text()).not.toContain('新增诊断请求约')
    api.update.mockResolvedValueOnce(inline)
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(api.update.mock.calls[0][1].protection.intelligence).toMatchObject(schedules)
    await w.get('[data-edit-policy]').trigger('click')
    await flushPromises()
    await w.get('#intelligence-step-fingerprint').trigger('click')
    expect(w.text()).not.toContain('独立诊断检测')
    expect(w.text()).not.toContain('新增诊断请求约')
    api.update.mockResolvedValueOnce(inline)
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(api.update.mock.calls[1][1].protection.intelligence).toMatchObject({
      ...schedules, fingerprint_probe_enabled: false, disabled_question_ids: ['fingerprint'],
    })
    w.unmount()
  })
  it('restores skipped checks by ID from the latest workflow and allows enabling them again', async () => {
    const existing = {
      ...plan,
      protection: { ...plan.protection!, intelligence: {
        ...plan.protection!.intelligence!, questions: [defaultQuestions[0]], disabled_question_ids: ['pelican'],
      } },
    }
    api.workflow.mockResolvedValue({ revision: 'v2', questions: [
      { ...defaultQuestions[1], name: '新题名' }, workflowQuestions[2], defaultQuestions[0],
    ] })
    const w = mountPanel([existing])
    const row = w.get('[data-policy-id="9"]')
    expect(row.text()).toContain('糖果')
    expect(row.text()).not.toContain('鹈鹕')
    await w.get('[data-edit-policy]').trigger('click')
    await flushPromises()
    const step = w.get('#intelligence-step-pelican')
    expect(step.attributes('aria-checked')).toBe('false')
    expect(w.get('aside').text()).toContain('随机题 → 糖果')
    expect(w.get('#intelligence-fingerprint-probe').attributes('disabled')).toBeUndefined()
    expect(w.find('#intelligence-capability-probe').exists()).toBe(false)
    await step.trigger('click')
    expect(w.get('aside').text()).toContain('新题名 → 随机题 → 糖果')
    api.update.mockResolvedValueOnce(plan)
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    const saved = api.update.mock.calls[0][1].protection.intelligence
    expect(saved.disabled_question_ids).toEqual([])
    expect(saved).not.toHaveProperty('questions')
    w.unmount()
  })
  it('keeps skips for temporarily unchecked questions without blocking independent diagnostics', async () => {
    api.workflow.mockResolvedValue({ revision: 'v3', questions: workflowQuestions.map(q =>
      q.kind === 'capability' ? { ...q, enabled: false } : q,
    ) })
    const w = mountPanel([{ ...plan, protection: { ...plan.protection!, intelligence: {
      ...plan.protection!.intelligence!, disabled_question_ids: ['capability'],
    } } }])
    await w.get('[data-edit-policy]').trigger('click')
    await flushPromises()
    expect(w.find('#intelligence-step-capability').exists()).toBe(false)
    await w.get('#intelligence-capability-probe').trigger('click')
    api.update.mockResolvedValueOnce(plan)
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(api.update.mock.calls[0][1].protection.intelligence).toMatchObject({
      capability_probe_enabled: true, disabled_question_ids: ['capability'],
    })
    w.unmount()
  })
  it('blocks saving until the workflow loads and supports skipping a default step after retry', async () => {
    api.workflow.mockRejectedValueOnce(new Error('offline'))
    const w = mountPanel([plan])
    await w.get('[data-edit-policy]').trigger('click')
    await flushPromises()
    expect(w.get('[data-save-policy]').attributes('disabled')).toBeDefined()
    expect(w.find('#intelligence-capability-probe').exists()).toBe(false)
    await w.get('[data-retry-workflow]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('已开启 2/2 项')
    await w.get('#intelligence-step-candy').trigger('click')
    expect(w.text()).not.toContain('糖果题参考答案')
    expect(w.get('aside').text()).toContain('预计每天约 96 次请求')
    api.update.mockResolvedValueOnce(plan)
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(api.update.mock.calls[0][1].protection.intelligence.disabled_question_ids).toEqual(['candy'])
    w.unmount()
  })
  it('keeps a failed edit in the dialog and updates the list only after a successful retry', async () => {
    const w = mountPanel([plan])
    await w.get('[data-edit-policy]').trigger('click')
    await flushPromises()
    await w.get('[data-policy-name]').setValue('Nightly')
    api.update.mockRejectedValueOnce(new Error('Save failed'))
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(w.get('[role="dialog"] [role="alert"]').text()).toBe('Save failed')
    expect(w.get<HTMLInputElement>('[data-policy-name]').element.value).toBe('Nightly')
    expect(w.get('[data-policy-id="9"]').text()).toContain('OpenAI')

    api.update.mockResolvedValueOnce({ ...plan, name: 'Nightly' })
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(w.find('[role="dialog"]').exists()).toBe(false)
    expect(w.get('[data-policy-id="9"]').text()).toContain('Nightly')
    w.unmount()
  })
  it('uses the common efforts from scope and restores the preferred level when targets change back', async () => {
    api.scope.mockImplementation(async (_groups, models: string[]) => ({
      targets: models.length, account_ids: [1], group_counts: { 1: 1 },
      reasoning_efforts: models.length === 1 ? ['high', 'xhigh', 'max'] : ['high'],
    }))
    const w = mountPanel([{ ...plan, reasoning_effort: 'xhigh' }])
    await w.get('[data-edit-policy]').trigger('click')
    await flushPromises()
    const select = w.get<HTMLSelectElement>('[data-intelligence-effort]')
    expect(Array.from(select.element.options, o => o.value)).toEqual(['default', 'high', 'xhigh', 'max'])
    expect(select.element.value).toBe('xhigh')
    await select.setValue('max')
    await w.get('input[value="gpt-b"]').setValue(true)
    await flushPromises()
    expect(select.element.value).toBe('default')
    expect(w.get('[role="status"]').text()).toContain('max')
    await w.get('input[value="gpt-b"]').setValue(false)
    await flushPromises()
    expect(select.element.value).toBe('max')
    expect(w.find('[role="status"]').exists()).toBe(false)
    w.unmount()
  })
  it('saves model default when the server explicitly reports no common effort', async () => {
    api.scope.mockResolvedValue({ targets: 1, account_ids: [1], group_counts: { 1: 1 }, reasoning_efforts: [] })
    const w = mountPanel([{ ...plan, reasoning_effort: 'high' }])
    await w.get('[data-edit-policy]').trigger('click')
    await flushPromises()
    const select = w.get<HTMLSelectElement>('[data-intelligence-effort]').element
    expect(Array.from(select.options, o => o.value)).toEqual(['default'])
    expect(w.get('[role="status"]').text()).toContain('high')
    api.update.mockResolvedValue(plan)
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(api.update).toHaveBeenCalledWith(9, expect.objectContaining({ reasoning_effort: 'default' }))
    w.unmount()
  })
  it('restores and submits an explicitly selected model-default effort', async () => {
    const existing = {
      ...plan,
      reasoning_effort: '',
      protection: { ...plan.protection!, intelligence: { ...plan.protection!.intelligence!, model_default_effort: true } },
    }
    const w = mountPanel([existing])
    await w.get('[data-policy-id="9"] [data-edit-policy]').trigger('click')
    expect(w.get('[role="dialog"] h3').text()).toContain('OpenAI')
    await flushPromises()
    expect(w.get<HTMLSelectElement>('[data-intelligence-effort]').element.value).toBe('default')
    api.update.mockResolvedValue(existing)
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(api.update).toHaveBeenCalledWith(
      9,
      expect.objectContaining({
        reasoning_effort: 'default',
        protection: expect.objectContaining({ intelligence: expect.objectContaining({ model_default_effort: true }) }),
      }),
    )
    w.unmount()
  })
  it('adds a second automatic-scope policy independently of an existing policy and discards cancelled drafts', async () => {
    const existing = { ...plan, excluded_account_ids: [1] }
    const w = mountPanel([existing])
    await w.get('[data-new-policy]').trigger('click')
    expect(w.get('[role="dialog"] h3').text()).toBe('新增策略')
    expect(w.get('[data-policy-id="9"]').isVisible()).toBe(true)
    await w.get('input[value="1"]').setValue(true)
    await flushPromises()
    let finishCancelled!: () => void
    api.scope.mockImplementationOnce(() => new Promise((resolve) => {
      finishCancelled = () => resolve({ targets: 1, account_ids: [1], group_counts: { 1: 1 } })
    }))
    await w.get('input[value="gpt-a"]').setValue(true)
    await w.get('[data-cancel-policy]').trigger('click')
    expect(api.create).not.toHaveBeenCalled()
    expect(api.update).not.toHaveBeenCalled()

    await w.get('[data-new-policy]').trigger('click')
    expect(w.get<HTMLInputElement>('input[value="1"]').element.checked).toBe(false)
    await w.get('[data-policy-name]').setValue('Plus Nightly')
    await w.get('input[value="2"]').setValue(true)
    await flushPromises()
    api.scope.mockResolvedValueOnce({ targets: 2, account_ids: [2, 3], group_counts: { 2: 2 } })
    await w.get('input[value="gpt-a"]').setValue(true)
    await flushPromises()
    finishCancelled()
    await flushPromises()
    expect(api.scope).toHaveBeenLastCalledWith([2], ['gpt-a'], [], expect.any(AbortSignal))
    expect(w.text()).toContain('2 个去重账号，1 个所选模型，共 2 个支持')
    api.create.mockImplementationOnce(async (payload) => ({ ...payload, id: 15 }))
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(api.create).toHaveBeenCalledWith(expect.objectContaining({ name: 'Plus Nightly', group_ids: [2], model_ids: ['gpt-a'] }))
    expect(api.create.mock.calls[0][0]).not.toHaveProperty('excluded_account_ids')
    expect(api.update).not.toHaveBeenCalled()
    expect(w.findAll('[data-policy-id]')).toHaveLength(2)
    expect(w.get('[data-policy-id="15"]').text()).toContain('Plus Nightly')
    w.unmount()
  })
  it('honors saved legacy exceptions and only clears them when the administrator saves that change', async () => {
    const existing = { ...plan, group_ids: [1, 2], excluded_account_ids: [2] }
    const w = mountPanel([existing])
    api.scope.mockImplementation(async (_groups, _models, excluded: number[]) => excluded.includes(2)
      ? { targets: 1, account_ids: [1], group_counts: { 1: 1, 2: 0 } }
      : { targets: 2, account_ids: [1, 2], group_counts: { 1: 2, 2: 1 } })
    api.update.mockImplementation(async (id, payload) => ({ ...existing, ...payload, id }))
    await w.get('[data-policy-id="9"] [data-edit-policy]').trigger('click')
    await flushPromises()
    expect(w.find('[data-plan-exclusions]').exists()).toBe(false)
    expect(api.scope).toHaveBeenLastCalledWith([1, 2], ['gpt-a'], [2], expect.any(AbortSignal))
    expect(w.text()).toContain('1 个去重账号')
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(api.update.mock.calls[0][1]).not.toHaveProperty('excluded_account_ids')

    await w.get('[data-policy-id="9"] [data-edit-policy]').trigger('click')
    await w.get('[data-clear-legacy-exclusions]').setValue(true)
    await flushPromises()
    expect(api.scope).toHaveBeenLastCalledWith([1, 2], ['gpt-a'], [], expect.any(AbortSignal))
    expect(w.text()).toContain('2 个去重账号')
    expect(w.text()).toContain('1 个跨所选分组共享的账号')
    await w.get('[data-cancel-policy]').trigger('click')
    expect(api.update).toHaveBeenCalledTimes(1)

    await w.get('[data-policy-id="9"] [data-edit-policy]').trigger('click')
    await flushPromises()
    expect(api.scope).toHaveBeenLastCalledWith([1, 2], ['gpt-a'], [2], expect.any(AbortSignal))
    await w.get('[data-clear-legacy-exclusions]').setValue(true)
    await flushPromises()
    await w.get('[data-save-policy]').trigger('click')
    await flushPromises()
    expect(api.update).toHaveBeenLastCalledWith(9, expect.objectContaining({ excluded_account_ids: [] }))
    await w.get('[data-policy-id="9"] [data-edit-policy]').trigger('click')
    expect(w.find('[data-clear-legacy-exclusions]').exists()).toBe(false)
    w.unmount()
  })
  it('dispatches run, enable, disable and results for the selected row', async () => {
    const second = { ...plan, id: 15, name: 'Second', enabled: false }
    const legacy = { ...plan, id: 20, name: 'Legacy', protection: { enabled: false, rules: [] } }
    const w = mountPanel([plan, second, legacy])
    expect(w.findAll('[data-policy-id]')).toHaveLength(2)
    expect(w.find('[data-policy-id="20"]').exists()).toBe(false)
    expect(w.findComponent(IntelligencePolicyResults).exists()).toBe(false)
    const row = w.get('[data-policy-id="15"]')
    expect(row.text()).toContain('糖果题 → 鹈鹕')
    api.update.mockImplementation(async (id, payload) => ({ ...second, ...payload, id }))
    await row.get('[data-toggle-policy]').trigger('click')
    await flushPromises()
    expect(api.update).toHaveBeenLastCalledWith(15, { enabled: true })
    await row.get('[data-toggle-policy]').trigger('click')
    await flushPromises()
    expect(api.update).toHaveBeenLastCalledWith(15, { enabled: false })
    await w.get('[data-policy-id="15"] [data-policy-results]').trigger('click')
    expect(w.getComponent(IntelligencePolicyResults).props('plan').id).toBe(15)
    expect(w.get('[role=dialog] h3').text()).toContain('检测结果 · Second')
    expect(w.findAll('[data-policy-id]')).toHaveLength(2)
    await w.get('[data-close-dialog]').trigger('click')
    await w.get('[data-policy-id="9"] [data-run-policy]').trigger('click')
    await flushPromises()
    expect(api.run).toHaveBeenCalledWith(9)
    w.unmount()
  })
  it('keeps the latest scope and budget when a previous model selection resolves late', async () => {
    const w = mountPanel([{ ...plan, group_ids: [1, 2] }])
    await w.get('[data-policy-id="9"] [data-edit-policy]').trigger('click')
    await flushPromises()
    const stale = { targets: 4, account_ids: [1, 2, 3], group_counts: { 1: 2, 2: 2 } }
    const latest = { targets: 2, account_ids: [2, 3], group_counts: { 1: 1, 2: 2 } }
    let finishStale!: () => void
    api.scope.mockImplementationOnce(() => new Promise((resolve) => { finishStale = () => resolve(stale) }))
    await w.get('input[value="gpt-b"]').setValue(true)
    expect(api.scope).toHaveBeenLastCalledWith([1, 2], ['gpt-a', 'gpt-b'], [], expect.any(AbortSignal))
    api.scope.mockResolvedValueOnce(latest)
    await w.get('input[value="gpt-a"]').setValue(false)
    await flushPromises()
    finishStale()
    await flushPromises()
    expect(api.scope).toHaveBeenLastCalledWith([1, 2], ['gpt-b'], [], expect.any(AbortSignal))
    expect(w.text()).toContain('2 个去重账号，1 个所选模型，共 2 个支持')
    expect(w.text()).toContain('预计每天约 96 次请求')
    expect(w.get('aside ul').findAll('li')).toHaveLength(2)
    w.unmount()
  })
  it('opens results for the linked policy after the first catalog load', async () => {
    const second = { ...plan, id: 15, name: 'Second' }
    const w = mountPanel([], 15, false)
    await w.setProps({ plans: [plan, second], catalogReady: true })
    await flushPromises()
    expect(w.getComponent(IntelligencePolicyResults).props('plan').id).toBe(15)
    expect(w.get('[role=dialog] h3').text()).toContain('检测结果 · Second')
    expect(w.findAll('[data-policy-id]')).toHaveLength(2)
    await w.get('[data-close-dialog]').trigger('click')
    expect(w.findAll('[data-policy-id]')).toHaveLength(2)
    expect(w.findComponent(IntelligencePolicyResults).exists()).toBe(false)
    w.unmount()
  })
  it('shows inconclusive fingerprints as normal while retaining the original diagnostic evidence', async () => {
    const probe = {
      id: 1, account_id: 9, account_name: 'OpenAI', model: 'gpt-a', kind: 'fingerprint',
      status: 'pass', finished_at: '2026-10-27T12:00:10Z',
    }
    api.overview.mockResolvedValueOnce({ states: [], results: [], probes: [
      { ...probe, reason: 'reference analysis failed', detail: { status: 'unknown' } },
      { ...probe, id: 2, status: 'fail' },
      { ...probe, id: 3, kind: 'capability' },
      { ...probe, id: 4, status: 'fail', detail: { execution_failed: true } },
    ] })
    const w = mount(IntelligencePolicyResults, {
      props: { plan, refreshKey: 0 },
      global: { plugins: [i18n()], stubs: { BaseDialog: true } },
    })
    await flushPromises()
    const rows = w.get('[data-testid=intelligence-probe-results]').findAll('li')
    expect(rows.map(row => row.get('.badge').text())).toEqual(['正常', '异常', '通过', '请求失败'])
    expect(rows[0].text()).toContain('reference analysis failed')
    expect(rows[0].get('pre').text()).toContain('"status": "unknown"')
    expect(w.find('[data-testid=capability-comparison]').exists()).toBe(false)
    w.unmount()
  })
  it('uses the full comparison for each probe, excluding unknowns from rates and self from passing peers', async () => {
    const probe = {
      account_id: 9, account_name: 'OpenAI', model: 'gpt-a', kind: 'capability',
      status: 'pass', finished_at: '2026-10-27T12:00:10Z', comparison_id: 'set-a',
    }
    api.overview.mockResolvedValueOnce({
      states: [], results: [],
      probes: [
        { ...probe, id: 1 },
        { ...probe, id: 2, account_id: 10, status: 'fail', detail: { passed: 1, samples: 3 } },
        { ...probe, id: 3, account_id: 11, status: 'unknown', detail: { execution_failed: true } },
        { ...probe, id: 4, kind: 'fingerprint' },
        { ...probe, id: 5, comparison_id: 'missing' },
        { ...probe, id: 6, comparison_id: undefined },
      ],
      capability_comparisons: {
        'set-a': {
          source: 'workflow', mapped_model: 'gpt-b', reasoning_effort: 'high', platform: 'openai', protocol: 'chat_completions',
          passed: 2, failed: 1, unknown: 3,
          channels: [
            { channel_tag_id: 7, channel_tag_name: '北区', passed: 1, failed: 0, unknown: 1 },
            { channel_tag_id: 9, channel_tag_name: '北区', passed: 1, failed: 0, unknown: 0 },
            { channel_tag_id: 8, passed: 0, failed: 1, unknown: 0 },
            { passed: 0, failed: 0, unknown: 2 },
          ],
        },
      },
    })
    const w = mount(IntelligencePolicyResults, {
      props: { plan, refreshKey: 0 },
      global: { plugins: [i18n()], stubs: { BaseDialog: true } },
    })
    await flushPromises()
    const comparisons = w.findAll<HTMLDetailsElement>('[data-testid=capability-comparison]')
    expect(comparisons).toHaveLength(3)
    expect(w.text()).toContain('答对 1/3 题')
    const [passed, failed, unknown] = comparisons
    expect(passed.text()).toContain('通过率 66.7%（2/3）')
    expect(passed.text()).toContain('其他通过账号 1 个')
    expect(failed.text()).toContain('其他通过账号 2 个')
    expect(unknown.text()).toContain('其他通过账号 2 个')
    expect(w.find('table').exists()).toBe(false)
    failed.element.open = true
    await failed.trigger('toggle')
    expect(failed.text()).toContain('监测流程 · gpt-b · high')
    expect(failed.text()).toContain('OpenAI · Chat Completions')
    expect(failed.text()).toContain('同一轮使用相同题目、平台、公开模型、映射模型、推理强度和请求协议')
    expect(failed.text()).toContain('统计随本轮结果入库更新')
    expect(failed.text()).toContain('未完成、请求失败或推迟的检测不计分，也不计入通过率')
    expect(failed.findAll('tbody tr').map(row => row.findAll('th, td').map(cell => cell.text()))).toEqual([
      ['全部渠道', '66.7%', '2', '1', '3'],
      ['北区 #7', '100%', '1', '0', '1'],
      ['北区 #9', '100%', '1', '0', '0'],
      ['#8', '0%', '0', '1', '0'],
      ['未标记', '—', '0', '0', '2'],
    ])
    expect(w.findAll('table')).toHaveLength(1)
    w.unmount()
  })
  it('does not imply a passing peer for the only pass or a zero rate for ungraded comparisons', async () => {
    const probe = {
      account_id: 9, account_name: 'OpenAI', model: 'gpt-a', kind: 'capability',
      finished_at: '2026-10-27T12:00:10Z',
    }
    const comparison = {
      source: 'independent', mapped_model: 'gpt-a', reasoning_effort: 'default',
      failed: 0, unknown: 1, channels: [],
    }
    api.overview.mockResolvedValueOnce({
      states: [], results: [],
      probes: [
        { ...probe, id: 1, comparison_id: 'solo', status: 'pass' },
        { ...probe, id: 2, comparison_id: 'ungraded', status: 'unknown' },
      ],
      capability_comparisons: {
        solo: { ...comparison, passed: 1 },
        ungraded: { ...comparison, passed: 0 },
      },
    })
    const w = mount(IntelligencePolicyResults, {
      props: { plan, refreshKey: 0 },
      global: { plugins: [i18n()], stubs: { BaseDialog: true } },
    })
    await flushPromises()
    const [solo, ungraded] = w.findAll<HTMLDetailsElement>('[data-testid=capability-comparison]')
    expect(solo.text()).toContain('暂无其他账号通过')
    solo.element.open = true
    await solo.trigger('toggle')
    expect(solo.text()).toContain('独立检测 · gpt-a · 模型默认档位')
    expect(solo.text()).toContain('无法据此判断整体质量')
    expect(ungraded.text()).toContain('暂无已判定答卷')
    expect(ungraded.text()).not.toContain('%')
    w.unmount()
  })
  it('requires confirmation to release only the selected account-model hold in this plan', async () => {
    const w = mount(IntelligencePolicyResults, {
      props: { plan, refreshKey: 0 },
      global: {
        plugins: [i18n()],
        stubs: {
          BaseDialog: { props: ['show'], template: '<section v-if="show" role="dialog"><slot/><slot name="footer"/></section>' },
          TestResultOutput: true,
        },
      },
    })
    await flushPromises()
    const action = w.get('ul li button')
    await action.trigger('click')
    expect(w.get('[role=dialog]').text()).toContain('B #2 的 gpt-a')
    expect(api.release).not.toHaveBeenCalled()
    await w.get('[role=dialog] .btn-secondary').trigger('click')
    expect(api.release).not.toHaveBeenCalled()
    await action.trigger('click')
    api.overview.mockResolvedValue({ ...defaults, states: [] })
    await w.get('[role=dialog] .btn-primary').trigger('click')
    await flushPromises()
    expect(api.release).toHaveBeenCalledWith(9, 2, 'gpt-a')
    expect(w.find('ul li button').exists()).toBe(false)
    w.unmount()
  })
  it('retries only the selected missing artwork and reloads the authoritative result', async () => {
    const row = { ...defaults.results[0], artwork: 'missing', verdict: 'unknown', retryable_artwork: true }
    api.overview.mockResolvedValueOnce({ results: [row, { ...row, result_id: 6, retryable_artwork: false }], states: [] })
    const w = mount(IntelligencePolicyResults, {
      props: { plan, refreshKey: 0 },
      global: { plugins: [i18n()], stubs: { BaseDialog: true } },
    })
    await flushPromises()
    expect(w.findAll('[data-result-id] button')).toHaveLength(1)
    await w.get('[data-result-id] button').trigger('click')
    await flushPromises()
    expect(api.retry).toHaveBeenCalledWith(5)
    expect(api.art).not.toHaveBeenCalled()
    expect(w.get('[data-result-id]').text()).toContain('默认通过')
    expect(w.text()).toContain('沿用本轮已记录的检测结果')
    w.unmount()
  })
  it('shows only the checks saved for each round when current and historical results appear together', async () => {
    const row = defaults.results[0]
    const current = [
      { key: 'candy', status: 'pass', detail: '21' },
      { key: 'http_429', status: 'pass', detail: '0/3' },
    ]
    const historical = [
      { key: 'fingerprint', status: 'unknown', detail: '' },
      { key: 'codex_state', status: 'unknown', detail: '' },
      ...current,
    ]
    api.overview.mockResolvedValue({
      states: [],
      results: [
        { ...row, evidence: { auto_verdict: 'pass', checks: current } },
        { ...row, result_id: 4, evidence: { auto_verdict: 'unknown', checks: historical } },
      ],
    })
    const w = mount(IntelligencePolicyResults, {
      props: { plan, refreshKey: 0 },
      global: { plugins: [i18n()], stubs: { BaseDialog: true } },
    })
    await flushPromises()
    const checks = w.findAll('[data-result-id]').map(r => r.findAll('dt').map(check => check.text()))
    expect(checks[0]).toEqual(['糖果题 · 通过', '连续三轮 HTTP 429 · 通过'])
    expect(checks[1]).toEqual(['行为指纹 · 未能判定', 'Codex 状态探针 · 未能判定', ...checks[0]])
    w.unmount()
  })
  it('shows failed checks immediately and keeps inconclusive rounds when filtering by issues', async () => {
    const row = defaults.results[0]
    api.overview.mockResolvedValue({ states: [], results: [
      { ...row, result_id: 12, account_id: 8, account_name: 'Same name', model: 'model-A', verdict: 'confirmed',
        evidence: { auto_verdict: 'confirmed', checks: [
          { key: 'candy', status: 'fail', detail: '回答 19，参考答案 21' },
          { key: 'http_429', status: 'pass', detail: '0/3' },
        ] } },
      { ...row, result_id: 11, account_id: 9, account_name: 'Same name', model: 'model-B', verdict: 'unknown',
        error_message: '请求中断', evidence: null },
      ...Array.from({ length: 10 }, (_, i) => ({ ...row, result_id: 10 - i })),
    ] })
    const w = mount(IntelligencePolicyResults, {
      props: { plan, refreshKey: 0 }, global: { plugins: [i18n()], stubs: { BaseDialog: true } },
    })
    await flushPromises()
    expect(w.findAll('[data-result-id]')).toHaveLength(10)
    const failed = w.get('[data-result-id="12"]')
    for (const text of ['Same name', '#8', 'model-A', '糖果题 · 异常', '回答 19，参考答案 21']) expect(failed.text()).toContain(text)
    expect(failed.get('dt').element.closest('details')).toBeNull()
    await w.get('nav button:last-child').trigger('click')
    expect(w.find('[data-result-id="12"]').exists()).toBe(false)
    await w.get('input[type=checkbox]').setValue(true)
    expect(w.findAll('[data-result-id]')).toHaveLength(2)
    expect(w.get('[data-result-id="11"]').text()).toContain('请求中断')
    expect(w.get('[data-result-id="11"]').text()).toContain('该轮未保留分项明细')
    w.unmount()
  })
  it('shows the original candy response and failure without rendering response markup', async () => {
    const original = '  推导暂时没有得出答案。\n<script>alert("raw")</script>\n<b>21</b>  '
    const row = defaults.results[0]
    api.overview.mockResolvedValue({ states: [], results: [
      { ...row, verdict: 'unknown', evidence: {
        auto_verdict: 'unknown', checks: [],
        candy_response_text: original, candy_error_message: 'expected numeric output',
      } },
      { ...row, result_id: 4, evidence: { auto_verdict: 'unknown', checks: [], candy_response_text: '' } },
      { ...row, result_id: 3, evidence: { auto_verdict: 'pass', checks: [] } },
    ] })
    const w = mount(IntelligencePolicyResults, {
      props: { plan, refreshKey: 0 },
      global: { plugins: [i18n()], stubs: { BaseDialog: true } },
    })
    await flushPromises()
    const details = w.get('[data-result-id="5"] [data-candy-response]')
    expect(details.get('summary').text()).toBe('糖果题原始回答')
    expect(details.attributes()).not.toHaveProperty('open')
    expect(details.text()).toContain('失败原因 · expected numeric output')
    expect(details.get('pre').element.textContent).toBe(original)
    expect(details.find('script').exists()).toBe(false)
    expect(details.find('b').exists()).toBe(false)
    expect(w.get('[data-result-id="4"] [data-candy-response]').text()).toContain('本轮响应正文为空')
    expect(w.find('[data-result-id="3"] [data-candy-response]').exists()).toBe(false)
    w.unmount()
  })
  it('loads artwork only when selected and refreshes the final verdict from the server after a veto', async () => {
    const w = mount(IntelligencePolicyResults, {
      props: { plan, refreshKey: 0 },
      global: {
        plugins: [i18n()],
        stubs: {
          BaseDialog: { props: ['show'], template: '<section v-if="show" role="dialog"><slot/><slot name="footer"/></section>' },
          TestResultOutput: true,
        },
      },
    })
    await flushPromises()
    expect(w.text()).toContain('恢复进度 1/2')
    expect(w.text()).toContain('下次复测')
    expect(api.art).not.toHaveBeenCalled()
    await w.get('[data-result-id] button').trigger('click')
    await flushPromises()
    expect(api.art).toHaveBeenCalledWith(5, expect.any(AbortSignal))
    await w.get('textarea').setValue(' 图中没有自行车 ')
    api.overview.mockResolvedValue({
      ...defaults,
      results: [{ ...defaults.results[0], verdict: 'confirmed', reviewed: 'fail', review_reason: '图中没有自行车' }],
    })
    await w
      .findAll('[role=dialog] button')
      .find((b) => b.text() === '否决作品')!
      .trigger('click')
    await flushPromises()
    expect(api.review).toHaveBeenCalledWith(5, 'fail', '图中没有自行车')
    expect(w.find('[role=dialog]').exists()).toBe(false)
    expect(w.get('[data-result-id] details').text()).toContain('连续三轮 HTTP 429 · 通过')
    expect(w.get('[data-result-id]').text()).toContain('图中没有自行车')
    expect(w.get('[data-result-id]').text()).toContain('人工否决')
    expect(w.get('[data-result-id]').text()).toContain('确认降智')
    w.unmount()
  })
})
