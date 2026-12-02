import { describe, expect, it } from 'vitest'
import { checkinConditionKinds, newCheckinCondition, normalizeCheckinEligibility, validCheckinEligibility } from '../checkinEligibility'
import type { QQCheckinCondition, QQCheckinEligibility } from '@/api/qqbot'

const rules = (condition: QQCheckinCondition): QQCheckinEligibility => ({ operator: 'and', groups: [{ operator: 'and', conditions: [condition] }] })

describe('check-in eligibility configuration', () => {
  it('preserves legacy OR thresholds and the configured recent window', () => {
    const legacy = { min_recharge_total: 50, min_recharge_30d: 10, recharge_window_days: 7 }
    expect(normalizeCheckinEligibility(legacy)).toEqual({ operator: 'or', groups: [{ operator: 'or', conditions: [{ kind: 'recharge_total', target: 50 }, { kind: 'recharge_recent', target: 10, window_days: 7 }] }] })
    expect(normalizeCheckinEligibility({ ...legacy, min_recharge_total: 0, recharge_window_days: 0 }).groups[0]!.conditions).toEqual([{ kind: 'recharge_recent', target: 10, window_days: 30 }])
    const cleared: QQCheckinEligibility = { operator: 'or', groups: [] }
    expect(normalizeCheckinEligibility({ ...legacy, eligibility: cleared })).toEqual(cleared)
    expect(validCheckinEligibility(cleared)).toBe(true)
  })
  it('supports all metrics, validates boundaries and isolates drafts', () => {
    for (const kind of checkinConditionKinds) expect(validCheckinEligibility(rules(newCheckinCondition(kind)))).toBe(true)
    for (const condition of [
      { kind: 'usage_count', target: 1.5 }, { kind: 'usage_count', target: 1000001 }, { kind: 'usage_tokens', target: 1e15 + 1 },
      { kind: 'usage_amount', target: .001 }, { kind: 'usage_amount', target: NaN },
      { kind: 'usage_count_24h', target: 1.5 }, { kind: 'usage_count_24h', target: 1000001 },
      { kind: 'usage_amount_24h', target: .001 }, { kind: 'usage_amount_24h', target: Infinity },
      { kind: 'usage_tokens_24h', target: 1e15 + 1 }, { kind: 'usage_tokens_24h', target: 1.5 },
      { kind: 'usage_count_24h', target: 1, window_days: 1 }, { kind: 'usage_amount_24h', target: 1, daily_amount: 1 },
      { kind: 'recharge_recent', target: 5, window_days: 0 }, { kind: 'recharge_recent', target: 5, window_days: 3651 },
      { kind: 'recharge_recent', target: 5, window_days: 1.5 }, { kind: 'recharge_recent', target: 5 },
      { kind: 'recharge_total', target: 5, window_days: 7 }, { kind: 'usage_count', target: 1, daily_amount: 1 },
      { kind: 'recharge_streak', target: 7, daily_amount: .001 }, { kind: 'usage_amount_days', target: 1 },
      { kind: 'usage_amount_days', target: 3651, daily_amount: 1 }
    ] as QQCheckinCondition[]) expect(validCheckinEligibility(rules(condition)), JSON.stringify(condition)).toBe(false)
    expect(validCheckinEligibility(rules({ kind: 'recharge_recent', target: .01, window_days: 3650 }))).toBe(true)
    expect(validCheckinEligibility(rules({ kind: 'usage_amount_24h', target: .01 }))).toBe(true)
    expect(validCheckinEligibility(rules({ kind: 'usage_count_24h', target: 1000000 }))).toBe(true)
    expect(validCheckinEligibility(rules({ kind: 'usage_tokens_24h', target: 1e15 }))).toBe(true)
    expect(validCheckinEligibility({ operator: 'and', groups: [{ operator: 'and', conditions: [] }] })).toBe(false)
    const original = rules(newCheckinCondition())
    const draft = normalizeCheckinEligibility({ min_recharge_total: 0, min_recharge_30d: 0, recharge_window_days: 30, eligibility: original })
    draft.groups[0]!.conditions[0]!.target = 100
    expect(original.groups[0]!.conditions[0]!.target).toBe(1)
  })
})
