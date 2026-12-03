import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import USDTPaymentView from '../USDTPaymentView.vue'
const mocks = vi.hoisted(() => ({ getOrder: vi.fn(), verifyOrder: vi.fn(), cancelOrder: vi.fn(), qr: vi.fn(), copy: vi.fn() }))
vi.mock('@/api/payment', () => ({ paymentAPI: mocks }))
vi.mock('qrcode', () => ({ default: { toDataURL: mocks.qr } }))
const query = reactive({ order_id: '42' })
vi.mock('vue-router', () => ({ useRoute: () => ({ query }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string, args?: Record<string, string>) => args ? [key, ...Object.values(args)].join(' ') : key }) }))
const makeOrder = (status = 'PENDING') => ({
  id: 42, out_trade_no: 'sub2_usdt_42', status, amount: 1.5, payment_type: 'binance_usdt', expires_at: new Date(Date.now() + 60_000).toISOString(),
  usdt: { network: 'BSC', address: '0x' + 'a'.repeat(40), exact_amount: '1.52', cny_amount: '10.00', cny_pay_amount: '10.00', rate: '6.62', review_required: false }
})
let wrapper: ReturnType<typeof mount> | undefined
const open = (orderId?: number) => {
  wrapper = mount(USDTPaymentView, {
    props: { orderId },
    global: { stubs: { teleport: true, RouterLink: { template: '<a><slot /></a>' } } },
  })
  return wrapper
}
beforeEach(() => { vi.useFakeTimers(); vi.resetAllMocks(); mocks.getOrder.mockResolvedValue({ data: makeOrder() }); mocks.qr.mockResolvedValue('data:image/png;base64,dGVzdA=='); Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: mocks.copy } }) })
afterEach(() => { wrapper?.unmount(); wrapper = undefined; query.order_id = '42'; vi.useRealTimers() })
describe('USDT checkout', () => {
  it('opens the given order in a modal and closes without cancelling it', async () => {
    const order = { ...makeOrder(), id: 58 }
    mocks.getOrder.mockResolvedValue({ data: order })
    const view = open(order.id)
    await flushPromises()
    const dialog = view.get('[role="dialog"][aria-modal="true"]')
    expect(mocks.getOrder).toHaveBeenCalledWith(58)
    expect(dialog.get('[role="timer"]').text()).toBe('01:00')
    expect(dialog.text()).toContain('BNB Smart Chain / BSC (BEP20)')
    expect(dialog.text()).toContain('payment.usdt.expectedCredit 1.50')
    expect(dialog.text()).toContain(order.out_trade_no)
    await dialog.findAll('button').find(b => b.text() === 'payment.usdt.copyAddress')!.trigger('click')
    expect(mocks.copy).toHaveBeenCalledWith(order.usdt.address)
    await dialog.findAll('button').find(b => b.text() === 'common.close')!.trigger('click')
    expect(view.emitted('close')).toEqual([[]])
    expect(view.emitted('settled')).toBeUndefined()
    expect(mocks.cancelOrder).not.toHaveBeenCalled()
  })
  it('shows the original reserved amount without a zero-discount breakdown', async () => {
    const order = { ...makeOrder(), usdt: { ...makeOrder().usdt, base_amount: '1.52', discount_amount: '0.00' } }
    mocks.getOrder.mockResolvedValue({ data: order })
    const view = open(order.id)
    await flushPromises()
    expect(view.get('[data-testid="usdt-amount"]').text()).toBe('1.52 USDT')
    expect(view.find('[data-testid="usdt-discount"]').exists()).toBe(false)
    await view.findAll('button').find(b => b.text() === 'payment.usdt.copy')!.trigger('click')
    expect(mocks.copy).toHaveBeenCalledWith('1.52')
  })
  it('shows and copies the reserved discounted amount, with the original account credit', async () => {
    const order = { ...makeOrder(), usdt: { ...makeOrder().usdt, exact_amount: '1.51', base_amount: '1.52', discount_amount: '0.01' } }
    mocks.getOrder.mockResolvedValue({ data: order })
    const view = open(order.id)
    await flushPromises()
    expect(view.get('[data-testid="usdt-amount"]').text()).toBe('1.51 USDT')
    expect(view.get('[data-testid="usdt-discount"]').text()).toContain('1.52 USDT')
    expect(view.get('[data-testid="usdt-discount"]').text()).toContain('−0.01 USDT')
    expect(view.text()).toContain('payment.usdt.expectedCredit 1.50')
    expect(view.text()).toContain('1 USDT = ¥6.62')
    expect(view.text()).toContain('¥10.00')
    await view.findAll('button').find(b => b.text() === 'payment.usdt.copy')!.trigger('click')
    expect(mocks.copy).toHaveBeenCalledWith('1.51')
  })
  it('shows the selected network and retries the same order when the initial request fails', async () => {
    const order = makeOrder()
    order.usdt = { ...order.usdt, network: 'TRX', address: 'T' + 'a'.repeat(33) }
    mocks.getOrder.mockRejectedValueOnce(new Error('offline')).mockResolvedValue({ data: order })
    const view = open(order.id)
    await flushPromises()
    await view.findAll('button').find(b => b.text() === 'common.retry')!.trigger('click')
    await flushPromises()
    expect(mocks.getOrder.mock.calls).toEqual([[42], [42]])
    expect(view.text()).toContain('TRON (TRC20)')
    expect(view.text()).not.toContain('BEP20')
    expect(mocks.qr).toHaveBeenCalledWith(order.usdt.address, expect.any(Object))
  })
  it('keeps payment instructions hidden when an acknowledged cancellation is followed by a stale read', async () => {
    const order = makeOrder()
    mocks.cancelOrder.mockResolvedValue({ data: { message: 'cancelled' } })
    const view = open(order.id)
    await flushPromises()
    await view.findAll('button').find(b => b.text() === 'payment.usdt.cancel')!.trigger('click')
    await flushPromises()
    expect(view.find('[data-testid="usdt-address"]').exists()).toBe(false)
    expect(view.emitted('settled')).toEqual([[expect.objectContaining({ id: 42, status: 'CANCELLED' })]])
  })
  it('loads a changed route order and ignores the late response to the old order', async () => {
    let resolveFirst!: (v: unknown) => void
    const current = { ...makeOrder(), id: 55, out_trade_no: 'sub2_usdt_55' }
    mocks.getOrder.mockReturnValueOnce(new Promise(r => { resolveFirst = r }))
    mocks.getOrder.mockResolvedValue({ data: current })
    const view = open()
    query.order_id = '55'
    await flushPromises()
    resolveFirst({ data: makeOrder('COMPLETED') })
    await flushPromises()
    expect(mocks.getOrder.mock.calls).toEqual([[42], [55]])
    expect(view.text()).toContain(current.out_trade_no)
    expect(view.get('[data-testid="usdt-address"]').text()).toBe(current.usdt.address)
    expect(view.emitted('settled')).toBeUndefined()
  })
  it.each(['review', 'paid'])('keeps the QR hidden on a stale pending refresh after %s', async (evidence) => {
    const order = makeOrder()
    const first = evidence === 'review'
      ? { ...order, usdt: { ...order.usdt, review_required: true } }
      : { ...order, status: 'PAID', paid_at: new Date().toISOString() }
    mocks.getOrder.mockResolvedValue({ data: first })
    mocks.verifyOrder.mockResolvedValue({ data: order })
    const view = open(order.id)
    await flushPromises()
    await view.findAll('button').find(b => b.text() === 'payment.usdt.check')!.trigger('click')
    await flushPromises()
    expect(mocks.verifyOrder).toHaveBeenCalledWith(order.out_trade_no)
    expect(mocks.qr).not.toHaveBeenCalled()
    expect(view.find('[data-testid="usdt-address"]').exists()).toBe(false)
    expect(view.text()).toContain(evidence === 'review' ? 'payment.usdt.review' : 'payment.usdt.creditPending')
  })
  it('can refresh a persisted expired order after manual fulfillment', async () => {
    mocks.getOrder.mockResolvedValue({ data: makeOrder('EXPIRED') })
    const completed = makeOrder('COMPLETED')
    mocks.verifyOrder.mockResolvedValue({ data: completed })
    const view = open(completed.id)
    await flushPromises()
    await view.findAll('button').find(b => b.text() === 'payment.usdt.check')!.trigger('click')
    await flushPromises()
    expect(view.text()).toContain('payment.usdt.success')
    expect(view.emitted('settled')).toEqual([
      [expect.objectContaining({ status: 'EXPIRED' })],
      [expect.objectContaining({ status: 'COMPLETED' })],
    ])
  })
  it('renders CNY and exact USDT and encodes only the real address', async () => {
    const view = open(); await flushPromises(); expect(view.get('[data-testid="usdt-amount"]').text()).toContain('1.52'); expect(view.text()).toContain('¥10.00'); expect(view.text()).toContain('1 USDT = ¥6.62')
    expect(mocks.qr).toHaveBeenCalledWith(makeOrder().usdt.address, expect.any(Object)); expect(view.get('[data-testid="usdt-address"]').text()).toBe(makeOrder().usdt.address)
    await view.findAll('button').find(b => b.text() === 'payment.usdt.copy')!.trigger('click'); expect(mocks.copy).toHaveBeenCalledWith('1.52')
  })
  it('polls and stops after balance fulfillment', async () => {
    const view = open(); await flushPromises(); mocks.verifyOrder.mockResolvedValue({ data: makeOrder('COMPLETED') }); await vi.advanceTimersByTimeAsync(10_000)
    expect(view.emitted('settled')).toEqual([[expect.objectContaining({ id: 42, status: 'COMPLETED' })]])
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
