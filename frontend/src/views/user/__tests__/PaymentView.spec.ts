import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import PaymentView from '../PaymentView.vue'
import { PAYMENT_RECOVERY_STORAGE_KEY } from '@/components/payment/paymentFlow'
import { formatPaymentAmount } from '@/components/payment/currency'
import AmountInput from '@/components/payment/AmountInput.vue'
import PaymentMethodSelector from '@/components/payment/PaymentMethodSelector.vue'
import USDTPaymentDialog from '@/components/payment/USDTPaymentDialog.vue'
import RechargeCouponPicker from '@/components/payment/RechargeCouponPicker.vue'
import SubscriptionPlanCard from '@/components/payment/SubscriptionPlanCard.vue'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import type { CheckoutInfoResponse, MethodLimit, SubscriptionPlan } from '@/types/payment'

const routeState = vi.hoisted(() => ({
  path: '/purchase',
  query: {} as Record<string, unknown>,
}))

const routerReplace = vi.hoisted(() => vi.fn())
const routerPush = vi.hoisted(() => vi.fn())
const routerResolve = vi.hoisted(() => vi.fn(() => ({ href: '/payment/stripe?mock=1' })))
const createOrder = vi.hoisted(() => vi.fn())
const refreshUser = vi.hoisted(() => vi.fn())
const fetchActiveSubscriptions = vi.hoisted(() => vi.fn().mockResolvedValue(undefined))
const showError = vi.hoisted(() => vi.fn())
const showInfo = vi.hoisted(() => vi.fn())
const showWarning = vi.hoisted(() => vi.fn())
const getCheckoutInfo = vi.hoisted(() => vi.fn())
const getUSDTRate = vi.hoisted(() => vi.fn())
const bridgeInvoke = vi.hoisted(() => vi.fn())
const translate = vi.hoisted(() => vi.fn((key: string) => key))
// Public settings live in a reactive holder so tests can flip feature flags after mount
// and exercise the watchers that react to them.
const appStoreState = vi.hoisted(() => ({
  setPublicSettings: (_value: Record<string, unknown> | undefined) => {},
}))

vi.mock('vue-router', async () => {
  const actual = await vi.importActual<typeof import('vue-router')>('vue-router')
  return {
    ...actual,
    useRoute: () => routeState,
    useRouter: () => ({
      replace: routerReplace,
      push: routerPush,
      resolve: routerResolve,
    }),
  }
})

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: translate,
    }),
  }
})

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: {
      username: 'demo-user',
      balance: 0,
    },
    refreshUser,
  }),
}))

vi.mock('@/stores/payment', () => ({
  usePaymentStore: () => ({
    createOrder,
  }),
}))

vi.mock('@/stores/subscriptions', () => ({
  useSubscriptionStore: () => ({
    activeSubscriptions: [],
    fetchActiveSubscriptions,
  }),
}))

vi.mock('@/stores', async () => {
  const { reactive } = await import('vue')
  const state = reactive({ cachedPublicSettings: undefined as Record<string, unknown> | undefined })
  appStoreState.setPublicSettings = (value) => {
    state.cachedPublicSettings = value
  }
  return {
    useAppStore: () => ({
      showError,
      showInfo,
      showWarning,
      get cachedPublicSettings() {
        return state.cachedPublicSettings
      },
    }),
  }
})

vi.mock('@/api/payment', () => ({
  paymentAPI: {
    getCheckoutInfo,
    getUSDTRate,
  },
}))

vi.mock('@/utils/device', () => ({
  isMobileDevice: () => true,
}))

function checkoutInfoFixture(overrides: Partial<CheckoutInfoResponse> = {}) {
  const wxpayMethod: MethodLimit = {
    daily_limit: 0,
    daily_used: 0,
    daily_remaining: 0,
    single_min: 0,
    single_max: 0,
    fee_rate: 0,
    available: true,
  }
  const data: CheckoutInfoResponse = {
    methods: {
      wxpay: wxpayMethod,
    },
    global_min: 0,
    global_max: 0,
    plans: [],
    balance_disabled: false,
    balance_recharge_multiplier: 1,
    subscription_usd_to_cny_rate: 0,
    recharge_fee_rate: 0,
    help_text: '',
    help_image_url: '',
    stripe_publishable_key: '',
  }

  return {
    data: { ...data, ...overrides },
  }
}

function checkoutInfoWithPlansFixture(options: {
  checkout?: Partial<CheckoutInfoResponse>
  method?: Partial<MethodLimit>
  plan?: Partial<SubscriptionPlan>
} = {}) {
  const base = checkoutInfoFixture(options.checkout).data
  const plan: SubscriptionPlan = {
    id: 7,
    group_id: 3,
    name: 'Starter',
    description: '',
    price: 128,
    original_price: 0,
    validity_days: 30,
    validity_unit: 'day',
    rate_multiplier: 1,
    daily_limit_usd: null,
    weekly_limit_usd: null,
    monthly_limit_usd: null,
    features: [],
    group_platform: 'openai',
    sort_order: 1,
    for_sale: true,
    group_name: 'OpenAI',
    ...options.plan,
  }

  return {
    data: {
      ...base,
      methods: {
        ...base.methods,
        wxpay: {
          ...base.methods.wxpay,
          ...options.method,
        },
      },
      plans: [plan],
    },
  }
}

