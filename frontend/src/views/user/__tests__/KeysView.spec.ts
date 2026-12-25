import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { nextTick, reactive } from 'vue'

import { keysAPI } from '@/api'
import type { ApiKey, Group, GroupPlatform } from '@/types'
import KeysView from '../KeysView.vue'

const {
  listKeys,
  updateKey,
  getPublicSettings,
  getDashboardApiKeysUsage,
  getAvailableGroups,
  getUserGroupPrices,
  showError,
  showSuccess,
  copyToClipboard,
  isCurrentStep,
  nextStep,
  getGroupOutcomes,
  getDirectAccess,
} = vi.hoisted(() => ({
  listKeys: vi.fn(),
  updateKey: vi.fn(),
  getPublicSettings: vi.fn(),
  getDashboardApiKeysUsage: vi.fn(),
  getAvailableGroups: vi.fn(),
  getUserGroupPrices: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
  copyToClipboard: vi.fn(),
  isCurrentStep: vi.fn(),
  nextStep: vi.fn(),
  getGroupOutcomes: vi.fn(),
  getDirectAccess: vi.fn(),
}))

const messages: Record<string, string> = {
  'common.actions': 'Actions',
  'common.name': 'Name',
  'common.refresh': 'Refresh',
  'common.status': 'Status',
  'keys.apiKey': 'API Key',
  'keys.allGroups': 'All Groups',
  'keys.allStatus': 'All Status',
  'keys.columnSettings': 'Column Settings',
  'keys.createKey': 'Create API Key',
  'keys.created': 'Created',
  'keys.expiresAt': 'Expires',
  'keys.group': 'Group',
  'keys.fallbackGroupShortLabel': 'Fallback',
  'keys.noFallbackGroup': 'No fallback group',
  'keys.selectFallbackGroup': 'Select fallback',
  'keys.clickToChangeFallbackGroup': 'Click to change fallback group',
  'keys.fallbackGroupChangedSuccess': 'Fallback group changed successfully',
  'keys.groupChangedFallbackClearedSuccess': 'Primary group changed and fallback cleared',
  'keys.id': 'ID',
  'keys.currentConcurrency': 'Current Concurrency',
  'keys.lastUsedAt': 'Last Used',
  'keys.lastUsedIP': 'Last Used IP',
  'keys.rateLimitColumn': 'Rate Limit',
  'keys.searchPlaceholder': 'Search name or key...',
  'keys.status.active': 'Active',
  'keys.status.expired': 'Expired',
  'keys.status.inactive': 'Inactive',
  'keys.status.quota_exhausted': 'Quota exhausted',
  'keys.usage': 'Usage',
}

vi.mock('@/api', () => ({
  keysAPI: {
    list: listKeys,
    create: vi.fn(),
    regenerate: vi.fn(),
    update: updateKey,
    delete: vi.fn(),
    toggleStatus: vi.fn(),
  },
  authAPI: {
    getPublicSettings,
  },
  usageAPI: {
    getDashboardApiKeysUsage,
  },
  userGroupsAPI: {
    getAvailable: getAvailableGroups,
    getUserGroupPrices,
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess,
  }),
}))

let mockAuth: { user: { id: number } | null }
vi.mock('@/stores/auth', () => ({
  useAuthStore: () => mockAuth,
}))

vi.mock('@/api/channelMonitorV2', () => ({ getGroupOutcomes }))
vi.mock('@/api/directAccess', () => ({ directAccessAPI: { getState: getDirectAccess } }))

vi.mock('@/stores/onboarding', () => ({
  useOnboardingStore: () => ({
    isCurrentStep,
    nextStep,
  }),
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard,
  }),
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => messages[key] ?? key,
    }),
  }
})

const createApiKey = (): ApiKey => ({
  id: 1,
  user_id: 1,
  key: 'sk-tes...1234',
  name: 'test-key',
  group_id: null,
  fallback_group_id: null,
  status: 'active',
  ip_whitelist: [],
  ip_blacklist: [],
  last_used_at: null,
  last_used_ip: null,
  quota: 0,
  quota_used: 0,
  expires_at: null,
  created_at: '2026-06-27T00:00:00Z',
  updated_at: '2026-06-27T00:00:00Z',
  current_concurrency: 3,
  rate_limit_5h: 0,
  rate_limit_1d: 0,
  rate_limit_7d: 0,
  usage_5h: 0,
  usage_1d: 0,
  usage_7d: 0,
  window_5h_start: null,
  window_1d_start: null,
  window_7d_start: null,
  reset_5h_at: null,
  reset_1d_at: null,
  reset_7d_at: null,
})

const createGroup = (id: number, name: string, platform: GroupPlatform = 'openai'): Group =>
  ({
    id,
    name,
    platform,
    description: null,
    rate_multiplier: 1,
    subscription_type: 'standard',
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 1,
    status: 'active',
  }) as Group

const AppLayoutStub = {
  template: '<div><slot /></div>',
}

const TablePageLayoutStub = {
  template: `
    <div>
      <slot name="filters" />
      <slot name="actions" />
      <slot name="table" />
      <slot name="pagination" />
    </div>
  `,
}

const DataTableStub = {
  name: 'DataTable',
  props: { columns: Array, data: Array, selectedKeys: Array, selectable: Boolean, loading: Boolean },
  emits: ['sort', 'update:selectedKeys'],
  template: `
    <div>
      <div data-test="columns">{{ columns.map((col) => col.key).join(',') }}</div>
      <div data-test="columns-meta">{{ JSON.stringify(columns.map((col) => ({ key: col.key, sortable: !!col.sortable }))) }}</div>
      <button data-test="sort-current-concurrency" @click="$emit('sort', 'current_concurrency', 'asc')">
        Sort Current Concurrency
      </button>
      <div v-for="row in data" :key="row.id">
        <div
          v-if="columns.some((col) => col.key === 'id')"
          data-test="key-id"
        >
          <slot name="cell-id" :value="row.id" :row="row" />
        </div>
        <div data-test="key-mask"><slot name="cell-key" :value="row.key" :row="row" /></div>
        <slot name="cell-name" :value="row.name" :row="row" />
        <div data-test="group-cell">
          <slot name="cell-group" :value="row.group" :row="row" />
        </div>
        <slot name="cell-actions" :row="row" />
        <div data-test="current-concurrency">
          <slot name="cell-current_concurrency" :value="row.current_concurrency" :row="row" />
        </div>
        <div data-test="usage">
          <slot name="cell-usage" :row="row" />
        </div>
        <div
          v-if="columns.some((col) => col.key === 'last_used_ip')"
          data-test="last-used-ip"
        >
          <slot name="cell-last_used_ip" :value="row.last_used_ip" :row="row" />
        </div>
      </div>
      <slot name="empty" />
    </div>
  `,
}

