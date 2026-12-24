import { flushPromises, shallowMount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import zh from '@/i18n/locales/zh'
import GroupsView from '../GroupsView.vue'

const { create, update, list, showError } = vi.hoisted(() => ({
  create: vi.fn(), update: vi.fn(), list: vi.fn(), showError: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    groups: {
      list, create, update,
      getModelAllowlistCandidates: vi.fn().mockResolvedValue([]),
      getPlatformCounts: vi.fn().mockResolvedValue([]),
      getUsageSummary: vi.fn().mockResolvedValue([]),
      getCapacitySummary: vi.fn().mockResolvedValue([]),
      getLiveCapability: vi.fn().mockResolvedValue({ supported: false })
    }
  }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess: vi.fn() }) }))
const auth = vi.hoisted(() => ({ isSimpleMode: false }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/onboarding', () => ({ useOnboardingStore: () => ({ isCurrentStep: () => false }) }))

const policyStub = { template: '<div />', methods: { validate: () => true, resetValidation: vi.fn() } }
const mountView = () => shallowMount(GroupsView, {
  global: {
    plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })],
    stubs: {
      AppLayout: { template: '<main><slot /></main>' },
      TablePageLayout: { template: '<section><slot name="filters" /><slot name="table" /></section>' },
      DataTable: { props: ['data'], template: '<div v-if="data.length"><slot name="cell-actions" :row="data[0]" /></div>' },
      BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' },
      ReasoningEffortPolicyFields: policyStub,
      StrictFailoverFields: policyStub,
      GroupSmartWSFields: { template: '<div />', methods: { validate: () => true, save: () => true } },
      GroupI18nField: false,
      GroupCacheControlFields: false,
      Toggle: false
    }
  }
})

const toggle = '[data-testid="cache-control-toggle"]'
const floor = '[data-testid="cache-hit-rate-floor"]'
const limit = '[data-testid="cache-hit-rate-limit"]'
const jitterEnabled = '[data-testid="cache-jitter-enabled"]'
const jitter = '[data-testid="cache-hit-rate-jitter"]'
const compensateZero = '[data-testid="cache-compensate-zero"]'
const selectPlatform = async (wrapper: ReturnType<typeof mountView>, platform: string) => {
  wrapper.getComponent('[data-tour="group-form-platform"]').vm.$emit('update:modelValue', platform)
  await flushPromises()
}

