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
  mobileMenuScrollTop: 0,
  sidebarCollapsed: false,
  toggleSidebar() { this.sidebarCollapsed = !this.sidebarCollapsed },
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
  app.mobileMenuScrollTop = 0
  app.sidebarCollapsed = false
  app.backendModeEnabled = false
  adminSettings.customMenuItems = []
})

afterEach(() => vi.restoreAllMocks())

async function mountSidebar(path: string, desktop = false) {
  const media = window.matchMedia('(min-width: 1024px)')
  const viewport = Object.assign(new EventTarget(), {
    matches: desktop,
    media: media.media,
    onchange: null,
    addListener: vi.fn(),
    removeListener: vi.fn()
  })
  vi.spyOn(window, 'matchMedia').mockReturnValue(viewport)
  async function setDesktop(matches: boolean) {
    viewport.matches = matches
    viewport.dispatchEvent(Object.assign(new Event('change'), { matches }))
    await nextTick()
  }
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
  const nav = wrapper.find('nav#console-navigation')
  const links = () => nav.findAll('a').map(link => link.attributes('href'))
  const more = () => nav.get('[data-testid="nav-more"]')
  return { wrapper, router, nav, links, more, setDesktop }
}

describe('Desktop sidebar', () => {
  it('shows all enabled personal destinations once, grouped without a More button', async () => {
    const { wrapper, nav, links } = await mountSidebar('/purchase', true)
    expect(nav.find('[data-testid="nav-more"]').exists()).toBe(false)
    expect(nav.findAll('h2').map(title => title.text())).toEqual([
      'nav.workspaceSection', 'nav.billingSection', 'nav.settingsSection'
    ])
    expect(links()).toEqual([
      '/dashboard', '/keys', '/usage', '/monitor', '/activities', '/purchase', '/subscriptions', '/orders', '/redeem', '/profile'
    ])
    expect(nav.get('.current').attributes('href')).toBe('/purchase')
    expect(wrapper.findAll('[data-tour="sidebar-my-keys"]')).toHaveLength(1)
    app.cachedPublicSettings.payment_enabled = false
    await nextTick()
    expect(links()).not.toContain('/purchase')
    expect(links()).not.toContain('/orders')
  })

  it('keeps site activities separate from bot administration across workspaces', async () => {
    auth.isAdmin = true
    const { wrapper, nav, links, router } = await mountSidebar('/admin/activities/reports', true)
    const group = () => nav.get('button[aria-label="nav.activityManagement"]')
    const section = group().element.closest('.nav-section')
    expect(section?.querySelector('h2')?.textContent).toBe('nav.workspaceSection')
    expect(group().attributes('aria-expanded')).toBe('true')
    expect(links().filter(path => path.startsWith('/admin/activities'))).toEqual([
      '/admin/activities', '/admin/activities/records', '/admin/activities/reports'
    ])
    expect(nav.get('.current').attributes('href')).toBe('/admin/activities/reports')
    expect(nav.get('button[aria-label="qqbot.title"]').attributes('aria-expanded')).toBe('false')
    expect(links()).not.toContain('/activities')

    await wrapper.get('.sidebar-toggle').trigger('click')
    expect(group().classes()).toContain('current')
    await group().trigger('click')
    await nav.get('.nav-flyout a[href="/admin/activities/records"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/admin/activities/records')
    expect(nav.find('.nav-flyout').exists()).toBe(false)
    await wrapper.get('.sidebar-toggle').trigger('click')
    expect(nav.get('.current').attributes('href')).toBe('/admin/activities/records')

    await router.push('/admin/qqbot/bindings')
    expect(group().attributes('aria-expanded')).toBe('false')
    expect(nav.get('.current').attributes('href')).toBe('/admin/qqbot/bindings')
    expect(links()).toContain('/admin/qqbot/runtime')
    expect(links()).not.toContain('/admin/qqbot/activities')

    await router.push('/activities')
    expect(nav.get('.current').attributes('href')).toBe('/activities')
    expect(nav.get('.current').text()).toBe('activities.title')
    expect(nav.find('button[aria-label="nav.activityManagement"]').exists()).toBe(false)
    expect(links()).not.toContain('/admin/activities')
  })

  it('keeps the active child visible and keyboard accessible in either sidebar state', async () => {
    auth.isAdmin = true
    const { wrapper, nav, links, router } = await mountSidebar('/admin/channels/pricing', true)
    const group = () => nav.get<HTMLButtonElement>('button[aria-label="nav.channelManagement"]')
    const toggle = wrapper.get('.sidebar-toggle')
    expect(nav.findAll('#sidebar-group-manage')).toHaveLength(1)
    expect(nav.findAll('#sidebar-channel-manage')).toHaveLength(1)
    expect(links().slice(0, 4)).toEqual(['/admin/dashboard', '/admin/users', '/admin/groups', '/admin/accounts'])
    expect(links()).not.toContain('/keys')
    expect(group().attributes('aria-expanded')).toBe('true')
    expect(nav.get('.current').attributes('href')).toBe('/admin/channels/pricing')
    expect(links()).toContain('/admin/channels/cache-control')
    await group().trigger('click')
    expect(group().classes()).toContain('current')
    expect(links()).not.toContain('/admin/channels/pricing')
    await toggle.trigger('click')
    expect(toggle.attributes('aria-expanded')).toBe('false')
    expect(toggle.attributes('aria-label')).toBe('nav.expandSidebar')
    group().element.focus()
    await nextTick()
    expect(wrapper.get('.sidebar-tooltip').text()).toBe('nav.channelManagement')
    await group().trigger('click')
    expect(wrapper.find('.sidebar-tooltip').exists()).toBe(false)
    const child = nav.get<HTMLAnchorElement>('.nav-flyout a[href="/admin/tests"]')
    child.element.focus()
    await child.trigger('keydown', { key: 'Escape' })
    expect(nav.find('.nav-flyout').exists()).toBe(false)
    expect(document.activeElement).toBe(group().element)
    await group().trigger('click')
    document.body.click()
    await nextTick()
    expect(nav.find('.nav-flyout').exists()).toBe(false)
    await group().trigger('click')
    await nav.get('a[href="/admin/tests"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/admin/tests')
    expect(nav.find('.nav-flyout').exists()).toBe(false)
    expect(group().classes()).toContain('current')
    await toggle.trigger('click')
    expect(nav.get('.current').attributes('href')).toBe('/admin/tests')
    expect(toggle.attributes('aria-expanded')).toBe('true')
  })

  it('shows direct API approvals only in the admin workspace', async () => {
    auth.isAdmin = true
    const { nav, links, router } = await mountSidebar('/admin/direct-access', true)
    expect(nav.get('.current').attributes('href')).toBe('/admin/direct-access')
    expect(links().filter(link => link === '/admin/direct-access')).toHaveLength(1)
    await router.push('/keys')
    expect(links()).not.toContain('/admin/direct-access')
  })

  it('restores the desktop scroll independently of the phone menu', async () => {
    auth.isAdmin = true
    app.mobileMenuScrollTop = 175
    const { wrapper, nav } = await mountSidebar('/admin/dashboard', true)
    nav.get('.sidebar-list').element.scrollTop = 218
    wrapper.unmount()
    expect(app.sidebarScrollTop).toBe(218)
    const next = await mountSidebar('/admin/accounts', true)
    expect(next.nav.get('.sidebar-list').element.scrollTop).toBe(218)
    expect(app.mobileMenuScrollTop).toBe(175)
  })

  it('switches breakpoints without duplicating tools, guide targets or open panels', async () => {
    app.sidebarCollapsed = true
    const { wrapper, more, nav, setDesktop } = await mountSidebar('/keys')
    await more().trigger('click')
    expect(wrapper.findAll('.console-heading .header-tools')).toHaveLength(1)
    await setDesktop(true)
    expect(wrapper.findAll('.console-actions .header-tools')).toHaveLength(1)
    expect(wrapper.findAll('[data-tour="sidebar-my-keys"]')).toHaveLength(1)
    expect(nav.find('[data-testid="nav-more-menu"]').exists()).toBe(false)
    expect(wrapper.find('.is-compact').exists()).toBe(true)
    await setDesktop(false)
    expect(more().attributes('aria-expanded')).toBe('false')
    expect(wrapper.find('.is-compact').exists()).toBe(false)
    expect(wrapper.findAll('[data-tour="sidebar-my-keys"]')).toHaveLength(1)
    expect(wrapper.findAll('.header-tools')).toHaveLength(1)
    expect(app.sidebarCollapsed).toBe(true)
  })

  it('omits the sidebar and collapse toggle when no navigation is available', async () => {
    app.backendModeEnabled = true
    app.sidebarCollapsed = true
    const { wrapper } = await mountSidebar('/dashboard', true)
    expect(wrapper.find('nav').exists()).toBe(false)
    expect(wrapper.find('.sidebar-toggle').exists()).toBe(false)
    expect(wrapper.find('.is-docked, .is-compact').exists()).toBe(false)
    expect(wrapper.get('.sidebar-brand').text()).toBe('Sub2API')
  })
})

