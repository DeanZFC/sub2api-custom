import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import BinancePaymentView from '../BinancePaymentView.vue'

const mocks = vi.hoisted(() => ({ getOrder: vi.fn(), verifyOrder: vi.fn(), cancelOrder: vi.fn() }))
vi.mock('@/api/payment', () => ({ paymentAPI: mocks }))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: { order_id: '42' } }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const makeOrder = (status = 'PENDING') => ({
  id: 42, out_trade_no: 'sub2_binance_42', status, amount: 10, payment_type: 'binance_pay',
  expires_at: new Date(Date.now() + 60_000).toISOString(),
  binance_pay: { receiver_id: '123456', exact_amount: '10.00012345' }
})
let wrapper: ReturnType<typeof mount> | undefined
const open = (orderId?: number) => {
  const view = mount(BinancePaymentView, {
    props: { orderId },
    global: { stubs: { teleport: true, RouterLink: { template: '<a><slot /></a>' } } },
  })
  wrapper = view
  return view
}
beforeEach(() => { vi.useFakeTimers(); vi.resetAllMocks(); mocks.getOrder.mockResolvedValue({ data: makeOrder() }) })
afterEach(() => { wrapper?.unmount(); wrapper = undefined; vi.useRealTimers() })

describe('Binance payment', () => {
  it('opens the chosen order in a dialog and closing stops its checks without cancelling', async () => {
    mocks.getOrder.mockResolvedValue({ data: { ...makeOrder(), id: 51, out_trade_no: 'uid_order_51' } })
    const view = open(51); await flushPromises()
    const dialog = view.get('[role="dialog"]')
    expect(mocks.getOrder).toHaveBeenCalledWith(51)
    expect(dialog.text()).toContain('uid_order_51')
    expect(dialog.get('[role="timer"]').text()).toBe('01:00')
    expect(dialog.find('img').exists()).toBe(false)
    await dialog.get('[aria-label="Close modal"]').trigger('click')
    expect(view.emitted('close')).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(mocks.verifyOrder).not.toHaveBeenCalled()
    expect(mocks.cancelOrder).not.toHaveBeenCalled()
  })
  it('ignores a late response from an order that is no longer open', async () => {
    let resolve!: (value: unknown) => void
    mocks.getOrder.mockReturnValueOnce(new Promise(r => { resolve = r }))
      .mockResolvedValueOnce({ data: { ...makeOrder(), id: 51, out_trade_no: 'uid_order_51' } })
    const view = open(42); await view.setProps({ orderId: 51 }); await flushPromises()
    resolve({ data: makeOrder('COMPLETED') }); await flushPromises()
    expect(view.emitted('settled')).toBeUndefined()
    expect(view.text()).toContain('uid_order_51')
  })
  it('reports the persisted cancellation and retires payment instructions', async () => {
    mocks.getOrder.mockResolvedValueOnce({ data: makeOrder() }).mockResolvedValueOnce({ data: makeOrder('CANCELLED') })
    mocks.cancelOrder.mockResolvedValue({ data: { message: 'cancelled' } })
    const view = open(42); await flushPromises()
    await view.findAll('button').find(b => b.text() === 'payment.usdt.cancel')!.trigger('click')
    await flushPromises()
    expect(mocks.cancelOrder).toHaveBeenCalledWith(42)
    expect(view.emitted('settled')).toEqual([[expect.objectContaining({ id: 42, status: 'CANCELLED' })]])
    expect(view.find('[data-testid="binance-exact-amount"]').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(mocks.verifyOrder).not.toHaveBeenCalled()
  })
  it('keeps payment instructions hidden after a detected transfer when reading the result fails', async () => {
    mocks.getOrder.mockResolvedValueOnce({ data: makeOrder() }).mockRejectedValueOnce(new Error('offline'))
    mocks.cancelOrder.mockResolvedValue({ data: { message: 'already_paid' } })
    const view = open(42); await flushPromises()
    await view.findAll('button').find(b => b.text() === 'payment.usdt.cancel')!.trigger('click')
    await flushPromises()
    expect(view.find('[data-testid="binance-exact-amount"]').exists()).toBe(false)
    expect(view.text()).toContain('payment.result.processingHint')
    mocks.verifyOrder.mockResolvedValue({ data: makeOrder('COMPLETED') })
    await vi.advanceTimersByTimeAsync(10_000)
    expect(view.emitted('settled')).toEqual([[expect.objectContaining({ status: 'COMPLETED' })]])
  })
  it('can retry a failed initial read from the same dialog', async () => {
    mocks.getOrder.mockRejectedValueOnce(new Error('offline'))
    const view = open(42); await flushPromises()
    await view.findAll('button').find(b => b.text() === 'common.retry')!.trigger('click')
    await flushPromises()
    expect(view.get('[data-testid="binance-exact-amount"]').text()).toContain('10.00012345')
  })
  it('keeps instructions hidden if a refresh returns stale pending data after payment', async () => {
    mocks.getOrder.mockResolvedValue({ data: makeOrder('PAID') })
    mocks.verifyOrder.mockResolvedValue({ data: makeOrder() })
    const view = open(42); await flushPromises(); await vi.advanceTimersByTimeAsync(10_000)
    expect(view.find('[data-testid="binance-exact-amount"]').exists()).toBe(false)
    expect(view.text()).toContain('payment.status.paid')
  })
  it('displays the exact eight decimals and stops polling after crediting', async () => {
    const view = open(); await flushPromises()
    expect(view.get('[data-testid="binance-exact-amount"]').text()).toContain('10.00012345')
    expect(view.text()).toContain('123456')
    expect(view.text()).toContain('USD 10.00')
    mocks.verifyOrder.mockResolvedValue({ data: makeOrder('COMPLETED') })
    await vi.advanceTimersByTimeAsync(10_000); await flushPromises()
    expect(mocks.verifyOrder).toHaveBeenCalledWith('sub2_binance_42')
    expect(view.text()).toContain('payment.binancePay.success')
    expect(view.find('[data-testid="binance-exact-amount"]').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(mocks.verifyOrder).toHaveBeenCalledTimes(1)
  })
  it('shows the locked CNY quote and preserves every digit of the transfer amount', async () => {
    const order = makeOrder()
    mocks.getOrder.mockResolvedValue({ data: {
      ...order,
      binance_pay: { ...order.binance_pay, exact_amount: '1.51012345', cny_amount: '10.00', cny_pay_amount: '9.98', rate: '6.610000' },
    } })
    const view = open(); await flushPromises()
    expect(view.get('[data-testid="binance-exact-amount"]').text()).toContain('1.51012345 USDT')
    expect(view.text()).toContain('1 USDT = 6.610000 CNY')
    expect(view.text()).toContain('USD 10.00')
    expect(view.text()).toContain('¥9.98')
    expect(view.text()).not.toContain('payment.binancePay.expectedCredit ¥10.00')
  })
  it('hides payment instructions at expiry but still checks delayed receipts', async () => {
    const order = makeOrder(); order.expires_at = new Date(Date.now() + 5000).toISOString()
    mocks.getOrder.mockResolvedValue({ data: order }); mocks.verifyOrder.mockResolvedValue({ data: order })
    const view = open(); await flushPromises(); await vi.advanceTimersByTimeAsync(10_000)
    expect(view.text()).toContain('payment.binancePay.expired')
    expect(view.find('[data-testid="binance-exact-amount"]').exists()).toBe(false)
    expect(mocks.verifyOrder).toHaveBeenCalledOnce()
  })
  it.each(['CANCELLED', 'FAILED', 'REFUNDED'])('does not invite payment for %s orders', async (status) => {
    mocks.getOrder.mockResolvedValue({ data: makeOrder(status) })
    const view = open(); await flushPromises()
    expect(view.text()).toContain(`payment.status.${status.toLowerCase()}`)
    expect(view.find('[data-testid="binance-exact-amount"]').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(30_000); expect(mocks.verifyOrder).not.toHaveBeenCalled()
  })
  it('rejects an amount that lost its identifying decimals', async () => {
    const order = makeOrder(); order.binance_pay.exact_amount = '10.00'; mocks.getOrder.mockResolvedValue({ data: order })
    const view = open(); await flushPromises()
    expect(view.find('[data-testid="binance-exact-amount"]').exists()).toBe(false)
    expect(view.text()).toContain('payment.binancePay.invalid')
  })
  it('does not start polling if the page is left before loading completes', async () => {
    let resolve!: (value: unknown) => void
    mocks.getOrder.mockReturnValue(new Promise(r => { resolve = r }))
    open(); wrapper?.unmount(); wrapper = undefined
    resolve({ data: makeOrder() }); await flushPromises(); await vi.advanceTimersByTimeAsync(30_000)
    expect(mocks.verifyOrder).not.toHaveBeenCalled()
  })
  it('retains the order and retries after a failed status check', async () => {
    mocks.verifyOrder.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ data: makeOrder('COMPLETED') })
    const view = open(); await flushPromises(); await vi.advanceTimersByTimeAsync(10_000)
    expect(view.text()).toContain('payment.binancePay.error')
    await vi.advanceTimersByTimeAsync(10_000)
    expect(view.text()).toContain('payment.binancePay.success')
  })
})
