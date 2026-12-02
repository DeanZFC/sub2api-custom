import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import UserOrdersView from '../UserOrdersView.vue'
import Select from '@/components/common/Select.vue'
import Pagination from '@/components/common/Pagination.vue'

const api = vi.hoisted(() => ({ getMyOrders: vi.fn(), getRefundEligibleProviders: vi.fn() }))
vi.mock('@/api/payment', () => ({ paymentAPI: api }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showError: vi.fn() }) }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))
enableAutoUnmount(afterEach)

beforeEach(() => {
  vi.clearAllMocks()
  api.getMyOrders.mockResolvedValue({ data: { items: [], total: 100 } })
  api.getRefundEligibleProviders.mockResolvedValue({ data: { provider_instance_ids: [] } })
})

async function openOrders() {
  const wrapper = mount(UserOrdersView, {
    global: { stubs: {
      AppLayout: { template: '<div><slot /></div>' },
      RouterLink: RouterLinkStub, BaseDialog: true, Icon: true, Pagination: true, teleport: true
    } }
  })
  await flushPromises()
  wrapper.getComponent(Pagination).vm.$emit('update:page', 4)
  await flushPromises()
  return wrapper
}

describe('order status filtering', () => {
  it('loads the first page with the selected status', async () => {
    const wrapper = await openOrders()
    const select = wrapper.getComponent(Select)
    await select.get('button').trigger('click')
    await select.findAll('[role="option"]').find(option => option.text() === 'payment.status.pending')!.trigger('click')
    await flushPromises()
    expect(api.getMyOrders).toHaveBeenLastCalledWith({ page: 1, page_size: 20, status: 'PENDING' })
    expect(wrapper.getComponent(Pagination).props('page')).toBe(1)
    expect(api.getMyOrders).toHaveBeenCalledTimes(3)
  })

  it('keeps the current page on manual refresh', async () => {
    const wrapper = await openOrders()
    await wrapper.get('[title="common.refresh"]').trigger('click')
    await flushPromises()
    expect(api.getMyOrders).toHaveBeenLastCalledWith({ page: 4, page_size: 20, status: undefined })
  })
  it('shows exact chain amounts, deposit progress and links to the saved order in each state', async () => {
    const base = { amount: 10, pay_amount: 10, fee_rate: 0, currency: 'USDT', payment_type: 'binance_usdt', created_at: '2026-01-11T12:00:00Z', usdt: { exact_amount: '10.00' } }
    api.getMyOrders.mockResolvedValue({ data: { items: [
      { ...base, id: 73, out_trade_no: 'pending', status: 'PENDING' },
      { ...base, id: 74, out_trade_no: 'confirming', status: 'PENDING', usdt: { ...base.usdt, deposit_detected: true } },
      { ...base, id: 75, out_trade_no: 'review', status: 'EXPIRED', usdt: { ...base.usdt, review_required: true } },
      { ...base, id: 76, out_trade_no: 'crediting', status: 'FAILED', paid_at: '2026-01-11T12:05:00Z' },
      { ...base, id: 77, out_trade_no: 'completed', status: 'COMPLETED' },
      { ...base, id: 78, out_trade_no: 'cancelled', status: 'CANCELLED' },
      { ...base, id: 90, out_trade_no: 'alipay', status: 'PENDING', payment_type: 'alipay', currency: 'CNY', usdt: undefined }
    ], total: 7 } })
    const wrapper = await openOrders()
    expect(wrapper.findAllComponents(RouterLinkStub).map(link => link.props('to'))).toEqual(
      [73, 74, 75, 76, 77, 78].map(id => ({ path: '/payment/usdt', query: { order_id: String(id) } }))
    )
    expect(wrapper.text()).toContain('10.00 USDT')
    expect(wrapper.text()).toContain('$10.00')
    for (const progress of ['confirming', 'review', 'creditPending']) {
      expect(wrapper.text()).toContain('payment.usdt.orderStatus.' + progress)
    }
    expect(wrapper.text()).toContain('payment.status.completed')
    expect(wrapper.text()).toContain('payment.status.cancelled')
    expect(wrapper.findAll('button').filter(b => b.text().includes('payment.orders.cancel'))).toHaveLength(1)
  })
})