describe('Mobile console navigation', () => {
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
    expect(links()).toEqual(['/dashboard', '/keys', '/usage', '/monitor', '/purchase'])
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
    expect(selected()).toEqual(['nav.dashboardShortcut'])
    await more().trigger('click')
    expect(selected()).toEqual(['common.more'])
    await more().trigger('click')
    expect(selected()).toEqual(['nav.dashboardShortcut'])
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
    expect(links()).toEqual(['/dashboard', '/keys', '/usage', '/purchase'])
    await more().trigger('click')
    expect(links()).not.toContain('/monitor')
    expect(links()).toContain('/subscriptions')
    expect(links()).toContain('/activities')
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

  it('opens the activity management group from More and keeps the user center separate', async () => {
    auth.isAdmin = true
    const { router, nav, more, links } = await mountSidebar('/admin/dashboard')
    await more().trigger('click')
    const group = nav.get('button[aria-label="nav.activityManagement"]')
    expect(group.attributes('aria-expanded')).toBe('false')
    await group.trigger('click')
    expect(links()).toContain('/admin/activities/records')
    expect(links()).toContain('/admin/activities/reports')
    await nav.get('a[href="/admin/activities"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/admin/activities')
    expect(more().attributes('aria-expanded')).toBe('false')
    expect(more().classes()).toContain('selected')

    await router.push('/activities')
    await more().trigger('click')
    expect(nav.get('.current').attributes('href')).toBe('/activities')
    expect(nav.find('button[aria-label="nav.activityManagement"]').exists()).toBe(false)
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
    expect(links()).toContain('/admin/channels/cache-control')
    await group().trigger('click')
    expect(links()).not.toContain('/admin/channels/pricing')
  })

  it('saves the navigation scroll position on unmount and restores it on remount', async () => {
    const { wrapper, nav, more } = await mountSidebar('/dashboard')
    await more().trigger('click')
    nav.get('[data-testid="nav-more-menu"]').element.scrollTop = 148
    wrapper.unmount()
    expect(app.mobileMenuScrollTop).toBe(148)
    expect(app.sidebarScrollTop).toBe(0)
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
    expect(nav.get('a[href="/purchase"]').attributes('aria-label')).toBe('nav.recharge')
    expect(nav.get('a[href="/purchase"]').text()).toBe('nav.rechargeShortcut')
    app.cachedPublicSettings = { subscription_enabled: true, payment_balance_disabled: true }
    await nextTick()
    expect(links()).toContain('/subscriptions')
    expect(nav.get('a[href="/purchase"]').attributes('aria-label')).toBe('nav.subscribe')
    expect(nav.get('a[href="/purchase"]').text()).toBe('nav.subscribeShortcut')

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
