import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount, RouterLinkStub } from '@vue/test-utils'
import { nextTick, reactive } from 'vue'
import AppSidebar from '../AppSidebar.vue'

const auth = reactive({ isAdmin: true, isSimpleMode: true })
const route = reactive({ path: '/dashboard', meta: {} })
const app = reactive({
  sidebarScrollTop: 0,
  publicSettingsLoaded: true,
  cachedPublicSettings: {
    available_channels_enabled: true,
    channel_monitor_enabled: true
  }
})

vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/stores', () => ({
  useAppStore: () => app,
  useAuthStore: () => auth,
  useOnboardingStore: () => ({}),
  useAdminSettingsStore: () => ({ customMenuItems: [], fetch: vi.fn() })
}))
vi.mock('@/stores/intelligenceGroups', () => ({
  useIntelligenceGroupsStore: () => ({ groups: [], load: vi.fn() })
}))
vi.mock('vue-router', () => ({ useRoute: () => route }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/composables/useBatchImageAccess', () => ({
  useBatchImageAccess: () => ({ canUseBatchImage: { value: false }, refreshBatchImageAccess: vi.fn() })
}))
vi.mock('@/components/common/VersionBadge.vue', () => ({ default: { template: '<span />' } }))

enableAutoUnmount(afterEach)

async function renderLinks() {
  const wrapper = mount(AppSidebar, { global: { stubs: { RouterLink: RouterLinkStub } } })
  await nextTick()
  return () => wrapper.findAllComponents(RouterLinkStub).map((link) => link.props('to'))
}

describe('channel navigation', () => {
  beforeEach(() => {
    auth.isAdmin = true
    auth.isSimpleMode = true
    route.path = '/dashboard'
    app.cachedPublicSettings = { available_channels_enabled: true, channel_monitor_enabled: true }
    vi.stubGlobal('matchMedia', () => Object.assign(new EventTarget(), { matches: true }))
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it.each([true, false])('honors both public switches independently in simple mode (admin=%s)', async (isAdmin) => {
    auth.isAdmin = isAdmin
    const links = await renderLinks()
    expect(links()).toContain('/available-channels')
    expect(links()).toContain('/monitor')
    expect(links()).not.toContain('/admin/channels/monitor')
    expect(links()).not.toContain('/admin/channels/pricing')
    expect(links()).not.toContain('/subscriptions')

    app.cachedPublicSettings.channel_monitor_enabled = false
    await nextTick()
    expect(links()).toContain('/available-channels')
    expect(links()).not.toContain('/monitor')
    expect(links()).not.toContain('/admin/channels/monitor')

    app.cachedPublicSettings = { available_channels_enabled: false, channel_monitor_enabled: true }
    await nextTick()
    expect(links()).not.toContain('/available-channels')
    expect(links()).toContain('/monitor')
    expect(links()).not.toContain('/admin/channels/monitor')
  })

  it('keeps monitoring configuration in the simple admin workspace without pricing or subscriptions', async () => {
    route.path = '/admin/channels/monitor'
    const links = await renderLinks()
    expect(links()).toContain('/admin/channels/monitor')
    expect(links()).not.toContain('/admin/channels/pricing')
    expect(links()).not.toContain('/admin/subscriptions')
    expect(links()).not.toContain('/available-channels')
    expect(links()).not.toContain('/monitor')

    app.cachedPublicSettings.channel_monitor_enabled = false
    await nextTick()
    expect(links()).not.toContain('/admin/channels/monitor')

    app.cachedPublicSettings = { available_channels_enabled: false, channel_monitor_enabled: true }
    await nextTick()
    expect(links()).toContain('/admin/channels/monitor')
  })

  it('keeps one copy of each link across the full admin and personal workspaces', async () => {
    auth.isSimpleMode = false
    const links = await renderLinks()
    const personalLinks = links()
    route.path = '/admin/channels/monitor'
    await nextTick()
    const allLinks = [...personalLinks, ...links()]
    for (const path of ['/available-channels', '/monitor', '/admin/channels/monitor', '/admin/channels/pricing']) {
      expect(allLinks.filter((link) => link === path)).toHaveLength(1)
    }
  })
})
