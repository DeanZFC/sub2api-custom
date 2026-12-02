import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import USDTPaymentView from '../USDTPaymentView.vue'
const mocks = vi.hoisted(() => ({ getOrder: vi.fn(), verifyOrder: vi.fn(), cancelOrder: vi.fn(), qr: vi.fn(), copy: vi.fn() }))
vi.mock('@/api/payment', () => ({ paymentAPI: mocks }))
vi.mock('qrcode', () => ({ default: { toDataURL: mocks.qr } }))
vi.mock('vue-router', () => ({ useRoute: () => ({ query: { order_id: '42' } }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
const makeOrder = (status = 'PENDING') => ({
  id: 42, out_trade_no: 'sub2_usdt_42', status, amount: 1.5, payment_type: 'binance_usdt', expires_at: new Date(Date.now() + 60_000).toISOString(),
  usdt: { network: 'BSC', address: '0x' + 'a'.repeat(40), exact_amount: '1.52', cny_amount: '10.00', cny_pay_amount: '10.00', rate: '6.62', review_required: false }
})
let wrapper: ReturnType<typeof mount> | undefined
const open = () => { wrapper = mount(USDTPaymentView, { global: { stubs: { RouterLink: { template: '<a><slot /></a>' } } } }); return wrapper }
beforeEach(() => { vi.useFakeTimers(); vi.resetAllMocks(); mocks.getOrder.mockResolvedValue({ data: makeOrder() }); mocks.qr.mockResolvedValue('data:image/png;base64,dGVzdA=='); Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: mocks.copy } }) })
afterEach(() => { wrapper?.unmount(); wrapper = undefined; vi.useRealTimers() })
describe('USDT checkout', () => {
  it('renders CNY and exact USDT and encodes only the real address', async () => {
    const view = open(); await flushPromises(); expect(view.get('[data-testid="usdt-amount"]').text()).toContain('1.52'); expect(view.text()).toContain('¥10.00'); expect(view.text()).toContain('1 USDT = ¥6.62')
    expect(mocks.qr).toHaveBeenCalledWith(makeOrder().usdt.address, expect.any(Object)); expect(view.get('[data-testid="usdt-address"]').text()).toBe(makeOrder().usdt.address)
    await view.findAll('button').find(b => b.text() === 'payment.usdt.copy')!.trigger('click'); expect(mocks.copy).toHaveBeenCalledWith('1.52')
  })
  it('polls and stops after balance fulfillment', async () => {
    const view = open(); await flushPromises(); mocks.verifyOrder.mockResolvedValue({ data: makeOrder('COMPLETED') }); await vi.advanceTimersByTimeAsync(10_000)
    expect(mocks.verifyOrder).toHaveBeenCalledWith('sub2_usdt_42'); expect(view.find('[data-testid="usdt-qr"]').exists()).toBe(false); expect(view.text()).toContain('payment.usdt.success')
    await vi.advanceTimersByTimeAsync(30_000); expect(mocks.verifyOrder).toHaveBeenCalledOnce()
  })
  it('hides the address at the deadline and stops polling once expiry is persisted', async () => {
    const order = makeOrder(); order.expires_at = new Date(Date.now() + 5000).toISOString(); mocks.getOrder.mockResolvedValue({ data: order }); mocks.verifyOrder.mockResolvedValue({ data: order })
    const view = open(); await flushPromises(); await vi.advanceTimersByTimeAsync(10_000); expect(view.find('[data-testid="usdt-address"]').exists()).toBe(false); expect(view.text()).toContain('payment.usdt.expired'); expect(mocks.verifyOrder).toHaveBeenCalledOnce()
    mocks.verifyOrder.mockResolvedValue({ data: { ...order, status: 'EXPIRED' } })
    await vi.advanceTimersByTimeAsync(10_000)
    expect(mocks.verifyOrder).toHaveBeenCalledTimes(2)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(mocks.verifyOrder).toHaveBeenCalledTimes(2)
  })
  it('replaces confirmation with expiry at the deadline, even before the next server poll', async () => {
    const order = makeOrder()
    order.expires_at = new Date(Date.now() + 5000).toISOString()
    mocks.getOrder.mockResolvedValue({ data: { ...order, usdt: { ...order.usdt, deposit_detected: true } } })
    const view = open()
    await flushPromises()
    expect(view.text()).toContain('payment.usdt.confirming')
    await vi.advanceTimersByTimeAsync(5000)
    expect(view.text()).toContain('payment.usdt.expired')
    expect(view.text()).not.toContain('payment.usdt.confirming')
    expect(view.find('[data-testid="usdt-address"]').exists()).toBe(false)
    mocks.verifyOrder.mockResolvedValue({ data: { ...order, status: 'EXPIRED', usdt: { ...order.usdt, review_required: true } } })
    await vi.advanceTimersByTimeAsync(25_000)
    expect(view.text()).toContain('payment.usdt.expired')
    await vi.advanceTimersByTimeAsync(60_000)
    expect(mocks.verifyOrder).toHaveBeenCalledOnce()
  })
  it('blocks payment and polling during manual review', async () => {
    const order = makeOrder(); order.usdt.review_required = true; mocks.getOrder.mockResolvedValue({ data: order }); const view = open(); await flushPromises()
    expect(view.text()).toContain('payment.usdt.review'); expect(view.find('[data-testid="usdt-amount"]').exists()).toBe(false); expect(mocks.qr).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(30_000); expect(mocks.verifyOrder).not.toHaveBeenCalled()
  })
  it('keeps payment and cancellation hidden while a detected transfer confirms', async () => {
    const order = makeOrder()
    mocks.getOrder.mockResolvedValue({ data: { ...order, usdt: { ...order.usdt, deposit_detected: true } } })
    const view = open()
    await flushPromises()
    expect(view.text()).toContain('payment.usdt.confirming')
    expect(view.text()).not.toContain('payment.usdt.cancel')
    expect(view.find('[data-testid="usdt-address"]').exists()).toBe(false)
    expect(mocks.qr).not.toHaveBeenCalled()
    mocks.verifyOrder.mockResolvedValue({ data: makeOrder('COMPLETED') })
    await vi.advanceTimersByTimeAsync(30_000)
    expect(view.text()).toContain('payment.usdt.success')
  })
  it('refreshes a paid order while balance recovery runs past the checkout deadline', async () => {
    const order = { ...makeOrder('FAILED'), paid_at: new Date().toISOString(), expires_at: new Date(Date.now() - 3_600_000).toISOString() }
    mocks.getOrder.mockResolvedValue({ data: order })
    mocks.verifyOrder.mockResolvedValue({ data: makeOrder('COMPLETED') })
    const view = open()
    await flushPromises()
    expect(view.text()).toContain('payment.usdt.creditPending')
    expect(mocks.qr).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(30_000)
    expect(view.text()).toContain('payment.usdt.success')
  })
  it.each([
    ['USDT_DEPOSIT_CONFIRMING', 'payment.usdt.confirming'],
    ['USDT_REVIEW_REQUIRED', 'payment.usdt.review'],
  ])('stops showing payment instructions when cancellation returns %s', async (reason, notice) => {
    const view = open()
    await flushPromises()
    mocks.cancelOrder.mockRejectedValue({ reason })
    await view.findAll('button').find(b => b.text() === 'payment.usdt.cancel')!.trigger('click')
    await flushPromises()
    expect(view.text()).toContain(notice)
    expect(view.text()).not.toContain('payment.usdt.cancel')
    expect(view.find('[data-testid="usdt-qr"]').exists()).toBe(false)
  })
  it('allows retry after an unverified cancellation and preserves the order', async () => {
    const view = open()
    await flushPromises()
    mocks.cancelOrder.mockRejectedValue({ reason: 'USDT_VERIFICATION_UNAVAILABLE', message: 'Try again shortly' })
    await view.findAll('button').find(b => b.text() === 'payment.usdt.cancel')!.trigger('click')
    await flushPromises()
    expect(view.get('[role="alert"]').text()).toBe('Try again shortly')
    expect(view.text()).toContain('payment.usdt.cancel')
    expect(view.text()).not.toContain('payment.status.cancelled')
  })
  it('keeps the QR hidden after an already-paid cancel response and a stale pending read', async () => {
    mocks.cancelOrder.mockResolvedValue({ data: { message: 'already_paid' } })
    const view = open()
    await flushPromises()
    await view.findAll('button').find(b => b.text() === 'payment.usdt.cancel')!.trigger('click')
    await flushPromises()
    expect(view.text()).toContain('payment.usdt.confirming')
    expect(view.find('[data-testid="usdt-qr"]').exists()).toBe(false)
  })
  it('cancels via API and hides payment', async () => {
    const view = open(); await flushPromises(); mocks.getOrder.mockResolvedValue({ data: makeOrder('CANCELLED') }); mocks.cancelOrder.mockResolvedValue({ data: {} })
    await view.findAll('button').find(b => b.text() === 'payment.usdt.cancel')!.trigger('click'); await flushPromises(); expect(mocks.cancelOrder).toHaveBeenCalledWith(42); expect(view.find('[data-testid="usdt-qr"]').exists()).toBe(false)
  })
  it('rejects malformed addresses', async () => {
    const order = makeOrder(); order.usdt.address = 'invalid'; mocks.getOrder.mockResolvedValue({ data: order }); const view = open(); await flushPromises(); expect(view.text()).toContain('payment.usdt.invalid'); expect(mocks.qr).not.toHaveBeenCalled()
  })
  it('does not poll after unmount during loading', async () => {
    let resolve!: (v: unknown) => void; mocks.getOrder.mockReturnValue(new Promise(r => { resolve = r })); open(); wrapper?.unmount(); wrapper = undefined; resolve({ data: makeOrder() }); await flushPromises(); await vi.advanceTimersByTimeAsync(30_000); expect(mocks.qr).not.toHaveBeenCalled(); expect(mocks.verifyOrder).not.toHaveBeenCalled()
  })
})
