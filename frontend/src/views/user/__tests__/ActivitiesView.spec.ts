import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createI18n } from 'vue-i18n'
import type { Activities } from '@/api/activities'
import activities from '@/i18n/locales/zh/activities'
import common from '@/i18n/locales/zh/common'
import ActivitiesView from '../ActivitiesView.vue'

const { api, confirm, refreshUser } = vi.hoisted(() => ({
  api: { get: vi.fn(), post: vi.fn() },
  confirm: vi.fn(),
  refreshUser: vi.fn(),
}))
vi.mock('@/api/client', () => ({ apiClient: api }))
vi.mock('@/composables/useDialogRequest', () => ({ requestConfirmation: confirm }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ refreshUser }) }))
enableAutoUnmount(afterEach)

function overview(): Activities {
  return {
    date: '2026-12-17',
    bound: false,
    rankings_enabled: true,
    checkin: {
      enabled: true, done: false, eligible: true, rule: '每日一次', reason: '',
      counting_eligible: true, counting_reason: '', total: 19, streak: 3,
      min_amount: 0.00000001, max_amount: 2, coupon_quantity: 1, streak_days: 7,
      streak_reward: '抽奖机会 × 1', milestones: [],
      participation: { operator: 'and', groups: [] },
      counting: { operator: 'and', groups: [] },
      history: Array.from({ length: 7 }, (_, i) => ({
        date: '2026-12-' + (11 + i), done: i !== 6 && i !== 2, counted: i !== 6 && i > 2, amount: i === 6 || i === 2 ? 0 : 0.12,
      })),
    },
    tasks: [{ id: '1', name: '首次调用', progress: '1 / 1', eligible: true, status: '', reward: 'USD 1', period: 'once' }],
    lottery: {
      enabled: true, title: '幸运抽奖', remaining: 12, used: 8, draws_until_guarantee: 2,
      guarantee_every: 10,
      prizes: [{ name: '赠送额度', amount: 1, chances: 0, probability_bps: 233 }],
      guarantee_prizes: [{ name: '大奖', amount: 10, chances: 1, probability_bps: 10000 }],
    },
    invite: {
      enabled: true, eligible: false, rule: '每人一美元', daily_limit: 5, today: 0,
      rewarded: 2, pending_join: 1, pending_binding: 0,
    },
    rewards: {
      total: 8.12345678, coupon_available: 1, coupon_total: 2, sources: [{ label: '连签', amount: 1 }],
      recent: [{ kind: 'growth', name: '任务奖励', reward: '礼品', status: 'pending', created_at: '2026-12-16T10:00:00Z' }],
    },
  }
}

async function openPage(data = overview(), tab = 'checkin') {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/activities', component: ActivitiesView }],
  })
  await router.push({ path: '/activities', query: { tab, filter: 'a' } })
  api.get.mockResolvedValueOnce({ data })
  const wrapper = mount(ActivitiesView, {
    global: {
      plugins: [router, createI18n({ legacy: false, locale: 'zh', messages: { zh: { ...common, activities } } })],
      stubs: {
        AppLayout: { template: '<main><slot /></main>' },
        BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' },
        RouterLink: RouterLinkStub,
      },
    },
  })
  await flushPromises()
  return wrapper
}

beforeEach(() => {
  vi.resetAllMocks()
  api.post.mockResolvedValue({ data: { message: '已完成' } })
  refreshUser.mockResolvedValue({})
})

