import { beforeAll, describe, expect, it, vi } from 'vitest'
import type { RouteRecordRaw } from 'vue-router'

type Guard = (to: Record<string, unknown>, from: Record<string, unknown>, next: ReturnType<typeof vi.fn>) => Promise<void>
const harness = vi.hoisted(() => ({ routes: [] as RouteRecordRaw[], guard: null as Guard | null }))
const auth = vi.hoisted(() => ({ checkAuth: vi.fn(), isAuthenticated: false, isAdmin: false, hasPendingAuthSession: false }))
const app = vi.hoisted(() => ({ siteName: 'Test', backendModeEnabled: false, publicSettingsLoaded: true, cachedPublicSettings: { payment_enabled: false } }))
vi.mock('vue-router', () => ({
  createWebHistory: vi.fn(),
  createRouter: ({ routes }: { routes: RouteRecordRaw[] }) => {
    harness.routes = routes
    return { beforeEach: (guard: Guard) => { harness.guard = guard }, afterEach: vi.fn(), onError: vi.fn() }
  },
}))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/stores/adminSettings', () => ({ useAdminSettingsStore: () => ({ customMenuItems: [] }) }))
vi.mock('@/composables/useNavigationLoading', () => ({ useNavigationLoadingState: () => ({ startNavigation: vi.fn(), endNavigation: vi.fn(), isLoading: { value: false } }) }))
vi.mock('@/composables/useRoutePrefetch', () => ({ useRoutePrefetch: () => ({ triggerPrefetch: vi.fn(), cancelPendingPrefetch: vi.fn(), resetPrefetchState: vi.fn() }) }))

beforeAll(async () => {
  await (await import('@/i18n')).initI18n()
  await import('@/router')
})
describe('QQ checkout public route', () => {
  it.each([false, true])('allows an unsigned visitor even when backend mode is %s', async backendMode => {
    app.backendModeEnabled = backendMode
    const route = harness.routes.find(record => record.path === '/payment/qq')!
    expect(route.meta).toMatchObject({ requiresAuth: false, requiresPayment: false })
    const next = vi.fn()
    await harness.guard!({ path: route.path, fullPath: '/payment/qq#token=scoped', name: route.name, meta: route.meta, params: {} }, {}, next)
    expect(next).toHaveBeenCalledOnce()
    expect(next).toHaveBeenCalledWith()
  })
})