const SelectStub = {
  name: 'Select',
  props: ['modelValue', 'options'],
  emits: ['update:modelValue', 'open-change'],
  template: '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"></select>',
}

const SearchInputStub = {
  name: 'SearchInput',
  props: ['modelValue'],
  emits: ['update:modelValue', 'search'],
  template: '<input :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />',
}

const PaginationStub = {
  name: 'Pagination',
  props: ['page', 'total', 'pageSize'],
  emits: ['update:page', 'update:pageSize'],
  template: `
    <div>
      <button data-test="page-size-50" @click="$emit('update:pageSize', 50)">50</button>
      <button data-test="page-2" @click="$emit('update:page', 2)">Page 2</button>
    </div>
  `,
}

const IconStub = {
  props: ['name'],
  template: '<span data-test="icon">{{ name }}</span>',
}

const GroupBadgeStub = {
  props: ['name', 'userGroupPrice'],
  template: '<span data-test="group-badge">{{ name }} {{ userGroupPrice?.tag_name }}</span>',
}

const GroupOptionItemStub = {
  props: ['name', 'userGroupPrice'],
  template: '<span data-test="group-option-item">{{ name }} {{ userGroupPrice?.tag_name }}<slot name="status" /></span>',
}

const mountView = async () => {
  const wrapper = mount(KeysView, {
    global: {
      stubs: {
        AppLayout: AppLayoutStub,
        TablePageLayout: TablePageLayoutStub,
        DataTable: DataTableStub,
        Pagination: PaginationStub,
        BaseDialog: {
          props: ['show', 'title'],
          emits: ['close'],
          template: '<div v-if="show" role="dialog"><button data-test="close-dialog" @click="$emit(\'close\')">Close</button><slot /><slot name="footer" /></div>',
        },
        ConfirmDialog: true,
        TotpStepUpDialog: true,
        EmptyState: true,
        Select: SelectStub,
        SearchInput: SearchInputStub,
        Icon: IconStub,
        UseKeyModal: true,
        BulkEditKeysModal: true,
        TestKeyModal: true,
        EndpointPopover: true,
        GroupBadge: GroupBadgeStub,
        GroupOptionItem: GroupOptionItemStub,
        GroupChannelStatus: {
          props: ['outcomes', 'loading', 'unavailable'],
          template: '<span data-group-preview :data-unavailable="unavailable">{{ outcomes?.[0]?.count }}</span>',
        },
        Teleport: true,
      },
    },
  })
  await flushPromises()
  await nextTick()
  return wrapper
}

const visibleColumnKeys = (wrapper: VueWrapper) =>
  wrapper.get('[data-test="columns"]').text().split(',').filter(Boolean)

const visibleColumnMeta = (wrapper: VueWrapper): Array<{ key: string; sortable: boolean }> =>
  JSON.parse(wrapper.get('[data-test="columns-meta"]').text())

const getButtonByText = (wrapper: VueWrapper, text: string) => {
  const button = wrapper.findAll('button').find((item) => item.text().includes(text))
  if (!button) {
    throw new Error(`Button not found: ${text}`)
  }
  return button
}

