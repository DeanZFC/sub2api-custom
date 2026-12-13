import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick, reactive } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { CustomMenuItem, PublicSettings } from '@/types'
import AppHeader from '../AppHeader.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/components/common/VersionBadge.vue', () => ({ default: { render: () => null } }))
vi.mock('@/i18n', () => ({ i18n: {} }))
vi.mock('@/components/common/LocaleSwitcher.vue', () => ({ default: { render: () => null } }))
vi.mock('@/components/common/AnnouncementBell.vue', () => ({ default: { render: () => null } }))
vi.mock('@/components/common/SubscriptionProgressMini.vue', () => ({ default: { render: () => null } }))
vi.mock('@/stores/adminSettings', () => ({ useAdminSettingsStore: () => adminSettings }))
vi.mock('@/stores', () => ({
  useAppStore: () => app,
  useAuthStore: () => auth,
  useOnboardingStore: () => ({ replay: vi.fn() }),
  useAdminSettingsStore: () => adminSettings
}))
// The feature flag registry imports the app store directly.
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/stores/intelligenceGroups', () => ({
  useIntelligenceGroupsStore: () => ({ groups: [], load: vi.fn() })
}))
vi.mock('@/composables/useBatchImageAccess', () => ({
  useBatchImageAccess: () => ({ canUseBatchImage: { value: false }, refreshBatchImageAccess: vi.fn() })
}))

const app = reactive({
  siteName: 'Sub2API',
  docUrl: '',
  sidebarScrollTop: 0,
  backendModeEnabled: false,
  cachedPublicSettings: {} as Partial<PublicSettings>
})
const auth = reactive({
  isAdmin: false,
  isSimpleMode: false,
  user: { id: 12, username: 'Test', email: 'test@example.org' }
})
const adminSettings = reactive({
  opsMonitoringEnabled: true,
  paymentEnabled: true,
  fetch: vi.fn(),
  customMenuItems: [] as CustomMenuItem[]
})

enableAutoUnmount(afterEach)
beforeEach(() => {
  auth.isAdmin = false
  auth.isSimpleMode = false
  app.cachedPublicSettings = {}
  app.sidebarScrollTop = 0
  adminSettings.customMenuItems = []
})

async function mountSidebar(path: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/custom/:id', name: 'CustomPage', component: {} },
      { path: '/:pathMatch(.*)*', component: {} }
    ]
  })
  await router.push(path)
  const wrapper = mount(AppHeader, { attachTo: document.body, global: { plugins: [router] } })
  await nextTick()
  const nav = wrapper.get('nav#console-navigation')
  const links = () => nav.findAll('a').map(link => link.attributes('href'))
  const more = () => nav.get('[data-testid="nav-more"]')
  return { wrapper, router, nav, links, more }
}

