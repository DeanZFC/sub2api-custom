import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import QQPaymentView from '../QQPaymentView.vue'
import { QQCheckoutError } from '@/api/qqPayment'
import type { QQPaymentCheckout } from '@/types/payment'

const mocks = vi.hoisted(() => ({ checkout: vi.fn(), qr: vi.fn(), copy: vi.fn(), airwallexInit: vi.fn(), redirect: vi.fn(), replace: vi.fn() }))
vi.mock('@/api/qqPayment', async importOriginal => ({ ...await importOriginal<typeof import('@/api/qqPayment')>(), getQQPaymentCheckout: mocks.checkout }))
vi.mock('qrcode', () => ({ default: { toDataURL: mocks.qr } }))
vi.mock('@airwallex/components-sdk', () => ({ init: mocks.airwallexInit }))
const route = reactive({ hash: '#token=scoped-token', path: '/payment/qq', query: {} as Record<string, string> })
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ replace: mocks.replace }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ locale: { value: 'zh' }, t: (key: string, args?: Record<string, string>) => args ? [key, ...Object.values(args)].join(' ') : key }) }))

const makeOrder = (overrides: Partial<QQPaymentCheckout> = {}): QQPaymentCheckout => ({
  order_id: 42, amount: 50, pay_amount: 102, fee_rate: 2, bonus_amount: 0, currency: 'CNY', payment_type: 'wxpay',
  status: 'PENDING', expires_at: new Date(Date.now() + 60_000).toISOString(), qr_code: 'weixin://wxpay/bizpayurl?pr=order42', ...overrides,
})
let wrapper: ReturnType<typeof mount> | undefined
const open = () => {
  wrapper = mount(QQPaymentView, { global: { stubs: { QQStripeCheckout: { name: 'QQStripeCheckout', props: ['clientSecret', 'publishableKey', 'returnUrl'], emits: ['submitted'], template: '<button data-testid="stripe" @click="$emit(\'submitted\')">Stripe</button>' } } } })
  return wrapper
}
beforeEach(() => {
  vi.useFakeTimers()
  vi.resetAllMocks()
  localStorage.clear()
  sessionStorage.clear()
  route.hash = '#token=scoped-token'
  route.query = {}
  mocks.checkout.mockResolvedValue(makeOrder())
  mocks.qr.mockResolvedValue('data:image/png;base64,dGVzdA==')
  mocks.airwallexInit.mockResolvedValue({ payments: { redirectToCheckout: mocks.redirect } })
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: mocks.copy } })
})
afterEach(() => { wrapper?.unmount(); wrapper = undefined; vi.useRealTimers() })

