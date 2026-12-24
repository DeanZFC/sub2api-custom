import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, ref } from 'vue'

import UsageView from '../UsageView.vue'
import { getChannelTagQuality, getChannelTagUsage, type ChannelTagUsage } from '@/api/admin/usage'
import { listChannelTags } from '@/api/admin/channelTags'

const { list, exportList, getStats, getSnapshotV2, getById, getModelStats, listErrorLogs, routeQuery, aoaToSheet, sheetAddAoa, saveAs, xlsxWrite } = vi.hoisted(() => {
  vi.stubGlobal('localStorage', {
    getItem: vi.fn(() => null),
    setItem: vi.fn(),
    removeItem: vi.fn(),
  })

  return {
    list: vi.fn(),
		exportList: vi.fn(),
    getStats: vi.fn(),
    getSnapshotV2: vi.fn(),
    getById: vi.fn(),
    getModelStats: vi.fn(),
    listErrorLogs: vi.fn(),
    routeQuery: {} as Record<string, string>,
		aoaToSheet: vi.fn(() => ({})),
		sheetAddAoa: vi.fn(),
		saveAs: vi.fn(),
		xlsxWrite: vi.fn(() => new Uint8Array([1, 2, 3])),
  }
})

const messages: Record<string, string> = {
  'admin.dashboard.timeRange': 'Time Range',
  'admin.dashboard.day': 'Day',
  'admin.dashboard.hour': 'Hour',
  'admin.usage.failedToLoadUser': 'Failed to load user',
  'admin.usage.user': 'User',
  'admin.usage.username': 'Username',
	'admin.usage.requestId': 'Request ID',
	'admin.usage.upstreamRequestId': 'Upstream ID',
	'usage.requestedModel': 'Requested model',
	'usage.sentUpstreamModel': 'Sent upstream model',
	'usage.upstreamResponseModel': 'Upstream response model',
	'usage.upstreamModelMismatch': 'Upstream model mismatch',
	'common.yes': 'Yes',
	'common.no': 'No',
}

vi.mock('@/api/admin', () => ({
  adminAPI: {
    usage: {
      list,
      getStats,
    },
    dashboard: {
      getSnapshotV2,
      getModelStats,
    },
    users: {
      getById,
    },
  },
}))

vi.mock('@/api/admin/usage', () => ({
  getChannelTagUsage: vi.fn().mockResolvedValue({ items: [] }),
  getChannelTagQuality: vi.fn().mockResolvedValue({ models: [], items: [], trend: [], unattributed: 0 }),
  adminUsageAPI: {
		list: exportList,
  },
}))

vi.mock('@/api/admin/channelTags', () => ({
  listChannelTags: vi.fn().mockResolvedValue([]),
}))

vi.mock('file-saver', () => ({ saveAs }))

vi.mock('vue-chartjs', () => ({
  Doughnut: { props: ['data'], template: '<div class="chart-data">{{ JSON.stringify(data) }}</div>' },
  Line: { template: '<div />' },
  Bar: { template: '<div />' },
}))

vi.mock('xlsx', () => ({
	utils: {
		aoa_to_sheet: aoaToSheet,
		sheet_add_aoa: sheetAddAoa,
		book_new: vi.fn(() => ({})),
		book_append_sheet: vi.fn(),
	},
	write: xlsxWrite,
}))

vi.mock('@/api/admin/ops', () => ({
  listErrorLogs,
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showWarning: vi.fn(),
    showSuccess: vi.fn(),
    showInfo: vi.fn(),
  }),
}))

