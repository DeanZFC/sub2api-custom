import { beforeEach, describe, expect, it, vi } from 'vitest'

const { get, put, post, patch } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), patch: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get, put, post, patch } }))

import { qqbotAPI } from '@/api/qqbot'
import { adminActivitiesAPI } from '@/api/activities'

describe('QQ bot and site activity APIs', () => {
  beforeEach(() => {
    get.mockReset()
    put.mockReset()
    post.mockReset()
    patch.mockReset()
  })

  it('sends only the scoped question to the dedicated preview endpoint', async () => {
    const value = { text: '真实回答', action: 'chat', input_tokens: 1, output_tokens: 1, duration_ms: 20, knowledge_sources: [] }
    post.mockResolvedValueOnce({ data: value })
    const request = { group_id: 'group', member_id: 'member', question: '接入方式是什么？' }
    expect(await qqbotAPI.chatPreview(request)).toEqual(value)
    expect(post).toHaveBeenCalledOnce()
    expect(post).toHaveBeenCalledWith('/admin/qqbot/chat-preview', request, { timeout: 180000 })
  })

  it('uploads one portrait reference and confirms the server-generated draft by ID', async () => {
    const profile = { name: '团子', alias: '', appearance: '', personality: '', food: '' }
    const reference = new File([Uint8Array.of(1, 2, 3)], 'character.png', {type: 'image/png'})
    post.mockResolvedValueOnce({ data: { pet: {} } })
    put.mockResolvedValueOnce({ data: { pet: {} } })
    await qqbotAPI.previewPet('app', false, 'g', profile, 'base', { reference, replacePortrait: true })
    expect(post).toHaveBeenCalledWith('/admin/qqbot/groups/g/pet/preview', {
      profile, preview_id: 'base', reference_image: 'AQID', replace_portrait: true,
    }, { params: { app_id: 'app', sandbox: false }, timeout: 230000 })
    await qqbotAPI.confirmPetPortrait('app', false, 'g', 'base', 'draft')
    expect(put).toHaveBeenCalledWith('/admin/qqbot/groups/g/pet/portrait',
      { preview_id: 'base', draft_id: 'draft' }, { params: { app_id: 'app', sandbox: false } })
  })

  it('queues announcements with the saved bot identity and stable request ID', async () => {
    const request = { app_id: 'app', sandbox: false, groups: ['group'], text: '公告', mention_all: true, request_id: '11111111-1111-4111-8111-111111111111' }
    const value = { batch_id: 'batch', jobs: [{ id: 'job', group_id: 'group' }], duplicate: false }
    post.mockResolvedValueOnce({ data: value })
    expect(await qqbotAPI.sendAnnouncement(request)).toEqual(value)
    expect(post).toHaveBeenCalledWith('/admin/qqbot/announcements', request)
  })

  it('preserves section versions for independent check-in and growth saves', async () => {
    const headers = {
      'x-qqbot-config-version': 'all-1',
      'x-qqbot-checkin-version': 'checkin-1',
      'x-qqbot-tasks-version': 'tasks-1',
      'x-qqbot-periodic_tasks-version': 'periodic-1',
    }
    get.mockResolvedValueOnce({ data: { enabled: true }, headers })
    const loaded = await qqbotAPI.checkinConfig()
    expect(get).toHaveBeenCalledWith('/admin/activities/checkin')
    expect(loaded._sections).toEqual({ checkin: 'checkin-1', tasks: 'tasks-1', periodic_tasks: 'periodic-1' })

    const draft = { ...loaded, _section: 'tasks', _version: loaded._sections?.tasks }
    put.mockResolvedValueOnce({ data: {}, headers: { ...headers, 'x-qqbot-tasks-version': 'tasks-2' } })
    const saved = await qqbotAPI.saveCheckin(draft)
    expect(put).toHaveBeenCalledWith('/admin/activities/checkin', draft, {
      headers: { 'If-Match': 'tasks-1', 'X-QQBot-Section': 'tasks' },
    })
    expect(saved._sections?.tasks).toBe('tasks-2')
  })

  it('uses site activity routes for the lottery, invitation rules and participation records', async () => {
    get.mockResolvedValue({ data: {}, headers: { etag: 'rules-1' } })
    put.mockResolvedValueOnce({ data: {}, headers: { etag: 'rules-2' } })
    const lottery = await qqbotAPI.lotteryConfig()
    expect((await qqbotAPI.saveLottery(lottery))._version).toBe('rules-2')
    expect(put).toHaveBeenCalledWith('/admin/activities/lottery', lottery, {
      headers: { 'If-Match': 'rules-1', 'X-QQBot-Section': '' },
    })
    await qqbotAPI.lotteryState(9)
    await qqbotAPI.lotteryDraws('member', 2)
    await qqbotAPI.inviteConfig()
    await qqbotAPI.activityRecords('checkin', 'member', 3)
    expect(get.mock.calls).toEqual([
      ['/admin/activities/lottery'],
      ['/admin/activities/lottery/users/9'],
      ['/admin/activities/lottery/draws', { params: { search: 'member', page: 2 } }],
      ['/admin/activities/invite'],
      ['/admin/activities/records/checkin', { params: { search: 'member', page: 3, page_size: 20 } }],
    ])
  })

  it('reads site spending and saves both reward limits on a separate version', async () => {
    const budget = { version: 'budget-1', reward_budget_daily: null, reward_alert_daily: 1.5 }
    get.mockResolvedValueOnce({ data: { ...budget, reward_amount: 1, pending_rewards: 3, reward_alert: false, day: '2026-12-17' } })
    put.mockResolvedValueOnce({ data: { saved: true } })
    expect(await adminActivitiesAPI.overview()).toMatchObject(budget)
    await adminActivitiesAPI.saveBudget(budget)
    expect(get).toHaveBeenCalledWith('/admin/activities/overview')
    expect(put).toHaveBeenCalledWith('/admin/activities/budget', budget)
  })

  it('keeps templates, preview, reports and fulfillment together under activity management', async () => {
    get.mockResolvedValue({ data: {} })
    post.mockResolvedValueOnce({ data: {} })
    patch.mockResolvedValueOnce({ data: {} })
    const filter = { start_date: '2026-12-10', end_date: '2026-12-11', group_id: '', kind: 'checkin', reward_type: 'balance', search: '' } as const
    const template = { template: 'light', version: 'v1', budget: 4, confirmed: true } as const
    await qqbotAPI.activityTemplates()
    await qqbotAPI.applyActivityTemplate(template)
    await qqbotAPI.activityPreview(3)
    await qqbotAPI.reports(filter)
    await qqbotAPI.rewardCodes('member', 'pending', 2)
    await qqbotAPI.updateRewardCode(17, 'fulfill', 'Delivered')
    expect(get.mock.calls).toEqual([
      ['/admin/activities/activity-templates'],
      ['/admin/activities/activity-preview', { params: { user_id: 3 } }],
      ['/admin/activities/reports', { params: filter }],
      ['/admin/activities/reward-codes', { params: { search: 'member', status: 'pending', page: 2 } }],
    ])
    expect(post).toHaveBeenCalledWith('/admin/activities/activity-templates', template)
    expect(patch).toHaveBeenCalledWith('/admin/activities/reward-codes/17', { action: 'fulfill', note: 'Delivered' })
  })

  it('keeps the bot overview, transfers and recommendations on QQ routes', async () => {
    get.mockResolvedValue({ data: {}, headers: {} })
    await qqbotAPI.overview()
    await qqbotAPI.transferConfig()
    await qqbotAPI.recommendationConfig()
    expect(get.mock.calls).toEqual([
      ['/admin/qqbot/overview'],
      ['/admin/qqbot/transfer'],
      ['/admin/qqbot/recommendations'],
    ])
  })

  it('uses the uncompressed config version when a proxy rewrites the ETag', async () => {
    const version = 'a'.repeat(64)
    const config = {
      enabled: true,
      rewards_enabled: false,
      effective_day: '',
      token_rewards: [],
      amount_rewards: [],
    }
    get.mockResolvedValueOnce({
      data: config,
      headers: { etag: `"${version}-gzip"`, 'x-qqbot-config-version': version },
    })
    put.mockResolvedValueOnce({ data: config, headers: { 'x-qqbot-config-version': version } })

    const loaded = await qqbotAPI.rankingConfig()
    expect(get).toHaveBeenCalledWith('/admin/activities/rankings')
    expect(loaded._version).toBe(version)

    await qqbotAPI.saveRankings(loaded)
    expect(put).toHaveBeenCalledWith('/admin/activities/rankings', loaded, {
      headers: { 'If-Match': version, 'X-QQBot-Section': '' },
    })
  })

  it('sends a disabled invitation switch with its saved rules and config version', async () => {
    const config = { _version: 'invite-1', enabled: false, invite_reward: 2.5, invite_daily_limit: 8, min_recharge_total: 20, min_recharge_30d: 10, recharge_window_days: 60 }
    put.mockResolvedValueOnce({ data: config, headers: { 'x-qqbot-config-version': 'invite-2' } })
    expect(await qqbotAPI.saveInvite(config)).toEqual({ ...config, _version: 'invite-2' })
    expect(put).toHaveBeenCalledWith('/admin/activities/invite', config, {
      headers: { 'If-Match': 'invite-1', 'X-QQBot-Section': '' },
    })
  })
})