function jsapiOrderFixture(resumeToken: string) {
  return {
    order_id: 123,
    amount: 88,
    pay_amount: 88,
    fee_rate: 0,
    expires_at: '2099-01-01T00:10:00.000Z',
    payment_type: 'wxpay',
    out_trade_no: 'sub2_jsapi_123',
    result_type: 'jsapi_ready' as const,
    resume_token: resumeToken,
    jsapi: {
      appId: 'wx123',
      timeStamp: '1712345678',
      nonceStr: 'nonce',
      package: 'prepay_id=wx123',
      signType: 'RSA',
      paySign: 'signed',
    },
  }
}

function oauthOrderFixture() {
  return {
    order_id: 456,
    amount: 128,
    pay_amount: 128,
    fee_rate: 0,
    expires_at: '2099-01-01T00:10:00.000Z',
    payment_type: 'wxpay',
    result_type: 'oauth_required' as const,
    oauth: {
      authorize_url: '/api/v1/auth/oauth/wechat/payment/start?payment_type=wxpay&redirect=%2Fpurchase%3Ffrom%3Dwechat',
      appid: 'wx123',
      scope: 'snsapi_base',
      redirect_url: '/auth/wechat/payment/callback',
    },
  }
}

async function mountSubscriptionConfirm(options: Parameters<typeof checkoutInfoWithPlansFixture>[0] = {}) {
  vi.useRealTimers()
  routeState.path = '/purchase'
  routeState.query = {
    tab: 'subscription',
    group: '3',
  }
  routerReplace.mockReset().mockResolvedValue(undefined)
  routerPush.mockReset().mockResolvedValue(undefined)
  routerResolve.mockClear()
  createOrder.mockReset()
  refreshUser.mockReset()
  fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
  showError.mockReset()
  showInfo.mockReset()
  showWarning.mockReset()
  getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoWithPlansFixture(options))
  bridgeInvoke.mockReset()
  window.localStorage.clear()
  ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined

  const wrapper = shallowMount(PaymentView, {
    global: {
      stubs: {
        AppLayout: {
          template: '<div><slot /></div>',
        },
        Teleport: true,
        Transition: false,
      },
    },
  })
  await flushPromises()
  await flushPromises()
  return wrapper
}

async function mountSubscriptionPlanList(planCount: number) {
  vi.useRealTimers()
  routeState.path = '/purchase'
  routeState.query = { tab: 'subscription' }
  routerReplace.mockReset().mockResolvedValue(undefined)
  routerPush.mockReset().mockResolvedValue(undefined)
  routerResolve.mockClear()
  createOrder.mockReset()
  refreshUser.mockReset()
  fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
  showError.mockReset()
  showInfo.mockReset()
  showWarning.mockReset()
  const basePlan = checkoutInfoWithPlansFixture().data.plans[0]
  const plans = Array.from({ length: planCount }, (_, index) => ({
    ...basePlan,
    id: index + 1,
    name: `Plan ${index + 1}`,
  }))
  getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture({ plans }))
  bridgeInvoke.mockReset()
  window.localStorage.clear()
  ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined

  const wrapper = shallowMount(PaymentView, {
    global: {
      stubs: {
        AppLayout: {
          template: '<div><slot /></div>',
        },
        Teleport: true,
        Transition: false,
      },
    },
  })
  await flushPromises()
  await flushPromises()
  return wrapper
}

describe('PaymentView help text', () => {
  beforeEach(() => {
    vi.useRealTimers()
    routeState.path = '/purchase'
    routeState.query = {}
    createOrder.mockReset()
    window.localStorage.clear()
  })

  async function mountHelp(help_text: string, help_image_url = '') {
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture({ help_text, help_image_url }))
    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          BaseDialog: false,
          Teleport: true,
          Transition: true,
        },
      },
    })
    await flushPromises()
    return wrapper
  }

  it('renders headings, emphasis, links, and lists in payment help without starting checkout', async () => {
    const wrapper = await mountHelp('## Recharge help\n\n**Read first**\n\n- [Contact support](https://example.com/help)')
    const help = wrapper.get('.markdown-body')
    expect(help.get('h2').text()).toBe('Recharge help')
    expect(help.get('strong').text()).toBe('Read first')
    expect(help.get('li a').attributes('href')).toBe('https://example.com/help')
    expect(createOrder).not.toHaveBeenCalled()
  })

  it('removes scripts, event handlers, and unsafe URLs from rendered help', async () => {
    const wrapper = await mountHelp([
      '<script>alert(1)</script>',
      '<img src="https://example.com/help.png" onerror="alert(1)">',
      '[Unsafe](javascript:alert%281%29)',
      '[Support](https://example.com/help)',
    ].join('\n\n'))
    const help = wrapper.get('.markdown-body')
    expect(help.find('script').exists()).toBe(false)
    expect(help.get('img').attributes('onerror')).toBeUndefined()
    expect(help.findAll('a').map(link => link.attributes('href'))).toEqual([undefined, 'https://example.com/help'])
  })

  it('keeps plain-text soft line breaks and the separate help image preview', async () => {
    const wrapper = await mountHelp('First line\nSecond line', 'https://example.com/help.png')
    const help = wrapper.get('.markdown-body')
    expect(help.get('p').text()).toBe('First line\nSecond line')
    expect(help.find('br').exists()).toBe(false)
    await wrapper.get('img').trigger('click')
    expect(wrapper.findAll('img')).toHaveLength(2)
    expect(wrapper.get('[role="dialog"] img').attributes('src')).toBe('https://example.com/help.png')
    await wrapper.get('.modal-close').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  })

  it('keeps image-only help without an empty Markdown container', async () => {
    const wrapper = await mountHelp('', 'https://example.com/help.png')
    expect(wrapper.find('.markdown-body').exists()).toBe(false)
    expect(wrapper.get('img').attributes('src')).toBe('https://example.com/help.png')
  })
})