vi.mock('@/utils/format', async (importOriginal) => ({
  ...await importOriginal<typeof import('@/utils/format')>(),
  formatReasoningEffort: (value: string | null | undefined) => value ?? '-',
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

vi.mock('vue-router', () => ({
  useRoute: () => ({
    query: routeQuery
  })
}))

const AppLayoutStub = { template: '<div><slot /></div>' }
const UsageFiltersStub = defineComponent({
  setup(_, { expose }) {
    const userKeyword = ref('')
    const accountKeyword = ref('')
    let userSearchRevision = 0
    const setUserKeyword = (email: string) => {
      userSearchRevision += 1
      userKeyword.value = email
    }
    expose({
      getAccountKeyword: () => accountKeyword.value,
      setAccountKeyword: (name: string) => { accountKeyword.value = name },
      getUserSearchRevision: () => userSearchRevision,
      setUserKeyword,
      simulateUserInput: setUserKeyword,
    })
    return { userKeyword, accountKeyword }
  },
  template: '<div><span data-test="user-filter-label">{{ userKeyword }}</span><span data-test="account-filter-label">{{ accountKeyword }}</span><slot name="after-reset" /></div>',
})
const UsageTableStub = {
  props: { columns: Array, showRequestDuration: Boolean },
  emits: ['userClick'],
  template: '<div data-test="usage-table"><button class="user-click" @click="$emit(\'userClick\', 2)">user</button></div>',
}
const UserTokenRankingStub = {
  emits: ['select-user'],
  template: '<div data-test="ranking"><button class="pick-user" @click="$emit(\'select-user\', 5, \'rank@test.com\')">pick</button></div>',
}
const ModelDistributionChartStub = {
  props: ['metric'],
  emits: ['update:metric'],
  template: `
    <div data-test="model-chart">
      <span class="metric">{{ metric }}</span>
      <button class="switch-metric" @click="$emit('update:metric', 'actual_cost')">switch</button>
    </div>
  `,
}
const GroupDistributionChartStub = {
  props: ['metric'],
  emits: ['update:metric'],
  template: `
    <div data-test="group-chart">
      <span class="metric">{{ metric }}</span>
      <button class="switch-metric" @click="$emit('update:metric', 'actual_cost')">switch</button>
    </div>
  `,
}

const mountRouteFilteredUsageView = () => mount(UsageView, {
  global: { stubs: {
    AppLayout: AppLayoutStub, UsageStatsCards: true, UsageFilters: UsageFiltersStub,
    UsageTable: true, UsageExportProgress: true, UsageCleanupDialog: true,
    UserBalanceHistoryModal: true, Pagination: true, Select: true,
    DateRangePicker: true, Icon: true, TokenUsageTrend: true,
    ModelDistributionChart: true, GroupDistributionChart: true,
    EndpointDistributionChart: true, UserTokenRanking: true,
  } },
})

describe('admin UsageView route filters', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    Object.keys(routeQuery).forEach((key) => delete routeQuery[key])
    list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockReset().mockResolvedValue({
      total_requests: 0,
      total_input_tokens: 0,
      total_output_tokens: 0,
      total_cache_tokens: 0,
      total_tokens: 0,
      total_cost: 0,
      total_actual_cost: 0,
      average_duration_ms: 0,
    })
    getSnapshotV2.mockReset().mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockReset().mockResolvedValue({ models: [] })
    getById.mockReset()
  })

  afterEach(() => {
    Object.keys(routeQuery).forEach((key) => delete routeQuery[key])
    vi.useRealTimers()
  })

  it('queries only the local calendar day on entry and recalculates today on reset', async () => {
    vi.setSystemTime(new Date(2026, 11, 18, 23, 58))
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()

    const expectToday = (date: string) => {
      const range = { start_date: date, end_date: date }
      expect(list).toHaveBeenLastCalledWith(expect.objectContaining(range), expect.anything())
      expect(getStats).toHaveBeenLastCalledWith(expect.objectContaining(range))
      expect(getModelStats).toHaveBeenLastCalledWith(expect.objectContaining(range))
      expect(getChannelTagUsage).toHaveBeenLastCalledWith(expect.objectContaining(range), expect.anything())
      expect(getSnapshotV2).toHaveBeenLastCalledWith(expect.objectContaining({ ...range, granularity: 'hour' }))
    }
    expectToday('2026-12-18')

    vi.setSystemTime(new Date(2026, 11, 19, 0, 1))
    wrapper.findComponent(UsageFiltersStub).vm.$emit('reset')
    await flushPromises()
    expectToday('2026-12-19')
    wrapper.unmount()
  })

  it('preserves an explicit date range when opening usage from the dashboard', async () => {
    const range = { start_date: '2026-03-02', end_date: '2026-03-08' }
    Object.assign(routeQuery, range)
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()
    expect(list).toHaveBeenCalledWith(expect.objectContaining(range), expect.anything())
    expect(getSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({ ...range, granularity: 'day' }))
    wrapper.unmount()
  })

  it('marks the fast list total as a lower bound and clears it on the last page', async () => {
    list.mockResolvedValueOnce({ items: [], total: 21, pages: 2, total_is_lower_bound: true })
      .mockResolvedValueOnce({ items: [], total: 37, pages: 2 })
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    const pagination = wrapper.getComponent({ name: 'Pagination' })
    expect(pagination.props('totalIsLowerBound')).toBe(true)
    expect(list).toHaveBeenCalledWith(expect.objectContaining({ exact_total: false }), expect.anything())

    pagination.vm.$emit('update:page', 2)
    await flushPromises()
    expect(pagination.props('total')).toBe(37)
    expect(pagination.props('totalIsLowerBound')).toBe(false)
    wrapper.unmount()
  })

  it('shows the routed user while applying user_id to usage requests', async () => {
    routeQuery.user_id = '42'
    getById.mockResolvedValue({ id: 42, email: 'route-user@test.com' })

    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()

    expect(getById).toHaveBeenCalledWith(42, true)
    expect(list).toHaveBeenCalledWith(expect.objectContaining({ user_id: 42 }), expect.anything())
    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('route-user@test.com')
  })

  it('does not apply a stale routed user label after user_id changes', async () => {
    routeQuery.user_id = '42'
    let resolveLookup!: (user: { id: number; email: string }) => void
    getById.mockReturnValue(new Promise((resolve) => { resolveLookup = resolve }))

    const wrapper = mountRouteFilteredUsageView()
    await wrapper.vm.$nextTick()
    ;(wrapper.vm as any).filters.user_id = 84
    ;(wrapper.findComponent(UsageFiltersStub).vm as any).setUserKeyword('current-user@test.com')

    resolveLookup({ id: 42, email: 'stale-user@test.com' })
    await flushPromises()

    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('current-user@test.com')
  })

  it('does not overwrite newer user input when the routed user lookup succeeds', async () => {
    routeQuery.user_id = '42'
    let resolveLookup!: (user: { id: number; email: string }) => void
    getById.mockReturnValue(new Promise((resolve) => { resolveLookup = resolve }))

    const wrapper = mountRouteFilteredUsageView()
    await wrapper.vm.$nextTick()
    ;(wrapper.findComponent(UsageFiltersStub).vm as any).simulateUserInput('new-search@test.com')

    resolveLookup({ id: 42, email: 'route-user@test.com' })
    await flushPromises()

    expect((wrapper.vm as any).filters.user_id).toBe(42)
    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('new-search@test.com')
  })

  it('does not overwrite newer user input when the routed user lookup fails', async () => {
    routeQuery.user_id = '42'
    let rejectLookup!: (error: Error) => void
    getById.mockReturnValue(new Promise((_, reject) => { rejectLookup = reject }))

    const wrapper = mountRouteFilteredUsageView()
    await wrapper.vm.$nextTick()
    ;(wrapper.findComponent(UsageFiltersStub).vm as any).simulateUserInput('new-search@test.com')

    rejectLookup(new Error('lookup failed'))
    await flushPromises()

    expect((wrapper.vm as any).filters.user_id).toBe(42)
    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('new-search@test.com')
  })

  it('shows the routed user ID when its label lookup fails', async () => {
    routeQuery.user_id = '42'
    getById.mockRejectedValue(new Error('lookup failed'))

    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()

    expect(list).toHaveBeenCalledWith(expect.objectContaining({ user_id: 42 }), expect.anything())
    expect(wrapper.find('[data-test="user-filter-label"]').text()).toBe('42')
  })
})

