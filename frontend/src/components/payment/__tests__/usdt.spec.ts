import { describe, expect, it } from 'vitest'
import { quoteUSDT, usdtOrderProgress } from '../usdt'
import type { PaymentOrder } from '@/types/payment'
describe('CNY to USDT ceiling', () => {
  it.each([[10, '1.52'], [6.62, '1.00'], [13.24, '2.00'], [0.01, '0.01'], [1, '0.16'], [100, '15.11']])('converts ¥%s exactly', (amount, expected) => expect(quoteUSDT(Number(amount), '6.62')).toBe(expected))
  it('preserves a fraction before the ceiling', () => expect(quoteUSDT(1, '0.99999999')).toBe('1.01'))
  it.each(['0', '-1', 'NaN', '1e2', '0.123456789'])('rejects invalid rate %s', rate => expect(quoteUSDT(10, rate)).toBeNull())
})

describe('USDT confirmation deadline', () => {
  const deadline = Date.parse('2026-12-02T03:15:00Z')
  const order: PaymentOrder = {
    id: 1, user_id: 1, amount: 10, pay_amount: 1.52, fee_rate: 0,
    payment_type: 'binance_usdt', out_trade_no: 'usdt-1', status: 'PENDING',
    order_type: 'balance', created_at: '2026-12-02T03:00:00Z', expires_at: new Date(deadline).toISOString(), refund_amount: 0,
    usdt: { network: 'BSC', address: 'receiver', exact_amount: '1.52', cny_amount: '10.00', cny_pay_amount: '10.00', rate: '6.62', review_required: false, deposit_detected: true }
  }
  it('requires review as soon as an unconfirmed transfer reaches the deadline', () => {
    expect(usdtOrderProgress(order, deadline - 1)).toBe('confirming')
    expect(usdtOrderProgress(order, deadline)).toBe('review')
    expect(usdtOrderProgress({ ...order, status: 'EXPIRED' }, deadline - 1)).toBe('review')
  })
  it('keeps recovery available for a payment confirmed before the deadline', () => {
    expect(usdtOrderProgress({ ...order, status: 'FAILED', paid_at: new Date(deadline - 1).toISOString() }, deadline + 60_000)).toBe('creditPending')
  })
})