describe('user KeysView', () => {
  beforeEach(() => {
    localStorage.clear()
    mockAuth = reactive({ user: { id: 1 } })
    getDirectAccess.mockReset().mockResolvedValue({ data: { enabled: false } })

    listKeys.mockReset()
    updateKey.mockReset()
    vi.mocked(keysAPI.create).mockReset()
    vi.mocked(keysAPI.regenerate).mockReset()
    getPublicSettings.mockReset()
    getDashboardApiKeysUsage.mockReset()
    getAvailableGroups.mockReset()
    getUserGroupPrices.mockReset()
    showError.mockReset()
    showSuccess.mockReset()
    copyToClipboard.mockReset()
    isCurrentStep.mockReset()
    nextStep.mockReset()
    getGroupOutcomes.mockReset()
    getGroupOutcomes.mockResolvedValue({})

    listKeys.mockResolvedValue({
      items: [createApiKey()],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    getPublicSettings.mockResolvedValue({})
    getDashboardApiKeysUsage.mockResolvedValue({ stats: {} })
    getAvailableGroups.mockResolvedValue([])
    getUserGroupPrices.mockResolvedValue({})
    updateKey.mockResolvedValue(createApiKey())
    isCurrentStep.mockReturnValue(false)
  })

  it.each([
    { platform: 'openai', choice: 'codexHttp', app: 'codex', webSocket: false },
    { platform: 'openai', choice: 'codexWebSocket', app: 'codex', webSocket: true },
    { platform: 'antigravity', choice: 'geminiCli', app: 'gemini', webSocket: undefined },
    { platform: 'composite', choice: 'claudeCode', app: 'claude', webSocket: undefined },
    { platform: 'composite', choice: 'codexHttp', app: 'codex', webSocket: false },
    { platform: 'composite', choice: 'geminiCli', app: 'gemini', webSocket: undefined },
  ])('imports a $platform key to CC Switch after choosing $choice', async ({ platform, choice, app, webSocket }) => {
    vi.mocked(keysAPI.regenerate).mockResolvedValue({
      ...createApiKey(), group_id: 1, group: createGroup(1, 'Test group', platform as GroupPlatform),
      key: 'sk-test-key', secret_available: true,
    })
    const wrapper = await mountView()
    const open = vi.spyOn(window, 'open').mockReturnValue(null)

    try {
      await getButtonByText(wrapper, 'keys.regenerate').trigger('click')
      const confirm = wrapper.findAllComponents({ name: 'ConfirmDialog' }).find(dialog => dialog.props('title') === 'keys.regenerate')!
      confirm.vm.$emit('confirm')
      await flushPromises()
      const importButton = getButtonByText(wrapper, 'keys.importToCcSwitch')
      await importButton.trigger('click')
      expect(wrapper.findAll('[role="dialog"]')).toHaveLength(2)
      if (platform === 'composite') {
        const dialogText = wrapper.findAll('[role="dialog"]')[1].text()
        expect(dialogText).toContain('keys.ccsClientSelect.claudeCode')
        expect(dialogText).toContain('keys.ccsClientSelect.codexHttp')
        expect(dialogText).toContain('keys.ccsClientSelect.geminiCli')
        expect(dialogText).not.toContain('keys.ccsClientSelect.codexWebSocket')
      }
      await wrapper.findAll('[role="dialog"]')[1].get('[data-test="close-dialog"]').trigger('click')
      expect(wrapper.findAll('[role="dialog"]')).toHaveLength(1)
      expect(open).not.toHaveBeenCalled()

      await importButton.trigger('click')
      await getButtonByText(wrapper, `keys.ccsClientSelect.${choice}`).trigger('click')
      expect(wrapper.findAll('[role="dialog"]')).toHaveLength(1)
      expect(open).toHaveBeenCalledTimes(1)
      expect(open).toHaveBeenCalledWith(expect.stringMatching(/^ccswitch:\/\/v1\/import\?/), '_self')
      const params = new URL(open.mock.calls[0][0] as string).searchParams
      expect(params.get('app')).toBe(app)

      if (webSocket === undefined) {
        const suffix = platform === 'antigravity' ? '/antigravity' : ''
        expect(params.get('endpoint')).toBe(`${window.location.origin}${suffix}`)
        expect(params.has('config')).toBe(false)
      } else {
        const { config } = JSON.parse(atob(params.get('config') || '')) as { config: string }
        const [, provider] = config.split('[model_providers.sub2api]\n')
        expect(provider).toContain(`\nsupports_websockets = ${webSocket}\n`)
        expect(provider).toContain(`base_url = "${window.location.origin}"`)
        expect(provider).toContain('experimental_bearer_token = "sk-test-key"')
      }
    } finally {
      open.mockRestore()
      wrapper.unmount()
    }
  })

  it.each([
    { initialStatus: 'quota_exhausted', status: 'active', formStatus: 'active' },
    { initialStatus: 'inactive', status: 'inactive', formStatus: 'inactive' },
    { initialStatus: 'active', status: 'active', formStatus: 'inactive' },
  ] as const)('syncs quota reset from $initialStatus to $status with form status $formStatus', async ({ initialStatus, status, formStatus }) => {
    const key: ApiKey = {
      ...createApiKey(), group_id: 1, quota: 10, quota_used: 10,
      status: initialStatus,
    }
    listKeys.mockResolvedValueOnce({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
    updateKey.mockResolvedValue({ ...key, status, quota_used: 0 })
    const wrapper = await mountView()
    await getButtonByText(wrapper, 'common.edit').trigger('click')
    await wrapper.get('[data-tour="key-form-name"]').setValue('Unsaved name')
    const statusSelect = wrapper.findAllComponents({ name: 'Select' })
      .find((select) => select.props('options').length === 2 &&
        select.props('options')[0].value === 'active')!
    statusSelect.vm.$emit('update:modelValue', 'inactive')
    await wrapper.get('button[title="keys.resetQuotaUsed"]').trigger('click')
    const confirmation = wrapper.findAllComponents({ name: 'ConfirmDialog' })
      .find((dialog) => dialog.props('title') === 'keys.resetQuotaTitle')!
    confirmation.vm.$emit('confirm')
    await flushPromises()

    expect(updateKey).toHaveBeenNthCalledWith(1, key.id, { reset_quota: true })
    expect(wrapper.findComponent({ name: 'DataTable' }).props('data')[0])
      .toMatchObject({ status, quota_used: 0 })
    expect(statusSelect.props('modelValue')).toBe(formStatus)
    expect((wrapper.get('[data-tour="key-form-name"]').element as HTMLInputElement).value)
      .toBe('Unsaved name')

    await wrapper.get('#key-form').trigger('submit')
    await flushPromises()
    expect(updateKey).toHaveBeenNthCalledWith(2, key.id, expect.objectContaining({ name: 'Unsaved name', status: formStatus }))
    wrapper.unmount()
  })


  it('shows a regenerated secret once and removes it when closed', async () => {
    const secret = 'sk-new-once-123456789abcdef'
    vi.mocked(keysAPI.regenerate).mockResolvedValue({ ...createApiKey(), key: secret, secret_available: true })
    copyToClipboard.mockResolvedValue(true)
    const wrapper = await mountView()
    expect(wrapper.get('[data-test="key-mask"]').text()).toBe('sk-tes...1234')
    expect(wrapper.get('[data-test="key-mask"]').find('button').exists()).toBe(false)
    await getButtonByText(wrapper, 'keys.regenerate').trigger('click')
    expect(keysAPI.regenerate).not.toHaveBeenCalled()
    const confirm = wrapper.findAllComponents({ name: 'ConfirmDialog' }).find(dialog => dialog.props('title') === 'keys.regenerate')!
    expect(confirm.props('show')).toBe(true)
    confirm.vm.$emit('confirm')
    await flushPromises()
    expect(keysAPI.regenerate).toHaveBeenCalledWith(1)
    expect(wrapper.get('[data-testid="one-time-key"]').text()).toBe(secret)
    await getButtonByText(wrapper, 'keys.copyToClipboard').trigger('click')
    expect(copyToClipboard).toHaveBeenCalledWith(secret, 'keys.copied')
    await getButtonByText(wrapper, 'keys.secretSaved').trigger('click')
    expect(wrapper.find('[data-testid="one-time-key"]').exists()).toBe(false)
    await getButtonByText(wrapper, 'keys.useKey').trigger('click')
    expect(wrapper.findComponent({ name: 'UseKeyModal' }).props('apiKey')).toBe('')
    expect(wrapper.html()).not.toContain(secret)
    expect(JSON.stringify(localStorage)).not.toContain(secret)
    wrapper.unmount()
  })

  it('does not treat an idempotent replay as a revealed secret', async () => {
    vi.mocked(keysAPI.regenerate).mockResolvedValue(createApiKey())
    const wrapper = await mountView()
    await getButtonByText(wrapper, 'keys.regenerate').trigger('click')
    const confirm = wrapper.findAllComponents({ name: 'ConfirmDialog' }).find(dialog => dialog.props('title') === 'keys.regenerate')!
    confirm.vm.$emit('confirm')
    await flushPromises()
    expect(wrapper.find('[data-testid="one-time-key"]').exists()).toBe(false)
    expect(showError).toHaveBeenCalledWith('keys.secretUnavailable')
    wrapper.unmount()
  })

  it('uses the default API key columns with low-frequency columns hidden', async () => {
    const wrapper = await mountView()

    expect(visibleColumnKeys(wrapper)).toEqual([
      'name',
      'key',
      'group',
      'current_concurrency',
      'usage',
      'expires_at',
      'status',
      'created_at',
      'actions',
    ])
    expect(visibleColumnKeys(wrapper)).not.toContain('rate_limit')
    expect(visibleColumnKeys(wrapper)).not.toContain('last_used_at')
    expect(visibleColumnKeys(wrapper)).not.toContain('last_used_ip')
    expect(visibleColumnKeys(wrapper)).not.toContain('id')
  })

  it('opens testing for the selected key and refreshes usage after testing', async () => {
    const key = { ...createApiKey(), group_id: 10 }
    listKeys.mockResolvedValue({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = await mountView()
    await wrapper.get('[data-test="test-key-1"]').trigger('click')
    const dialog = wrapper.findComponent({ name: 'TestKeyModal' })
    expect(dialog.props('show')).toBe(true)
    expect(dialog.props('apiKey').id).toBe(1)
    const calls = listKeys.mock.calls.length
    dialog.vm.$emit('tested')
    await flushPromises()
    expect(listKeys).toHaveBeenCalledTimes(calls + 1)
    dialog.vm.$emit('close')
    await nextTick()
    expect(dialog.props('show')).toBe(false)
    wrapper.unmount()
  })

  it.each([
    { status: 'inactive', group_id: 10 },
    { status: 'quota_exhausted', group_id: 10 },
    { status: 'expired', group_id: 10 },
    { status: 'active', group_id: null },
  ])('disables testing unavailable keys: %o', async config => {
    listKeys.mockResolvedValue({ items: [{ ...createApiKey(), ...config }], total: 1, page: 1, page_size: 20, pages: 1 })
    const wrapper = await mountView()
    expect(wrapper.get('[data-test="test-key-1"]').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('opens bulk editing with only selected visible keys', async () => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    expect(table.props('selectable')).toBe(true)
    table.vm.$emit('update:selectedKeys', [1, 99])
    await nextTick()
    await wrapper.get('[data-test="bulk-edit-keys"]').trigger('click')
    const modal = wrapper.findComponent({ name: 'BulkEditKeysModal' })
    expect(modal.props('show')).toBe(true)
    expect(modal.props('selectedKeys').map((key: ApiKey) => key.id)).toEqual([1])
    wrapper.unmount()
  })

  it.each(['filter', 'page size', 'sort'])('clears selection on %s changes', async (change) => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    if (change === 'filter') {
      wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('search')
    } else if (change === 'page size') {
      await wrapper.get('[data-test="page-size-50"]').trigger('click')
    } else {
      table.vm.$emit('sort', 'created_at', 'asc')
    }
    await flushPromises()
    expect(table.props('selectedKeys')).toEqual([])
    expect(wrapper.find('[data-test="bulk-edit-keys"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('removes successful keys from the selection and refreshes the table', async () => {
    listKeys.mockResolvedValue({
      items: [createApiKey(), { ...createApiKey(), id: 2, name: 'Second' }],
      total: 2, pages: 1
    })
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1, 2])
    await nextTick()
    await wrapper.get('[data-test="bulk-edit-keys"]').trigger('click')
    wrapper.findComponent({ name: 'BulkEditKeysModal' }).vm.$emit('updated', [1])
    await flushPromises()
    expect(listKeys).toHaveBeenCalledTimes(2)
    expect(table.props('selectedKeys')).toEqual([2])
    wrapper.unmount()
  })

  it('clears the previous direct endpoint immediately on account changes and logout', async () => {
    const endpoint = 'https://direct.example.org'
    getDirectAccess.mockResolvedValueOnce({
      data: { enabled: true, endpoint, active: { id: 10, user_id: 1, ips: ['8.8.8.8'], status: 'approved' } }
    })
    const wrapper = await mountView()
    expect(wrapper.text()).toContain(endpoint)
    let finish!: (response: unknown) => void
    getDirectAccess.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    mockAuth.user = { id: 2 }
    await nextTick()
    expect(wrapper.html()).not.toContain(endpoint)
    expect(getDirectAccess).toHaveBeenCalledTimes(2)
    mockAuth.user = null
    await nextTick()
    finish({ data: { enabled: true, endpoint, active: { id: 12, user_id: 2, ips: ['9.9.9.9'], status: 'approved' } } })
    await flushPromises()
    expect(wrapper.find('[data-test="direct-action"]').exists()).toBe(false)
    expect(wrapper.html()).not.toContain(endpoint)
    wrapper.unmount()
  })

  it('drops keys that are no longer visible after a refresh', async () => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    listKeys.mockResolvedValue({ items: [], total: 0, pages: 0 })
    await wrapper.get('button[title="Refresh"]').trigger('click')
    await flushPromises()
    expect(getDirectAccess).toHaveBeenCalledTimes(2)
    expect(table.props('selectedKeys')).toEqual([])
    wrapper.unmount()
  })

  it('shows a hidden column when toggled and persists the preference', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'Rate Limit').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('rate_limit')
    expect(localStorage.getItem('api-key-hidden-columns')).toBe(
      JSON.stringify(['id', 'last_used_at', 'last_used_ip'])
    )
    expect(localStorage.getItem('api-key-column-settings-version')).toBe('3')
  })

  it('shows the API key ID column when toggled', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'ID').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('id')
    expect(wrapper.get('[data-test="key-id"]').text()).toBe('#1')
    expect(visibleColumnMeta(wrapper).find((column) => column.key === 'id')?.sortable).toBe(true)
  })

  it('shows the last used IP column when toggled', async () => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), last_used_ip: '203.0.113.10' }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'Last Used IP').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('last_used_ip')
    expect(wrapper.get('[data-test="last-used-ip"]').text()).toBe('203.0.113.10')
  })

  it('restores column preferences from localStorage on mount', async () => {
    localStorage.setItem('api-key-hidden-columns', JSON.stringify(['group', 'created_at']))
    localStorage.setItem('api-key-column-settings-version', '1')

    const wrapper = await mountView()

    expect(visibleColumnKeys(wrapper)).toEqual([
      'name',
      'key',
      'current_concurrency',
      'usage',
      'rate_limit',
      'expires_at',
      'status',
      'last_used_at',
      'actions',
    ])
    expect(localStorage.getItem('api-key-hidden-columns')).toBe(
      JSON.stringify(['group', 'created_at', 'last_used_ip', 'id'])
    )
    expect(localStorage.getItem('api-key-column-settings-version')).toBe('3')
  })

  it('does not include always-visible columns in the toggleable menu', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await nextTick()

    const columnMenuText = wrapper.text()
    expect(columnMenuText).toContain('API Key')
    expect(columnMenuText).toContain('ID')
    expect(columnMenuText).toContain('Current Concurrency')
    expect(columnMenuText).toContain('Rate Limit')
    expect(columnMenuText).toContain('Last Used IP')
    expect(columnMenuText).not.toContain('Name')
    expect(columnMenuText).not.toContain('Actions')
  })

  it('renders the current concurrency value', async () => {
    const wrapper = await mountView()

    expect(wrapper.get('[data-test="current-concurrency"]').text()).toBe('3')
  })

  it('marks current concurrency as sortable', async () => {
    const wrapper = await mountView()

    const currentConcurrencyColumn = visibleColumnMeta(wrapper).find(
      (column) => column.key === 'current_concurrency'
    )
    expect(currentConcurrencyColumn?.sortable).toBe(true)
  })

  it.each([
    { key: 'current_concurrency', order: 'asc' },
    { key: 'group', order: 'asc' },
    { key: 'group', order: 'desc' },
  ] as const)('keeps filters and resets pagination and selection when sorting $key $order', async ({ key, order }) => {
    getAvailableGroups.mockResolvedValue([{ id: 42, name: 'OpenAI' }])
    const wrapper = await mountView()

    await wrapper.get('[data-test="page-size-50"]').trigger('click')
    await flushPromises()

    await wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('update:modelValue', 'target')
    await wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('search')
    await flushPromises()

    const selects = wrapper.findAllComponents({ name: 'Select' })
    await selects[0].vm.$emit('update:modelValue', 42)
    await flushPromises()
    await selects[1].vm.$emit('update:modelValue', 'active')
    await flushPromises()

    await wrapper.get('[data-test="page-2"]').trigger('click')
    await flushPromises()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    expect(table.props('selectedKeys')).toEqual([1])
    expect(visibleColumnMeta(wrapper).find((column) => column.key === key)?.sortable).toBe(true)
    listKeys.mockClear()

    table.vm.$emit('sort', key, order)
    await flushPromises()

    expect(table.props('selectedKeys')).toEqual([])
    expect(listKeys).toHaveBeenLastCalledWith(
      1,
      50,
      {
        search: 'target',
        status: 'active',
        group_id: 42,
        sort_by: key,
        sort_order: order,
      },
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    )
  })

  it('loads channel status only when a form group chooser opens and shares the snapshot with fallback and edit', async () => {
    getAvailableGroups.mockResolvedValue([createGroup(10, 'OpenAI')])
    getPublicSettings.mockResolvedValue({ channel_monitor_enabled: true, channel_monitor_mode: 'v2' })
    const wrapper = await mountView()
    expect(getGroupOutcomes).not.toHaveBeenCalled()
    await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
    expect(getGroupOutcomes).not.toHaveBeenCalled()

    const primary = wrapper.findComponent('[data-tour="key-form-group"]')
    primary.vm.$emit('open-change', true)
    await flushPromises()
    expect(getGroupOutcomes).toHaveBeenCalledTimes(1)
    expect(getGroupOutcomes).toHaveBeenCalledWith(
      [10], expect.any(AbortSignal),
    )
    primary.vm.$emit('open-change', false)
    wrapper.findComponent('[data-test="fallback-group-select"]').vm.$emit('open-change', true)
    await flushPromises()
    expect(getGroupOutcomes).toHaveBeenCalledTimes(1)
    await wrapper.get('[data-test="close-dialog"]').trigger('click')
    await getButtonByText(wrapper, 'common.edit').trigger('click')
    wrapper.findComponent('[data-tour="key-form-group"]').vm.$emit('open-change', true)
    await flushPromises()
    expect(getGroupOutcomes).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('maps inline group status by group ID and still saves the chosen group', async () => {
    const primary = createGroup(10, 'Same name')
    const fallback = createGroup(11, 'Same name')
    getAvailableGroups.mockResolvedValue([primary, fallback])
    getPublicSettings.mockResolvedValue({ channel_monitor_enabled: true, channel_monitor_mode: 'v2' })
    getGroupOutcomes.mockResolvedValue({ 10: [{ count: 19, passed: 19 }], 11: [{ count: 100, passed: 98 }] })
    const wrapper = await mountView()
    await wrapper.get('[data-test="primary-group-trigger-1"]').trigger('click')
    await flushPromises()
    const previews = wrapper.findAll('[data-group-preview]')
    expect(previews.map(preview => preview.text())).toEqual(['19', '100'])
    await previews[1].trigger('click')
    await flushPromises()
    expect(updateKey).toHaveBeenCalledWith(1, { group_id: 11 })
    wrapper.unmount()
  })

  it('loads visible primary and fallback groups in one batch and reuses the picker snapshot when it closes', async () => {
    const primary = createGroup(10, 'Primary')
    const fallback = createGroup(11, 'Fallback')
    const key = { ...createApiKey(), group_id: primary.id, group: primary }
    listKeys.mockResolvedValue({
      items: [{ ...key, fallback_group_id: fallback.id, fallback_group: fallback }, { ...key, id: 2 }],
      total: 2, page: 1, page_size: 20, pages: 1,
    })
    getPublicSettings.mockResolvedValue({ channel_monitor_enabled: true, channel_monitor_mode: 'v2' })
    getAvailableGroups.mockResolvedValue([primary, fallback, createGroup(12, 'Another group')])
    getGroupOutcomes.mockResolvedValue({ 10: [{ count: 19, passed: 19 }], 11: [{ count: 5, passed: 4 }] })
    const wrapper = await mountView()
    expect(getGroupOutcomes.mock.calls.map(([ids]) => ids)).toEqual([[10, 11]])
    const cells = wrapper.findAll('[data-test="group-cell"]')
    expect(cells[0].findAll('[data-group-preview]').map(strip => strip.text())).toEqual(['19', '5'])
    expect(cells[1].findAll('[data-group-preview]').map(strip => strip.text())).toEqual(['19'])
    await wrapper.get('[data-test="primary-group-trigger-1"]').trigger('click')
    await flushPromises()
    expect(getGroupOutcomes.mock.calls.map(([ids]) => ids)).toEqual([[10, 11], [10, 11, 12]])
    await wrapper.get('[data-test="primary-group-trigger-1"]').trigger('click')
    expect(getGroupOutcomes).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('keeps group selection working when the monitor is unavailable', async () => {
    getAvailableGroups.mockResolvedValue([createGroup(10, 'OpenAI')])
    getPublicSettings.mockResolvedValue({ channel_monitor_enabled: true, channel_monitor_mode: 'v2' })
    getGroupOutcomes.mockRejectedValue(new Error('monitor unavailable'))
    const wrapper = await mountView()
    await wrapper.get('[data-test="primary-group-trigger-1"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-group-preview]').attributes('data-unavailable')).toBe('true')
    expect(showError).not.toHaveBeenCalled()
    await getButtonByText(wrapper, 'OpenAI').trigger('click')
    await flushPromises()
    expect(updateKey).toHaveBeenCalledWith(1, { group_id: 10 })
    wrapper.unmount()
  })

  it.each([
    { channel_monitor_enabled: false, channel_monitor_mode: 'v2' },
    { channel_monitor_enabled: true, channel_monitor_mode: 'v1' },
  ])('does not request or show V2 status when monitoring is inactive: %o', async settings => {
    getAvailableGroups.mockResolvedValue([createGroup(10, 'OpenAI')])
    getPublicSettings.mockResolvedValue(settings)
    const wrapper = await mountView()
    await wrapper.get('[data-test="primary-group-trigger-1"]').trigger('click')
    await flushPromises()
    expect(getGroupOutcomes).not.toHaveBeenCalled()
    expect(wrapper.find('[data-group-preview]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows the fallback group in the group cell and switches it independently', async () => {
    const primary = createGroup(10, 'Primary OpenAI')
    const fallback = createGroup(11, 'Fallback OpenAI')
    const candidate = createGroup(12, 'Secondary OpenAI')
    listKeys.mockResolvedValueOnce({
      items: [
        {
          ...createApiKey(),
          group_id: primary.id,
          fallback_group_id: fallback.id,
          group: primary,
          fallback_group: fallback,
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    getAvailableGroups.mockResolvedValueOnce([primary, fallback, candidate])

    const wrapper = await mountView()
    const fallbackTrigger = wrapper.get('[data-test="fallback-group-trigger-1"]')

    expect(fallbackTrigger.text()).toContain('Fallback OpenAI')
    expect(fallbackTrigger.text()).toContain('Select fallback')

    await fallbackTrigger.trigger('click')
    await nextTick()
    await getButtonByText(wrapper, 'Secondary OpenAI').trigger('click')
    await flushPromises()

    expect(updateKey).toHaveBeenCalledWith(1, { fallback_group_id: candidate.id })
    expect(showSuccess).toHaveBeenCalledWith('Fallback group changed successfully')
  })

  it('uses each group’s own rate source in the key row and picker', async () => {
    const primary = createGroup(10, 'GPT-ProMax')
    const fallback = createGroup(11, 'GPT-Plus')
    getAvailableGroups.mockResolvedValue([primary, fallback])
    getUserGroupPrices.mockResolvedValue({
      10: { rate: 0.155, source: 'tag', tag_name: '元老' },
      11: { rate: 0.16, source: 'tag', tag_name: '内测' },
    })
    listKeys.mockResolvedValue({
      items: [{ ...createApiKey(), group_id: 10, group: primary, fallback_group_id: 11, fallback_group: fallback }],
      total: 1, page: 1, page_size: 20, pages: 1,
    })
    const wrapper = await mountView()
    expect(wrapper.get('[data-test="primary-group-trigger-1"]').text()).toContain('元老')
    expect(wrapper.get('[data-test="fallback-group-trigger-1"]').text()).toContain('内测')
    await wrapper.get('[data-test="primary-group-trigger-1"]').trigger('click')
    expect(wrapper.findAll('[data-test="group-option-item"]').map(option => option.text())).toEqual(
      expect.arrayContaining([expect.stringContaining('GPT-ProMax 元老'), expect.stringContaining('GPT-Plus 内测')]),
    )
    wrapper.unmount()
  })

  it('clears the fallback group from the quick selector', async () => {
    const primary = createGroup(10, 'Primary OpenAI')
    const fallback = createGroup(11, 'Fallback OpenAI')
    listKeys.mockResolvedValueOnce({
      items: [
        {
          ...createApiKey(),
          group_id: primary.id,
          fallback_group_id: fallback.id,
          group: primary,
          fallback_group: fallback,
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    getAvailableGroups.mockResolvedValueOnce([primary, fallback])

    const wrapper = await mountView()
    await wrapper.get('[data-test="fallback-group-trigger-1"]').trigger('click')
    await nextTick()
    await wrapper.get('[data-test="clear-fallback-group"]').trigger('click')
    await flushPromises()

    expect(updateKey).toHaveBeenCalledWith(1, { fallback_group_id: null })
  })

  it('clears an incompatible fallback when switching the primary group', async () => {
    const primary = createGroup(10, 'Primary OpenAI')
    const fallback = createGroup(11, 'Fallback OpenAI')
    const anthropic = createGroup(20, 'Anthropic', 'anthropic')
    listKeys.mockResolvedValueOnce({
      items: [
        {
          ...createApiKey(),
          group_id: primary.id,
          fallback_group_id: fallback.id,
          group: primary,
          fallback_group: fallback,
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    getAvailableGroups.mockResolvedValueOnce([primary, fallback, anthropic])

    const wrapper = await mountView()
    await wrapper.get('[data-test="primary-group-trigger-1"]').trigger('click')
    await wrapper.get('input[name="inline-key-provider"][value="anthropic"]').setValue()
    await getButtonByText(wrapper, 'Anthropic').trigger('click')
    await flushPromises()

    expect(updateKey).toHaveBeenCalledWith(1, {
      group_id: anthropic.id,
      fallback_group_id: null,
    })
    expect(showSuccess).toHaveBeenCalledWith('Primary group changed and fallback cleared')
  })

  describe('group provider selection', () => {
    const platforms = ['anthropic', 'openai', 'kimi', 'zhipu', 'deepseek', 'minimax', 'gemini', 'grok', 'antigravity', 'composite', 'opencode_go', 'typesafe']
    const availableGroups = platforms.map((platform, index) => ({
      id: index + 1,
      // Deliberately ambiguous names: classification must follow the platform.
      name: `Shared group ${index + 1}`,
      platform,
      rate_multiplier: 1,
      subscription_type: 'standard',
    }))
    const groupSelect = (wrapper: VueWrapper) => wrapper.findComponent('[data-tour="key-form-group"]')
    const optionIds = (wrapper: VueWrapper) => groupSelect(wrapper).props('options').map((option: { value: number }) => option.value)
    const chooseProvider = (wrapper: VueWrapper, value: string) => wrapper.get(`input[name="key-provider"][value="${value}"]`).setValue()
    const openCreate = async () => {
      const wrapper = await mountView()
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      return wrapper
    }

    beforeEach(() => {
      getAvailableGroups.mockResolvedValue(availableGroups)
    })

    it('classifies all configured platforms and retains the complete table filter', async () => {
      const wrapper = await openCreate()
      expect(wrapper.findAll('input[name="key-provider"]')).toHaveLength(4)
      expect(optionIds(wrapper)).toEqual([1])
      await chooseProvider(wrapper, 'openai')
      expect(optionIds(wrapper)).toEqual([2])
      await chooseProvider(wrapper, 'domestic')
      expect(optionIds(wrapper)).toEqual([3, 4, 5, 6])
      await chooseProvider(wrapper, 'other')
      expect(optionIds(wrapper)).toEqual([7, 8, 9, 10, 11, 12])
      expect(wrapper.findAllComponents({ name: 'Select' })[0].props('options')).toHaveLength(14)
    })

    it('clears the previous group on provider change and submits only the newly selected group', async () => {
      const wrapper = await openCreate()
      await wrapper.get('[data-tour="key-form-name"]').setValue('My key')
      await groupSelect(wrapper).vm.$emit('update:modelValue', 1)
      await chooseProvider(wrapper, 'domestic')
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      await wrapper.get('#key-form').trigger('submit')
      expect(keysAPI.create).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('keys.groupRequired')

      await groupSelect(wrapper).vm.$emit('update:modelValue', 5)
      vi.mocked(keysAPI.create).mockResolvedValue({ ...createApiKey(), group_id: 5, key: 'sk-created-once-123456789', secret_available: true })
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(keysAPI.create).toHaveBeenCalledOnce()
      expect(vi.mocked(keysAPI.create).mock.calls[0].slice(0, 2)).toEqual(['My key', 5])
      expect(wrapper.get('[data-testid="one-time-key"]').text()).toBe('sk-created-once-123456789')
      await getButtonByText(wrapper, 'keys.secretSaved').trigger('click')
      expect(wrapper.html()).not.toContain('sk-created-once-123456789')
    })

    it('defaults to a provider with available groups and disables empty categories', async () => {
      getAvailableGroups.mockResolvedValue([availableGroups[5]])
      const wrapper = await openCreate()
      expect(wrapper.get<HTMLInputElement>('input[value="domestic"]').element.checked).toBe(true)
      expect(wrapper.get<HTMLInputElement>('input[value="anthropic"]').element.disabled).toBe(true)
      expect(optionIds(wrapper)).toEqual([6])
    })

    it('shows the empty state when no groups are available', async () => {
      getAvailableGroups.mockResolvedValue([])
      const wrapper = await openCreate()
      expect(wrapper.get('[data-tour="key-form-provider"]').text()).toContain('common.noGroupsAvailable')
      expect(optionIds(wrapper)).toEqual([])
      expect(wrapper.findAll<HTMLInputElement>('input[name="key-provider"]').every((input) => input.element.disabled)).toBe(true)
    })

    it('selects an available provider when groups arrive after opening', async () => {
      let resolveGroups!: (value: typeof availableGroups) => void
      getAvailableGroups.mockReturnValue(new Promise((resolve) => { resolveGroups = resolve }))
      const wrapper = await openCreate()
      resolveGroups([availableGroups[1]])
      await flushPromises()
      expect(wrapper.get<HTMLInputElement>('input[value="openai"]').element.checked).toBe(true)
      expect(optionIds(wrapper)).toEqual([2])
    })

    it('resets provider and group when reopening create and classifies ungrouped edit options', async () => {
      const wrapper = await openCreate()
      await chooseProvider(wrapper, 'domestic')
      await groupSelect(wrapper).vm.$emit('update:modelValue', 5)
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      expect(optionIds(wrapper)).toEqual([1])
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(wrapper.find('[data-tour="key-form-provider"]').exists()).toBe(true)
      expect(optionIds(wrapper)).toEqual([1])
    })

    it.each([
      { groupId: 1, provider: 'anthropic', expectedIds: [1] },
      { groupId: 2, provider: 'openai', expectedIds: [2] },
      { groupId: 5, provider: 'domestic', expectedIds: [3, 4, 5, 6] },
      { groupId: 8, provider: 'other', expectedIds: [7, 8, 9, 10, 11, 12] },
    ])('opens edit with the current $provider group selected without changing it', async ({ groupId, provider, expectedIds }) => {
      const key = { ...createApiKey(), group_id: groupId }
      listKeys.mockResolvedValue({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')

      expect(wrapper.get<HTMLInputElement>(`input[name="key-provider"][value="${provider}"]`).element.checked).toBe(true)
      expect(optionIds(wrapper)).toEqual(expectedIds)
      expect(groupSelect(wrapper).props('modelValue')).toBe(groupId)
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(updateKey).toHaveBeenCalledWith(1, expect.objectContaining({ group_id: groupId }))
      wrapper.unmount()
    })

    it('clears primary and fallback when changing provider in edit and submits the new selection', async () => {
      const primary = createGroup(10, 'OpenAI primary')
      const fallback = createGroup(11, 'OpenAI fallback')
      const domestic = createGroup(12, 'Domestic', 'deepseek')
      getAvailableGroups.mockResolvedValue([primary, fallback, domestic])
      const key = { ...createApiKey(), group_id: 10, fallback_group_id: 11, group: primary, fallback_group: fallback }
      listKeys.mockResolvedValue({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(wrapper.findComponent('[data-test="fallback-group-select"]').props('modelValue')).toBe(11)
      await chooseProvider(wrapper, 'domestic')
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      expect(wrapper.findComponent('[data-test="fallback-group-select"]').props('modelValue')).toBeNull()
      expect(optionIds(wrapper)).toEqual([12])
      expect(updateKey).not.toHaveBeenCalled()
      await wrapper.get('#key-form').trigger('submit')
      expect(showError).toHaveBeenCalledWith('keys.groupRequired')
      expect(updateKey).not.toHaveBeenCalled()
      groupSelect(wrapper).vm.$emit('update:modelValue', 12)
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(updateKey).toHaveBeenCalledWith(1, expect.objectContaining({ group_id: 12, fallback_group_id: null }))
      wrapper.unmount()
    })

    it('restores the saved provider and groups after cancelling an edit', async () => {
      const primary = createGroup(10, 'OpenAI primary')
      const fallback = createGroup(11, 'OpenAI fallback')
      getAvailableGroups.mockResolvedValue([primary, fallback, createGroup(12, 'Claude', 'anthropic')])
      const key = { ...createApiKey(), group_id: 10, fallback_group_id: 11, group: primary, fallback_group: fallback }
      listKeys.mockResolvedValue({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      await chooseProvider(wrapper, 'anthropic')
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(wrapper.get<HTMLInputElement>('input[name="key-provider"][value="openai"]').element.checked).toBe(true)
      expect(groupSelect(wrapper).props('modelValue')).toBe(10)
      expect(wrapper.findComponent('[data-test="fallback-group-select"]').props('modelValue')).toBe(11)
      expect(updateKey).not.toHaveBeenCalled()
      wrapper.unmount()
    })

    it('resolves the current edit category when available groups arrive late', async () => {
      let resolveGroups!: (value: typeof availableGroups) => void
      getAvailableGroups.mockReturnValue(new Promise((resolve) => { resolveGroups = resolve }))
      const key = { ...createApiKey(), group_id: 5 }
      listKeys.mockResolvedValue({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      resolveGroups(availableGroups)
      await flushPromises()
      expect(wrapper.get<HTMLInputElement>('input[name="key-provider"][value="domestic"]').element.checked).toBe(true)
      expect(optionIds(wrapper)).toEqual([3, 4, 5, 6])
      expect(groupSelect(wrapper).props('modelValue')).toBe(5)
      wrapper.unmount()
    })

    it('filters the inline list by provider, scopes search, and saves only a group click', async () => {
      const key = { ...createApiKey(), group_id: 2 }
      listKeys.mockResolvedValue({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
      const wrapper = await mountView()
      await wrapper.get('[data-test="primary-group-trigger-1"]').trigger('click')
      const dropdown = () => wrapper.get('[data-test="key-group-dropdown"]')
      const names = () => dropdown().findAll('[data-test="group-option-item"]').map(option => option.text())
      expect(dropdown().get<HTMLInputElement>('input[name="inline-key-provider"][value="openai"]').element.checked).toBe(true)
      expect(names()).toEqual(['Shared group 2'])
      await dropdown().get('input[type="text"]').setValue('Shared group 5')
      expect(names()).toEqual([])
      await dropdown().get('input[value="domestic"]').setValue()
      expect(dropdown().get<HTMLInputElement>('input[type="text"]').element.value).toBe('')
      expect(names()).toEqual(['Shared group 3', 'Shared group 4', 'Shared group 5', 'Shared group 6'])
      await dropdown().get('input[type="text"]').setValue('group 5')
      expect(names()).toEqual(['Shared group 5'])
      expect(updateKey).not.toHaveBeenCalled()
      await dropdown().get('[data-test="group-option-item"]').trigger('click')
      await flushPromises()
      expect(updateKey).toHaveBeenCalledWith(1, { group_id: 5 })
      expect(wrapper.find('[data-test="key-group-dropdown"]').exists()).toBe(false)
      wrapper.unmount()
    })

    it('resets inline category when opening another key and keeps fallback platform restrictions', async () => {
      const openai = createGroup(10, 'OpenAI')
      const deepseek = createGroup(20, 'DeepSeek', 'deepseek')
      const deepseekFallback = createGroup(21, 'DeepSeek fallback', 'deepseek')
      getAvailableGroups.mockResolvedValue([openai, deepseek, deepseekFallback, createGroup(22, 'Kimi', 'kimi')])
      const keys = [
        { ...createApiKey(), group_id: 10, group: openai },
        { ...createApiKey(), id: 2, group_id: 20, group: deepseek },
      ]
      listKeys.mockResolvedValue({ items: keys, total: 2, page: 1, page_size: 20, pages: 1 })
      const wrapper = await mountView()
      await wrapper.get('[data-test="primary-group-trigger-1"]').trigger('click')
      await wrapper.get('[data-test="primary-group-trigger-2"]').trigger('click')
      expect(wrapper.get<HTMLInputElement>('input[name="inline-key-provider"][value="domestic"]').element.checked).toBe(true)
      await wrapper.get('[data-test="fallback-group-trigger-2"]').trigger('click')
      const dropdown = wrapper.get('[data-test="key-group-dropdown"]')
      expect(dropdown.find('[data-test="inline-group-provider"]').exists()).toBe(false)
      expect(dropdown.findAll('[data-test="group-option-item"]').map(option => option.text())).toEqual(['DeepSeek fallback'])
      await dropdown.get('[data-test="group-option-item"]').trigger('click')
      await flushPromises()
      expect(updateKey).toHaveBeenCalledWith(2, { fallback_group_id: 21 })
      wrapper.unmount()
    })

    it('initializes the inline provider after late group loading and disables empty categories', async () => {
      let resolveGroups!: (value: typeof availableGroups) => void
      getAvailableGroups.mockReturnValue(new Promise((resolve) => { resolveGroups = resolve }))
      const wrapper = await mountView()
      await wrapper.get('[data-test="primary-group-trigger-1"]').trigger('click')
      expect(wrapper.findAll<HTMLInputElement>('input[name="inline-key-provider"]').every(input => input.element.disabled)).toBe(true)
      resolveGroups([availableGroups[1]])
      await flushPromises()
      expect(wrapper.get<HTMLInputElement>('input[name="inline-key-provider"][value="openai"]').element.checked).toBe(true)
      expect(wrapper.get<HTMLInputElement>('input[name="inline-key-provider"][value="domestic"]').element.disabled).toBe(true)
      expect(wrapper.get('[data-test="group-option-item"]').text()).toBe('Shared group 2')
      wrapper.unmount()
    })
  })

  describe('usage stats loading', () => {
    it('renders the key list without waiting for slow usage stats', async () => {
      let resolveUsage!: (value: { stats: Record<string, unknown> }) => void
      getDashboardApiKeysUsage.mockReturnValue(new Promise((resolve) => { resolveUsage = resolve }))
      const wrapper = await mountView()

      const table = wrapper.findComponent({ name: 'DataTable' })
      expect(table.props('loading')).toBe(false)
      expect(table.props('data')).toHaveLength(1)
      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(true)

      resolveUsage({
        stats: { 1: { api_key_id: 1, today_actual_cost: 0.5, total_actual_cost: 12.25 } },
      })
      await flushPromises()
      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(false)
      expect(wrapper.get('[data-test="usage"]').text()).toContain('$12.2500')
    })

    it('stops showing usage placeholders when the usage request fails', async () => {
      const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
      getDashboardApiKeysUsage.mockRejectedValue(new Error('timeout'))
      const wrapper = await mountView()

      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(false)
      const usage = () => wrapper.get('[data-test="usage"]').text()
      expect(usage()).not.toContain('$')
      expect(usage()).toContain('—')

      getDashboardApiKeysUsage.mockResolvedValueOnce({
        stats: { 1: { api_key_id: 1, today_actual_cost: 0, total_actual_cost: 12 } },
      })
      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(usage()).toContain('$0.0000')
      expect(usage()).toContain('$12.0000')

      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(usage()).not.toContain('$')
      consoleError.mockRestore()
    })
  })
})
