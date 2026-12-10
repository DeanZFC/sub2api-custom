import { onBeforeUnmount, ref, watch, type Ref } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'

export function useTagDraftGuard(dirty: Readonly<Ref<boolean>>, saving: Readonly<Ref<boolean>>) {
  const discardDialogOpen = ref(false)
  let pending: ((discard: boolean) => void) | undefined

  function resolveDiscard(discard: boolean) {
    pending?.(discard && !saving.value)
    pending = undefined
    discardDialogOpen.value = false
  }

  async function confirmDiscard(): Promise<boolean> {
    // A second navigation supersedes the first. Confirming must execute only the latest action.
    if (pending) resolveDiscard(false)
    if (saving.value) return false
    if (!dirty.value) return true
    return new Promise(resolve => {
      pending = resolve
      discardDialogOpen.value = true
    })
  }

  onBeforeRouteLeave(() => confirmDiscard())
  onBeforeUnmount(() => resolveDiscard(false))

  // Attach the native refresh/close prompt only while there is work to protect.
  watch(() => dirty.value || saving.value, (shouldWarn, _, onCleanup) => {
    if (!shouldWarn) return
    const beforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault()
      event.returnValue = ''
    }
    window.addEventListener('beforeunload', beforeUnload)
    onCleanup(() => window.removeEventListener('beforeunload', beforeUnload))
  }, { immediate: true, flush: 'sync' })

  return { confirmDiscard, discardDialogOpen, resolveDiscard }
}