describe('admin UsageView native compaction filter', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockReset().mockResolvedValue({
      total_requests: 0,
      total_input_tokens: 0,
      total_output_tokens: 0,
      total_cache_tokens: 0,
      total_tokens: 0,
      total_cost: 0,
      total_actual_cost: 0,
      average_duration_ms: 0,
    })
    getSnapshotV2.mockReset().mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockReset().mockResolvedValue({ models: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('propagates the filter to list/stats/model/snapshot requests and clears it on reset', async () => {
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()

    list.mockClear()
    getStats.mockClear()
    getModelStats.mockClear()
    getSnapshotV2.mockClear()

    ;(wrapper.vm as any).filters.native_compaction_v2 = true
    ;(wrapper.vm as any).applyFilters()
    await flushPromises()

    expect((wrapper.vm as any).breakdownFilters.native_compaction_v2).toBe(true)
    expect(list).toHaveBeenCalledWith(
      expect.objectContaining({ native_compaction_v2: true }),
      expect.anything()
    )
    expect(getStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: true }))
    expect(getModelStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: true }))
    expect(getSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: true }))

    list.mockClear()
    getStats.mockClear()
    getModelStats.mockClear()
    getSnapshotV2.mockClear()

    ;(wrapper.vm as any).resetFilters()
    await flushPromises()

    expect((wrapper.vm as any).filters.native_compaction_v2).toBeNull()
    expect((wrapper.vm as any).breakdownFilters).not.toHaveProperty('native_compaction_v2')
    expect(list).toHaveBeenCalledWith(
      expect.objectContaining({ native_compaction_v2: null }),
      expect.anything()
    )
    expect(getStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
    expect(getModelStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
    expect(getSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
  })
})

describe('admin UsageView distribution metric toggles', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset()
    getStats.mockReset()
    getSnapshotV2.mockReset()
    getById.mockReset()
    getModelStats.mockReset()

    list.mockResolvedValue({
      items: [],
      total: 0,
      pages: 0,
    })
    getStats.mockResolvedValue({
      total_requests: 0,
      total_input_tokens: 0,
      total_output_tokens: 0,
      total_cache_tokens: 0,
      total_tokens: 0,
      total_cost: 0,
      total_actual_cost: 0,
      average_duration_ms: 0,
    })
    getSnapshotV2.mockResolvedValue({
      trend: [],
      models: [],
      groups: [],
    })
    getModelStats.mockResolvedValue({ models: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('keeps previous model stats visible during refresh until new data arrives', async () => {
    // 首次加载返回 A
    getModelStats.mockResolvedValueOnce({ models: [{ model: 'A', total_tokens: 10 }] })

    const wrapper = mount(UsageView, {
      global: { stubs: {
        AppLayout: AppLayoutStub, UsageStatsCards: true, UsageFilters: UsageFiltersStub,
        UsageTable: true, UsageExportProgress: true, UsageCleanupDialog: true,
        UserBalanceHistoryModal: true, AuditLogModal: true, Pagination: true, Select: true,
        DateRangePicker: true, Icon: true, TokenUsageTrend: true,
        ModelDistributionChart: ModelDistributionChartStub, GroupDistributionChart: GroupDistributionChartStub,
        EndpointDistributionChart: true, UserTokenRanking: true,
      } },
    })
    vi.advanceTimersByTime(120)
    await flushPromises()
    expect((wrapper.vm as any).requestedModelStats).toEqual([{ model: 'A', total_tokens: 10 }])

    // 刷新:让第二次 getModelStats 处于 pending,断言旧数据 A 仍在(不被清空成 [])
    let resolveSecond: (v: any) => void = () => {}
    getModelStats.mockReturnValueOnce(new Promise((res) => { resolveSecond = res }))
    ;(wrapper.vm as any).refreshData()
    await flushPromises()
    expect((wrapper.vm as any).requestedModelStats).toEqual([{ model: 'A', total_tokens: 10 }])

    // 新数据到达后替换为 B
    resolveSecond({ models: [{ model: 'B', total_tokens: 20 }] })
    await flushPromises()
    expect((wrapper.vm as any).requestedModelStats).toEqual([{ model: 'B', total_tokens: 20 }])
  })

  it('keeps model and group metric toggles independent without refetching chart data', async () => {
    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub,
          UsageStatsCards: true,
          UsageFilters: UsageFiltersStub,
          UsageTable: true,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: ModelDistributionChartStub,
          GroupDistributionChart: GroupDistributionChartStub,
          UserTokenRanking: true,
        },
      },
    })

    vi.advanceTimersByTime(120)
    await flushPromises()

    expect(getSnapshotV2).toHaveBeenCalledTimes(1)

    const modelChart = wrapper.find('[data-test="model-chart"]')
    const groupChart = wrapper.find('[data-test="group-chart"]')

    expect(modelChart.find('.metric').text()).toBe('tokens')
    expect(groupChart.find('.metric').text()).toBe('tokens')

    await modelChart.find('.switch-metric').trigger('click')
    await flushPromises()

    expect(modelChart.find('.metric').text()).toBe('actual_cost')
    expect(groupChart.find('.metric').text()).toBe('tokens')
    expect(getSnapshotV2).toHaveBeenCalledTimes(1)

    await groupChart.find('.switch-metric').trigger('click')
    await flushPromises()

    expect(modelChart.find('.metric').text()).toBe('actual_cost')
    expect(groupChart.find('.metric').text()).toBe('actual_cost')
    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
  })
})

