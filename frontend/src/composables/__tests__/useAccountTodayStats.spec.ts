import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, ref } from 'vue'
import { useAccountTodayStats } from '@/composables/useAccountTodayStats'

const { getBatchTodayStats } = vi.hoisted(() => ({ getBatchTodayStats: vi.fn() }))
vi.mock('@/api/admin', () => ({ adminAPI: { accounts: { getBatchTodayStats } } }))

const now = '2026-12-17T15:59:59.000Z'
const snapshot = { updated_at: '2026-12-17T15:59:44Z', day_end: '2026-12-18T00:00:00+08:00' }
const used = { requests: 6, tokens: 100, cost: 1.25, upstream_errors: 2 }
const zero = { requests: 0, tokens: 0, cost: 0, user_cost: 0, upstream_errors: 0 }

describe('useAccountTodayStats', () => {
  let scope: ReturnType<typeof effectScope>
  const ids = ref<number[]>([])
  function setup(...accounts: number[]) {
    ids.value = accounts
    return scope.run(() => useAccountTodayStats(() => ids.value))!
  }

  beforeEach(() => {
    scope = effectScope()
    vi.useFakeTimers()
    vi.setSystemTime(new Date(now))
    getBatchTodayStats.mockReset()
  })

  afterEach(() => {
    scope.stop()
    vi.useRealTimers()
  })

  it('distinguishes real zeros from missing or malformed rows and retains each last success time', async () => {
    const { rows, refresh } = setup(1, 2, 3, 4)
    getBatchTodayStats.mockResolvedValueOnce({
      ...snapshot, stats: { 1: zero, 2: used, 3: { ...used, user_cost: 'invalid' }, 4: { requests: 0 } }
    })
    await refresh()
    expect(rows.value).toEqual({
      1: { stats: zero, updatedAt: snapshot.updated_at },
      2: { stats: used, updatedAt: snapshot.updated_at },
      3: { failedAt: now },
      4: { failedAt: now }
    })
    getBatchTodayStats.mockResolvedValueOnce({ day_end: snapshot.day_end, stats: { 1: used, 3: zero } })
    await refresh()
    expect(rows.value[1]).toEqual({ stats: used, updatedAt: now })
    expect(rows.value[2]).toEqual({ stats: used, updatedAt: snapshot.updated_at, failedAt: now })
    expect(rows.value[3]).toEqual({ stats: zero, updatedAt: now })
    expect(rows.value[4]).toEqual({ failedAt: now })
  })

  it('keeps only overlapping IDs on page changes and ignores the previous page response', async () => {
    const { rows, refresh, loading } = setup(1, 2)
    getBatchTodayStats.mockResolvedValueOnce({ ...snapshot, stats: { 1: used, 2: zero } })
    await refresh()
    let finish!: (value: unknown) => void
    getBatchTodayStats.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const pending = refresh()
    ids.value = [2, 1]
    expect(loading.value).toBe(true)
    ids.value = [2, 3]
    expect(getBatchTodayStats.mock.calls[1][1].aborted).toBe(true)
    expect(loading.value).toBe(false)
    getBatchTodayStats.mockRejectedValueOnce(new Error('offline'))
    await refresh()
    finish({ ...snapshot, stats: { 1: used, 2: used } })
    await pending
    expect(rows.value).toEqual({
      2: { stats: zero, updatedAt: snapshot.updated_at, failedAt: now },
      3: { failedAt: now }
    })
    ids.value = []
    await refresh()
    expect(rows.value).toEqual({})
    expect(getBatchTodayStats).toHaveBeenCalledTimes(3)
  })

  it('ignores an older failure after a newer success and cancels outstanding work on disposal', async () => {
    const { refresh, rows } = setup(1)
    let fail!: (reason: Error) => void
    getBatchTodayStats.mockReturnValueOnce(new Promise((_, reject) => { fail = reject }))
    const pending = refresh()
    getBatchTodayStats.mockResolvedValueOnce({ ...snapshot, stats: { 1: used } })
    await refresh()
    fail(new Error('late error'))
    await pending
    expect(rows.value[1]).toEqual({ stats: used, updatedAt: snapshot.updated_at })
    getBatchTodayStats.mockResolvedValueOnce({ ...snapshot, stats: { 1: zero } })
    const last = refresh()
    scope.stop()
    await last
    await vi.advanceTimersByTimeAsync(1000)
    expect(getBatchTodayStats.mock.calls[2][1].aborted).toBe(true)
    expect(getBatchTodayStats).toHaveBeenCalledTimes(3)
    expect(rows.value[1].stats).toEqual(used)
  })

  it('clears old values at site midnight even if the automatic reload fails', async () => {
    const { rows, refresh } = setup(1)
    getBatchTodayStats.mockResolvedValueOnce({ ...snapshot, stats: { 1: used } })
      .mockRejectedValueOnce(new Error('offline'))
    await refresh()
    await vi.advanceTimersByTimeAsync(999)
    expect(rows.value[1].stats).toEqual(used)
    await vi.advanceTimersByTimeAsync(1)
    expect(getBatchTodayStats).toHaveBeenCalledTimes(2)
    expect(rows.value[1]).toEqual({ failedAt: new Date().toISOString() })
    getBatchTodayStats.mockResolvedValueOnce({ ...snapshot, stats: { 1: used } })
    await refresh()
    expect(rows.value[1]).toEqual({ failedAt: new Date().toISOString() })
  })

  it('expires legacy responses without time metadata at local midnight', async () => {
    vi.setSystemTime(new Date(2026, 11, 17, 23, 59, 59))
    const { rows, refresh } = setup(1)
    getBatchTodayStats.mockResolvedValueOnce({ stats: { 1: used } }).mockResolvedValueOnce({ stats: {} })
    await refresh()
    expect(rows.value[1].stats).toEqual(used)
    await vi.advanceTimersByTimeAsync(1000)
    expect(rows.value[1]).toEqual({ failedAt: new Date().toISOString() })
  })
})
