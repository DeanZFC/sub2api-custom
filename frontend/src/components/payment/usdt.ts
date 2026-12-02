import type { PaymentOrder } from '@/types/payment'

export type USDTOrderProgress = 'review' | 'confirming' | 'creditPending'

export function isUSDTMethod(method: string): method is 'binance_usdt' | 'binance_pay' {
  return method === 'binance_usdt' || method === 'binance_pay'
}

export function usdtOrderProgress(order: PaymentOrder | null, now = Date.now()): USDTOrderProgress | undefined {
  if (!order?.usdt || order.status === 'COMPLETED') return
  if (order.usdt.review_required) return 'review'
  if (order.usdt.deposit_detected && !order.paid_at && ['PENDING', 'CANCELLED', 'EXPIRED'].includes(order.status)) {
    return order.status === 'EXPIRED' || Date.parse(order.expires_at) <= now ? 'review' : 'confirming'
  }
  if (order.paid_at && ['PENDING', 'PAID', 'RECHARGING', 'FAILED'].includes(order.status)) return 'creditPending'
}

// CNY cents / (CNY per USDT) = USDT cents. All division uses integer arithmetic.
export function quoteUSDT(cnyAmount: number, rate: string): string | null {
  if (!Number.isFinite(cnyAmount) || cnyAmount <= 0 || cnyAmount > 1e9 || !/^\d+(\.\d{1,8})?$/.test(rate)) return null
  const [whole, fraction = ''] = rate.split('.')
  const divisor = BigInt(whole + fraction)
  if (divisor <= 0n) return null
  const cnyCents = BigInt(cnyAmount.toFixed(2).replace('.', ''))
  const numerator = cnyCents * 10n ** BigInt(fraction.length)
  const cents = (numerator + divisor - 1n) / divisor
  return `${cents / 100n}.${String(cents % 100n).padStart(2, '0')}`
}

// CNY equivalent of a quoted USDT amount, rounded to the nearest CNY cent.
export function quotedUSDTInCNY(usdt: string, rate: string): string {
  const [whole, fraction = ''] = rate.split('.')
  const scale = 10n ** BigInt(fraction.length)
  const product = BigInt(usdt.replace('.', '')) * BigInt(whole + fraction)
  const cents = (product + scale / 2n) / scale
  return `${cents / 100n}.${String(cents % 100n).padStart(2, '0')}`
}
