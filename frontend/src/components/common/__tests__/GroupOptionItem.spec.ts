import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

import GroupOptionItem from '../GroupOptionItem.vue'
import GroupBadge from '../GroupBadge.vue'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  }
})

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ cachedPublicSettings: null }),
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: { tags: [
      { id: 4, name: '内测', color: '#ff0011' },
      { id: 8, name: '元老', color: '#b45309' },
    ] },
  }),
}))

describe('GroupOptionItem description layout', () => {
  it('applies multiline and overflow-safe text styles', () => {
    const description = 'First section\nvery-long-unbroken-description-value-that-must-not-overflow'
    const wrapper = mount(GroupOptionItem, {
      props: {
        name: 'Example group',
        platform: 'openai',
        description,
      },
      global: {
        stubs: {
          GroupBadge: true,
        },
      },
    })

    const descriptionElement = wrapper
      .findAll('span')
      .find((element) => element.text() === description)

    expect(descriptionElement).toBeDefined()
    expect(descriptionElement?.classes()).toContain('whitespace-pre-line')
    expect(descriptionElement?.classes()).toContain('[overflow-wrap:anywhere]')
    expect(descriptionElement?.classes()).toContain('line-clamp-3')
    expect(wrapper.find('[title]').attributes('title')).toBe(description)
  })
})

describe.each([GroupBadge, GroupOptionItem])('group rate attribution', (component) => {
  it('shows only the winning tag name above discounted, equal and higher rates', async () => {
    const props = { name: 'GPT-ProMax', platform: 'openai' as const, rateMultiplier: 0.165 }
    const wrapper = mount(component, { props, global: { stubs: { PlatformIcon: true } } })
    for (const rate of [0.155, 0.165, 0.2]) {
      await wrapper.setProps({ userGroupPrice: { source: 'tag', rate, tag_id: 8, tag_name: '元老' } })
      const badge = wrapper.get('[title="元老"]')
      expect(badge.text()).toBe('元老')
      expect(badge.classes()).toContain('rounded-full')
      expect((badge.element as HTMLElement).style.getPropertyValue('--tag-color')).toBe('#b45309')
      expect(wrapper.text()).not.toContain('来自')
      expect(wrapper.text()).not.toContain('内测')
      expect(wrapper.text().indexOf('元老')).toBeLessThan(wrapper.text().indexOf(`${rate}x`))
      expect(wrapper.text()).toContain(`${rate}x`)
    }
    await wrapper.setProps({ userGroupPrice: { source: 'tag', rate: 0.155, tag_id: 99, tag_name: '元老' } })
    const unknownTag = wrapper.get('[title="元老"]').element as HTMLElement
    expect(unknownTag.style.getPropertyValue('--tag-color')).toBe('#94a3b8')
    await wrapper.setProps({ userGroupPrice: { source: 'personal', rate: 0.155 } })
    expect(wrapper.text()).toContain('0.155x')
    expect(wrapper.text()).not.toContain('元老')
    await wrapper.setProps({ userGroupPrice: undefined, userRateMultiplier: 0.14 })
    expect(wrapper.text()).toContain('0.14x')
    expect(wrapper.text()).not.toContain('元老')
  })
})
