import { beforeEach, describe, expect, it, vi } from 'vitest'
import { loadCheckinConfig, saveCheckinSettings, saveGrowthSettings, validCheckinDistribution, validCheckinRewardTiers } from '../checkinSettings'
import type { QQCheckinConfig } from '@/api/qqbot'
const api = vi.hoisted(() => ({ checkinConfig: vi.fn(), saveCheckin: vi.fn() }))
vi.mock('@/api/qqbot', () => ({ qqbotAPI: api }))

describe('check-in draft revision protection', () => {
  const draft = () => ({ enabled: true, min_amount: 0.1, max_amount: 0.2, min_recharge_total: 0, min_recharge_30d: 0, recharge_window_days: 30, streak_days: 7, streak_chances: 0, streak_reward: { type: 'chances', amount: 0, quantity: 0, prize_name: '', claim_instructions: '' }, growth: { tasks: [], periodic_tasks: [] } }) as QQCheckinConfig
  beforeEach(() => {
    vi.resetAllMocks()
    api.checkinConfig.mockResolvedValue({ ...draft(), _version: 'fresh-whole-config', _sections: { checkin: 'fresh-checkin' } })
    api.saveCheckin.mockImplementation(async value => value)
  })
  it('persists base coupons and preserves them while saving growth tasks', async () => {
    api.checkinConfig.mockResolvedValue({ ...draft(), coupon_template_id: 12, coupon_quantity: 2 })
    const config = await loadCheckinConfig()
    await saveGrowthSettings(config)
    expect(api.saveCheckin.mock.lastCall![0]).toEqual(expect.objectContaining({ coupon_template_id: 12, coupon_quantity: 2 }))
    config.coupon_quantity = 3
    await saveCheckinSettings(config)
    expect(api.saveCheckin.mock.lastCall![0]).toEqual(expect.objectContaining({ coupon_template_id: 12, coupon_quantity: 3 }))
  })
  it('clones counting rules and preserves saved conditions when an unrelated growth draft is saved', async () => {
    const counting_eligibility = { operator: 'and', groups: [{ operator: 'or', conditions: [{ kind: 'usage_count', target: 10 }] }] }
    api.checkinConfig.mockResolvedValue({ ...draft(), counting_eligibility })
    const config = await loadCheckinConfig()
    config.counting_eligibility!.groups[0]!.conditions[0]!.target = 20
    await saveGrowthSettings(config)
    expect(api.saveCheckin.mock.lastCall![0].counting_eligibility).toEqual(counting_eligibility)
    await saveCheckinSettings(config)
    expect(api.saveCheckin.mock.lastCall![0].counting_eligibility.groups[0].conditions[0].target).toBe(20)
    config.counting_eligibility!.groups = []
    await saveCheckinSettings(config)
    expect(api.saveCheckin.mock.lastCall![0].counting_eligibility.groups).toEqual([])
  })
  it('keeps the original section revision while refreshing unrelated fields', async () => {
    await saveCheckinSettings({ ...draft(), _version: 'old-whole-config', _sections: { checkin: 'old-checkin' } })
    expect(api.saveCheckin).toHaveBeenCalledWith(expect.objectContaining({ _version: 'old-checkin', _section: 'checkin' }))
  })
  it('keeps tier edits local to the check-in draft and persists explicit removal', async () => {
    const reward_tiers = [{ min_amount: 1, max_amount: 1.5, eligibility: { operator: 'and', groups: [{ operator: 'and', conditions: [{ kind: 'usage_amount_24h', target: 20 }] }] } }]
    api.checkinConfig.mockResolvedValue({ ...draft(), reward_tiers, _sections: { tasks: 'tasks-v1', checkin: 'checkin-v1' } })
    await saveCheckinSettings(draft())
    expect(api.saveCheckin.mock.lastCall![0].reward_tiers).toEqual(reward_tiers)
    const config = await loadCheckinConfig()
    config.reward_tiers![0]!.eligibility.groups[0]!.conditions[0]!.target = 30
    await saveGrowthSettings(config)
    const growth = api.saveCheckin.mock.lastCall![0]
    expect(growth.reward_tiers[0].eligibility.groups[0].conditions[0].target).toBe(20)
    expect(growth._version).toBe('tasks-v1')
    await saveCheckinSettings(config)
    const saved = api.saveCheckin.mock.lastCall![0]
    config.reward_tiers![0]!.eligibility.groups[0]!.conditions[0]!.target = 40
    expect(saved.reward_tiers[0].eligibility.groups[0].conditions[0].target).toBe(30)
    expect(saved._version).toBe('checkin-v1')
    config.reward_tiers = []
    await saveCheckinSettings(config)
    expect(api.saveCheckin.mock.lastCall![0].reward_tiers).toEqual([])
  })
  it('validates tier ranges, required conditions and shared limits', () => {
    const tier = (count: number) => ({
      min_amount: 0, max_amount: 0,
      eligibility: { operator: 'and' as const, groups: [{ operator: 'and' as const, conditions: Array.from({ length: count }, () => ({ kind: 'usage_amount_24h' as const, target: 20 })) }] }
    })
    expect(validCheckinRewardTiers([])).toBe(true)
    expect(validCheckinRewardTiers(Array(8).fill(tier(4)))).toBe(true)
    expect(validCheckinRewardTiers(Array(9).fill(tier(1)))).toBe(false)
    expect(validCheckinRewardTiers([tier(17), tier(16)])).toBe(false)
    expect(validCheckinRewardTiers([tier(0)])).toBe(false)
    expect(validCheckinRewardTiers([{ ...tier(1), eligibility: { operator: 'and', groups: [] } }])).toBe(false)
    expect(validCheckinRewardTiers([{ ...tier(1), max_amount: 0.00000001 }])).toBe(true)
    for (const max_amount of [-1, NaN, Infinity, 1001, 0.000000001]) {
      expect(validCheckinRewardTiers([{ ...tier(1), max_amount }])).toBe(false)
    }
  })
  it('defaults older configurations and saves edited probabilities with the draft revision', async () => {
    const config = await loadCheckinConfig()
    expect(config.milestones).toEqual([])
    expect(config.counting_eligibility).toEqual({ operator: 'or', groups: [] })
    expect(config.reward_distribution).toEqual({ bands: [{ end_bps: 5000, probability_bps: 7000 }, { end_bps: 7500, probability_bps: 2000 }, { end_bps: 10000, probability_bps: 1000 }] })
    config.reward_distribution = { bands: [{ end_bps: 1200, probability_bps: 1234 }, { end_bps: 6789, probability_bps: 4321 }, { end_bps: 10000, probability_bps: 4445 }] }
    await saveCheckinSettings(config)
    expect(api.saveCheckin).toHaveBeenCalledWith(expect.objectContaining({ reward_distribution: config.reward_distribution, _version: 'fresh-checkin' }))
  })
  it('preserves current probabilities while saving unrelated growth tasks', async () => {
    const reward_distribution = { bands: [{ end_bps: 2500, probability_bps: 0 }, { end_bps: 10000, probability_bps: 10000 }] }
    api.checkinConfig.mockResolvedValue({ ...draft(), reward_distribution })
    await saveGrowthSettings(draft())
    expect(api.saveCheckin).toHaveBeenCalledWith(expect.objectContaining({ reward_distribution }))
  })
  it('validates integer basis points, zero weights and total probability', () => {
    expect(validCheckinDistribution({ bands: [{ end_bps: 2500, probability_bps: 0 }, { end_bps: 10000, probability_bps: 10000 }] })).toBe(true)
    expect(validCheckinDistribution({ bands: [{ end_bps: 1200, probability_bps: 1234 }, { end_bps: 6789, probability_bps: 4321 }, { end_bps: 10000, probability_bps: 4445 }] })).toBe(true)
    for (const probability_bps of [-1, NaN, Infinity, 7000.1, 10001, 6999]) {
      expect(validCheckinDistribution({ bands: [{ end_bps: 500, probability_bps }, { end_bps: 10000, probability_bps: 3000 }] })).toBe(false)
    }
    for (const end_bps of [0, NaN, 1234.5, 10000, 10001]) {
      expect(validCheckinDistribution({ bands: [{ end_bps, probability_bps: 5000 }, { end_bps: 10000, probability_bps: 5000 }] })).toBe(false)
    }
    expect(validCheckinDistribution({ bands: [] })).toBe(false)
    expect(validCheckinDistribution({ bands: [{ end_bps: 9999, probability_bps: 10000 }] })).toBe(false)
    expect(validCheckinDistribution(undefined)).toBe(false)
  })
  it('never upgrades an unversioned draft to the freshly fetched revision', async () => {
    await saveCheckinSettings(draft())
    expect(api.saveCheckin.mock.calls[0]![0]._version).toBeUndefined()
    expect(api.saveCheckin.mock.calls[0]![0]._section).toBeUndefined()
  })
  it('keeps milestone drafts scoped to check-in while growth saves preserve current milestones', async () => {
    const milestone = { id: 'seven_days', name: 'Seven days', kind: 'checkin_total', days: 7, enabled: true, reward: { type: 'chances', amount: 0, quantity: 2, prize_name: '', claim_instructions: '' } }
    api.checkinConfig.mockResolvedValue({ ...draft(), milestones: [milestone], _sections: { tasks: 'tasks-original', checkin: 'checkin-original' } })
    const config = await loadCheckinConfig()
    config.milestones[0]!.days = 30
    await saveGrowthSettings(config)
    expect(api.saveCheckin.mock.lastCall![0]).toEqual(expect.objectContaining({ milestones: [milestone], _section: 'tasks', _version: 'tasks-original' }))
    await saveCheckinSettings(config)
    expect(api.saveCheckin.mock.lastCall![0]).toEqual(expect.objectContaining({ milestones: [expect.objectContaining({ days: 30 })], _section: 'checkin', _version: 'checkin-original' }))
  })

  it('normalizes an omitted check-in metric to cumulative days', async () => {
    api.checkinConfig.mockResolvedValue({ ...draft(), milestones: [{ id: 'seven_days', name: 'Seven days', days: 7, enabled: false, reward: draft().streak_reward }] })
    expect((await loadCheckinConfig()).milestones[0]!.kind).toBe('checkin_total')
  })

})
