import { describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import appRouter from '@/router'
import zh from '@/i18n/locales/zh'

vi.mock('@/views/admin/QQBotActivitiesView.vue', () => ({ default: { template: '<main />' } }))
vi.mock('@/views/admin/QQBotRecordsView.vue', () => ({ default: { template: '<main />' } }))
vi.mock('@/views/admin/QQBotReportsView.vue', () => ({ default: { template: '<main />' } }))
vi.mock('@/views/admin/QQBotRuntimeView.vue', () => ({ default: { template: '<main />' } }))

describe('Activity navigation', () => {
  it('distinguishes the user activity center from the admin menu', () => {
    expect(zh.activities.title).toBe('活动中心')
    expect(zh.nav.activityManagement).toBe('活动管理')
    expect([zh.qqbot.activitiesTitle, zh.qqbot.recordsTitle, zh.qqbot.reports.title]).toEqual([
      '活动配置', '参与记录', '奖励报表'
    ])
  })

  it('requires login for participation and an administrator for management', () => {
    expect(appRouter.resolve('/activities').meta).toMatchObject({
      requiresAuth: true, requiresAdmin: false, titleKey: 'activities.title'
    })
    for (const path of ['/admin/activities', '/admin/activities/records', '/admin/activities/reports']) {
      expect(appRouter.resolve(path).meta).toMatchObject({ requiresAuth: true, requiresAdmin: true })
    }
  })

  it.each([
    ['activities?tab=growth&section=invite#start', '/admin/activities?tab=growth&section=invite#start'],
    ['checkin', '/admin/activities?tab=checkin'],
    ['lottery', '/admin/activities?tab=lottery'],
    ['reports', '/admin/activities/reports'],
    ['records?tab=activities', '/admin/activities/records?tab=activities'],
    ['records?tab=checkin', '/admin/activities/records?tab=checkin'],
    ['records?tab=lottery', '/admin/activities/records?tab=lottery'],
    ['records?tab=invite', '/admin/activities/records?tab=invite'],
    ['records?tab=diagnostics', '/admin/qqbot/runtime?tab=diagnostics'],
    ['records', '/admin/qqbot/runtime']
  ])('keeps legacy /admin/qqbot/%s bookmarks working', async (from, expected) => {
    const router = createRouter({ history: createMemoryHistory(), routes: appRouter.options.routes })
    await router.push('/admin/qqbot/' + from)
    expect(router.currentRoute.value.fullPath).toBe(expected)
    expect(router.currentRoute.value.meta.requiresAdmin).toBe(true)
  })
})