describe('admin UsageView request ID column visibility', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.mocked(localStorage.getItem).mockReset().mockReturnValue(null)
    vi.mocked(localStorage.setItem).mockReset()
    list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockReset().mockResolvedValue({
      total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
      total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
    })
    getSnapshotV2.mockReset().mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockReset().mockResolvedValue({ models: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('keeps request ID hidden by default and allows enabling it from column settings', async () => {
    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub,
          UsageStatsCards: true,
          UsageFilters: UsageFiltersStub,
          UsageTable: UsageTableStub,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          AuditLogModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: true,
          GroupDistributionChart: true,
          EndpointDistributionChart: true,
          UserTokenRanking: true,
        },
      },
    })
    await wrapper.vm.$nextTick()

    const usageTable = wrapper.findComponent(UsageTableStub)
    expect(usageTable.props('showRequestDuration')).toBe(true)
    expect(usageTable.props('columns')).not.toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'request_id' })]),
    )

    await wrapper.get('button[title="admin.users.columnSettings"]').trigger('click')
    const requestIdToggle = wrapper.findAll('button').find((button) => button.text() === 'Request ID')
    expect(requestIdToggle).toBeDefined()
    await requestIdToggle!.trigger('click')

    expect(usageTable.props('columns')).toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'request_id', label: 'Request ID' })]),
    )
    expect(localStorage.setItem).toHaveBeenCalledWith(
      'usage-hidden-columns-version',
      'upstream-request-id-hidden-by-default',
    )
  })

  it('keeps upstream ID hidden by default and allows enabling it from column settings', async () => {
    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub,
          UsageStatsCards: true,
          UsageFilters: UsageFiltersStub,
          UsageTable: UsageTableStub,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          AuditLogModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: true,
          GroupDistributionChart: true,
          EndpointDistributionChart: true,
          UserTokenRanking: true,
        },
      },
    })
    await wrapper.vm.$nextTick()

    const usageTable = wrapper.findComponent(UsageTableStub)
    expect(usageTable.props('columns')).not.toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'upstream_request_id' })]),
    )

    await wrapper.get('button[title="admin.users.columnSettings"]').trigger('click')
    const upstreamToggle = wrapper.findAll('button').find((button) => button.text() === 'Upstream ID')
    expect(upstreamToggle).toBeDefined()
    await upstreamToggle!.trigger('click')

    expect(usageTable.props('columns')).toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'upstream_request_id', label: 'Upstream ID' })]),
    )
  })

  it('shows username column by default and allows hiding it from column settings', async () => {
    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub,
          UsageStatsCards: true,
          UsageFilters: UsageFiltersStub,
          UsageTable: UsageTableStub,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          AuditLogModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: true,
          GroupDistributionChart: true,
          EndpointDistributionChart: true,
          UserTokenRanking: true,
        },
      },
    })
    await wrapper.vm.$nextTick()

    const usageTable = wrapper.findComponent(UsageTableStub)
    expect(usageTable.props('columns')).toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'username', label: 'Username' })]),
    )

    await wrapper.get('button[title="admin.users.columnSettings"]').trigger('click')
    const usernameToggle = wrapper.get('[data-testid="usage-column-toggle-username"]')
    await usernameToggle.trigger('click')

    expect(usageTable.props('columns')).not.toEqual(
      expect.arrayContaining([expect.objectContaining({ key: 'username' })]),
    )
  })
})

describe('admin UsageView handleUserClick', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset()
    getStats.mockReset()
    getSnapshotV2.mockReset()
    getById.mockReset()

    list.mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockResolvedValue({
      total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
      total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
    })
    getSnapshotV2.mockResolvedValue({ trend: [], models: [], groups: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('opens user via include_deleted when clicking a usage row user', async () => {
    getById.mockResolvedValue({ id: 2, email: 'd@test.com', deleted_at: '2026-05-28T00:00:00Z' })

    const wrapper = mount(UsageView, {
      global: {
        stubs: {
          AppLayout: AppLayoutStub,
          UsageStatsCards: true,
          UsageFilters: UsageFiltersStub,
          UsageTable: UsageTableStub,
          UsageExportProgress: true,
          UsageCleanupDialog: true,
          UserBalanceHistoryModal: true,
          AuditLogModal: true,
          Pagination: true,
          Select: true,
          DateRangePicker: true,
          Icon: true,
          TokenUsageTrend: true,
          ModelDistributionChart: true,
          GroupDistributionChart: true,
          EndpointDistributionChart: true,
          UserTokenRanking: true,
        },
      },
    })

    vi.advanceTimersByTime(120)
    await flushPromises()

    await wrapper.find('[data-test="usage-table"] .user-click').trigger('click')
    await flushPromises()

    expect(getById).toHaveBeenCalledWith(2, true)
  })
})

describe('admin UsageView errors tab filter forwarding', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset()
    getStats.mockReset()
    getSnapshotV2.mockReset()
    getModelStats.mockReset()
    listErrorLogs.mockReset()

    list.mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockResolvedValue({
      total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
      total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
    })
    getSnapshotV2.mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockResolvedValue({ models: [] })
    listErrorLogs.mockResolvedValue({ items: [], total: 0, pages: 0 })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('forwards model/account_id/group_id to listErrorLogs on the errors tab', async () => {
    const wrapper = mount(UsageView, {
      global: { stubs: {
        AppLayout: AppLayoutStub, UsageStatsCards: true, UsageFilters: UsageFiltersStub,
        UsageTable: true, UsageExportProgress: true, UsageCleanupDialog: true,
        UserBalanceHistoryModal: true, AuditLogModal: true, Pagination: true, Select: true,
        DateRangePicker: true, Icon: true, TokenUsageTrend: true,
        ModelDistributionChart: true, GroupDistributionChart: true, EndpointDistributionChart: true,
        UserTokenRanking: true, OpsErrorLogTable: true, OpsErrorDetailModal: true,
      } },
    })
    vi.advanceTimersByTime(120)
    await flushPromises()

    // 模拟用户在过滤器里选择了模型/账户/分组
    const vm = wrapper.vm as any
    vm.filters.model = 'gpt-5.3-codex'
    vm.filters.account_id = 7
    vm.filters.group_id = 3
    await flushPromises()

    // 切换到「错误请求」标签（第二个 tab 按钮）触发 loadAdminErrors
    const tabs = wrapper.findAll('[data-testid="usage-detail-tab"]')
    await tabs[1].trigger('click')
    await flushPromises()

    expect(listErrorLogs).toHaveBeenCalledWith(expect.objectContaining({
      view: 'all',
      model: 'gpt-5.3-codex',
      account_id: 7,
      group_id: 3,
    }))
  })
})