describe('PaymentView subscription plan grid', () => {
  it.each([3, 4, 6])('keeps %i plans on the existing mobile/tablet/desktop grid', async (planCount) => {
    const wrapper = await mountSubscriptionPlanList(planCount)
    const cards = wrapper.findAllComponents(SubscriptionPlanCard)

    expect(cards).toHaveLength(planCount)
    expect([...(cards[0].element.parentElement?.classList ?? [])]).toEqual(expect.arrayContaining([
      'grid',
      'grid-cols-1',
      'sm:grid-cols-2',
      'lg:grid-cols-3',
    ]))
  })
})

describe('PaymentView deferred USDT quote', () => {
  function rateFixture(rate = '6.610000') {
    return { data: { rate, source: 'binance_p2p_buy', quoted_at: new Date().toISOString(), expires_at: new Date(Date.now() + 60_000).toISOString() } }
  }
  async function mountUSDTRecharge(checkout: Partial<CheckoutInfoResponse> = {}) {
    routeState.path = '/purchase'
    routeState.query = {}
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture({
      balance_recharge_multiplier: 0.14,
      methods: { binance_usdt: { ...checkoutInfoFixture().data.methods.wxpay, currency: 'CNY' } },
      usdt_options: [{ provider_id: 7, provider_name: 'USDT', network: 'BSC', name: 'BNB Smart Chain (BEP20)', deposit_dust: '0.01', rate: '6.62' }],
      ...checkout,
    }))
    const wrapper = shallowMount(PaymentView, {
      global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, Teleport: true, Transition: false } },
    })
    await flushPromises()
    wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10)
    await flushPromises()
    return wrapper
  }

  it('keeps quotes hidden and reserves only after confirmation, submitting the CNY face value', async () => {
    getUSDTRate.mockReset().mockResolvedValue(rateFixture())
    createOrder.mockReset().mockRejectedValue(new Error('stop before redirect'))
    const wrapper = await mountUSDTRecharge()
    const input = wrapper.getComponent(AmountInput)
    expect(input.props()).toMatchObject({ multiplier: 0.14, currency: 'CNY', denominationSymbol: '¥' })
    expect(wrapper.find('[data-testid="usdt-preview"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="usdt-quote"]').findAll('dd')).toHaveLength(0)
    expect(wrapper.text()).not.toContain('6.610000')
    expect(wrapper.text()).not.toContain('$1.40')
    expect(createOrder).not.toHaveBeenCalled()
    expect(wrapper.findComponent(RechargeCouponPicker).exists()).toBe(false)
    const submit = wrapper.findAll('button').find(button => button.text().includes('payment.createOrder'))!
    expect(submit.text()).not.toContain('USDT')
    await submit.trigger('click')
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({ payment_type: 'binance_usdt', order_type: 'balance', amount: 10, usdt_rate: '6.610000' }))
    wrapper.unmount()
  })

  it('applies CNY channel limits with discounts and fees without revealing an unreserved quote', async () => {
    getUSDTRate.mockReset().mockResolvedValue(rateFixture())
    const wrapper = await mountUSDTRecharge({
      methods: { binance_usdt: { ...checkoutInfoFixture().data.methods.wxpay, currency: 'CNY', single_max: 10 } },
      recharge_bonus_mode: 'discount',
      recharge_bonus_tiers: [{ min_amount: 10, bonus_percent: 10 }],
      recharge_fee_rate: 5,
    })
    expect(wrapper.get('[data-testid="usdt-quote"]').findAll('dd')).toHaveLength(0)
    const submit = wrapper.findAll('button').find(button => button.text().includes('payment.createOrder'))!
    expect(submit.attributes('disabled')).toBeUndefined()
    wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 20)
    await flushPromises()
    expect(submit.attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it.each(['binance_usdt', 'wxpay'])('enforces configured recharge bounds for %s before discounts', async (method) => {
    getUSDTRate.mockReset().mockResolvedValue(rateFixture())
    createOrder.mockReset()
    const wrapper = await mountUSDTRecharge({
      min_amount: 10,
      max_amount: 20,
      methods: { [method]: { ...checkoutInfoFixture().data.methods.wxpay, currency: 'CNY' } },
      usdt_options: [{ provider_id: 7, provider_name: 'USDT', network: 'BSC', name: 'BNB Smart Chain (BEP20)', deposit_dust: '0.01', rate: '6.62' }],
      recharge_bonus_mode: 'discount',
      recharge_bonus_tiers: [{ min_amount: 10, bonus_percent: 10 }],
    })
    const input = wrapper.getComponent(AmountInput)
    expect(input.props()).toMatchObject({ min: 10, max: 20, multiplier: 0.14 })
    const submit = wrapper.findAll('button').find(button => button.text().includes('payment.createOrder'))!
    for (const amount of [9, 21]) {
      input.vm.$emit('update:modelValue', amount)
      await flushPromises()
      expect(submit.attributes('disabled')).toBeDefined()
      await submit.trigger('click')
      expect(createOrder).not.toHaveBeenCalled()
    }
    for (const amount of [10, 20]) {
      input.vm.$emit('update:modelValue', amount)
      await flushPromises()
      expect(submit.attributes('disabled')).toBeUndefined()
    }
    wrapper.unmount()
  })

  it('keeps an exact seven-cent fee when converting the CNY total', async () => {
    getUSDTRate.mockReset().mockResolvedValue(rateFixture('1.000000'))
    const wrapper = await mountUSDTRecharge({ recharge_fee_rate: 0.7, usdt_options: [{ provider_id: 7, provider_name: 'USDT', network: 'BSC', name: 'BSC', deposit_dust: '10.065', rate: '1' }] })
    expect(wrapper.findAll('button').find(b => b.text().includes('payment.createOrder'))!.attributes('disabled')).toBeUndefined()
    expect(wrapper.find('[data-testid="usdt-preview"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('keeps payment disabled until a failed rate request is retried successfully', async () => {
    getUSDTRate.mockReset().mockRejectedValueOnce(new Error('unavailable')).mockResolvedValueOnce(rateFixture('7.000000'))
    const wrapper = await mountUSDTRecharge()
    const submit = wrapper.findAll('button').find(button => button.text().includes('payment.createOrder'))!
    expect(submit.attributes('disabled')).toBeDefined()
    expect(submit.text()).not.toContain('10.00')
    expect(wrapper.text()).toContain('payment.usdt.rateUnavailable')
    await wrapper.get('[data-testid="usdt-quote"] button').trigger('click')
    await flushPromises()
    expect(submit.text()).not.toContain('USDT')
    expect(submit.attributes('disabled')).toBeUndefined()
    wrapper.unmount()
  })

  it('refreshes a changed rate and waits for another confirmation', async () => {
    getUSDTRate.mockReset().mockResolvedValueOnce(rateFixture()).mockResolvedValueOnce(rateFixture('7.000000'))
    createOrder.mockReset().mockRejectedValueOnce({ reason: 'USDT_RATE_CHANGED' })
    const wrapper = await mountUSDTRecharge()
    const submit = wrapper.findAll('button').find(button => button.text().includes('payment.createOrder'))!
    await submit.trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledTimes(1)
    expect(submit.text()).not.toContain('USDT')
    expect(showError).toHaveBeenCalledWith('payment.usdt.rateChanged')
    wrapper.unmount()
  })

  it('blocks new USDT payment when a refreshed rate is abnormal', async () => {
    getUSDTRate.mockReset().mockResolvedValueOnce(rateFixture()).mockRejectedValue({ reason: 'USDT_RATE_ABNORMAL' })
    createOrder.mockReset().mockRejectedValueOnce({ reason: 'USDT_RATE_ABNORMAL' })
    const wrapper = await mountUSDTRecharge()
    const submit = wrapper.findAll('button').find(button => button.text().includes('payment.createOrder'))!
    await submit.trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledTimes(1)
    expect(showError).toHaveBeenCalledWith('payment.errors.USDT_RATE_ABNORMAL')
    expect(submit.attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('refreshes the rate used for validation without displaying an unreserved quote', async () => {
    vi.useFakeTimers()
    try {
      getUSDTRate.mockReset().mockImplementationOnce(async () => rateFixture())
        .mockImplementationOnce(async () => rateFixture('7.000000'))
      const wrapper = await mountUSDTRecharge()
      await vi.advanceTimersByTimeAsync(60_000)
      await flushPromises()
      expect(wrapper.get('[data-testid="usdt-quote"]').text()).toContain('payment.usdt.allocateOnConfirm')
      expect(wrapper.find('[data-testid="usdt-preview"]').exists()).toBe(false)
      wrapper.unmount()
      await vi.advanceTimersByTimeAsync(60_000)
      expect(getUSDTRate).toHaveBeenCalledTimes(2)
    } finally {
      vi.useRealTimers()
    }
  })

  it('uses the selected payment method currency in both locale templates', async () => {
    translate.mockClear()
    routeState.path = '/purchase'
    routeState.query = {}
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture({
      balance_recharge_multiplier: 0.5,
      methods: {
        stripe: {
          ...checkoutInfoFixture().data.methods.wxpay,
          currency: 'USD',
        },
      },
    }))

    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10)
    await flushPromises()

    expect(translate).toHaveBeenCalledWith('payment.rechargeRatePreview', {
      currency: 'USD',
      usd: '0.50',
    })
    expect(en.payment.rechargeRatePreview).toBe('Current rate: 1 {currency} = {usd} USD')
    expect(zh.payment.rechargeRatePreview).toBe('当前倍率：1 {currency} = {usd} USD')
  })
})

describe('PaymentView subscription confirmation amounts', () => {
  it('shows converted CNY pay amount using the subscription rate, not the balance multiplier', async () => {
    const wrapper = await mountSubscriptionConfirm({
      checkout: {
        balance_recharge_multiplier: 0.14,
        subscription_usd_to_cny_rate: 7.15,
      },
      method: {
        currency: 'CNY',
      },
      plan: {
        price: 9.99,
        original_price: 12.99,
      },
    })

    const text = wrapper.text()
    const convertedPrice = formatPaymentAmount(71.43, 'CNY')
    const convertedOriginalPrice = formatPaymentAmount(92.88, 'CNY')

    expect(text).toContain(convertedPrice)
    expect(text).toContain(convertedOriginalPrice)
    expect(text).not.toContain(formatPaymentAmount(9.99, 'CNY'))
    // 换算必须使用订阅汇率（×7.15），而不是余额倍率（÷0.14 = 71.36）
    expect(text).not.toContain(formatPaymentAmount(71.36, 'CNY'))
    expect(wrapper.findAll('button').some(button => button.text().includes(convertedPrice))).toBe(true)
  })

  it('keeps plan price when the subscription rate is not configured or payment currency is not CNY', async () => {
    // opt-in 回归锁：即使余额倍率已配置，未配置订阅汇率时 CNY 订阅仍按 price 直付
    const cnyWrapper = await mountSubscriptionConfirm({
      checkout: {
        balance_recharge_multiplier: 0.14,
        subscription_usd_to_cny_rate: 0,
      },
      method: {
        currency: 'CNY',
      },
      plan: {
        price: 7.99,
      },
    })

    expect(cnyWrapper.text()).toContain(formatPaymentAmount(7.99, 'CNY'))
    expect(cnyWrapper.text()).not.toContain(formatPaymentAmount(57.07, 'CNY'))
    expect(cnyWrapper.text()).not.toContain(formatPaymentAmount(57.13, 'CNY'))

    const usdWrapper = await mountSubscriptionConfirm({
      checkout: {
        subscription_usd_to_cny_rate: 7.15,
      },
      method: {
        currency: 'USD',
      },
      plan: {
        price: 7.99,
        original_price: 9.99,
      },
    })

    expect(usdWrapper.text()).toContain(formatPaymentAmount(7.99, 'USD'))
    expect(usdWrapper.text()).toContain(formatPaymentAmount(9.99, 'USD'))
  })

  it('adds fee rate after CNY rate conversion to match backend pay_amount', async () => {
    const wrapper = await mountSubscriptionConfirm({
      checkout: {
        subscription_usd_to_cny_rate: 7.15,
        recharge_fee_rate: 2.5,
      },
      method: {
        currency: 'CNY',
      },
      plan: {
        price: 9.99,
      },
    })

    const text = wrapper.text()
    const convertedPrice = formatPaymentAmount(71.43, 'CNY')
    const fee = formatPaymentAmount(1.79, 'CNY')
    const total = formatPaymentAmount(73.22, 'CNY')

    expect(text).toContain(convertedPrice)
    expect(text).toContain(fee)
    expect(text).toContain(total)
    expect(wrapper.findAll('button').some(button => button.text().includes(total))).toBe(true)
  })
})

describe('PaymentView payment recovery', () => {
  beforeEach(() => {
    vi.useRealTimers()
    routeState.path = '/purchase'
    routeState.query = {}
    routerReplace.mockReset().mockResolvedValue(undefined)
    routerPush.mockReset().mockResolvedValue(undefined)
    routerResolve.mockClear()
    createOrder.mockReset()
    refreshUser.mockReset()
    fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
    showError.mockReset()
    showInfo.mockReset()
    showWarning.mockReset()
    bridgeInvoke.mockReset()
    window.localStorage.clear()
    ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined
  })

  it('reopens a saved UID order on the recharge page and refreshes the balance when it completes', async () => {
    refreshUser.mockResolvedValue(undefined)
    getCheckoutInfo.mockResolvedValue(checkoutInfoFixture({
      methods: { binance_pay: { ...checkoutInfoFixture().data.methods.wxpay, currency: 'USDT' } },
    }))
    window.localStorage.setItem(PAYMENT_RECOVERY_STORAGE_KEY, JSON.stringify({
      orderId: 88, amount: 10, qrCode: '', expiresAt: '2099-01-01T00:10:00Z', paymentType: 'binance_pay',
      payUrl: '/payment/binance?order_id=88', clientSecret: '', payAmount: 1.52000024, orderType: 'balance',
      paymentMode: 'popup', resumeToken: '', createdAt: Date.now(),
    }))
    const wrapper = shallowMount(PaymentView, {
      global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, Teleport: true, Transition: false } },
    })
    await flushPromises()
    const dialog = wrapper.getComponent(USDTPaymentDialog)
    expect(dialog.props()).toMatchObject({ orderId: 88, paymentType: 'binance_pay' })
    expect(wrapper.findComponent(AmountInput).exists()).toBe(false)
    dialog.vm.$emit('close')
    await flushPromises()
    expect(wrapper.findComponent(USDTPaymentDialog).exists()).toBe(false)
    await wrapper.findAll('button').find(b => b.text().includes('payment.usdt.openOrder'))!.trigger('click')
    wrapper.getComponent(USDTPaymentDialog).vm.$emit('settled', { id: 88, status: 'COMPLETED', order_type: 'balance' })
    await flushPromises()
    expect(refreshUser).toHaveBeenCalledOnce()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
    expect(wrapper.findComponent(USDTPaymentDialog).exists()).toBe(true)
    expect(routerPush).not.toHaveBeenCalled()
    expect(createOrder).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('restores a custom EasyPay method as the selected payment method', async () => {
    getCheckoutInfo.mockResolvedValue(checkoutInfoFixture({
      methods: {
        wxpay: checkoutInfoFixture().data.methods.wxpay,
        ldc: {
          daily_limit: 0,
          daily_used: 0,
          daily_remaining: 0,
          single_min: 0,
          single_max: 0,
          fee_rate: 0,
          available: true,
          display_name: 'LDC Pay',
        },
      },
    }))
    window.localStorage.setItem(PAYMENT_RECOVERY_STORAGE_KEY, JSON.stringify({
      orderId: 888,
      amount: 66,
      qrCode: 'ldc-qr',
      expiresAt: '2099-01-01T00:10:00.000Z',
      paymentType: 'ldc',
      payUrl: 'https://pay.example.com/ldc',
      outTradeNo: 'sub2_ldc_888',
      clientSecret: '',
      intentId: '',
      currency: '',
      countryCode: '',
      paymentEnv: '',
      payAmount: 66,
      orderType: 'balance',
      paymentMode: 'popup',
      resumeToken: '',
      createdAt: Date.now(),
    }))

    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          AppLayout: {
            template: '<div><slot /></div>',
          },
          PaymentStatusPanel: {
            template: '<button data-test="payment-done" @click="$emit(\'done\')" />',
          },
          PaymentMethodSelector: {
            props: ['selected'],
            template: '<div data-test="method-selector">{{ selected }}</div>',
          },
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()
    await wrapper.find('[data-test="payment-done"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-test="method-selector"]').text()).toBe('ldc')
  })
})

describe('PaymentView WeChat JSAPI flow', () => {
  beforeEach(() => {
    routeState.path = '/purchase'
    routeState.query = {
      wechat_resume: '1',
      wechat_resume_token: 'resume-token-123',
    }
    routerReplace.mockReset().mockResolvedValue(undefined)
    routerPush.mockReset().mockResolvedValue(undefined)
    routerResolve.mockClear()
    createOrder.mockReset()
    refreshUser.mockReset()
    fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
    showError.mockReset()
    showInfo.mockReset()
    showWarning.mockReset()
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture())
    bridgeInvoke.mockReset()
    window.localStorage.clear()
    ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = {
      invoke: bridgeInvoke,
    }
  })

  it('resets payment state and redirects to /payment/result after JSAPI reports success', async () => {
    createOrder.mockResolvedValue(jsapiOrderFixture('resume-token-123'))
    bridgeInvoke.mockImplementation((_action, _payload, callback) => {
      callback({ err_msg: 'get_brand_wcpay_request:ok' })
    })

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(routerReplace).toHaveBeenCalledWith({ path: '/purchase', query: {} })
    expect(routerPush).toHaveBeenCalledWith({
      path: '/payment/result',
      query: {
        order_id: '123',
        out_trade_no: 'sub2_jsapi_123',
        resume_token: 'resume-token-123',
      },
    })
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
  })

  it('resets payment state when JSAPI reports cancellation', async () => {
    createOrder.mockResolvedValue(jsapiOrderFixture('resume-token-cancel'))
    bridgeInvoke.mockImplementation((_action, _payload, callback) => {
      callback({ err_msg: 'get_brand_wcpay_request:cancel' })
    })

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(showInfo).toHaveBeenCalledWith('payment.qr.cancelled')
    expect(routerPush).not.toHaveBeenCalled()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
  })

  it('clears stale recovery state when JSAPI never becomes available', async () => {
    vi.useFakeTimers()
    createOrder.mockResolvedValue(jsapiOrderFixture('resume-token-missing-bridge'))
    ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined

    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })

    await flushPromises()
    await vi.advanceTimersByTimeAsync(4000)
    await flushPromises()
    await flushPromises()

    expect(showError).toHaveBeenCalledWith(
      'payment.errors.wechatJsapiUnavailable payment.errors.wechatOpenInWeChatHint',
    )
    expect(routerPush).not.toHaveBeenCalled()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
    expect(wrapper.html()).not.toContain('payment-status-panel-stub')
  })

  it('clears a stale recovery snapshot before handling wechat resume callback params', async () => {
    createOrder.mockRejectedValueOnce(new Error('resume failed'))
    window.localStorage.setItem(PAYMENT_RECOVERY_STORAGE_KEY, JSON.stringify({
      orderId: 999,
      amount: 66,
      qrCode: 'stale-qr',
      expiresAt: '2099-01-01T00:10:00.000Z',
      paymentType: 'alipay',
      payUrl: 'https://pay.example.com/stale',
      outTradeNo: 'stale-out-trade-no',
      clientSecret: '',
      intentId: '',
      currency: '',
      countryCode: '',
      paymentEnv: '',
      payAmount: 66,
      orderType: 'balance',
      paymentMode: 'popup',
      resumeToken: '',
      createdAt: Date.UTC(2099, 0, 1, 0, 0, 0),
    }))

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({
      wechat_resume_token: 'resume-token-123',
    }))
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
  })

  it('keeps subscription resume context for token-only WeChat callbacks', async () => {
    routeState.query = {
      wechat_resume: '1',
      wechat_resume_token: 'resume-subscription-7',
      payment_type: 'wxpay_direct',
      order_type: 'subscription',
      plan_id: '7',
    }
    getCheckoutInfo.mockResolvedValue(checkoutInfoWithPlansFixture())
    createOrder.mockResolvedValue(oauthOrderFixture())

    const originalLocation = window.location
    const locationState = {
      href: 'http://localhost/purchase',
      origin: 'http://localhost',
    }
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: locationState,
    })

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(routerReplace).toHaveBeenCalledWith({ path: '/purchase', query: {} })
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({
      payment_type: 'wxpay',
      order_type: 'subscription',
      plan_id: 7,
      wechat_resume_token: 'resume-subscription-7',
    }))
    expect(locationState.href).toContain('/api/v1/auth/oauth/wechat/payment/start?')
    expect(new URL(locationState.href, 'http://localhost').searchParams.get('redirect')).toBe(
      '/purchase?from=wechat&payment_type=wxpay&order_type=subscription&plan_id=7',
    )

    Object.defineProperty(window, 'location', {
      configurable: true,
      value: originalLocation,
    })
  })

  it('falls back to QR flow when mobile WeChat payment is unavailable', async () => {
    routeState.query = {
      wechat_resume: '1',
      wechat_resume_token: 'resume-token-h5',
      payment_type: 'wxpay_direct',
    }
    createOrder
      .mockRejectedValueOnce({ reason: 'WECHAT_H5_NOT_AUTHORIZED' })
      .mockResolvedValueOnce({
        order_id: 778,
        amount: 88,
        pay_amount: 88,
        fee_rate: 0,
        expires_at: '2099-01-01T00:10:00.000Z',
        payment_type: 'wxpay',
        qr_code: 'weixin://wxpay/bizpayurl?pr=fallback-native',
        out_trade_no: 'sub2_qr_778',
      })

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(createOrder).toHaveBeenNthCalledWith(1, expect.objectContaining({
      payment_type: 'wxpay',
      is_mobile: true,
      wechat_resume_token: 'resume-token-h5',
    }))
    expect(createOrder).toHaveBeenNthCalledWith(2, expect.objectContaining({
      payment_type: 'wxpay',
      is_mobile: false,
      payment_source: 'hosted_redirect',
    }))
    expect(showWarning).toHaveBeenCalledWith('payment.errors.mobilePaymentFallbackToQr')
    expect(showError).not.toHaveBeenCalled()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toContain('weixin://wxpay/bizpayurl?pr=fallback-native')
  })
})

