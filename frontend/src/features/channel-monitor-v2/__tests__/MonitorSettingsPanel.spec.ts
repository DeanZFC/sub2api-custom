import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import Select from '@/components/common/Select.vue'
import MonitorSettingsPanel from '../MonitorSettingsPanel.vue'
import { CONCRETE_PLATFORM_OPTIONS } from '@/constants/platforms'
import type { MonitorConfig } from '@/api/channelMonitorV2'

const mocks = vi.hoisted(() => ({
  getConfig: vi.fn(),
  updateConfig: vi.fn(),
  groups: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}))
vi.mock('@/api/channelMonitorV2', () => ({
  getConfig: mocks.getConfig,
  updateConfig: mocks.updateConfig,
  MONITOR_ERROR_CATEGORIES: ['authentication', 'network'],
}))
vi.mock('@/api/admin', () => ({ adminAPI: { groups: { getAllIncludingInactive: mocks.groups } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({
  cachedPublicSettings: { channel_monitor_enabled: true },
  showError: mocks.showError,
  showSuccess: mocks.showSuccess,
}) }))
vi.mock('@/utils/featureFlags', () => ({
  getChannelMonitorMode: () => 'v2',
  isChannelMonitorV2Mode: () => true,
}))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string) => key, te: () => false }),
}))

function config(): MonitorConfig {
  return {
    version: 2,
    enabled: true,
    refresh_interval_seconds: 60,
    platforms: [
      { platform: 'openai', enabled: false, models: ['gpt-4'] },
      { platform: 'custom-provider', enabled: true, models: ['custom-model'] },
    ],
    group_ids: [42],
    ignored_error_categories: [],
    health_thresholds: {
      minimum_sample: 70, warning_error_rate: 0.1, critical_error_rate: 0.3,
      target_ttft_ms: 1500, warning_ttft_ms: 2000, critical_ttft_ms: 5000,
      warning_cache_rate: 0.7, critical_cache_rate: 0.4,
      error_weight: 0.5, ttft_weight: 0.3, cache_weight: 0.2,
    },
  }
}

async function panel(value = config()) {
  mocks.getConfig.mockResolvedValue(value)
  const wrapper = mount(MonitorSettingsPanel, { global: { stubs: { RouterLink: true, teleport: true } } })
  await flushPromises()
  return wrapper
}

function button(wrapper: Awaited<ReturnType<typeof panel>>, key: string) {
  return wrapper.findAll('button').find((item) => item.text() === 'channelMonitorV2.settings.' + key)!
}

async function add(wrapper: Awaited<ReturnType<typeof panel>>, platform: string) {
  wrapper.findComponent(Select).vm.$emit('update:modelValue', platform)
  await flushPromises()
  await button(wrapper, 'addPlatform').trigger('click')
}

beforeEach(() => {
  vi.clearAllMocks()
  mocks.groups.mockResolvedValue([])
  mocks.updateConfig.mockImplementation(async (value) => JSON.parse(JSON.stringify(value)))
})

