import { defineComponent, h, ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { describe, expect, it } from 'vitest'
import { useTagDraftGuard } from '../useTagDraftGuard'

async function mountGuard() {
  const dirty = ref(false)
  const saving = ref(false)
  let guard!: ReturnType<typeof useTagDraftGuard>
  const tags = defineComponent({
    setup() {
      guard = useTagDraftGuard(dirty, saving)
      return () => h('div')
    }
  })
  const other = defineComponent({ render: () => h('div') })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/tags', component: tags },
      { path: '/users', component: other },
      { path: '/groups', component: other }
    ]
  })
  await router.push('/tags')
  const wrapper = mount(RouterView, { global: { plugins: [router] } })
  return { dirty, saving, router, wrapper, guard }
}

function unloadPrevented() {
  const event = new Event('beforeunload', { cancelable: true })
  window.dispatchEvent(event)
  return event.defaultPrevented
}

describe('useTagDraftGuard', () => {
  it('protects drafts during tag switches and refreshes, and releases prompts after save or unmount', async () => {
    const { dirty, saving, guard, wrapper } = await mountGuard()
    expect(await guard.confirmDiscard()).toBe(true)
    expect(unloadPrevented()).toBe(false)

    dirty.value = true
    const first = guard.confirmDiscard()
    expect(guard.discardDialogOpen.value).toBe(true)
    const second = guard.confirmDiscard()
    expect(await first).toBe(false)
    guard.resolveDiscard(false)
    expect(await second).toBe(false)
    expect(unloadPrevented()).toBe(true)

    const interrupted = guard.confirmDiscard()
    saving.value = true
    guard.resolveDiscard(true)
    expect(await interrupted).toBe(false)
    dirty.value = false
    expect(unloadPrevented()).toBe(true)
    expect(await guard.confirmDiscard()).toBe(false)
    saving.value = false
    expect(unloadPrevented()).toBe(false)

    dirty.value = true
    const pending = guard.confirmDiscard()
    wrapper.unmount()
    expect(await pending).toBe(false)
    expect(unloadPrevented()).toBe(false)
  })

  it('keeps the active route when cancelled and only approves the latest navigation', async () => {
    const { dirty, saving, router, wrapper, guard } = await mountGuard()
    saving.value = true
    await router.push('/users')
    expect(router.currentRoute.value.path).toBe('/tags')
    saving.value = false
    dirty.value = true
    const cancelled = router.push('/users')
    await flushPromises()
    guard.resolveDiscard(false)
    await cancelled
    expect(router.currentRoute.value.path).toBe('/tags')

    const first = router.push('/users')
    await flushPromises()
    const second = router.push('/groups')
    await flushPromises()
    guard.resolveDiscard(true)
    await Promise.all([first, second])
    expect(router.currentRoute.value.path).toBe('/groups')
    expect(unloadPrevented()).toBe(false)
    wrapper.unmount()
  })
})