describe('admin UsageView ranking tab', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset()
    getStats.mockReset()
    getSnapshotV2.mockReset()
    getModelStats.mockReset()

    list.mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockResolvedValue({
      total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
      total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
    })
    getSnapshotV2.mockResolvedValue({ trend: [], models: [], groups: [] })
    getModelStats.mockResolvedValue({ models: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('mounts ranking lazily and drill-down sets user filter then jumps back to usage tab', async () => {
    const wrapper = mount(UsageView, {
      global: { stubs: {
        AppLayout: AppLayoutStub, UsageStatsCards: true, UsageFilters: UsageFiltersStub,
        UsageTable: true, UsageExportProgress: true, UsageCleanupDialog: true,
        UserBalanceHistoryModal: true, Pagination: true, Select: true,
        DateRangePicker: true, Icon: true, TokenUsageTrend: true,
        ModelDistributionChart: true, GroupDistributionChart: true, EndpointDistributionChart: true,
        UserTokenRanking: UserTokenRankingStub, OpsErrorLogTable: true, OpsErrorDetailModal: true,
      } },
    })
    vi.advanceTimersByTime(120)
    await flushPromises()

    // 懒挂载:切到排行 tab 前不渲染
    expect(wrapper.find('[data-test="ranking"]').exists()).toBe(false)

    const tabs = wrapper.findAll('[data-testid="usage-detail-tab"]')
    expect(tabs).toHaveLength(3)
    await tabs[2].trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-test="ranking"]').exists()).toBe(true)

    // 下钻:设置 user_id、切回用量明细 tab 并按新筛选重新拉取列表
    list.mockClear()
    await wrapper.find('[data-test="ranking"] .pick-user').trigger('click')
    await flushPromises()

    expect((wrapper.vm as any).activeTab).toBe('usage')
    expect((wrapper.vm as any).filters.user_id).toBe(5)
    expect(list).toHaveBeenCalledWith(expect.objectContaining({ user_id: 5 }), expect.anything())
  })
})