describe('MonitorSettingsPanel platform configuration', () => {
  it('adds a missing provider for automatic called-model discovery without changing existing settings', async () => {
    const original = config()
    const wrapper = await panel(original)
    expect(button(wrapper, 'save').attributes('disabled')).toBeDefined()
    expect(wrapper.findComponent(Select).props('options')).not.toContainEqual(expect.objectContaining({ value: 'openai' }))

    await wrapper.findComponent(Select).find('button').trigger('click')
    const option = wrapper.findAll('[role="option"]').find((item) => item.text() === 'DeepSeek')!
    await option.trigger('click')
    await button(wrapper, 'addPlatform').trigger('click')
    expect(button(wrapper, 'addPlatform').attributes('disabled')).toBeDefined()
    expect(wrapper.findComponent(Select).props('options')).not.toContainEqual(
      expect.objectContaining({ value: 'deepseek' })
    )
    await button(wrapper, 'save').trigger('click')
    await flushPromises()

    expect(mocks.updateConfig).toHaveBeenCalledWith({
      ...original,
      platforms: [...original.platforms, {
        platform: 'deepseek', enabled: true, models: [],
      }],
    })
    expect(button(wrapper, 'save').attributes('disabled')).toBeDefined()
    expect(original.platforms).toHaveLength(2)

    const persisted = mocks.updateConfig.mock.results[0].value
    wrapper.unmount()
    const reloaded = await panel(await persisted)
    expect(reloaded.findAll('input[type="text"]')).toHaveLength(0)
    expect(reloaded.findComponent(Select).props('options')).not.toContainEqual(
      expect.objectContaining({ value: 'deepseek' })
    )
    reloaded.unmount()
  })

  it('can start with no configured platforms and rejects duplicate additions', async () => {
    const wrapper = await panel({ ...config(), platforms: [] })
    expect(button(wrapper, 'addPlatform').attributes('disabled')).toBeDefined()
    await add(wrapper, 'kimi')
    await add(wrapper, 'kimi')
    await button(wrapper, 'save').trigger('click')
    await flushPromises()
    expect(mocks.updateConfig.mock.calls[0][0].platforms).toEqual([
      { platform: 'kimi', enabled: true, models: [] },
    ])
    wrapper.unmount()
  })

  it('restores the server config and available options when saving fails', async () => {
    const wrapper = await panel()
    mocks.updateConfig.mockRejectedValueOnce(new Error('save failed'))
    await add(wrapper, 'minimax')
    await button(wrapper, 'save').trigger('click')
    await flushPromises()
    expect(mocks.showError).toHaveBeenCalledOnce()
    expect(wrapper.findComponent(Select).props('options')).toContainEqual(
      expect.objectContaining({ value: 'minimax' })
    )
    expect(wrapper.findAll('input[type="text"]')).toHaveLength(0)
    expect(button(wrapper, 'save').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('hides the add control after every supported platform is configured', async () => {
    const wrapper = await panel({
      ...config(),
      platforms: CONCRETE_PLATFORM_OPTIONS.map(({ value }) => ({ platform: value, enabled: true, models: [] })),
    })
    expect(wrapper.findComponent(Select).exists()).toBe(false)
    expect(button(wrapper, 'addPlatform')).toBeUndefined()
    wrapper.unmount()
  })
})

describe('MonitorSettingsPanel group traffic', () => {
  const settings = 'channelMonitorV2.settings.'
  const groupRows = [
    { id: 1, name: 'Discount', platform: 'openai' },
    { id: 2, name: 'Standard', platform: 'openai' },
    { id: 3, name: 'Claude', platform: 'anthropic' },
    { id: 4, name: 'VIP', platform: 'openai' },
    { id: 5, name: 'Team', platform: 'openai' },
  ]
  type Panel = Awaited<ReturnType<typeof panel>>
  function picker(wrapper: Panel, label: string) {
    return wrapper.findAllComponents(Select).find((item) => item.props('ariaLabel') === settings + label)!
  }
  function checkbox(wrapper: Panel, name: string) {
    return wrapper.findAll('label').find((item) => item.text().includes(name))!.get('input')
  }
  async function select(wrapper: Panel, label: string, id: number) {
    picker(wrapper, label).vm.$emit('update:modelValue', id)
    await flushPromises()
  }
  async function saveGroups(wrapper: Panel) {
    await button(wrapper, 'save').trigger('click')
    await flushPromises()
    return mocks.updateConfig.mock.lastCall![0] as MonitorConfig
  }
  beforeEach(() => mocks.groups.mockResolvedValue(groupRows))

  it('replaces a sole explicitly selected source with its display group and excludes invalid sources', async () => {
    const wrapper = await panel({ ...config(), group_ids: [1], group_sources: {} })
    await select(wrapper, 'displayGroup', 2)
    expect(picker(wrapper, 'sourceGroup').props('options').map((option) => option.value)).toEqual([1, 4, 5])
    await select(wrapper, 'sourceGroup', 1)
    await button(wrapper, 'addSource').trigger('click')
    expect(checkbox(wrapper, 'Discount').element.checked).toBe(false)
    expect(checkbox(wrapper, 'Discount').element.disabled).toBe(true)
    expect(checkbox(wrapper, 'Standard').element.checked).toBe(true)
    expect(checkbox(wrapper, 'Standard').element.disabled).toBe(true)
    expect(picker(wrapper, 'displayGroup').props('options').map((option) => option.value)).not.toContain(1)
    await select(wrapper, 'displayGroup', 4)
    expect(picker(wrapper, 'sourceGroup').props('options').map((option) => option.value)).toEqual([5])
    expect(await saveGroups(wrapper)).toMatchObject({ group_ids: [2], group_sources: { 2: [1] } })
    wrapper.unmount()
  })

  it('keeps all-groups mode when adding sources and keeps mapped targets when narrowing the selection', async () => {
    const wrapper = await panel({ ...config(), group_ids: [], group_sources: { 2: [1] } })
    await select(wrapper, 'displayGroup', 2)
    await select(wrapper, 'sourceGroup', 4)
    await button(wrapper, 'addSource').trigger('click')
    expect(await saveGroups(wrapper)).toMatchObject({ group_ids: [], group_sources: { 2: [1, 4] } })
    expect(checkbox(wrapper, 'Standard').element.checked).toBe(false)
    expect(checkbox(wrapper, 'Standard').element.disabled).toBe(false)
    await checkbox(wrapper, 'Standard').setValue(true)
    expect(await saveGroups(wrapper)).toMatchObject({ group_ids: [2], group_sources: { 2: [1, 4] } })
    await button(wrapper, 'groupsAll').trigger('click')
    await checkbox(wrapper, 'Team').setValue(true)
    expect(await saveGroups(wrapper)).toMatchObject({ group_ids: [2, 5], group_sources: { 2: [1, 4] } })
    await button(wrapper, 'groupsAll').trigger('click')
    expect(await saveGroups(wrapper)).toMatchObject({ group_ids: [], group_sources: { 2: [1, 4] } })
    wrapper.unmount()
  })

  it('makes deleted groups removable and sends an explicit empty map when the last source is removed', async () => {
    const wrapper = await panel({ ...config(), group_ids: [2], group_sources: { 2: [1, 99] } })
    const removeButtons = () => wrapper.findAll('button[aria-label="channelMonitorV2.settings.removeSource"]')
    expect(removeButtons().map((item) => item.text())).toEqual(['Discount · #1', '#99'])
    await removeButtons()[1].trigger('click')
    await removeButtons()[0].trigger('click')
    expect(checkbox(wrapper, 'Standard').element.disabled).toBe(false)
    expect(checkbox(wrapper, 'Discount').element.disabled).toBe(false)
    expect(await saveGroups(wrapper)).toMatchObject({ group_ids: [2], group_sources: {} })
    wrapper.unmount()
  })
})