describe('anonymous QQ checkout', () => {
  it('opens only the fragment token order without login, persisted secrets or editable account fields', async () => {
    route.query = { order_id: '999', user_id: '88', amount: '1', client_secret: 'untrusted' }
    const view = open()
    await flushPromises()
    expect(mocks.checkout).toHaveBeenCalledWith('scoped-token', expect.any(AbortSignal))
    expect(view.get('[data-testid="pay-amount"]').text()).toBe('102.00 CNY')
    expect(view.text()).toContain('50.00 USD')
    expect(mocks.qr).toHaveBeenCalledWith(makeOrder().qr_code, expect.any(Object))
    expect(view.find('input, select').exists()).toBe(false)
    expect(view.find('a[href*="login"]').exists()).toBe(false)
    expect(localStorage.length).toBe(0)
    expect(sessionStorage.length).toBe(0)
    expect(view.text()).not.toContain('untrusted')
    expect(view.text()).not.toContain('999')
  })

  it('rejects a missing fragment even if a query token or order id is supplied', async () => {
    route.hash = ''
    route.query = { token: 'query-secret', order_id: '42' }
    const view = open()
    await flushPromises()
    expect(mocks.checkout).not.toHaveBeenCalled()
    expect(view.get('[role="alert"]').text()).toBe('payment.qqCheckout.missing')
  })

  it('removes Stripe callback secrets from history and still resolves only the scoped token', async () => {
    route.query = { payment_intent: 'pi_other', payment_intent_client_secret: 'redirect-secret', redirect_status: 'succeeded' }
    const view = open()
    await flushPromises()
    expect(mocks.replace).toHaveBeenCalledWith({ path: '/payment/qq', hash: '#token=scoped-token' })
    expect(mocks.checkout).toHaveBeenCalledWith('scoped-token', expect.any(AbortSignal))
    expect(view.get('[data-testid="order-status"]').text()).toBe('payment.qqCheckout.pending')
    expect(view.text()).not.toContain('redirect-secret')
  })

  it('shows an invalid token message without leaking errors or redirecting to login', async () => {
    mocks.checkout.mockRejectedValue(new QQCheckoutError(401, 'INVALID_QQ_CHECKOUT_TOKEN'))
    const view = open()
    await flushPromises()
    expect(view.get('[role="alert"]').text()).toBe('payment.qqCheckout.invalid')
    expect(view.find('button').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(mocks.checkout).toHaveBeenCalledOnce()
  })

  it('polls the same token and removes all payment materials when the recharge completes', async () => {
    const view = open()
    await flushPromises()
    mocks.checkout.mockResolvedValue(makeOrder({ status: 'COMPLETED', qr_code: undefined }))
    await vi.advanceTimersByTimeAsync(10_000)
    expect(mocks.checkout).toHaveBeenLastCalledWith('scoped-token', expect.any(AbortSignal))
    expect(view.get('[data-testid="order-status"]').text()).toBe('payment.qqCheckout.completed')
    expect(view.find('[data-testid="payment-qr"]').exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(mocks.checkout).toHaveBeenCalledTimes(2)
  })

  it.each(['CANCELLED', 'EXPIRED', 'FAILED', 'REFUNDED'] as const)('never exposes stale payment details for %s orders', async status => {
    mocks.checkout.mockResolvedValue(makeOrder({ status, pay_url: 'https://pay.example/order42' }))
    const view = open()
    await flushPromises()
    expect(view.find('[data-testid="pay-link"]').exists()).toBe(false)
    expect(view.find('[data-testid="payment-qr"]').exists()).toBe(false)
    expect(mocks.qr).not.toHaveBeenCalled()
  })

  it('hides payment details locally as soon as the payment deadline passes', async () => {
    mocks.checkout.mockResolvedValue(makeOrder({ expires_at: new Date(Date.now() + 5000).toISOString(), pay_url: 'https://pay.example/order42' }))
    const view = open()
    await flushPromises()
    expect(view.find('[data-testid="pay-link"]').exists()).toBe(true)
    await vi.advanceTimersByTimeAsync(5000)
    expect(view.find('[data-testid="pay-link"]').exists()).toBe(false)
    expect(view.find('[data-testid="payment-qr"]').exists()).toBe(false)
    expect(view.get('[data-testid="order-status"]').text()).toBe('payment.qqCheckout.expired')
  })

  it('renders the fixed USDT network, address and exact amount and stops payment after a detected deposit', async () => {
    const usdt = { network: 'BSC', address: '0x' + 'a'.repeat(40), exact_amount: '15.39', cny_amount: '100.00', cny_pay_amount: '102.00', rate: '6.62', review_required: false }
    const value = makeOrder({ payment_type: 'binance_usdt', pay_amount: 15.39, currency: 'USDT', qr_code: undefined, usdt, pay_url: '/payment/usdt?order_id=42' })
    mocks.checkout.mockResolvedValue(value)
    const view = open()
    await flushPromises()
    expect(view.get('[data-testid="usdt-amount"]').text()).toBe('15.39 USDT')
    expect(view.get('[data-testid="usdt-address"]').text()).toBe(usdt.address)
    expect(view.text()).toContain('BNB Smart Chain (BEP20)')
    expect(mocks.qr).toHaveBeenCalledWith(usdt.address, expect.any(Object))
    expect(view.find('[data-testid="pay-link"]').exists()).toBe(false)
    await view.findAll('button').find(button => button.text() === 'payment.usdt.copyAddress')!.trigger('click')
    expect(mocks.copy).toHaveBeenCalledWith(usdt.address)
    mocks.checkout.mockResolvedValue({ ...value, usdt: { ...usdt, deposit_detected: true } })
    await vi.advanceTimersByTimeAsync(10_000)
    expect(view.find('[data-testid="usdt-address"]').exists()).toBe(false)
    mocks.checkout.mockResolvedValue(value)
    await vi.advanceTimersByTimeAsync(10_000)
    expect(view.find('[data-testid="usdt-address"]').exists()).toBe(false)
    expect(view.get('[data-testid="order-status"]').text()).toBe('payment.usdt.confirming')
  })

  it('does not allow a late response for an old token to replace the newly opened order', async () => {
    let resolveFirst!: (value: QQPaymentCheckout) => void
    mocks.checkout.mockReturnValueOnce(new Promise<QQPaymentCheckout>(resolve => { resolveFirst = resolve }))
    const view = open()
    const signal = mocks.checkout.mock.calls[0]![1] as AbortSignal
    route.hash = '#token=next-token'
    mocks.checkout.mockResolvedValue(makeOrder({ order_id: 55, amount: 5 }))
    await flushPromises()
    expect(signal.aborted).toBe(true)
    resolveFirst(makeOrder())
    await flushPromises()
    expect(view.text()).toContain('#55')
    expect(view.text()).not.toContain('#42')
  })

  it('binds Stripe only to server-supplied credentials and waits for server-confirmed credit', async () => {
    mocks.checkout.mockResolvedValue(makeOrder({ qr_code: undefined, payment_type: 'stripe', client_secret: 'server-secret', stripe_publishable_key: 'pk_test' }))
    route.query = { client_secret: 'untrusted', order_id: '123' }
    const view = open()
    await flushPromises()
    const stripe = view.findComponent({ name: 'QQStripeCheckout' })
    expect(stripe.props()).toMatchObject({ clientSecret: 'server-secret', publishableKey: 'pk_test', returnUrl: expect.stringContaining('/payment/qq#token=scoped-token') })
    await view.get('[data-testid="stripe"]').trigger('click')
    await flushPromises()
    expect(view.get('[data-testid="order-status"]').text()).toBe('payment.qqCheckout.confirming')
    expect(view.find('[data-testid="stripe"]').exists()).toBe(false)
  })

  it('starts Airwallex only on explicit payment click and returns to the scoped order', async () => {
    mocks.checkout.mockResolvedValue(makeOrder({ qr_code: undefined, payment_type: 'airwallex', client_secret: 'awx-secret', intent_id: 'int_42', payment_env: 'demo', country_code: 'CN' }))
    const view = open()
    await flushPromises()
    expect(mocks.airwallexInit).not.toHaveBeenCalled()
    await view.findAll('button').find(button => button.text() === 'payment.qqCheckout.openPayment')!.trigger('click')
    await flushPromises()
    expect(mocks.redirect).toHaveBeenCalledWith(expect.objectContaining({ intent_id: 'int_42', client_secret: 'awx-secret', successUrl: expect.stringContaining('/payment/qq#token=scoped-token') }))
  })

  it('does not render executable payment URLs', async () => {
    mocks.checkout.mockResolvedValue(makeOrder({ qr_code: undefined, pay_url: 'javascript:alert(1)' }))
    const view = open()
    await flushPromises()
    expect(view.find('[data-testid="pay-link"]').exists()).toBe(false)
    expect(view.text()).toContain('payment.qqCheckout.unavailable')
  })
})