describe('Console navigation', () => {
  it('provides a direct round trip for administrators and no switch for regular users', async () => {
    const { wrapper, router } = await mountSidebar('/dashboard')
    const selector = '[data-testid="workspace-switch"]'
    expect(wrapper.find(selector).exists()).toBe(false)

    auth.isAdmin = true
    await nextTick()
    const control = () => wrapper.get(selector)
    expect(control().attributes('href')).toBe('/admin/dashboard')
    expect(control().attributes('data-tour')).toBeUndefined()
    await control().trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/admin/dashboard')
    expect(control().attributes('href')).toBe('/dashboard')
    expect(control().attributes('data-tour')).toBe('switch-to-user')
    await control().trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/dashboard')
    expect(wrapper.find('[data-tour="sidebar-my-keys"]').exists()).toBe(true)
  })

  it('navigates to a personal page from More and closes it after navigation', async () => {
    const { nav, links, more, router } = await mountSidebar('/dashboard')
    expect(links()).toEqual(['/dashboard', '/keys', '/usage', '/monitor'])
    expect(links()).not.toContain('/profile')
    expect(more().attributes('aria-expanded')).toBe('false')

    await more().trigger('click')
    expect(more().attributes('aria-expanded')).toBe('true')
    expect(nav.find('a[href^="/admin/"]').exists()).toBe(false)
    await nav.get('a[href="/profile"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/profile')
    expect(more().attributes('aria-expanded')).toBe('false')
    expect(links()).not.toContain('/profile')
  })

  it('highlights only one destination while More opens, closes and navigates', async () => {
    const { nav, more, router } = await mountSidebar('/dashboard')
    const selected = () => nav.findAll('.console-link.selected').map(item => item.text())
    expect(selected()).toEqual(['nav.dashboard'])
    await more().trigger('click')
    expect(selected()).toEqual(['common.more'])
    await more().trigger('click')
    expect(selected()).toEqual(['nav.dashboard'])
    await more().trigger('click')
    await nav.get('a[href="/profile"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/profile')
    expect(selected()).toEqual(['common.more'])
    await nav.get('a[href="/keys"]').trigger('click')
    await flushPromises()
    expect(selected()).toEqual([nav.get('a[href="/keys"]').text()])
  })

  it('dismisses More with Escape or an outside click and returns keyboard focus to the button', async () => {
    const { nav, more } = await mountSidebar('/dashboard')
    await more().trigger('click')
    const link = nav.get<HTMLAnchorElement>('a[href="/profile"]')
    link.element.focus()
    await link.trigger('keydown', { key: 'Escape' })
    expect(more().attributes('aria-expanded')).toBe('false')
    expect(document.activeElement).toBe(more().element)

    await more().trigger('click')
    document.body.click()
    await nextTick()
    expect(more().attributes('aria-expanded')).toBe('false')
  })

  it('leaves the other pinned links unchanged when monitoring is disabled', async () => {
    app.cachedPublicSettings.channel_monitor_enabled = false
    const { links, more } = await mountSidebar('/dashboard')
    expect(links()).toEqual(['/dashboard', '/keys', '/usage'])
    await more().trigger('click')
    expect(links()).not.toContain('/monitor')
    expect(links()).toContain('/subscriptions')
  })

  it('keeps the admin links separate when an administrator changes workspace', async () => {
    auth.isAdmin = true
    const { router, links, more, nav } = await mountSidebar('/admin/dashboard')
    expect(links()).toEqual(['/admin/dashboard', '/admin/users', '/admin/groups', '/admin/accounts'])
    expect(links()).not.toContain('/admin/settings')
    await more().trigger('click')
    expect(links()).toContain('/admin/settings')
    expect(links()).not.toContain('/keys')

    await router.push('/dashboard')
    expect(more().attributes('aria-expanded')).toBe('false')
    expect(links()).toContain('/keys')
    await more().trigger('click')
    expect(nav.find('a[href^="/admin/"]').exists()).toBe(false)
  })

  it('opens a group in More, follows its child and allows collapsing the active group', async () => {
    auth.isAdmin = true
    const { router, nav, more, links } = await mountSidebar('/admin/dashboard')
    const group = () => nav.findAll('button').find(button => button.text() === 'nav.channelManagement')!
    await more().trigger('click')
    expect(links()).not.toContain('/admin/channels/pricing')
    await group().trigger('click')
    expect(router.currentRoute.value.path).toBe('/admin/dashboard')
    await nav.get('a[href="/admin/channels/pricing"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/admin/channels/pricing')
    expect(more().attributes('aria-expanded')).toBe('false')

    await more().trigger('click')
    expect(links()).toContain('/admin/channels/pricing')
    await group().trigger('click')
    expect(links()).not.toContain('/admin/channels/pricing')
  })

  it('saves the navigation scroll position on unmount and restores it on remount', async () => {
    const { wrapper, nav, more } = await mountSidebar('/dashboard')
    await more().trigger('click')
    nav.get('[data-testid="nav-more-menu"]').element.scrollTop = 148
    wrapper.unmount()
    expect(app.sidebarScrollTop).toBe(148)
    const next = await mountSidebar('/keys')
    await next.more().trigger('click')
    expect(next.nav.get('[data-testid="nav-more-menu"]').element.scrollTop).toBe(148)
  })

  it('keeps keys and MCP in the personal workspace in simple mode', async () => {
    auth.isAdmin = true
    auth.isSimpleMode = true
    app.cachedPublicSettings.mcp_enabled = true
    const { router, links, more } = await mountSidebar('/admin/dashboard')
    await more().trigger('click')
    expect(links()).toContain('/admin/settings')
    expect(links()).not.toContain('/keys')
    expect(links()).not.toContain('/settings/mcp')

    await router.push('/keys')
    expect(links()).toContain('/keys')
    await more().trigger('click')
    expect(links()).toContain('/settings/mcp')
    expect(links()).not.toContain('/usage')
    app.cachedPublicSettings.mcp_enabled = false
    await nextTick()
    expect(links()).not.toContain('/settings/mcp')
  })

  it('respects subscription, billing and ticket settings in both workspaces', async () => {
    auth.isAdmin = true
    app.cachedPublicSettings.subscription_enabled = false
    const { router, nav, links, more } = await mountSidebar('/dashboard')
    await more().trigger('click')
    expect(links()).not.toContain('/subscriptions')
    expect(nav.get('a[href="/purchase"]').text()).toBe('nav.recharge')
    app.cachedPublicSettings = { subscription_enabled: true, payment_balance_disabled: true }
    await nextTick()
    expect(links()).toContain('/subscriptions')
    expect(nav.get('a[href="/purchase"]').text()).toBe('nav.subscribe')

    await router.push('/admin/dashboard')
    await more().trigger('click')
    expect(links()).toContain('/admin/subscriptions')
    expect(links()).not.toContain('/admin/harvest-flow')
    app.cachedPublicSettings = { subscription_enabled: false, openai_codex_ticket_enabled: true }
    await nextTick()
    expect(links()).not.toContain('/admin/subscriptions')
    expect(links()).toContain('/admin/harvest-flow')
  })
})

describe('Custom pages', () => {
  beforeEach(() => {
    const icon = '<svg><path fill="#abc" stroke="#123" d="M0 0h1" /></svg>'
    const userPage: CustomMenuItem = {
      id: 'help', label: 'Help', visibility: 'user', sort_order: 0, url: '/help', icon_svg: icon
    }
    app.cachedPublicSettings.custom_menu_items = [userPage]
    adminSettings.customMenuItems = [
      userPage, { ...userPage, id: 'admin-help', label: 'Admin help', visibility: 'admin' }
    ]
  })

  it('chooses the workspace by the page visibility when the same admin visits both pages', async () => {
    auth.isAdmin = true
    const { router, links, more } = await mountSidebar('/custom/admin-help')
    expect(links()).toContain('/admin/dashboard')
    await more().trigger('click')
    expect(links()).toContain('/custom/admin-help')
    expect(links()).not.toContain('/custom/help')

    await router.push('/custom/help')
    expect(links()).toContain('/dashboard')
    await more().trigger('click')
    expect(links()).toContain('/custom/help')
    expect(links()).not.toContain('/custom/admin-help')
  })

  it('only shows personal links to regular users and preserves uploaded SVG colors', async () => {
    const { nav, links, more } = await mountSidebar('/custom/help')
    expect(links()).toContain('/keys')
    await more().trigger('click')
    expect(links()).not.toContain('/custom/admin-help')
    const path = nav.get('a[href="/custom/help"] svg path')
    expect(path.attributes('fill')).toBe('#abc')
    expect(path.attributes('stroke')).toBe('#123')
  })
})
