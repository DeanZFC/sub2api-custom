import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { getGroupOutcomes, type MonitorOutcomeSegment } from '@/api/channelMonitorV2'
import { useGroupChannelStatus } from '@/composables/useGroupChannelStatus'

vi.mock('@/api/channelMonitorV2', () => ({ getGroupOutcomes: vi.fn() }))

const outcomesMock = vi.mocked(getGroupOutcomes)
const wrappers: Array<{ unmount: () => void }> = []
let now: number

type Outcomes = Record<number, MonitorOutcomeSegment[]>
const groupSample = [{ count: 2, passed: 1 }]

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((resolveFn, rejectFn) => {
    resolve = resolveFn
    reject = rejectFn
  })
  return { promise, resolve, reject }
}

function setup(initial: { enabled?: boolean; active?: boolean; userId?: number | null; groupIds?: number[] } = {}) {
  const enabled = ref(initial.enabled ?? true)
  const active = ref(initial.active ?? false)
  const userId = ref<number | null>(initial.userId === undefined ? 42 : initial.userId)
  const groupIds = ref(initial.groupIds ?? [7, 9])
  let status!: ReturnType<typeof useGroupChannelStatus>
  const wrapper = mount(defineComponent({
    setup() {
      status = useGroupChannelStatus({ enabled, selectorOpen: active, userId, groupIds, visibleGroupIds: ref([]) })
      return () => h('div')
    },
  }))
  wrappers.push(wrapper)
  return { status, enabled, active, userId, groupIds, wrapper }
}

async function settle() {
  await nextTick()
  await flushPromises()
}

