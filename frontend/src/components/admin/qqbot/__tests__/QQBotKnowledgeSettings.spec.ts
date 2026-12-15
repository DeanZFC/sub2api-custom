import { mount, flushPromises } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh'
import en from '@/i18n/locales/en'
import QQBotKnowledgeSettings from '../QQBotKnowledgeSettings.vue'
import type { QQSiteKnowledgeConfig } from '@/api/qqbot'

function setup(model: QQSiteKnowledgeConfig = { enabled: false, content: '' }, locale = 'zh') {
  const i18n = createI18n({ legacy: false, locale, messages: { zh, en } })
  const wrapper = mount(QQBotKnowledgeSettings, { props: { modelValue: model }, global: { plugins: [i18n] } })
  return { wrapper, model, t: i18n.global.t }
}

describe('QQ site knowledge entries', () => {
  it('preserves typed keyword separators and resets raw drafts when a saved config replaces the model', async () => {
    const { wrapper: w, model } = setup()
    await w.get('[data-testid="knowledge-add"]').trigger('click')
    const input = w.get('[data-testid="knowledge-entry-keywords-0"]')
    const field = input.element as HTMLInputElement
    field.value = 'API,'
    await input.trigger('input')
    expect(field.value).toBe('API,')
    expect(model.entries![0]!.keywords).toEqual(['API'])
    await w.get('[data-testid="knowledge-entry-title-0"]').setValue('接入教程')
    expect(field.value).toBe('API,')
    field.value += ' 充值'
    await input.trigger('input')
    expect(field.value).toBe('API, 充值')
    expect(model.entries![0]!.keywords).toEqual(['API', '充值'])
    const replacement = { ...model, entries: model.entries!.map(entry => ({ ...entry, keywords: ['新关键词'] })) }
    await w.setProps({ modelValue: replacement })
    expect((w.get('[data-testid="knowledge-entry-keywords-0"]').element as HTMLInputElement).value).toBe('新关键词')
    w.unmount()
  })

  it.each(['zh', 'en'])('%s creates, edits and removes independent entries while retaining legacy content', async locale => {
    const { wrapper: w, model, t } = setup({ enabled: true, content: 'Existing public guide' }, locale)
    await w.get('[data-testid="knowledge-add"]').trigger('click')
    expect(model.content).toBe('Existing public guide')
    expect(model.entries).toHaveLength(1)
    expect(model.entries![0]!.id).toMatch(/^knowledge_[a-f0-9]+$/)
    expect(model.entries![0]!.enabled).toBe(false)
    await w.get('[data-testid="knowledge-entry-title-0"]').setValue('Setup guide')
    await w.get('[data-testid="knowledge-entry-category-0"]').setValue('API')
    await w.get('[data-testid="knowledge-entry-keywords-0"]').setValue('setup, API URL，key')
    await w.get('[data-testid="knowledge-entry-content-0"]').setValue('Use the documented endpoint.')
    await w.get('[data-testid="knowledge-entry-url-0"]').setValue('https://example.test/guide')
    await w.get('[data-testid="knowledge-entry-enabled-0"]').setValue(true)
    expect(model.entries![0]!.keywords).toEqual(['setup', 'API URL', 'key'])
    expect(w.text()).toContain(t('qqbot.knowledge.entriesHelp'))
    expect((w.get('[data-testid="knowledge-content"]').element as HTMLTextAreaElement).validationMessage).toBe('')
    await w.get('[data-testid="knowledge-remove-0"]').trigger('click')
    expect(model.entries).toEqual([])
    expect(model.content).toBe('Existing public guide')
    w.unmount()
  })

  it('accepts entries without legacy content and validates missing content, URL and aggregate length', async () => {
    const { wrapper: w, model, t } = setup({ enabled: true, content: '' })
    await flushPromises()
    const textarea = w.get('[data-testid="knowledge-content"]').element as HTMLTextAreaElement
    expect(textarea.validationMessage).toBe(t('qqbot.knowledge.required'))
    await w.get('[data-testid="knowledge-add"]').trigger('click')
    await w.get('[data-testid="knowledge-entry-enabled-0"]').setValue(true)
    expect(textarea.validationMessage).toBe(t('qqbot.knowledge.entryRequired'))
    await w.get('[data-testid="knowledge-entry-title-0"]').setValue('充值教程')
    await w.get('[data-testid="knowledge-entry-content-0"]').setValue('公开充值步骤')
    expect(textarea.validationMessage).toBe('')
    await w.get('[data-testid="knowledge-entry-url-0"]').setValue('javascript:alert(1)')
    expect(textarea.validationMessage).toBe(t('qqbot.knowledge.invalidURL'))
    await w.get('[data-testid="knowledge-entry-url-0"]').setValue('https://user:password@example.test')
    expect(textarea.validationMessage).toBe(t('qqbot.knowledge.invalidURL'))
    await w.get('[data-testid="knowledge-entry-url-0"]').setValue('https://example.test')
    expect(textarea.validationMessage).toBe('')
    await w.get('[data-testid="knowledge-content"]').setValue('中'.repeat(12000))
    expect(textarea.validationMessage).toBe('')
    await w.get('[data-testid="knowledge-content"]').setValue('中'.repeat(12001))
    expect(textarea.validationMessage).toBe(t('qqbot.assistant.introTooLong', { max: 12000 }))
    expect(model.entries).toHaveLength(1)
    w.unmount()
  })

  it('retains disabled drafts and caps entry count at 160', async () => {
    const entries = Array.from({ length: 159 }, (_, i) => ({ id: 'draft-' + i, title: '', category: '', content: '', url: '', keywords: [], enabled: false, updated_at: '' }))
    const { wrapper: w, model } = setup({ enabled: false, content: '', entries })
    await w.get('[data-testid="knowledge-add"]').trigger('click')
    expect(model.entries).toHaveLength(160)
    expect(w.get('[data-testid="knowledge-add"]').attributes('disabled')).toBeDefined()
    expect((w.get('[data-testid="knowledge-content"]').element as HTMLTextAreaElement).validationMessage).toBe('')
    await w.get('[data-testid="knowledge-remove-2"]').trigger('click')
    expect(model.entries).toHaveLength(159)
    expect(w.get('[data-testid="knowledge-add"]').attributes('disabled')).toBeUndefined()
    w.unmount()
  })

  it('searches content and filters status without changing the entry index, supports undo and expands only the selected editor', async () => {
    const entries = Array.from({ length: 160 }, (_, i) => ({
      id: 'guide-' + i, title: 'Topic ' + i, category: 'Guides', content: i === 158 ? 'Long-tail match' : 'Content',
      url: '', keywords: ['API'], enabled: i % 2 === 0, updated_at: ''
    }))
    const { wrapper: w, model } = setup({ enabled: true, content: '', entries })
    expect(w.findAll('article')).toHaveLength(160)
    expect(w.findAll('textarea')).toHaveLength(1)
    await w.get('[data-testid="knowledge-search"]').setValue('LONG-tail')
    expect(w.findAll('article')).toHaveLength(1)
    await w.get('[data-testid="knowledge-filter"]').setValue('disabled')
    expect(w.findAll('article')).toHaveLength(0)
    await w.get('[data-testid="knowledge-filter"]').setValue('enabled')
    await w.get('[data-testid="knowledge-open-158"]').trigger('click')
    await w.get('[data-testid="knowledge-entry-content-158"]').setValue('Edited')
    expect(w.findAll('textarea')).toHaveLength(2)
    expect(model.entries![158]!.content).toBe('Edited')
    await w.get('[data-testid="knowledge-remove-158"]').trigger('click')
    expect(model.entries![158]!.id).toBe('guide-159')
    await w.get('[data-testid="knowledge-undo"]').trigger('click')
    expect(model.entries![158]!.id).toBe('guide-158')
    expect(w.get('[data-testid="knowledge-entry-content-158"]').element).toHaveProperty('value', 'Edited')
    expect(w.findAll('textarea')).toHaveLength(2)
    w.unmount()
  })
  it('keeps errors in collapsed entries visible even if filtered and resets undo after a reload', async () => {
    const { wrapper: w, model } = setup()
    await w.get('[data-testid="knowledge-add"]').trigger('click')
    await w.get('[data-testid="knowledge-entry-url-0"]').setValue('file:///not-valid')
    await w.get('[data-testid="knowledge-filter"]').setValue('invalid')
    expect(w.findAll('article')).toHaveLength(1)
    await w.get('[data-testid="knowledge-search"]').setValue('absent')
    expect(w.findAll('article')).toHaveLength(0)
    await w.get('[data-testid="knowledge-reveal"]').trigger('click')
    expect(w.find('[data-testid="knowledge-entry-url-0"]').exists()).toBe(true)
    await w.get('[data-testid="knowledge-remove-0"]').trigger('click')
    expect(w.find('[data-testid="knowledge-undo"]').exists()).toBe(true)
    await w.setProps({ modelValue: { ...model, content: 'Reloaded content' } })
    expect(w.find('[data-testid="knowledge-undo"]').exists()).toBe(false)
    w.unmount()
  })

})