describe('admin UsageView Excel export', () => {
	beforeEach(() => {
		vi.useFakeTimers()
		list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
		exportList.mockReset().mockResolvedValue({
			items: [{
				id: 1,
				created_at: '2026-08-04T00:00:00Z',
				user: { id: 7, email: 'alice@test.com', username: 'Alice' },
				model: 'gpt-5.6-sol',
				upstream_model: 'gpt-5.5',
				upstream_response_model: 'gpt-5.4',
				upstream_model_mismatch: true,
				request_type: 'sync',
				input_tokens: 1,
				output_tokens: 1,
				cache_read_tokens: 0,
				cache_creation_tokens: 0,
				duration_ms: 10,
			}],
			total: 1,
			pages: 1,
		})
		getStats.mockReset().mockResolvedValue({
			total_requests: 0, total_input_tokens: 0, total_output_tokens: 0,
			total_cache_tokens: 0, total_tokens: 0, total_cost: 0, total_actual_cost: 0, average_duration_ms: 0,
		})
		getSnapshotV2.mockReset().mockResolvedValue({ trend: [], models: [], groups: [] })
		getModelStats.mockReset().mockResolvedValue({ models: [] })
		aoaToSheet.mockClear()
		sheetAddAoa.mockClear()
		saveAs.mockClear()
		xlsxWrite.mockClear()
	})

	afterEach(() => {
		vi.useRealTimers()
	})

	it('exports requested, sent, response, and mismatch as separate admin columns', async () => {
		const wrapper = mountRouteFilteredUsageView()
		vi.advanceTimersByTime(120)
		await flushPromises()
		;(wrapper.vm as any).filters.native_compaction_v2 = true

		await (wrapper.vm as any).exportToExcel()
		await flushPromises()

		expect(exportList).toHaveBeenCalledWith(
			expect.objectContaining({ native_compaction_v2: true }),
			expect.anything()
		)

		const headers = aoaToSheet.mock.calls[0][0][0]
		expect(headers.slice(1, 3)).toEqual(['User', 'Username'])
		expect(headers.slice(5, 9)).toEqual([
			'Requested model',
			'Sent upstream model',
			'Upstream response model',
			'Upstream model mismatch',
		])
		const row = sheetAddAoa.mock.calls[0][1][0]
		expect(row.slice(1, 3)).toEqual(['alice@test.com', 'Alice'])
		expect(row.slice(5, 9)).toEqual(['gpt-5.6-sol', 'gpt-5.5', 'gpt-5.4', 'Yes'])
		expect(saveAs).toHaveBeenCalledTimes(1)
	})

	it('exports forwarding and full request time separately in milliseconds, leaving missing totals blank', async () => {
		exportList.mockResolvedValueOnce({
			items: [
				{ duration_ms: 10, request_duration_ms: 35 },
				{ duration_ms: 20 },
				{ duration_ms: 0, request_duration_ms: 0 },
			],
			total: 3,
		})
		const wrapper = mountRouteFilteredUsageView()
		await (wrapper.vm as any).exportToExcel()

		const headers = aoaToSheet.mock.calls[0][0][0]
		const forward = headers.indexOf('admin.usage.forwardDuration (ms)')
		const request = headers.indexOf('admin.usage.requestDuration (ms)')
		expect(sheetAddAoa.mock.calls[0][1].map(row => [row[forward], row[request]])).toEqual([
			[10, 35], [20, ''], [0, 0],
		])
	})

	it('appends original input and cache reads, keeping reported zero distinct from missing data', async () => {
		exportList.mockResolvedValueOnce({
			items: [
				{ input_tokens: 400, cache_read_tokens: 600, upstream_input_tokens: 1000, upstream_cache_read_tokens: 0 },
				{ input_tokens: 200, cache_read_tokens: 800, upstream_input_tokens: 0, upstream_cache_read_tokens: 1000 },
				{ input_tokens: 100, cache_read_tokens: 900 },
			],
			total: 3,
		})
		const wrapper = mountRouteFilteredUsageView()
		await (wrapper.vm as any).exportToExcel()
		const headers = aoaToSheet.mock.calls[0][0][0]
		expect(headers.slice(-2)).toEqual(['admin.usage.upstreamInputTokens', 'admin.usage.upstreamCacheReadTokens'])
		const input = headers.indexOf('admin.usage.inputTokens')
		const reads = headers.indexOf('admin.usage.cacheReadTokens')
		expect(sheetAddAoa.mock.calls[0][1].map(row => [row[input], row[reads], ...row.slice(-2)])).toEqual([
			[400, 600, 1000, 0], [200, 800, 0, 1000], [100, 900, '', ''],
		])
	})

	it('exports numeric cost components for image and text-only requests', async () => {
		exportList.mockResolvedValueOnce({
			items: [
				{ input_cost: 0.001, image_input_cost: 0.020, image_output_cost: 0.120, total_cost: 0.141 },
				{ output_cost: 0.003, cache_read_cost: 0.002, cache_creation_cost: 0.004, total_cost: 0.009 },
			],
			total: 2,
		})
		const wrapper = mountRouteFilteredUsageView()
		await (wrapper.vm as any).exportToExcel()

		const headers = aoaToSheet.mock.calls[0][0][0]
		const rows = sheetAddAoa.mock.calls[0][1]
		const costColumns = [
			'admin.usage.inputCost', 'admin.usage.outputCost', 'usage.imageInputCost',
			'usage.imageOutputCost', 'admin.usage.cacheReadCost', 'admin.usage.cacheCreationCost',
		].map(header => headers.indexOf(header))
		expect(rows.map(row => costColumns.map(column => row[column]))).toEqual([
			[0.001, 0, 0.020, 0.120, 0, 0],
			[0, 0.003, 0, 0, 0.002, 0.004],
		])
	})
})