describe('PaymentView subscription feature flag', () => {
  afterEach(() => {
    appStoreState.setPublicSettings(undefined)
  })

  function tabLabels(wrapper: Awaited<ReturnType<typeof mountSubscriptionPlanList>>) {
    return wrapper
      .findAll('button')
      .map((button) => button.text())
      .filter((text) => text === 'payment.tabTopUp' || text === 'payment.tabSubscribe')
  }

  it('keeps the top-up / subscribe switcher when subscription_enabled is absent (opt-out default)', async () => {
    const wrapper = await mountSubscriptionPlanList(2)

    expect(tabLabels(wrapper)).toEqual(['payment.tabTopUp', 'payment.tabSubscribe'])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(2)
  })

  it('drops the subscribe tab, hides the switcher and ignores ?tab=subscription when subscriptions are disabled', async () => {
    appStoreState.setPublicSettings({ subscription_enabled: false })
    const wrapper = await mountSubscriptionPlanList(2)

    expect(tabLabels(wrapper)).toEqual([])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(0)
    expect(wrapper.text()).toContain('payment.rechargeAccount')
  })

  it('shows an unavailable notice instead of a doomed top-up form when balance recharge is disabled too', async () => {
    appStoreState.setPublicSettings({ subscription_enabled: false })
    const wrapper = await mountSubscriptionConfirm({ checkout: { balance_disabled: true } })

    expect(tabLabels(wrapper)).toEqual([])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(0)
    expect(wrapper.text()).not.toContain('payment.confirmSubscription')
    expect(wrapper.text()).not.toContain('payment.rechargeAccount')
    expect(wrapper.text()).toContain('payment.billingUnavailable')
    wrapper.unmount()
  })

  it('falls back from the subscribe tab to top-up when the flag flips off after mount', async () => {
    const wrapper = await mountSubscriptionPlanList(2)
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(2)

    appStoreState.setPublicSettings({ subscription_enabled: false })
    await flushPromises()

    expect(tabLabels(wrapper)).toEqual([])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(0)
    expect(wrapper.text()).toContain('payment.rechargeAccount')
    wrapper.unmount()
  })

  it('enters the subscribe tab when a subscription-only site turns subscriptions back on', async () => {
    appStoreState.setPublicSettings({ subscription_enabled: false })
    const wrapper = await mountSubscriptionConfirm({ checkout: { balance_disabled: true } })
    expect(wrapper.text()).toContain('payment.billingUnavailable')

    appStoreState.setPublicSettings({ subscription_enabled: true })
    await flushPromises()

    expect(wrapper.text()).not.toContain('payment.billingUnavailable')
    expect(wrapper.text()).not.toContain('payment.rechargeAccount')
    expect(wrapper.findAllComponents(SubscriptionPlanCard).length).toBeGreaterThan(0)
    wrapper.unmount()
  })
})

