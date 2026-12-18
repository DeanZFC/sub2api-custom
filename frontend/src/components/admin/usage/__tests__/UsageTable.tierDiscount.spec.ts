import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import zh from '@/i18n/locales/zh'
import en from '@/i18n/locales/en'
import type { AdminUsageLog } from '@/types'
import UsageTable from '../UsageTable.vue'

vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))
enableAutoUnmount(afterEach)

const standard = {
  tier: 'priority' as const, total_cost: 0.2783788,
  input_cost: 0.12032, output_cost: 0.01744, cache_read_cost: 0.1406188,
  cache_creation_cost: 0, image_input_cost: 0, image_output_cost: 0,
}

async function openCost(overrides: Partial<AdminUsageLog> = {}, admin = false) {
  const row = {
    request_id: 'free-tier', model: 'gpt-6.2-astra', billing_mode: 'token',
    service_tier: 'priority', service_tier_surcharge_waived: true, service_tier_waiver: standard,
    input_tokens: 15040, output_tokens: 436, cache_read_tokens: 351547, cache_creation_tokens: 0,
    input_cost: 0.24064, output_cost: 0.03488, cache_read_cost: 0.2812376, cache_creation_cost: 0,
    total_cost: 0.5567576, rate_multiplier: 0.14, actual_cost: 0.03897303,
    ...overrides,
  } as AdminUsageLog
  const wrapper = mount(UsageTable, {
    props: { data: [row], columns: [{ key: 'cost', label: 'Cost' }], showAccountBilling: admin },
    global: {
      plugins: [createI18n({ legacy: false, locale: admin ? 'en' : 'zh', messages: { zh, en } })],
      stubs: { Teleport: true, Icon: true },
    },
  })
  await wrapper.get('button[aria-expanded]').trigger('mouseenter')
  return wrapper.get('[data-testid="cost-details-tooltip"]')
}

describe('service tier discounts in usage details', () => {
  it('shows the waived subtotal before the user rate without a separate discount row', async () => {
    const panel = await openCost()
    expect(panel.findAll('del').map(el => el.text())).toEqual(['$16.0000', '$80.0000'])
    const text = panel.text()
    expect(text).toContain('输入费用$0.12032000输出费用$0.01744000')
    expect(text).toContain('$8.0000 / 1M Token')
    expect(text).toContain('$40.0000 / 1M Token')
    expect(text).toContain('缓存读取费用$0.14061880')
    expect(text).toContain('服务档位Fast倍率0.14x原始$0.27837880用户扣费$0.03897303')
    expect(text).not.toMatch(/减免|估算|账号计费|\$0\.55675760/)
  })

  it('uses the saved Ultra Fast costs even if only some items were discounted', async () => {
    const panel = await openCost({
      service_tier: 'ultrafast', service_tier_waiver: { ...standard, tier: 'ultrafast' },
      input_cost: 0.36096, output_cost: 0.01744, total_cost: 0.6596376, account_rate_multiplier: 0.5,
    }, true)
    expect(panel.findAll('del').map(el => el.text())).toEqual(['$24.0000'])
    expect(panel.text()).toContain('$8.0000 / 1M tokens')
    expect(panel.text()).toContain('Original$0.27837880User billed$0.03897303')
    expect(panel.text()).not.toContain('discount')
    expect(panel.text()).toContain('Account billed$0.32981880')
  })

  it('uses the saved subtotal for mixed turns even at a zero user rate', async () => {
    const panel = await openCost({ service_tier: 'ultrafast', rate_multiplier: 0, actual_cost: 0 })
    expect(panel.text()).toContain('原始$0.27837880用户扣费$0.00000000')
  })

  it('labels estimates on older Fast rows and accounts for eight-digit settlement rounding', async () => {
    const panel = await openCost({ service_tier: 'fast', service_tier_waiver: undefined })
    expect(panel.text()).toContain('原始$0.27837880用户扣费$0.03897303')
    expect(panel.text()).not.toContain('减免')
    expect(panel.text()).toContain('估算')
  })

  it('keeps the trigger clickable when both prices cannot fit next to it', async () => {
    vi.stubGlobal('innerWidth', 320)
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      return this.getAttribute('role') === 'tooltip'
        ? new DOMRect(0, 0, 278, 241)
        : new DOMRect(260, 220, 16, 16)
    })
    try {
      const panel = await openCost()
      await nextTick()
      expect(parseFloat((panel.element as HTMLElement).style.top)).toBeGreaterThan(236)
    } finally {
      rect.mockRestore()
      vi.unstubAllGlobals()
    }
  })

  it.each([
    { service_tier_surcharge_waived: false },
    { service_tier_waiver: null, rate_multiplier: 0, actual_cost: 0 },
    { service_tier_waiver: null, service_tier: 'flex' },
    { service_tier_waiver: null, actual_cost: 0.08 },
    { billing_mode: 'per_request' },
  ])('does not invent a discount for %j', async overrides => {
    const panel = await openCost(overrides)
    expect(panel.find('del').exists()).toBe(false)
    expect(panel.text()).not.toMatch(/减免|NaN|Infinity/)
    expect(panel.text()).toContain('输入费用$0.24064000')
    expect(panel.text()).toContain('原始$0.55675760')
  })
})
