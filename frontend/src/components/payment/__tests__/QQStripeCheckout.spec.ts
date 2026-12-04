import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import QQStripeCheckout from '../QQStripeCheckout.vue'

const mocks = vi.hoisted(() => ({ loadStripe: vi.fn(), elements: vi.fn(), create: vi.fn(), mount: vi.fn(), destroy: vi.fn(), confirm: vi.fn(), handlers: {} as Record<string, () => void> }))
vi.mock('@stripe/stripe-js/pure', () => ({ loadStripe: mocks.loadStripe }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
let wrapper: ReturnType<typeof mount> | undefined
beforeEach(() => {
  vi.resetAllMocks()
  mocks.handlers = {}
  mocks.create.mockReturnValue({ on: (event: string, handler: () => void) => { mocks.handlers[event] = handler }, mount: mocks.mount, destroy: mocks.destroy })
  mocks.elements.mockReturnValue({ create: mocks.create })
  mocks.loadStripe.mockResolvedValue({ elements: mocks.elements, confirmPayment: mocks.confirm })
  mocks.confirm.mockResolvedValue({ paymentIntent: { status: 'processing' } })
})
afterEach(() => { wrapper?.unmount(); wrapper = undefined })

describe('QQ Stripe checkout', () => {
  it('confirms the server-bound intent only after a click and leaves balance completion to the server', async () => {
    const returnUrl = 'https://site.example/payment/qq#token=scoped'
    wrapper = mount(QQStripeCheckout, { props: { clientSecret: 'pi_42_secret', publishableKey: 'pk_test', returnUrl } })
    await flushPromises()
    expect(mocks.elements).toHaveBeenCalledWith({ clientSecret: 'pi_42_secret' })
    expect(mocks.confirm).not.toHaveBeenCalled()
    mocks.handlers.ready!()
    await flushPromises()
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(mocks.confirm).toHaveBeenCalledWith({ elements: mocks.elements.mock.results[0]!.value, confirmParams: { return_url: returnUrl }, redirect: 'if_required' })
    expect(wrapper.emitted('submitted')).toEqual([[]])
    expect(wrapper.text()).not.toContain('payment.qqCheckout.completed')
    expect(wrapper.get('button').attributes('disabled')).toBeDefined()
    wrapper.unmount()
    wrapper = undefined
    expect(mocks.destroy).toHaveBeenCalledOnce()
  })

  it('does not mount a payment element after leaving the order while SDK loads', async () => {
    let finish!: (value: unknown) => void
    mocks.loadStripe.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    wrapper = mount(QQStripeCheckout, { props: { clientSecret: 'secret', publishableKey: 'pk_test', returnUrl: 'https://site.example/payment/qq#token=one' } })
    await flushPromises()
    wrapper.unmount()
    wrapper = undefined
    finish({ elements: mocks.elements })
    await flushPromises()
    expect(mocks.elements).not.toHaveBeenCalled()
  })
})