describe('PaymentView recharge coupons', () => {
 it('waits for a valid quote and submits the owned coupon with original input amount', async () => {
  vi.useRealTimers();routeState.path='/purchase';routeState.query={};window.localStorage.clear()
  appStoreState.setPublicSettings(undefined)
  getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture())
  createOrder.mockReset().mockRejectedValue(new Error('test stops before provider redirect'))
  const w=shallowMount(PaymentView,{global:{stubs:{AppLayout:{template:'<div><slot /></div>'},Teleport:true,Transition:false}}});await flushPromises()
  w.getComponent(AmountInput).vm.$emit('update:modelValue',100);await flushPromises()
  const picker=w.getComponent(RechargeCouponPicker)
  picker.vm.$emit('change',42,null,true);await flushPromises()
  const submit=w.findAll('button').find(b=>b.text().includes('payment.createOrder'))!
  expect(submit.attributes()).toHaveProperty('disabled')
  picker.vm.$emit('change',42,null,false);await flushPromises();expect(submit.attributes()).toHaveProperty('disabled')
  picker.vm.$emit('change',42,{coupon_id:42,pay_base:90,pay_amount:90,credited:100,bonus_amount:10,coupon_bonus:0,discount_amount:10,fee_rate:0},false);await flushPromises()
  expect(submit.attributes('disabled')).toBeUndefined()
  await submit.trigger('click');await flushPromises()
  expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({coupon_id:42,amount:100,order_type:'balance'}));w.unmount()
 })
})

