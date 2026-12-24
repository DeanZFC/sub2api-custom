import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import TestKeyModal from '../TestKeyModal.vue'
import Select from '@/components/common/Select.vue'
import { KeyTestError } from '@/api/keyTest'
import type { ApiKey } from '@/types'

const { models, run, copy } = vi.hoisted(() => ({ models: vi.fn(), run: vi.fn(), copy: vi.fn() }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: copy }) }))
vi.mock('@/api/keyTest', async () => ({
  ...await vi.importActual<typeof import('@/api/keyTest')>('@/api/keyTest'),
  getKeyTestModels: models,
  runKeyTest: run,
}))
vi.mock('@/api/client', () => ({ apiClient: {} }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const key = { id: 7, name: 'My key', key: 'sk-masked...1234', status: 'active', group_id: 4, group: { name: 'Text group', platform: 'openai' } } as ApiKey
const mountModal = (platform = 'openai', allowImages = true) => mount(TestKeyModal, {
  props: { show: true, apiKey: { ...key, group: { ...key.group!, platform, allow_image_generation: allowImages } } },
  global: { stubs: { BaseDialog: {
    name: 'BaseDialog',
    props: ['show', 'closeOnEscape', 'showCloseButton'],
    emits: ['close'],
    template: '<div v-if="show"><slot/><slot name="footer"/></div>',
  }, teleport: true } },
})
const select = (wrapper: ReturnType<typeof mountModal>, id: string) => wrapper.findAllComponents(Select).find(component => component.props('id') === id)!

beforeEach(() => {
  vi.clearAllMocks()
  models.mockResolvedValue(['text-model-a', 'text-model-b'])
  run.mockResolvedValue({ model: 'text-model-b', text: 'OK', usage: { prompt_tokens: 10, completion_tokens: 2 } })
})

describe('TestKeyModal', () => {
  it('shows the key card, model and mode dropdowns, and ready console without spending quota', async () => {
    const wrapper = mountModal()
    await flushPromises()
    expect(models).toHaveBeenCalledWith(7, expect.any(AbortSignal))
    expect(run).not.toHaveBeenCalled()
    expect(wrapper.get('[data-test="test-key-info"]').text()).toContain('My key')
    expect(wrapper.get('[data-test="test-key-info"]').text()).toContain('Text group')
    expect(wrapper.get('[data-test="test-key-info"]').text()).toContain('active')
    expect(select(wrapper, 'key-test-model').props('options')).toHaveLength(2)
    expect(select(wrapper, 'key-test-mode').props('modelValue')).toBe('regular')
    expect(select(wrapper, 'key-test-mode').props('options')).toEqual([
      { value: 'regular', label: 'keys.test.modeRegular' },
      { value: 'compact', label: 'admin.accounts.openai.testModeCompact' },
    ])
    expect(wrapper.get('[data-test="test-console"]').text()).toContain('keys.test.ready')
    expect(wrapper.get('[data-test="test-billing-notice"]').text()).toContain('keys.test.billingHint')
    expect(wrapper.find('#key-test-prompt').exists()).toBe(false)
    expect(wrapper.text()).not.toContain(key.key)
    wrapper.unmount()
  })

  it('sends the selected key and regular hi prompt only after submit', async () => {
    const wrapper = mountModal()
    await flushPromises()
    select(wrapper, 'key-test-model').vm.$emit('update:modelValue', 'text-model-b')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(run).toHaveBeenCalledWith(7, 'text-model-b', expect.any(AbortSignal), expect.objectContaining({ mode: 'regular', prompt: undefined }))
    expect(wrapper.get('[data-test="test-result"]').text()).toContain('OK')
    expect(wrapper.get('[data-test="test-result"]').text()).toContain('10')
    await wrapper.get('[data-test="copy-test-output"]').trigger('click')
    expect(copy).toHaveBeenCalledWith(expect.stringContaining('OK'), 'admin.accounts.outputCopied')
    expect(copy.mock.calls[0][0]).not.toContain(key.key)
    expect(wrapper.get('[data-test="run-key-test"]').text()).toBe('keys.test.retry')
    expect(wrapper.emitted('tested')).toHaveLength(1)
    wrapper.unmount()
  })

  it('prevents duplicate requests and closing while a charged test is running', async () => {
    let resolve!: (value: unknown) => void
    run.mockImplementation(() => new Promise(done => { resolve = done }))
    const wrapper = mountModal()
    await flushPromises()
    await wrapper.get('form').trigger('submit')
    await wrapper.get('form').trigger('submit')
    expect(run).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-test="run-key-test"]').attributes('disabled')).toBeDefined()
    expect(select(wrapper, 'key-test-model').props('disabled')).toBe(true)
    expect(select(wrapper, 'key-test-mode').props('disabled')).toBe(true)
    const dialog = wrapper.findComponent({ name: 'BaseDialog' })
    expect(dialog.props('closeOnEscape')).toBe(false)
    dialog.vm.$emit('close')
    expect(wrapper.emitted('close')).toBeUndefined()
    resolve({ model: 'text-model-a', text: 'OK' })
    await flushPromises()
    expect(dialog.props('closeOnEscape')).toBe(true)
    wrapper.unmount()
  })

  it('shows quota or gateway failures and never automatically retries', async () => {
    run.mockRejectedValue({ error: { message: 'API key quota exhausted' } })
    const wrapper = mountModal()
    await flushPromises()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-test="test-error"]').text()).toContain('API key quota exhausted')
    expect(wrapper.find('[data-test="test-result"]').exists()).toBe(false)
    expect(run).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-test="run-key-test"]').text()).toBe('keys.test.retry')
    expect(wrapper.emitted('tested')).toHaveLength(1)
    wrapper.unmount()
  })

  it('allows manual model entry when discovery fails and discards stale model requests', async () => {
    let resolve!: (value: string[]) => void
    models.mockImplementationOnce(() => new Promise(done => { resolve = done }))
    models.mockRejectedValueOnce({ message: 'Unavailable' })
    const wrapper = mountModal()
    const oldSignal = models.mock.calls[0][1] as AbortSignal
    await wrapper.setProps({ apiKey: { ...key, id: 8 } })
    await flushPromises()
    expect(oldSignal.aborted).toBe(true)
    resolve(['stale-model'])
    await flushPromises()
    expect(select(wrapper, 'key-test-model').props('options')).toHaveLength(0)
    expect(select(wrapper, 'key-test-model').props('creatable')).toBe(true)
    expect(wrapper.text()).toContain('Unavailable')
    select(wrapper, 'key-test-model').vm.$emit('update:modelValue', 'manual-model')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(run).toHaveBeenCalledWith(8, 'manual-model', expect.any(AbortSignal), expect.objectContaining({ mode: 'regular' }))
    wrapper.unmount()
  })

  it('ignores a stale test response after the selected key changes', async () => {
    let resolve!: (value: unknown) => void
    run.mockImplementation(() => new Promise(done => { resolve = done }))
    const wrapper = mountModal()
    await flushPromises()
    await wrapper.get('form').trigger('submit')
    const signal = run.mock.calls[0][2] as AbortSignal
    await wrapper.setProps({ apiKey: { ...key, id: 8 } })
    resolve({ model: 'old-key-model', text: 'Stale output' })
    await flushPromises()
    expect(signal.aborted).toBe(true)
    expect(wrapper.find('[data-test="test-result"]').exists()).toBe(false)
    expect(wrapper.emitted('tested')).toBeUndefined()
    wrapper.unmount()
  })

  it.each(['openai', 'composite'])('sends a Compact probe for %s and clears results when changing mode', async platform => {
    run.mockResolvedValue({ model: 'text-model-a', usage: { prompt_tokens: 9, completion_tokens: 4 } })
    const wrapper = mountModal(platform)
    await flushPromises()
    select(wrapper, 'key-test-mode').vm.$emit('update:modelValue', 'compact')
    await flushPromises()
    expect(wrapper.text()).toContain('keys.test.compactHint')
    expect(wrapper.text()).not.toContain('keys.test.promptSummary')
    expect(run).not.toHaveBeenCalled()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(run).toHaveBeenCalledWith(7, 'text-model-a', expect.any(AbortSignal), expect.objectContaining({ mode: 'compact', prompt: undefined }))
    expect(wrapper.get('[data-test="test-result"]').text()).toContain('keys.test.compactSuccess')
    select(wrapper, 'key-test-mode').vm.$emit('update:modelValue', 'regular')
    await flushPromises()
    expect(wrapper.find('[data-test="test-result"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('keys.test.ready')
    wrapper.unmount()
  })

  it('shows a missing compaction item as a failure and resets the mode on key change', async () => {
    run.mockRejectedValue(new KeyTestError('keys.test.compactMissing'))
    const wrapper = mountModal()
    await flushPromises()
    select(wrapper, 'key-test-mode').vm.$emit('update:modelValue', 'compact')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-test="test-error"]').text()).toContain('keys.test.compactMissing')
    expect(wrapper.text()).not.toContain('keys.test.success')
    await wrapper.setProps({ apiKey: { ...key, id: 8 } })
    await flushPromises()
    expect(select(wrapper, 'key-test-mode').props('modelValue')).toBe('regular')
    expect(wrapper.find('[data-test="test-error"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows live text but ignores late progress from an earlier test', async () => {
    let progress!: (text: string) => void
    run.mockImplementation((_key, _model, _signal, { onText }) => {
      progress = onText
      return new Promise(() => {})
    })
    const wrapper = mountModal('anthropic')
    await flushPromises()
    expect(wrapper.find('#key-test-mode').exists()).toBe(false)
    await wrapper.get('form').trigger('submit')
    progress('Live text')
    await flushPromises()
    expect(wrapper.get('[data-test="test-console"]').text()).toContain('Live text')
    expect(wrapper.find('[data-test="test-result"]').exists()).toBe(false)
    await wrapper.setProps({ apiKey: { ...key, id: 8 } })
    progress('Late output')
    await flushPromises()
    expect(wrapper.text()).not.toContain('Live text')
    expect(wrapper.text()).not.toContain('Late output')
    wrapper.unmount()
  })

  it.each([
    ['openai', 'gpt-image-2'],
    ['gemini', 'gemini-3.1-flash-image'],
    ['antigravity', 'gemini-2.5-flash-image-preview'],
    ['composite', 'gemini-nano-banana-3'],
  ])('switches to an editable image prompt and preview for %s', async (platform, image) => {
    models.mockResolvedValue([image, 'text-model'])
    run.mockResolvedValue({ model: image, images: ['data:image/png;base64,aW1hZ2U='] })
    const wrapper = mountModal(platform)
    await flushPromises()
    expect(select(wrapper, 'key-test-model').props('modelValue')).toBe('text-model')
    if (platform === 'openai') select(wrapper, 'key-test-mode').vm.$emit('update:modelValue', 'compact')
    select(wrapper, 'key-test-model').vm.$emit('update:modelValue', image)
    await flushPromises()
    expect(wrapper.find('#key-test-mode').exists()).toBe(false)
    const prompt = wrapper.get<HTMLTextAreaElement>('#key-test-prompt')
    expect(prompt.element.value).toBe('admin.accounts.imagePromptDefault')
    await prompt.setValue('  ')
    expect(wrapper.get('[data-test="run-key-test"]').attributes('disabled')).toBeDefined()
    await prompt.setValue('  Draw a cat  ')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(run).toHaveBeenCalledWith(7, image, expect.any(AbortSignal), expect.objectContaining({ mode: 'image', prompt: 'Draw a cat' }))
    expect(wrapper.get('img').attributes('src')).toBe('data:image/png;base64,aW1hZ2U=')
    await wrapper.get('button[aria-haspopup="dialog"]').trigger('click')
    expect(wrapper.findAll('img')).toHaveLength(2)
    select(wrapper, 'key-test-model').vm.$emit('update:modelValue', 'text-model')
    await flushPromises()
    expect(wrapper.find('img').exists()).toBe(false)
    expect(wrapper.find('#key-test-prompt').exists()).toBe(false)
    if (platform === 'openai') expect(select(wrapper, 'key-test-mode').props('modelValue')).toBe('regular')
    wrapper.unmount()
  })

  it('keeps image tests disabled for groups without image access', async () => {
    models.mockResolvedValue(['gpt-image-1'])
    const wrapper = mountModal('openai', false)
    await flushPromises()
    expect(wrapper.text()).toContain('keys.test.imageDisabled')
    await wrapper.get('form').trigger('submit')
    expect(run).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('filters Grok models by mode and sends standalone search without a model', async () => {
    models.mockResolvedValue(['grok-imagine-image', 'grok-imagine-video', 'grok-4.5'])
    run.mockResolvedValue({ model: 'grok-web-search', text: 'Search results' })
    const wrapper = mountModal('grok')
    await flushPromises()
    expect(select(wrapper, 'key-test-model').props('modelValue')).toBe('grok-4.5')
    select(wrapper, 'key-test-mode').vm.$emit('update:modelValue', 'image')
    await flushPromises()
    expect(select(wrapper, 'key-test-model').props('modelValue')).toBe('grok-imagine-image')
    expect(select(wrapper, 'key-test-model').props('options')).toHaveLength(1)
    select(wrapper, 'key-test-mode').vm.$emit('update:modelValue', 'search')
    await flushPromises()
    expect(wrapper.find('#key-test-model').exists()).toBe(false)
    await wrapper.get('#key-test-prompt').setValue('xAI Grok')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(run).toHaveBeenCalledWith(7, '', expect.any(AbortSignal), expect.objectContaining({ mode: 'search', prompt: 'xAI Grok' }))
    expect(wrapper.get('[data-test="test-result"]').text()).toContain('Search results')
    wrapper.unmount()
  })
})
