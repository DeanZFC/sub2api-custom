import type { AdminUsageLog, UsageCostBreakdown } from '@/types'
import { BILLING_MODE_TOKEN, getDisplayBillingMode } from './billingMode'
import { normalizeUsageServiceTier } from './usageServiceTier'

export function isUnpricedQualityUsage(row?: AdminUsageLog | null): boolean {
  return !!row?.quality_usage && !row.billing_mode
}

export function accountBilledCost(row: AdminUsageLog): number | null {
  if (isUnpricedQualityUsage(row) && row.account_stats_cost == null) return null
  const base = row.account_stats_cost ?? row.total_cost ?? 0
  return base * (row.account_rate_multiplier ?? 1)
}

// Charges are settled to 8 decimal places (UsageBillingMonetaryScale).
const HALF_BILLING_UNIT = 0.5e-8

// Older rows only have the original costs and the rounded final charge.
// Assume a uniform surcharge for these estimates only, never for new snapshots.
function estimateWaivedCosts(row: AdminUsageLog): UsageCostBreakdown | null {
  const { actual_cost: billed, rate_multiplier: rate, total_cost: total } = row
  const tier = normalizeUsageServiceTier(row.service_tier)
  if (tier !== 'priority' && tier !== 'ultrafast') return null
  if (!isFiniteNumber(billed) || billed <= 0 || !isFiniteNumber(rate) || rate <= 0) return null
  if (total * rate - billed <= HALF_BILLING_UNIT) return null

  // Settlement rounds to 8 decimals. Recover a simple multiplier only when
  // it reproduces the charge, so those rounding differences don't affect unit prices.
  const multiplier = Math.round(total * rate / billed * 100) / 100
  const standard = multiplier > 1 && Math.abs(total / multiplier * rate - billed) <= HALF_BILLING_UNIT
    ? total / multiplier
    : billed / rate
  const factor = standard / total
  return {
    total_cost: standard,
    input_cost: row.input_cost * factor,
    output_cost: row.output_cost * factor,
    cache_creation_cost: row.cache_creation_cost * factor,
    cache_read_cost: row.cache_read_cost * factor,
    image_input_cost: (row.image_input_cost ?? 0) * factor,
    image_output_cost: (row.image_output_cost ?? 0) * factor,
  }
}

export function getWaivedTierCosts(row: AdminUsageLog | null): UsageCostBreakdown | null {
  if (!row?.service_tier_surcharge_waived || isUnpricedQualityUsage(row)) return null
  const mode = getDisplayBillingMode(row)
  if (mode && mode !== BILLING_MODE_TOKEN) return null
  if (!isFiniteNumber(row.total_cost) || row.total_cost <= 0) return null

  const costs = row.service_tier_waiver ?? estimateWaivedCosts(row)
  if (!costs || !isFiniteNumber(costs.total_cost) || costs.total_cost < 0) return null
  return costs
}

export const TOKENS_PER_MILLION = 1_000_000

interface TokenPriceFormatOptions {
  fractionDigits?: number
  withCurrencySymbol?: boolean
  emptyValue?: string
}

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}

export function calculateTokenUnitPrice(
  cost: number | null | undefined,
  tokens: number | null | undefined
): number | null {
  if (!isFiniteNumber(cost) || !isFiniteNumber(tokens) || tokens <= 0) {
    return null
  }

  return cost / tokens
}

export function calculateTokenPricePerMillion(
  cost: number | null | undefined,
  tokens: number | null | undefined
): number | null {
  const unitPrice = calculateTokenUnitPrice(cost, tokens)
  if (unitPrice == null) {
    return null
  }

  return unitPrice * TOKENS_PER_MILLION
}

export function formatTokenPricePerMillion(
  cost: number | null | undefined,
  tokens: number | null | undefined,
  options: TokenPriceFormatOptions = {}
): string {
  const pricePerMillion = calculateTokenPricePerMillion(cost, tokens)
  if (pricePerMillion == null) {
    return options.emptyValue ?? '-'
  }

  const fractionDigits = options.fractionDigits ?? 4
  const formatted = pricePerMillion.toFixed(fractionDigits)
  return options.withCurrencySymbol == false ? formatted : `$${formatted}`
}
