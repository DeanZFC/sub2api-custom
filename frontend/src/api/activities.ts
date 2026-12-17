import { apiClient } from './client'

export interface ActivityTask {
  id: string
  name: string
  progress: string
  eligible: boolean
  percent?: number
  chances?: number
  status: string
  reward: string
  period: 'once' | 'daily' | 'weekly' | 'periodic'
}

export interface ActivityPrize {
  name: string
  amount: number
  chances: number
  probability_bps: number
  coupon_quantity?: number
}

export interface CheckinCondition {
  label: string
  kind: string
  current: number
  target: number
  met: boolean
  daily_amount?: number
  window_days?: number
}

export interface CheckinRules {
  operator: 'and' | 'or'
  groups: {
    operator: 'and' | 'or'
    conditions: CheckinCondition[]
  }[]
}

export interface Activities {
  date: string
  bound: boolean
  rankings_enabled: boolean
  checkin: {
    enabled: boolean
    done: boolean
    eligible: boolean
    rule: string
    reason: string
    counting_eligible: boolean
    counting_reason: string
    total: number
    streak: number
    min_amount: number
    max_amount: number
    default_min_amount?: number
    default_max_amount?: number
    reward_tiers?: {
      min_amount: number
      max_amount: number
      eligibility: CheckinRules
      matched: boolean
    }[]
    coupon_quantity: number
    streak_days: number
    streak_reward: string
    milestones: ActivityTask[]
    history: { date: string; done: boolean; counted: boolean; amount: number }[]
    participation: CheckinRules
    counting: CheckinRules
  }
  tasks: ActivityTask[]
  lottery: {
    enabled: boolean
    title: string
    remaining: number
    used: number
    draws_until_guarantee: number
    guarantee_every: number
    prizes: ActivityPrize[]
    guarantee_prizes: ActivityPrize[]
  }
  invite: {
    enabled: boolean
    eligible: boolean
    rule: string
    daily_limit: number
    today: number
    rewarded: number
    pending_join: number
    pending_binding: number
  }
  rewards: {
    total: number
    coupon_total: number
    coupon_available: number
    sources: { label: string; amount: number }[]
    recent: { kind: string; name: string; reward: string; status: string; created_at: string }[]
  }
}

interface RankingEntry {
  rank: number
  email: string
}

export interface ActivityRankings {
  date: string
  tokens: RankingEntry[]
  amount: RankingEntry[]
}

export interface DrawRequest {
  count: number
  request_id: string
}

export interface ActivityDraw {
  name: string
  is_guaranteed: boolean
  prize_index: number
}

type ActionResult = { message: string; draws?: ActivityDraw[] }

export const activitiesAPI = {
  overview: async () => (await apiClient.get<Activities>('/activities')).data,
  rankings: async () => (await apiClient.get<ActivityRankings>('/activities/rankings')).data,
  checkin: async () => (await apiClient.post<ActionResult>('/activities/checkin')).data,
  claim: async () => (await apiClient.post<ActionResult>('/activities/claim')).data,
  draw: async (request: DrawRequest) =>
    (await apiClient.post<ActionResult>('/activities/lottery', request)).data,
}

export interface ActivityBudget {
  version: string
  reward_budget_daily: number | null
  reward_alert_daily: number
}

export interface ActivityOverview extends ActivityBudget {
  day: string
  reward_amount: number
  pending_rewards: number
  reward_alert: boolean
}

export const adminActivitiesAPI = {
  overview: async () => (await apiClient.get<ActivityOverview>('/admin/activities/overview')).data,
  saveBudget: async (budget: ActivityBudget) =>
    (await apiClient.put<{ saved: boolean }>('/admin/activities/budget', budget)).data
}
