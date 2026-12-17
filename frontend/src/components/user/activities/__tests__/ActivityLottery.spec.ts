import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { nextTick } from 'vue'
import type { Activities } from '@/api/activities'
import activities from '@/i18n/locales/zh/activities'
import ActivityLottery from '../ActivityLottery.vue'
import { sectorLabel } from '../lottery'

enableAutoUnmount(afterEach)
afterEach(() => {
  vi.restoreAllMocks()
  vi.useRealTimers()
})

const lottery: Activities['lottery'] = {
  enabled: true, title: '周年抽奖', remaining: 12, used: 16,
  guarantee_every: 10, draws_until_guarantee: 4,
  prizes: [
    { name: '普通奖', amount: 1, chances: 0, probability_bps: 235 },
    { name: '谢谢参与', amount: 0, chances: 0, probability_bps: 9765 },
  ],
  guarantee_prizes: [
    { name: '额度奖', amount: 5, chances: 0, probability_bps: 3000 },
    { name: '加抽', amount: 0, chances: 3, probability_bps: 3500 },
    { name: '充值券', amount: 0, chances: 0, coupon_quantity: 2, probability_bps: 3500 },
  ],
}

function openPanel(data = lottery) {
  return mount(ActivityLottery, {
    props: {
      lottery: data, busy: false, submitting: false, retry: null,
      tasks: [
        { id: '1', name: '已完成', progress: '', status: 'fulfilled', eligible: false, period: 'once', reward: '', chances: 2, percent: 100 },
        { id: '2', name: '成功调用', progress: '9/10 次', status: '', eligible: false, period: 'once', reward: '', chances: 3, percent: 90 },
      ],
      recent: ['checkin', 'lottery'].map(kind => ({
        kind, name: kind === 'lottery' ? '抽奖 · 旧奖品' : '每日签到', reward: '$1', status: 'fulfilled', created_at: '2026-12-12T12:00:00Z',
      })),
    },
    global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh: { activities } } })] },
  })
}

describe('activity lottery', () => {
  it('shows real chance sources, odds and only lottery history', async () => {
    const panel = openPanel()
    expect(panel.text()).toContain('可抽 12 次')
    expect(panel.text()).toContain('成功调用')
    expect(panel.text()).not.toContain('已完成')
    expect(panel.get('[aria-label="下次抽奖进度"]').attributes('aria-valuenow')).toBe('90')
    expect(panel.get('[aria-label="保底进度"]').attributes('aria-valuenow')).toBe('6')
    expect(panel.text()).toContain('旧奖品')
    expect(panel.text()).not.toContain('每日签到')
    expect(panel.text()).toContain('2.35%')
    await panel.findAll('button').find(b => b.text().includes('查看任务'))!.trigger('click')
    expect(panel.emitted('tasks')).toHaveLength(1)
    await panel.findAll('button').find(b => b.text() === '保底奖池')!.trigger('click')
    expect(panel.text()).toContain('充值优惠券 × 2')
    expect(panel.text()).not.toContain('2.35%')
    // Browsing another pool cannot change the draw mode.
    expect(panel.find('.wheel-guaranteed').exists()).toBe(false)
    expect(panel.findAll('option')).toHaveLength(10)
    await panel.get('select').setValue('4')
    await panel.get('.hub').trigger('click')
    expect(panel.emitted('draw')).toEqual([[4]])
  })

  it('uses the server index and switches to the guaranteed pool even across consecutive spins', async () => {
    vi.spyOn(window, 'matchMedia').mockReturnValue({ matches: true } as MediaQueryList)
    const panel = openPanel()
    await panel.vm.spin({ name: '普通奖', is_guaranteed: false, prize_index: 0 })
    await nextTick()
    // Two equal sectors: sector 0 starts facing east and rotates clockwise to north.
    expect(panel.get<HTMLElement>('.wheel').element.style.getPropertyValue('--turn')).toBe('270deg')
    await panel.vm.spin({ name: '充值券', is_guaranteed: true, prize_index: 2 })
    await nextTick()
    expect(panel.get<HTMLElement>('.wheel-guaranteed').element.style.getPropertyValue('--turn')).toBe('420deg')
    expect(panel.get('.wheel').classes()).not.toContain('wheel-moving')
    expect(panel.emitted('draw')).toBeUndefined()
    await panel.vm.spin({ name: '旧奖品', is_guaranteed: false, prize_index: 1 })
    expect(panel.get<HTMLElement>('.wheel').element.style.getPropertyValue('--turn')).toBe('420deg')
  })

  it('finishes the awaited animation even when the panel is closed mid-spin', async () => {
    vi.spyOn(window, 'matchMedia').mockReturnValue({ matches: false } as MediaQueryList)
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    const panel = openPanel({ ...lottery, draws_until_guarantee: 1 })
    expect(panel.text()).toContain('下一抽自动进入保底奖池')
    expect(panel.find('.wheel-guaranteed').exists()).toBe(true)
    const spinning = panel.vm.spin({ name: '谢谢参与', is_guaranteed: false, prize_index: 1 })
    await nextTick()
    await nextTick()
    expect(panel.get('.wheel').classes()).toContain('wheel-moving')
    expect(panel.get('.hub').attributes('disabled')).toBeDefined()
    panel.unmount()
    await spinning
  })

  it('does not invent a guarantee, progress or prizes when unavailable', async () => {
    const panel = openPanel({ ...lottery, remaining: 0, guarantee_every: 0, draws_until_guarantee: 0 })
    await panel.setProps({ tasks: [], recent: [] })
    expect(panel.get('.hub').attributes('disabled')).toBeDefined()
    expect(panel.find('[role="progressbar"]').exists()).toBe(false)
    expect(panel.text()).not.toContain('保底')
    expect(panel.text()).toContain('暂无抽奖记录')
    await panel.setProps({ lottery: { ...lottery, enabled: false } })
    expect(panel.find('.wheel').exists()).toBe(false)
    expect(panel.text()).not.toContain('普通奖')
    expect(sectorLabel({ ...lottery.prizes[0], amount: 10 }, 0, 6)).toBe('$10')
    expect(sectorLabel({ ...lottery.prizes[0], amount: 0.00000001 }, 0, 6)).toBe('#1')
  })
})