describe('useGroupChannelStatus', () => {
  beforeEach(() => {
    now = Date.UTC(2026, 8, 21, 1, 30)
    vi.spyOn(Date, 'now').mockImplementation(() => now)
    outcomesMock.mockReset()
    outcomesMock.mockResolvedValue({ 7: groupSample })
  })

  afterEach(() => {
    for (const wrapper of wrappers.splice(0)) wrapper.unmount()
    vi.restoreAllMocks()
  })

  it('loads only when an enabled selector is active and a user and group scope exist', async () => {
    const state = setup({ enabled: false, userId: null, groupIds: [] })
    await state.status.ensureLoaded()
    await settle()
    expect(outcomesMock).not.toHaveBeenCalled()

    state.active.value = true
    await settle()
    state.enabled.value = true
    await settle()
    state.userId.value = 42
    await settle()
    expect(outcomesMock).not.toHaveBeenCalled()

    state.active.value = false
    state.groupIds.value = [7]
    await settle()
    await state.status.ensureLoaded()
    expect(outcomesMock).not.toHaveBeenCalled()

    state.active.value = true
    await settle()
    expect(outcomesMock).toHaveBeenCalledTimes(1)
    expect(outcomesMock).toHaveBeenCalledWith(
      [7], expect.any(AbortSignal),
    )
  })

  it('deduplicates in-flight loads and normalizes reordered group scopes', async () => {
    const pending = deferred<Outcomes>()
    outcomesMock.mockReturnValueOnce(pending.promise)
    const state = setup({ active: true, groupIds: [9, 7, 9] })
    await nextTick()
    const load = state.status.ensureLoaded()
    void state.status.ensureLoaded()
    expect(state.status.loading.value).toBe(true)
    expect(outcomesMock).toHaveBeenCalledTimes(1)
    expect(outcomesMock.mock.calls[0][0]).toEqual([7, 9])

    state.groupIds.value = [7, 9]
    await nextTick()
    expect(outcomesMock.mock.calls[0][1]?.aborted).toBe(false)
    pending.resolve({ 7: groupSample })
    await load
    await settle()
    expect(outcomesMock).toHaveBeenCalledTimes(1)
    expect(state.status.loading.value).toBe(false)
    expect(state.status.outcomes.value).toEqual({ 7: groupSample })
  })

  it('uses a 60 second cache, does not poll, and clears stale bars before refresh', async () => {
    const interval = vi.spyOn(globalThis, 'setInterval')
    const state = setup({ active: true })
    await settle()
    expect(state.status.outcomes.value[7]).toEqual(groupSample)

    state.active.value = false
    await nextTick()
    now += 59_000
    state.active.value = true
    await settle()
    expect(outcomesMock).toHaveBeenCalledTimes(1)

    now += 2_000
    await settle()
    expect(outcomesMock).toHaveBeenCalledTimes(1)
    expect(interval).not.toHaveBeenCalled()

    const refresh = deferred<Outcomes>()
    outcomesMock.mockReturnValueOnce(refresh.promise)
    const load = state.status.ensureLoaded()
    expect(outcomesMock).toHaveBeenCalledTimes(2)
    expect(state.status.outcomes.value).toEqual({})
    expect(state.status.outcomes.value[7]).toBeUndefined()
    expect(state.status.loading.value).toBe(true)
    refresh.resolve({ 9: groupSample })
    await load
    expect(state.status.outcomes.value[9]).toEqual(groupSample)
  })

  it('aborts superseded group loads and ignores late responses from the old scope', async () => {
    const old = deferred<Outcomes>()
    const current = deferred<Outcomes>()
    outcomesMock.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise)
    const state = setup({ active: true, groupIds: [7] })
    const oldSignal = outcomesMock.mock.calls[0][1]
    state.groupIds.value = [9]
    expect(oldSignal?.aborted).toBe(true)
    expect(state.status.outcomes.value).toEqual({})
    await nextTick()
    expect(outcomesMock).toHaveBeenCalledTimes(2)
    current.resolve({ 9: groupSample })
    await settle()
    old.resolve({ 7: groupSample })
    await settle()
    expect(state.status.outcomes.value[7]).toBeUndefined()
    expect(state.status.outcomes.value[9]).toEqual(groupSample)
    expect(state.status.loading.value).toBe(false)
    expect(state.status.unavailable.value).toBe(false)
  })

  it('invalidates another user cache immediately and rejects late failed requests', async () => {
    const old = deferred<Outcomes>()
    const current = deferred<Outcomes>()
    outcomesMock.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise)
    const state = setup({ active: true })
    state.userId.value = 43
    expect(outcomesMock.mock.calls[0][1]?.aborted).toBe(true)
    await nextTick()
    current.resolve({ 9: groupSample })
    await settle()
    old.reject(new Error('old user request failed late'))
    await settle()
    expect(state.status.outcomes.value[9]).toEqual(groupSample)
    expect(state.status.unavailable.value).toBe(false)

    state.userId.value = null
    expect(state.status.outcomes.value).toEqual({})
    expect(state.status.outcomes.value[9]).toBeUndefined()
    await settle()
    expect(outcomesMock).toHaveBeenCalledTimes(2)
  })

  it.each(['disabled', 'empty groups'] as const)('clears cached results and cancels in-flight loads when %s', async (reason) => {
    const state = setup({ active: true })
    await settle()
    expect(state.status.outcomes.value[7]).toEqual(groupSample)
    now += 60_001
    const pending = deferred<Outcomes>()
    outcomesMock.mockReturnValueOnce(pending.promise)
    const load = state.status.ensureLoaded()
    const signal = outcomesMock.mock.calls[1][1]
    if (reason === 'disabled') state.enabled.value = false
    else state.groupIds.value = []
    expect(signal?.aborted).toBe(true)
    expect(state.status.outcomes.value).toEqual({})
    expect(state.status.loading.value).toBe(false)
    pending.resolve({ 7: groupSample })
    await load
    await settle()
    expect(state.status.outcomes.value[7]).toBeUndefined()
    expect(outcomesMock).toHaveBeenCalledTimes(2)
  })

  it('degrades failed loads without rejection and backs off until the cache expires', async () => {
    outcomesMock.mockRejectedValueOnce(new Error('monitor disabled'))
    const state = setup({ active: true })
    await settle()
    expect(state.status.unavailable.value).toBe(true)
    expect(state.status.loading.value).toBe(false)
    expect(state.status.outcomes.value).toEqual({})
    await expect(state.status.ensureLoaded()).resolves.toBeUndefined()
    expect(outcomesMock).toHaveBeenCalledTimes(1)

    now += 60_001
    await state.status.ensureLoaded()
    expect(outcomesMock).toHaveBeenCalledTimes(2)
    expect(state.status.unavailable.value).toBe(false)
    expect(state.status.outcomes.value[7]).toEqual(groupSample)
  })

  it('cancels a request on destruction and never writes its response or loads again', async () => {
    const pending = deferred<Outcomes>()
    outcomesMock.mockReturnValueOnce(pending.promise)
    const state = setup({ active: true })
    const signal = outcomesMock.mock.calls[0][1]
    state.wrapper.unmount()
    expect(signal?.aborted).toBe(true)
    pending.resolve({ 7: groupSample })
    await settle()
    await state.status.ensureLoaded()
    expect(state.status.outcomes.value).toEqual({})
    expect(state.status.loading.value).toBe(false)
    expect(outcomesMock).toHaveBeenCalledTimes(1)
  })
})