describe('site activities', () => {
  it('skips disabled activities for deep links and keyboard navigation, including when check-in is off', async () => {
    const data = overview()
    data.checkin.enabled = false
    data.invite.enabled = false
    data.rankings_enabled = false
    data.lottery.remaining = 0
    data.tasks[0].status = 'fulfilled'
    const page = await openPage(data, 'rankings')
    expect(page.findAll('[role="tab"]').map(tab => tab.text())).toEqual(['幸运抽奖', '成长任务', '我的奖励'])
    expect(api.get).not.toHaveBeenCalledWith('/activities/rankings')
    expect(page.vm.$route.query).toEqual({ tab: 'lottery', filter: 'a' })
    expect(page.get('[data-testid="draw"]').attributes('disabled')).toBeDefined()
    await page.get('#activity-lottery').trigger('keydown', { key: 'ArrowLeft' })
    await flushPromises()
    expect(page.get('[aria-selected="true"]').text()).toBe('我的奖励')
    await page.get('#activity-rewards').trigger('keydown', { key: 'ArrowRight' })
    await flushPromises()
    expect(page.get('[aria-selected="true"]').text()).toBe('幸运抽奖')
  })

  it('keeps reward history when every activity is closed and restores tabs on refresh', async () => {
    const data = overview()
    data.checkin.enabled = data.lottery.enabled = data.invite.enabled = data.rankings_enabled = false
    data.tasks = []
    const page = await openPage(data, 'checkin')
    expect(page.findAll('[role="tab"]').map(tab => tab.text())).toEqual(['我的奖励'])
    expect(page.get('[role="tabpanel"]').attributes('aria-labelledby')).toBe('activity-rewards')
    expect(page.text()).toContain('任务奖励')
    expect(page.vm.$route.query.tab).toBe('rewards')
    api.get.mockResolvedValueOnce({ data: overview() })
    await page.findAll('button').find(b => b.text() === '刷新进度')!.trigger('click')
    await flushPromises()
    expect(page.findAll('[role="tab"]')).toHaveLength(6)
    expect(page.get('[aria-selected="true"]').text()).toBe('我的奖励')
  })

  it('switches away when the current activity closes, preserving unrelated query parameters', async () => {
    const page = await openPage(overview(), 'lottery')
    const next = overview()
    next.lottery.enabled = false
    next.checkin.eligible = false
    next.tasks = []
    api.get.mockResolvedValueOnce({ data: next })
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(page.find('#activity-lottery').exists()).toBe(false)
    expect(page.find('#activity-tasks').exists()).toBe(false)
    expect(page.find('[data-testid="draw"]').exists()).toBe(false)
    expect(page.get('[data-testid="checkin"]').attributes('disabled')).toBeDefined()
    expect(page.vm.$route.query).toEqual({ tab: 'checkin', filter: 'a' })
    expect(page.get('[aria-selected="true"]').text()).toBe('每日签到')
  })

  it('defaults to check-in and keeps the active tab in the URL when using arrow keys', async () => {
    const page = await openPage(overview(), 'old-tab')
    expect(page.findAll('[role="tab"]')).toHaveLength(6)
    expect(page.get('[aria-selected="true"]').text()).toBe('每日签到')
    expect(page.find('[data-testid="draw"]').exists()).toBe(false)
    await page.get('#activity-checkin').trigger('keydown', { key: 'ArrowLeft' })
    await flushPromises()
    expect(page.vm.$route.query).toEqual({ tab: 'rewards', filter: 'a' })
    expect(page.get('[aria-selected="true"]').text()).toBe('我的奖励')
    expect(page.find('[data-testid="checkin"]').exists()).toBe(false)
    await page.get('#activity-rewards').trigger('keydown', { key: 'Home' })
    await flushPromises()
    expect(page.get('[aria-selected="true"]').text()).toBe('每日签到')
  })

  it('renders actual grouped rules, progress and counted versus uncounted days', async () => {
    const data = overview()
    data.checkin.eligible = false
    data.checkin.participation = { operator: 'and', groups: [
      { operator: 'or', conditions: [
        { label: '充值', kind: 'recharge_total', target: 50, current: 5, met: false },
        { label: '调用', kind: 'usage_count_24h', target: 100, current: 103, met: true },
      ] },
      { operator: 'and', conditions: [
        { label: 'Token', kind: 'usage_tokens', target: 1000, current: 200, met: false },
      ] },
    ] }
    const page = await openPage(data)
    expect(page.text()).toContain('全部条件组都需达标')
    expect(page.text()).toContain('满足以下任一条件即可')
    expect(page.text()).toContain('$5.00 / $50.00')
    expect(page.findAll('[role="progressbar"]').map(b => b.attributes('aria-valuenow'))).toEqual(['10', '100', '20'])
    expect(page.get('[data-testid="checkin"]').attributes('disabled')).toBeDefined()
    expect(page.findAll('ol button')).toHaveLength(7)
    await page.get('ol button').trigger('click')
    expect(page.text()).toContain('2026-12-11 · 已签到，未计入天数 · +$0.12')
  })

  it('shows the default reward while spending is below the tier and refreshes the range at the threshold', async () => {
    const data = overview()
    data.checkin.min_amount = data.checkin.default_min_amount = 0
    data.checkin.max_amount = data.checkin.default_max_amount = 1
    const spend = { label: '消费', kind: 'usage_amount_24h', target: 20, current: 19.99, met: false }
    data.checkin.reward_tiers = [{
      min_amount: 1, max_amount: 1.5, matched: false,
      eligibility: { operator: 'and', groups: [{ operator: 'and', conditions: [spend] }] },
    }]
    const page = await openPage(data)
    expect(page.get('header').text()).toContain('$0.00 – $1.00 · 充值优惠券 × 1')
    expect(page.get('header').text()).toContain('奖励档位以签到时的进度为准')
    expect(page.text()).toContain('近 24 小时消费金额')
    expect(page.text()).toContain('$19.99 / $20.00')
    expect(page.get('details [aria-current="true"]').text()).toContain('默认档 · $0.00 – $1.00')
    expect(page.get('[data-testid="checkin"]').attributes('disabled')).toBeUndefined()

    const next = structuredClone(data)
    const tier = next.checkin.reward_tiers![0]
    tier.matched = true
    Object.assign(tier.eligibility.groups[0].conditions[0], { current: 20, met: true })
    next.checkin.min_amount = 1
    next.checkin.max_amount = 1.5
    api.get.mockResolvedValueOnce({ data: next })
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(page.get('header').text()).toContain('$1.00 – $1.50')
    expect(page.get('summary').text()).toContain('当前为第 1 档')
    expect(page.get('details [aria-current="true"]').text()).toContain('第 1 档 · $1.00 – $1.50')

    const settled = structuredClone(data)
    settled.checkin.done = true
    Object.assign(settled.checkin.history.at(-1)!, { done: true, amount: 1.25, counted: true })
    api.get.mockResolvedValueOnce({ data: settled })
    await page.get('[data-testid="checkin"]').trigger('click')
    await flushPromises()
    expect(page.get('header').text()).toContain('今日签到奖励 $1.25 已到账')
    expect(page.get('header').text()).not.toContain('$0.00 – $1.00')
    expect(page.find('details [aria-current="true"]').exists()).toBe(false)
  })

  it('lets an unbound account check in once and refreshes its balance and shared state', async () => {
    const page = await openPage()
    expect(api.get).toHaveBeenCalledWith('/activities')
    expect(api.post).not.toHaveBeenCalled()
    expect(page.text()).toContain('3 天')
    expect(page.text()).toContain('$0.00000001')
    expect(page.text()).toContain('每日一次')
    expect(page.text()).not.toContain('签到奖励档位')
    const next = overview()
    next.checkin.done = true
    next.checkin.streak++
    api.get.mockResolvedValueOnce({ data: next })
    const button = page.get('[data-testid="checkin"]')
    await Promise.all([button.trigger('click'), button.trigger('click')])
    await flushPromises()
    expect(api.post).toHaveBeenCalledOnce()
    expect(api.post).toHaveBeenCalledWith('/activities/checkin')
    expect(refreshUser).toHaveBeenCalledOnce()
    expect(button.text()).toContain('今日已签到')
    expect(button.attributes('disabled')).toBeDefined()
    expect(page.text()).toContain('4 天')
    expect(page.text()).toContain('已完成')
  })

  it('keeps participation eligibility separate from streak eligibility and confirms loss of the day', async () => {
    const data = overview()
    data.checkin.counting_eligible = false
    data.checkin.counting_reason = '消费金额未达标'
    const page = await openPage(data)
    expect(page.text()).toContain('消费金额未达标')
    const button = page.get('[data-testid="checkin"]')
    confirm.mockResolvedValueOnce(false)
    await button.trigger('click')
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining('连签也会中断'), expect.any(Object))
    expect(api.post).not.toHaveBeenCalled()
    confirm.mockResolvedValueOnce(true)
    api.get.mockResolvedValueOnce({ data: { ...data, checkin: { ...data.checkin, done: true } } })
    await button.trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledWith('/activities/checkin')
    expect(page.text()).toContain('今天的签到未计入天数')
  })

  it('hides closed activities, disables ineligible actions and reloads progress on return from QQ', async () => {
    const data = overview()
    data.checkin.eligible = false
    data.checkin.reason = '未达到充值门槛'
    data.lottery.enabled = false
    const page = await openPage(data)
    expect(page.text()).toContain('未达到充值门槛')
    expect(page.get('[data-testid="checkin"]').attributes('disabled')).toBeDefined()
    expect(page.find('[data-testid="draw"]').exists()).toBe(false)
    expect(page.find('#activity-lottery').exists()).toBe(false)
    expect(page.text()).not.toContain('大奖')
    const next = overview()
    next.checkin.done = true
    next.lottery.remaining = 0
    api.get.mockResolvedValueOnce({ data: next })
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(page.text()).toContain('今日已签到')
    await page.get('#activity-lottery').trigger('click')
    await flushPromises()
    expect(page.get('[data-testid="draw"]').attributes('disabled')).toBeDefined()
    expect(api.post).not.toHaveBeenCalled()
  })

  it('limits batches to ten and retries the identical request after a lost response, even at zero balance', async () => {
    const page = await openPage(overview(), 'lottery')
    expect(page.findAll('option')).toHaveLength(10)
    await page.get('select').setValue('10')
    const next = overview()
    next.lottery.remaining = 0
    api.get.mockResolvedValue({ data: next })
    api.post.mockRejectedValueOnce(new Error('timeout'))
    await page.get('[data-testid="draw"]').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledWith('/activities/lottery', {
      count: 10, request_id: expect.stringMatching(/^[a-f0-9-]{36}$/),
    })
    expect(page.text()).toContain('timeout')
    await page.findAll('button').find(b => b.text().includes('重试上次的 10 抽'))!.trigger('click')
    await flushPromises()
    expect(api.post.mock.calls[1]).toEqual(api.post.mock.calls[0])
    expect(page.get('[data-testid="draw"]').attributes('disabled')).toBeDefined()
  })

  it('allows milestone-only settlement when growth and invitation activities are absent', async () => {
    const data = overview()
    data.invite.enabled = false
    data.checkin.milestones = [{ ...data.tasks[0], name: '累计签到 10 天' }]
    data.tasks = []
    const page = await openPage(data)
    expect(page.text()).toContain('累计签到 10 天')
    api.get.mockResolvedValueOnce({ data })
    await page.get('[data-testid="claim"]').trigger('click')
    expect(api.post).toHaveBeenCalledWith('/activities/claim')
  })

  it('treats each confirmed draw as a new request and reduces the batch limit after use', async () => {
    const page = await openPage(overview(), 'lottery')
    const data = overview()
    data.lottery.remaining = 2
    api.get.mockResolvedValue({ data })
    await page.get('[data-testid="draw"]').trigger('click')
    await flushPromises()
    expect(page.findAll('option')).toHaveLength(2)
    await page.get('[data-testid="draw"]').trigger('click')
    await flushPromises()
    const [first, second] = api.post.mock.calls
    expect(first[1].count).toBe(1)
    expect(second[1].request_id).not.toBe(first[1].request_id)
  })

  it('waits for the server draw before spinning and blocks switching tabs during submission', async () => {
    const page = await openPage(overview(), 'lottery')
    let resolveDraw!: (response: unknown) => void
    api.post.mockReturnValueOnce(new Promise(resolve => { resolveDraw = resolve }))
    api.get.mockResolvedValueOnce({ data: overview() })
    await page.get('[data-testid="draw"]').trigger('click')
    await page.get('#activity-checkin').trigger('click')
    await flushPromises()
    expect(page.vm.$route.query.tab).toBe('lottery')
    expect(page.get('[data-testid="draw"]').attributes('disabled')).toBeDefined()
    resolveDraw({ data: { message: '收到奖励', draws: [{ name: '赠送额度', prize_index: 0, is_guaranteed: false }] } })
    await flushPromises()
    expect(page.text()).toContain('收到奖励')
    expect(page.get('[data-testid="draw"]').attributes('disabled')).toBeUndefined()
    expect(api.post).toHaveBeenCalledOnce()
  })

  it('shows tasks, invitations and previous rewards and fetches rankings only on demand', async () => {
    const page = await openPage(overview(), 'tasks')
    expect(page.text()).toContain('首次调用')
    const select = async (title: string) => {
      await page.findAll('[role="tab"]').find(b => b.text() === title)!.trigger('click')
      await flushPromises()
    }
    api.get.mockResolvedValueOnce({ data: overview() })
    await page.get('[data-testid="claim"]').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledWith('/activities/claim')
    await select('邀请奖励')
    expect(page.getComponent(RouterLinkStub).props('to')).toBe('/profile')
    expect(page.text()).toContain('0 / 5')
    await select('我的奖励')
    expect(page.text()).toContain('$8.12345678')
    expect(page.text()).toContain('待管理员发放')
    expect(api.get).not.toHaveBeenCalledWith('/activities/rankings')
    api.get.mockResolvedValueOnce({ data: { date: '2026-12-17', tokens: [{ rank: 1, email: 'a***@b***' }], amount: [] } })
    await select('今日排行')
    await flushPromises()
    expect(api.get).toHaveBeenCalledWith('/activities/rankings')
    expect(page.text()).toContain('a***@b***')
    expect(page.text()).toContain('暂无上榜账号')
  })

  it('keeps a completed action visible and disables further actions when the follow-up refresh fails', async () => {
    const page = await openPage()
    api.get.mockRejectedValueOnce(new Error('offline'))
    await page.get('[data-testid="checkin"]').trigger('click')
    await flushPromises()
    expect(page.text()).toContain('已完成')
    expect(page.get('[role="alert"]').text()).toContain('未能取得最新进度')
    expect(page.get('[data-testid="checkin"]').attributes('disabled')).toBeDefined()
    await page.get('#activity-lottery').trigger('click')
    await flushPromises()
    expect(page.get('[data-testid="draw"]').attributes('disabled')).toBeDefined()
    api.get.mockResolvedValueOnce({ data: overview() })
    await page.findAll('button').find(b => b.text() === '刷新进度')!.trigger('click')
    await flushPromises()
    expect(page.find('[role="alert"]').exists()).toBe(false)
    expect(page.get('[data-testid="draw"]').attributes('disabled')).toBeUndefined()
  })
})
