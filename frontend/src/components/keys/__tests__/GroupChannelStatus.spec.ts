import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import dashboard from '@/i18n/locales/zh/dashboard'
import GroupChannelStatus from '../GroupChannelStatus.vue'

const i18n = createI18n({
  legacy: false, locale: 'zh', messages: { zh: { ...dashboard, common: { loading: '加载中', noData: '暂无数据' } } },
})

function render(counts: number[], passed = counts) {
  return mount(GroupChannelStatus, {
    props: { outcomes: counts.map((count, index) => ({ count, passed: passed[index] })) },
    global: { plugins: [i18n] },
  })
}

describe('group request history in API key options', () => {
  it('shows 20 green marks and a 100% success rate for 100 successful requests', () => {
    const wrapper = render(Array(20).fill(5))
    expect(wrapper.text()).toContain('100%')
    expect(wrapper.text()).toContain('近 100 次')
    expect(wrapper.findAll('[data-status-cell].bg-emerald-500')).toHaveLength(20)
  })

  it('keeps interleaved empty intervals gray without counting them as failures', () => {
    const counts = [3, 0, 0, 2, 0, 2, 0, 2, 0, 2, 0, 2, 0, 0, 2, 0, 0, 2, 0, 2]
    const wrapper = render(counts)
    expect(wrapper.get('strong').text()).toBe('100%')
    expect(wrapper.text()).toContain('近 19 次')
    const marks = wrapper.findAll('[data-status-cell]')
    expect(marks.map(mark => mark.classes().includes('bg-gray-200'))).toEqual(counts.map(count => count === 0))
  })

  it('weights the percentage by requests and distinguishes mixed and failed intervals', () => {
    const counts = [8, 2, 1, ...Array(17).fill(0)]
    const wrapper = render(counts, [8, 1, 0, ...Array(17).fill(0)])
    expect(wrapper.get('strong').text()).toBe('81.8%')
    expect(wrapper.findAll('[data-status-cell]')[1].classes()).toContain('bg-amber-400')
    expect(wrapper.findAll('[data-status-cell]')[2].classes()).toContain('bg-rose-500')
  })

  it('keeps the sample count in the tooltip for the compact list strip', async () => {
    const wrapper = render([3, ...Array(19).fill(0)])
    await wrapper.setProps({ compact: true })
    expect(wrapper.text()).toBe('100%')
    expect(wrapper.attributes('title')).toContain('最后 3 次请求')
    expect(wrapper.findAll('[data-status-cell].bg-gray-200')).toHaveLength(19)
  })

  it.each([
    { props: {}, label: '暂无数据' },
    { props: { loading: true }, label: '加载中' },
    { props: { unavailable: true }, label: '状态暂不可用' },
  ])('renders a neutral track for $label', async ({ props, label }) => {
    const wrapper = render(Array(20).fill(0))
    await wrapper.setProps(props)
    expect(wrapper.text()).toBe(label)
    expect(wrapper.findAll('[data-status-cell].bg-gray-200')).toHaveLength(20)
  })

  it('lets clicks on a mark select the parent option', async () => {
    const select = vi.fn()
    const wrapper = mount({
      components: { GroupChannelStatus },
      template: '<button @click="select"><GroupChannelStatus /></button>',
      setup: () => ({ select }),
    }, { global: { plugins: [i18n] } })
    await wrapper.get('[data-status-cell]').trigger('click')
    expect(select).toHaveBeenCalledOnce()
    expect(wrapper.findAll('button')).toHaveLength(1)
  })
})
