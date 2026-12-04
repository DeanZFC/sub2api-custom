import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh'
import en from '@/i18n/locales/en'
import QQBotRecommendationSettings from '../QQBotRecommendationSettings.vue'
import type { QQRecommendationConfig } from '@/api/qqbot'

const api = vi.hoisted(() => ({ recommendationConfig: vi.fn(), saveRecommendations: vi.fn() }))
vi.mock('@/api/qqbot', async original => ({ ...await original<typeof import('@/api/qqbot')>(), qqbotAPI: api }))

function config(overrides: Partial<QQRecommendationConfig> = {}): QQRecommendationConfig {
  return {
    enabled: true,
    intro: '官方清单',
    items: [{ id: 'coding', scenario: '代码', model: 'model-code', note: '适合复杂项目', enabled: true }],
    ...overrides
  }
}

function setup(locale = 'zh') {
  const i18n = createI18n({ legacy: false, locale, messages: { zh, en } })
  return { wrapper: mount(QQBotRecommendationSettings, { global: { plugins: [i18n] } }), t: i18n.global.t }
}

describe('QQ model recommendations', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    api.recommendationConfig.mockResolvedValue(config())
    api.saveRecommendations.mockImplementation(async (value: QQRecommendationConfig) => ({ ...value, _version: 'saved-2' }))
  })

  it.each(['zh', 'en'] as const)('%s loads existing items and saves trimmed input', async locale => {
    const { wrapper: w, t } = setup(locale)
    await flushPromises()
    expect((w.get('[data-testid="recommendations-enabled"]').element as HTMLInputElement).checked).toBe(true)
    expect((w.get('[data-testid="recommendation-scenario-0"]').element as HTMLInputElement).value).toBe('代码')
    await w.get('[data-testid="recommendation-scenario-0"]').setValue('  编程  ')
    await w.get('[data-testid="recommendation-model-0"]').setValue(' model-new ')
    await w.get('[data-testid="recommendation-note-0"]').setValue(' 更稳 ')
    await w.get('[data-testid="save-recommendations"]').trigger('click')
    await flushPromises()
    expect(api.saveRecommendations).toHaveBeenCalledWith(expect.objectContaining({
      enabled: true,
      intro: '官方清单',
      items: [expect.objectContaining({ id: 'coding', scenario: '编程', model: 'model-new', note: '更稳', enabled: true })]
    }))
    expect(w.text()).toContain(t('common.saved'))
    w.unmount()
  })

  it('adds and removes recommendations with unique identifiers', async () => {
    const { wrapper: w } = setup()
    await flushPromises()
    await w.get('[data-testid="add-recommendation"]').trigger('click')
    await w.get('[data-testid="add-recommendation"]').trigger('click')
    expect(w.findAll('section[data-testid^="recommendation-item-"]')).toHaveLength(3)
    await w.get('[data-testid="recommendation-scenario-1"]').setValue('写作')
    await w.get('[data-testid="recommendation-model-1"]').setValue('model-write')
    await w.get('[data-testid="recommendation-scenario-2"]').setValue('日常')
    await w.get('[data-testid="recommendation-model-2"]').setValue('model-daily')
    await w.get('[data-testid="save-recommendations"]').trigger('click')
    await flushPromises()
    const saved = api.saveRecommendations.mock.calls.at(-1)![0] as QQRecommendationConfig
    expect(saved.items).toHaveLength(3)
    expect(new Set(saved.items.map(item => item.id)).size).toBe(3)
    await w.get('[data-testid="remove-recommendation-0"]').trigger('click')
    expect(w.findAll('section[data-testid^="recommendation-item-"]')).toHaveLength(2)
    w.unmount()
  })

  it('rejects incomplete entries and enabled lists without an enabled entry', async () => {
    const { wrapper: w, t } = setup()
    await flushPromises()
    await w.get('[data-testid="add-recommendation"]').trigger('click')
    await w.get('[data-testid="save-recommendations"]').trigger('click')
    await flushPromises()
    expect(api.saveRecommendations).not.toHaveBeenCalled()
    expect(w.text()).toContain(t('qqbot.recommendations.invalid'))

    await w.get('[data-testid="remove-recommendation-1"]').trigger('click')
    await w.get('[data-testid="recommendation-item-enabled-0"]').setValue(false)
    await w.get('[data-testid="save-recommendations"]').trigger('click')
    await flushPromises()
    expect(api.saveRecommendations).not.toHaveBeenCalled()
    expect(w.text()).toContain(t('qqbot.recommendations.needEnabled'))
    w.unmount()
  })

  it('keeps the version for conflict detection after saving', async () => {
    const { wrapper: w } = setup()
    await flushPromises()
    await w.get('[data-testid="recommendation-note-0"]').setValue('更新')
    await w.get('[data-testid="save-recommendations"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="recommendation-note-0"]').setValue('再次更新')
    await w.get('[data-testid="save-recommendations"]').trigger('click')
    await flushPromises()
    expect(api.saveRecommendations).toHaveBeenLastCalledWith(expect.objectContaining({ _version: 'saved-2' }))
    w.unmount()
  })

  it('shows a load error instead of an empty editable form', async () => {
    api.recommendationConfig.mockRejectedValue(new Error('network down'))
    const { wrapper: w } = setup()
    await flushPromises()
    expect(w.text()).toContain('network down')
    expect(w.find('form').exists()).toBe(false)
    w.unmount()
  })
})
