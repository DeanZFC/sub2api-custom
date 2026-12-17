import type { QQCheckinCondition, QQCheckinConditionKind, QQCheckinConfig, QQCheckinEligibility } from '@/api/qqbot'

export const maxEligibilityGroups = 8
export const maxEligibilityConditions = 32
export const checkinConditionKinds: QQCheckinConditionKind[] = ['usage_amount', 'usage_tokens', 'usage_count', 'usage_count_24h', 'usage_amount_24h', 'usage_tokens_24h', 'recharge_total', 'recharge_recent', 'usage_amount_days', 'usage_amount_streak', 'recharge_days', 'recharge_streak']
export const isAmountDayCondition = (kind: QQCheckinConditionKind) => ['usage_amount_days', 'usage_amount_streak', 'recharge_days', 'recharge_streak'].includes(kind)
export const rollingUsageKinds = { usage_count_24h: 'usage_count', usage_amount_24h: 'usage_amount', usage_tokens_24h: 'usage_tokens' } as const
export const isRollingUsageCondition = (kind: QQCheckinConditionKind): kind is keyof typeof rollingUsageKinds => kind in rollingUsageKinds
export const isMoneyCondition = (kind: QQCheckinConditionKind) => ['usage_amount', 'usage_amount_24h', 'recharge_total', 'recharge_recent'].includes(kind)

export function conditionLimit(kind: QQCheckinConditionKind): number {
  if (isMoneyCondition(kind)) return 1_000_000_000
  if (kind === 'usage_count' || kind === 'usage_count_24h') return 1_000_000
  if (kind === 'usage_tokens' || kind === 'usage_tokens_24h') return 1e15
  return 3650
}

export function newCheckinCondition(kind: QQCheckinConditionKind = 'usage_count'): QQCheckinCondition {
  return { kind, target: 1, ...(isAmountDayCondition(kind) ? { daily_amount: 1 } : {}), ...(kind === 'recharge_recent' ? { window_days: 30 } : {}) }
}

export function copyCheckinEligibility(rules?: QQCheckinEligibility): QQCheckinEligibility {
  return rules ? { ...rules, groups: rules.groups.map(group => ({ ...group, conditions: group.conditions.map(condition => ({ ...condition })) })) } : { operator: 'or', groups: [] }
}

export function normalizeCheckinEligibility(config: Pick<QQCheckinConfig, 'eligibility' | 'min_recharge_total' | 'min_recharge_30d' | 'recharge_window_days'>): QQCheckinEligibility {
  if (config.eligibility) return copyCheckinEligibility(config.eligibility)
  const conditions: QQCheckinCondition[] = []
  if (config.min_recharge_total > 0) conditions.push({ kind: 'recharge_total', target: config.min_recharge_total })
  if (config.min_recharge_30d > 0) conditions.push({ kind: 'recharge_recent', target: config.min_recharge_30d, window_days: config.recharge_window_days || 30 })
  return { operator: 'or', groups: conditions.length ? [{ operator: 'or', conditions }] : [] }
}

export function checkinConditionCount(rules: QQCheckinEligibility) {
  return rules.groups.reduce((sum, group) => sum + group.conditions.length, 0)
}

export function validCheckinEligibility(rules: QQCheckinEligibility | undefined): boolean {
  if (!rules || !['and', 'or'].includes(rules.operator) || rules.groups.length > maxEligibilityGroups) return false
  if (checkinConditionCount(rules) > maxEligibilityConditions) return false
  const money = (value: number) => Number.isFinite(value) && value >= .01 && value <= 1_000_000_000 && Number(value.toFixed(2)) === value
  return rules.groups.every(group => ['and', 'or'].includes(group.operator) && group.conditions.length > 0 && group.conditions.every(condition => {
    if (!checkinConditionKinds.includes(condition.kind)) return false
    if (isMoneyCondition(condition.kind) ? !money(condition.target) : !Number.isInteger(condition.target) || condition.target < 1 || condition.target > conditionLimit(condition.kind)) return false
    if (isAmountDayCondition(condition.kind) ? !money(condition.daily_amount!) : (condition.daily_amount ?? 0) !== 0) return false
    if (condition.kind === 'recharge_recent' ? !Number.isInteger(condition.window_days) || condition.window_days! < 1 || condition.window_days! > 3650 : (condition.window_days ?? 0) !== 0) return false
    return true
  }))
}