describe('admin UsageView channel tag scope', () => {
  const base: ChannelTagUsage = {
    channel_tag_id: 0, account_count: 1, requests: 2, input_tokens: 100, output_tokens: 40,
    cache_tokens: 10, total_tokens: 150, actual_cost: 0.12, account_cost: 0.07,
  }
  beforeEach(() => {
    vi.useFakeTimers()
    list.mockReset().mockResolvedValue({ items: [], total: 0, pages: 0 })
    getStats.mockReset().mockResolvedValue({ total_requests: 2 })
    getSnapshotV2.mockReset().mockResolvedValue({ trend: [], groups: [] })
    getModelStats.mockReset().mockResolvedValue({ models: [] })
    listErrorLogs.mockReset().mockResolvedValue({ items: [], total: 0 })
    vi.mocked(listChannelTags).mockResolvedValue([
      { id: 4, name: 'Tag A', color: '#456789', archived: false, account_count: 2 },
    ])
    vi.mocked(getChannelTagUsage).mockReset().mockImplementation(async params => ({
      items: params.breakdown === 'accounts'
        ? [{ ...base, account_id: 15, account_name: 'Account 15' }]
        : [base],
    }))
  })
  afterEach(() => {
    vi.mocked(listChannelTags).mockResolvedValue([])
    vi.mocked(getChannelTagUsage).mockReset().mockResolvedValue({ items: [] })
    vi.useRealTimers()
  })

  it('opens channel quality on demand without losing the usage metric, expanded account or filters', async () => {
    vi.mocked(getChannelTagQuality).mockClear()
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    const distribution = wrapper.get('[data-testid="channel-tag-distribution"]')
    await distribution.get('[data-metric="requests"]').trigger('click')
    await distribution.get('[data-tag-id="0"]').trigger('click')
    await flushPromises()
    expect(distribution.text()).toContain('Account 15')
    expect(getChannelTagQuality).not.toHaveBeenCalled()
    const usageCalls = list.mock.calls.length
    await wrapper.get('[data-channel-tab="channelQuality"]').trigger('click')
    await flushPromises()
    expect(getChannelTagQuality).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-testid="channel-tag-quality"]').text()).toContain('admin.usage.channelQuality.empty')
    await wrapper.get('[data-quality-scope="all"]').trigger('click')
    expect(distribution.attributes('style')).toContain('display: none')
    await wrapper.get('[data-channel-tab="channelTags"]').trigger('click')
    expect(distribution.attributes('style') ?? '').not.toContain('display: none')
    expect(distribution.get('[data-metric="requests"]').attributes('aria-pressed')).toBe('true')
    expect(distribution.text()).toContain('Account 15')
    await wrapper.get('[data-channel-tab="channelQuality"]').trigger('click')
    expect(wrapper.get('[data-quality-scope="all"]').attributes('aria-pressed')).toBe('true')
    expect(getChannelTagQuality).toHaveBeenCalledTimes(1)
    expect(list).toHaveBeenCalledTimes(usageCalls)
    wrapper.unmount()
  })

  it('charts the top eight tags plus untagged and other while sorting and calculating shares over all rows', async () => {
    const tagged = Array.from({ length: 10 }, (_, index) => ({
      ...base, channel_tag_id: index + 1, account_cost: index + 1, requests: 10 - index,
    }))
    vi.mocked(getChannelTagUsage).mockResolvedValue({ items: [
      { ...base, requests: 5, account_cost: 5 }, ...tagged, { ...base, channel_tag_id: 11, requests: 0 },
    ] })
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    const card = wrapper.get('[data-testid="channel-tag-distribution"]')
    const chart = () => JSON.parse(card.get('.chart-data').text())
    expect(chart().labels.slice(-2)).toEqual(['admin.usage.channelTags.untagged', 'admin.usage.channelTags.other'])
    expect(chart().datasets[0].data).toEqual([10, 9, 8, 7, 6, 5, 4, 3, 5, 3])
    expect(card.findAll('[data-tag-id]')).toHaveLength(11)
    expect(card.get('[data-tag-id]').attributes('data-tag-id')).toBe('10')
    expect(card.get('tbody tr').text()).toContain('16.7%')
    await card.get('[data-metric="requests"]').trigger('click')
    expect(card.get('[data-tag-id]').attributes('data-tag-id')).toBe('1')
    expect(chart().labels[0]).toBe('#1')
    expect(getChannelTagUsage).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('keeps zero-token and zero-cost requests visible with undefined shares, recovering after a failed load', async () => {
    vi.mocked(getChannelTagUsage)
      .mockRejectedValueOnce(new Error('network error'))
      .mockResolvedValue({ items: [{
        ...base, account_cost: 0, actual_cost: 0, input_tokens: 0, output_tokens: 0, cache_tokens: 0, total_tokens: 0,
      }] })
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    const card = wrapper.get('[data-testid="channel-tag-distribution"]')
    expect(card.text()).toContain('admin.usage.channelTags.failedToLoad')
    await card.findAll('button').find(b => b.text() === 'common.retry')!.trigger('click')
    await flushPromises()
    expect(card.get('tbody tr').text()).toContain('—')
    await card.get('[data-metric="total_tokens"]').trigger('click')
    expect(card.get('tbody tr').text()).toContain('—')
    await card.get('[data-metric="requests"]').trigger('click')
    expect(card.get('tbody tr').text()).toContain('100.0%')
    wrapper.unmount()
  })

  it('ignores late account responses after another tag is expanded', async () => {
    let resolve!: (value: { items: ChannelTagUsage[] }) => void
    vi.mocked(getChannelTagUsage)
      .mockResolvedValueOnce({ items: [base, { ...base, channel_tag_id: 4 }] })
      .mockReturnValueOnce(new Promise(done => { resolve = done }))
      .mockResolvedValueOnce({ items: [{ ...base, channel_tag_id: 4, account_id: 42, account_name: 'New account' }] })
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    await wrapper.get('[data-tag-id="0"]').trigger('click')
    await wrapper.get('[data-tag-id="4"]').trigger('click')
    resolve({ items: [{ ...base, account_id: 1, account_name: 'Old account' }] })
    await flushPromises()
    expect(wrapper.text()).toContain('New account')
    expect(wrapper.text()).not.toContain('Old account')
    wrapper.unmount()
  })

  it('offers archived and deleted labels only for historical tag filters', async () => {
    vi.mocked(listChannelTags).mockResolvedValueOnce([
      { id: 4, name: 'Tag A', color: '#456789', archived: false, account_count: 2 },
      { id: 5, name: 'Tag B', color: '#123456', archived: true, account_count: 0 },
      { id: 6, name: 'Tag A', color: '#456789', archived: true, deleted: true, account_count: 0 },
    ])
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    const vm = wrapper.vm as any
    expect(listChannelTags).toHaveBeenLastCalledWith({ includeDeleted: true })
    expect(vm.accountTagOptions.map((o: { value: number | null }) => o.value)).toEqual([null, 0, 4])
    expect(vm.channelTagOptions.slice(2)).toEqual([
      { value: 4, label: 'Tag A' },
      { value: 5, label: 'admin.usage.channelTags.archived' },
      { value: 6, label: 'admin.usage.channelTags.deleted' },
    ])
    vm.filters.account_tag_id = 0
    vm.applyFilters()
    await flushPromises()
    const untagged = expect.objectContaining({ account_tag_id: 0 })
    expect(list).toHaveBeenLastCalledWith(untagged, expect.anything())
    expect(getChannelTagUsage).toHaveBeenLastCalledWith(untagged, expect.anything())
    for (const call of [getStats, getModelStats, getSnapshotV2]) {
      expect(call).toHaveBeenLastCalledWith(untagged)
    }
    expect(vm.breakdownFilters).toEqual(untagged)
    expect(vm.breakdownFilters).not.toHaveProperty('channel_tag_id')
    vm.openCleanupDialog()
    expect(vm.cleanupDialogVisible).toBe(false)
    await wrapper.findAll('[data-testid="usage-detail-tab"]')[1].trigger('click')
    await flushPromises()
    expect(listErrorLogs.mock.calls[0][0]).not.toHaveProperty('account_tag_id')
    expect(wrapper.text()).toContain('admin.usage.channelTags.errorsHint')
    wrapper.unmount()
  })

  it('uses tag 0 in all usage requests but never in errors or cleanup, and restores the expanded account on return', async () => {
    const wrapper = mountRouteFilteredUsageView()
    vi.advanceTimersByTime(120)
    await flushPromises()
    const vm = wrapper.vm as any
    const scope = {
      model: 'gpt-5.5', user_id: 8, group_id: 3, billing_type: 0, request_type: 'stream',
      billing_mode: 'token', upstream_model_mismatch: false, account_tag_id: 4,
    }
    Object.assign(vm.filters, scope)
    vm.applyFilters()
    await flushPromises()

    await wrapper.get('[data-metric="requests"]').trigger('click')
    await wrapper.get('[data-tag-id="0"]').trigger('click')
    await flushPromises()
    expect(getChannelTagUsage).toHaveBeenLastCalledWith(
      expect.objectContaining({ ...scope, breakdown: 'accounts', channel_tag_id: 0 }), expect.anything(),
    )
    const account = wrapper.get('[data-testid="channel-tag-distribution"] tbody tr:nth-child(2)')
    expect(account.text()).toContain('Account 15')
    await account.get('button').trigger('click')
    await flushPromises()
    const filtered = { ...scope, account_id: 15, channel_tag_id: 0 }
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining(filtered), expect.anything())
    expect(getChannelTagUsage).toHaveBeenLastCalledWith(expect.objectContaining(filtered), expect.anything())
    for (const call of [getStats, getModelStats, getSnapshotV2]) {
      expect(call).toHaveBeenLastCalledWith(expect.objectContaining(filtered))
    }
    expect(vm.breakdownFilters).toMatchObject(filtered)
    vm.modelDistributionSource = 'upstream'
    expect(vm.modelBreakdownFilters).toMatchObject({ ...filtered, requested_model: 'gpt-5.5' })
    expect(wrapper.get('[data-test="account-filter-label"]').text()).toBe('Account 15')
    vm.openCleanupDialog()
    expect(vm.cleanupDialogVisible).toBe(false)

    const tabs = wrapper.findAll('[data-testid="usage-detail-tab"]')
    await tabs[1].trigger('click')
    await flushPromises()
    expect(listErrorLogs.mock.calls[0][0]).not.toHaveProperty('channel_tag_id')
    expect(wrapper.text()).toContain('admin.usage.channelTags.errorsHint')
    await tabs[0].trigger('click')
    expect(vm.filters.channel_tag_id).toBe(0)
    await wrapper.get('[data-metric="total_tokens"]').trigger('click')
    await wrapper.get('[data-testid="return-to-channel-tags"]').trigger('click')
    await flushPromises()
    expect(vm.filters.channel_tag_id).toBeUndefined()
    expect(vm.filters.account_tag_id).toBe(4)
    expect(vm.filters.account_id).toBeUndefined()
    expect(vm.filters.model).toBe(scope.model)
    expect(wrapper.get('[data-test="account-filter-label"]').text()).toBe('')
    expect(wrapper.get('[data-metric="requests"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('[data-tag-id="0"]').attributes('aria-expanded')).toBe('true')
    wrapper.unmount()
  })

  it('discards the export if the admin view closes while tagged rows are loading', async () => {
    let resolve!: (response: unknown) => void
    exportList.mockReset().mockReturnValue(new Promise(done => { resolve = done }))
    saveAs.mockClear()
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    const pending = (wrapper.vm as any).exportToExcel()
    await vi.waitFor(() => expect(exportList).toHaveBeenCalledOnce())
    const { signal } = exportList.mock.calls[0][1]
    wrapper.unmount()
    expect(signal.aborted).toBe(true)
    resolve({ items: [{ model: 'x', channel_tag_id: 4, total_cost: 1 }], total: 1 })
    await pending
    expect(saveAs).not.toHaveBeenCalled()
  })

  it.each([
    { deleted: false, label: 'Tag A' },
    { deleted: true, label: 'admin.usage.channelTags.deleted' },
  ])('exports the tag selected by the tag-level drilldown and resets the scope (deleted=$deleted)', async ({ deleted, label }) => {
    vi.mocked(listChannelTags).mockResolvedValueOnce([
      { id: 4, name: 'Tag A', color: '#456789', archived: deleted, deleted, account_count: 0 },
    ])
    vi.mocked(getChannelTagUsage).mockResolvedValue({ items: [{ ...base, channel_tag_id: 4 }] })
    exportList.mockReset().mockResolvedValue({ items: [{ model: 'x', channel_tag_id: 4, total_cost: 1 }], total: 1 })
    aoaToSheet.mockClear()
    sheetAddAoa.mockClear()
    const wrapper = mountRouteFilteredUsageView()
    await flushPromises()
    const vm = wrapper.vm as any
    vm.filters.account_tag_id = 0
    await wrapper.get('[data-testid="channel-tag-distribution"] tbody tr td:last-child button').trigger('click')
    await flushPromises()
    expect(vm.filters.channel_tag_id).toBe(4)
    expect(vm.filters.account_id).toBeUndefined()
    await vm.exportToExcel()
    expect(exportList).toHaveBeenCalledWith(expect.objectContaining({ account_tag_id: 0, channel_tag_id: 4 }), expect.anything())
    const index = aoaToSheet.mock.calls[0][0][0].indexOf('admin.usage.channelTags.label')
    expect(index).toBeGreaterThan(0)
    expect(sheetAddAoa.mock.calls[0][1][0][index]).toBe(label)
    vm.resetFilters()
    await flushPromises()
    expect(vm.filters.channel_tag_id).toBeUndefined()
    expect(vm.filters.account_tag_id).toBeUndefined()
    expect(vm.breakdownFilters).not.toHaveProperty('channel_tag_id')
    expect(vm.breakdownFilters).not.toHaveProperty('account_tag_id')
    expect(wrapper.find('[data-testid="return-to-channel-tags"]').exists()).toBe(false)
    wrapper.unmount()
  })
})