describe('GroupsView cache control', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
    auth.isSimpleMode = false
    list.mockResolvedValue({ items: [], total: 0, pages: 1 })
  })

  it('requires a percentage only when enabled, saves it unchanged and resets the next form', async () => {
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-tour="groups-create-btn"]').trigger('click')
    await wrapper.get('input[data-tour="group-form-name"]').setValue('Cache limit')
    expect(wrapper.find(toggle).exists()).toBe(false)
    await selectPlatform(wrapper, 'openai')
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
    expect(wrapper.find(limit).exists()).toBe(false)
    await wrapper.get(toggle).trigger('click')
    const field = wrapper.get(limit)
    for (const value of ['', '-1', '100.01', '80.123']) {
      await field.setValue(value)
      await wrapper.get('#create-group-form').trigger('submit')
      expect(showError).toHaveBeenLastCalledWith(zh.admin.groups.cacheControl.invalidLimit)
      expect(create).not.toHaveBeenCalled()
    }
    await field.setValue(80.25)
    expect(wrapper.text()).toContain('80.25% 至 81.25%')
    await wrapper.get('#create-group-form').trigger('submit')
    await flushPromises()
    expect(create).toHaveBeenCalledWith(expect.objectContaining({
      cache_control_enabled: true, cache_hit_rate_limit: 80.25, cache_hit_rate_floor: 0,
      cache_hit_rate_jitter: 1, cache_compensate_zero: false
    }))
    await wrapper.get('[data-tour="groups-create-btn"]').trigger('click')
    await selectPlatform(wrapper, 'openai')
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
    await wrapper.get(toggle).trigger('click')
    expect(wrapper.get<HTMLInputElement>(limit).element.value).toBe('')
    wrapper.unmount()
  })

  it('supports a floor alone, validates percentages and resets the draft after saving', async () => {
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-tour="groups-create-btn"]').trigger('click')
    await wrapper.get('input[data-tour="group-form-name"]').setValue('Floor only')
    await selectPlatform(wrapper, 'openai')
    await wrapper.get(toggle).trigger('click')
    expect(wrapper.get<HTMLInputElement>(compensateZero).element.disabled).toBe(true)
    for (const value of [-1, 100.01, 60.123]) {
      await wrapper.get(floor).setValue(value)
      await wrapper.get('#create-group-form').trigger('submit')
      expect(showError).toHaveBeenLastCalledWith(zh.admin.groups.cacheControl.invalidFloor)
    }
    await wrapper.get(floor).setValue(60.25)
    expect(wrapper.get<HTMLInputElement>(limit).element.required).toBe(false)
    expect(wrapper.text()).toContain('60.25% 至 61.25%')
    expect(wrapper.text()).toContain(zh.admin.groups.cacheControl.fullRate)
    for (const value of ['', -1, 100.01, 0.005]) {
      await wrapper.get(jitter).setValue(value)
      await wrapper.get('#create-group-form').trigger('submit')
      expect(showError).toHaveBeenLastCalledWith(zh.admin.groups.cacheControl.invalidJitter)
    }
    expect(create).not.toHaveBeenCalled()
    await wrapper.get(jitterEnabled).setValue(false)
    expect(wrapper.find(jitter).exists()).toBe(false)
    expect(wrapper.text()).toContain('补至 60.25%')
    await wrapper.get(compensateZero).setValue(true)
    await wrapper.get('#create-group-form').trigger('submit')
    await flushPromises()
    expect(create).toHaveBeenCalledWith(expect.objectContaining({
      cache_control_enabled: true, cache_hit_rate_limit: 100, cache_hit_rate_floor: 60.25,
      cache_hit_rate_jitter: 0, cache_compensate_zero: true
    }))
    await wrapper.get('[data-tour="groups-create-btn"]').trigger('click')
    await selectPlatform(wrapper, 'openai')
    await wrapper.get(toggle).trigger('click')
    expect(wrapper.get<HTMLInputElement>(floor).element.value).toBe('0')
    expect(wrapper.get<HTMLInputElement>(jitter).element.value).toBe('1')
    expect(wrapper.get<HTMLInputElement>(compensateZero).element.checked).toBe(false)
    wrapper.unmount()
  })

  it('restores a fixed range, rejects inverted bounds and caps each jitter preview separately', async () => {
    const group = {
      id: 42, name: 'Test', platform: 'openai', rate_multiplier: 1, is_exclusive: false,
      model_pricing: [], cache_control_enabled: true, cache_hit_rate_limit: 90,
      cache_hit_rate_floor: 60, cache_hit_rate_jitter: 0, cache_compensate_zero: true
    }
    list.mockResolvedValue({ items: [group], total: 1, pages: 1 })
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === zh.common.edit)!.trigger('click')
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>(floor).element.value).toBe('60')
    expect(wrapper.get<HTMLInputElement>(jitterEnabled).element.checked).toBe(false)
    expect(wrapper.get<HTMLInputElement>(compensateZero).element.checked).toBe(true)
    expect(wrapper.text()).toContain('超过 90%')
    await wrapper.get(floor).setValue(90.01)
    expect(wrapper.text()).toContain(zh.admin.groups.cacheControl.invalidRange)
    await wrapper.get('#edit-group-form').trigger('submit')
    expect(showError).toHaveBeenLastCalledWith(zh.admin.groups.cacheControl.invalidRange)
    expect(update).not.toHaveBeenCalled()
    await wrapper.get(floor).setValue(89.75)
    await wrapper.get(jitterEnabled).setValue(true)
    await wrapper.get(jitter).setValue(2.5)
    await wrapper.get(compensateZero).setValue(false)
    expect(wrapper.text()).toContain('89.75% 至 90%')
    expect(wrapper.text()).toContain('90% 至 92.5%')
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(42, expect.objectContaining({
      cache_control_enabled: true, cache_hit_rate_limit: 90, cache_hit_rate_floor: 89.75,
      cache_hit_rate_jitter: 2.5, cache_compensate_zero: false
    }))
    wrapper.unmount()
  })

  it('loads the saved limit, caps the preview at 100% and preserves a zero limit when disabled', async () => {
    const group = {
      id: 42, name: 'Test', platform: 'openai', rate_multiplier: 1, is_exclusive: false,
      model_pricing: [], cache_control_enabled: true, cache_hit_rate_limit: 99.5
    }
    list.mockResolvedValue({ items: [group], total: 1, pages: 1 })
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === zh.common.edit)!.trigger('click')
    await flushPromises()
    const field = wrapper.get<HTMLInputElement>(limit)
    expect(field.element.value).toBe('99.5')
    expect(wrapper.text()).toContain('99.5% 至 100%')
    await field.setValue(100)
    expect(wrapper.text()).toContain(zh.admin.groups.cacheControl.fullRate)
    await field.setValue('')
    await wrapper.get('#edit-group-form').trigger('submit')
    expect(update).not.toHaveBeenCalled()
    await field.setValue(0)
    expect(wrapper.text()).toContain('0% 至 1%')
    await wrapper.get(toggle).trigger('click')
    expect(wrapper.find(limit).exists()).toBe(false)
    await wrapper.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(42, expect.objectContaining({ cache_control_enabled: false, cache_hit_rate_limit: 0 }))
    wrapper.unmount()
  })

  it('clears the draft on platform change and omits cache control for other groups', async () => {
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('[data-tour="groups-create-btn"]').trigger('click')
    await wrapper.get('input[data-tour="group-form-name"]').setValue('Test')
    await selectPlatform(wrapper, 'openai')
    await wrapper.get(toggle).trigger('click')
    await wrapper.get(limit).setValue(80)
    await selectPlatform(wrapper, 'composite')
    expect(wrapper.find(toggle).exists()).toBe(false)
    await selectPlatform(wrapper, 'openai')
    expect(wrapper.get(toggle).attributes('aria-checked')).toBe('false')
    await wrapper.get(toggle).trigger('click')
    expect(wrapper.get<HTMLInputElement>(limit).element.value).toBe('')
    await selectPlatform(wrapper, 'anthropic')
    expect(wrapper.find(toggle).exists()).toBe(false)
    await wrapper.get('#create-group-form').trigger('submit')
    expect(create).toHaveBeenCalledOnce()
    expect(create.mock.calls[0][0]).not.toHaveProperty('cache_control_enabled')
    expect(create.mock.calls[0][0]).not.toHaveProperty('cache_hit_rate_limit')
    expect(create.mock.calls[0][0]).not.toHaveProperty('cache_hit_rate_floor')
    expect(create.mock.calls[0][0]).not.toHaveProperty('cache_hit_rate_jitter')
    expect(create.mock.calls[0][0]).not.toHaveProperty('cache_compensate_zero')
    wrapper.unmount()
  })

  it.each([['anthropic', false], ['openai', true]] as const)(
    'does not validate or submit hidden settings for %s in simple mode %s',
    async (platform, isSimpleMode) => {
      auth.isSimpleMode = isSimpleMode
      const group = {
        id: 42, name: 'Test', platform, rate_multiplier: 1, is_exclusive: false,
        model_pricing: [], cache_control_enabled: true
      }
      list.mockResolvedValue({ items: [group], total: 1, pages: 1 })
      const wrapper = mountView()
      await flushPromises()
      await wrapper.findAll('button').find(button => button.text() === zh.common.edit)!.trigger('click')
      await flushPromises()
      expect(wrapper.find(toggle).exists()).toBe(false)
      await wrapper.get('#edit-group-form').trigger('submit')
      await flushPromises()
      expect(update).toHaveBeenCalledOnce()
      expect(update.mock.calls[0][1]).not.toHaveProperty('cache_control_enabled')
      expect(update.mock.calls[0][1]).not.toHaveProperty('cache_hit_rate_limit')
      expect(update.mock.calls[0][1]).not.toHaveProperty('cache_hit_rate_floor')
      expect(update.mock.calls[0][1]).not.toHaveProperty('cache_hit_rate_jitter')
      expect(update.mock.calls[0][1]).not.toHaveProperty('cache_compensate_zero')
      wrapper.unmount()
    }
  )
})