describe('CNY on-chain USDT recharge', () => {
  beforeEach(() => {
    routeState.path = '/purchase'
    routeState.query = {}
    getUSDTRate.mockReset().mockResolvedValue({ data: { rate: '6.610000', source: 'binance_p2p_buy', quoted_at: new Date().toISOString(), expires_at: new Date(Date.now() + 60_000).toISOString() } })
    window.localStorage.clear()
    routerPush.mockClear()
  })
  function chainCheckout() {
    return checkoutInfoFixture({
      methods: { binance_usdt: { ...checkoutInfoFixture().data.methods.wxpay, currency: 'CNY' } },
      balance_recharge_multiplier: 0.15,
      usdt_options: [{ provider_id: 7, provider_name: 'USDT', network: 'BSC', name: 'BNB Smart Chain (BEP20)', deposit_dust: '0.01', rate: '6.62' }],
    })
  }
  it('keeps amount in CNY and sends the chosen channel, never a client USDT amount', async () => {
    getCheckoutInfo.mockResolvedValue(chainCheckout())
    createOrder.mockResolvedValue({ order_id: 92, amount: 10, pay_amount: 1.51, currency: 'USDT', expires_at: '2099-01-01T00:10:00Z' })
    const wrapper = shallowMount(PaymentView, { global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, Teleport: true, Transition: false } } })
    await flushPromises(); wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10); await flushPromises()
    expect(wrapper.getComponent(AmountInput).props('currency')).toBe('CNY')
    expect(wrapper.find('[data-testid="usdt-preview"]').exists()).toBe(false)
    expect(wrapper.findComponent(RechargeCouponPicker).exists()).toBe(false)
    const submit = wrapper.findAll('button').find(b => b.text().includes('payment.createOrder'))!
    await submit.trigger('click'); await flushPromises()
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({ amount: 10, payment_type: 'binance_usdt', usdt_provider_id: 7, usdt_network: 'BSC', usdt_rate: '6.610000' }))
    expect(wrapper.getComponent(USDTPaymentDialog).props()).toMatchObject({ paymentType: 'binance_usdt', orderId: 92 })
    expect(wrapper.getComponent(AmountInput).props('modelValue')).toBe(10)
    expect(routerPush).not.toHaveBeenCalled()
    wrapper.unmount()
  })
  it('offers one USDT method and uses the selected chain with the live rate instead of the cached option rate', async () => {
    const checkout = chainCheckout()
    checkout.data.methods.binance_pay = { ...checkout.data.methods.binance_usdt, currency: 'USDT' }
    checkout.data.usdt_options!.push({ provider_id: 7, provider_name: 'USDT', network: 'TRX', name: 'TRON (TRC20)', deposit_dust: '2', rate: '1' })
    getCheckoutInfo.mockResolvedValue(checkout)
    createOrder.mockReset().mockRejectedValue(new Error('stop before order creation'))
    const wrapper = shallowMount(PaymentView, { global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, Teleport: true, Transition: false } } })
    await flushPromises()
    expect(wrapper.getComponent(PaymentMethodSelector).props('methods').map((method: { type: string }) => method.type)).toEqual(['binance_usdt'])
    expect(wrapper.get('#usdt-network').findAll('option').map(option => option.attributes('value'))).toEqual(['7:BSC', '7:TRX'])
    wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10)
    await flushPromises()
    const submit = wrapper.findAll('button').find(button => button.text().includes('payment.createOrder'))!
    expect(submit.attributes('disabled')).toBeUndefined()
    await wrapper.get('#usdt-network').setValue('7:TRX')
    expect(wrapper.find('[data-testid="usdt-preview"]').exists()).toBe(false)
    expect(submit.attributes('disabled')).toBeDefined()
    wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 20)
    await flushPromises()
    expect(wrapper.find('[data-testid="usdt-preview"]').exists()).toBe(false)
    expect(submit.attributes('disabled')).toBeUndefined()
    await submit.trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({ amount: 20, payment_type: 'binance_usdt', usdt_provider_id: 7, usdt_network: 'TRX', usdt_rate: '6.610000' }))
    wrapper.unmount()
  })
  it('excludes both USDT methods from subscription purchases', async () => {
    const checkout = checkoutInfoWithPlansFixture()
    checkout.data.methods.binance_pay = { ...checkout.data.methods.wxpay, currency: 'USDT' }
    checkout.data.methods.binance_usdt = { ...checkout.data.methods.wxpay, currency: 'CNY' }
    const wrapper = await mountSubscriptionConfirm({ checkout: checkout.data })
    expect(wrapper.getComponent(PaymentMethodSelector).props('methods').map((method: { type: string }) => method.type)).toEqual(['wxpay'])
    wrapper.unmount()
  })
  it('explains an amount reservation conflict without changing the chosen amount', async () => {
    getCheckoutInfo.mockResolvedValue(chainCheckout()); createOrder.mockRejectedValue({ reason: 'USDT_AMOUNT_OCCUPIED' })
    const wrapper = shallowMount(PaymentView, { global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, Teleport: true, Transition: false } } })
    await flushPromises(); wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10); await flushPromises()
    await wrapper.findAll('button').find(b => b.text().includes('payment.createOrder'))!.trigger('click'); await flushPromises()
    expect(wrapper.text()).toContain('payment.usdt.errors.USDT_AMOUNT_OCCUPIED'); expect(wrapper.find('[data-testid="usdt-preview"]').exists()).toBe(false); wrapper.unmount()
  })
  it('opens the existing order returned by the server even if the new quote differs', async () => {
    getCheckoutInfo.mockResolvedValue(chainCheckout())
    createOrder.mockResolvedValue({ order_id: 24, amount: 60, pay_amount: 9.25, currency: 'USDT', reused_order: true, expires_at: '2099-01-01T00:10:00Z' })
    const wrapper = shallowMount(PaymentView, { global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, Teleport: true, Transition: false } } })
    await flushPromises()
    wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10)
    await flushPromises()
    await wrapper.findAll('button').find(b => b.text().includes('payment.createOrder'))!.trigger('click')
    await flushPromises()
    expect(wrapper.getComponent(USDTPaymentDialog).props()).toMatchObject({ paymentType: 'binance_usdt', orderId: 24 })
    expect(routerPush).not.toHaveBeenCalled()
    expect(showInfo).toHaveBeenCalledWith('payment.usdt.resumedOrder')
    wrapper.unmount()
  })
})
