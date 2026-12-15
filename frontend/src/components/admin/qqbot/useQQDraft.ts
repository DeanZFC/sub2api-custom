import { computed, inject, onBeforeUnmount, ref, toValue, watch, type MaybeRefOrGetter } from 'vue'
import { routerKey, type Router } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { requestConfirmation } from '@/composables/useDialogRequest'

const registries = new WeakMap<Router, Set<() => boolean>>()

export function useQQDraft<T>(source: MaybeRefOrGetter<T>) {
  const snapshot = () => JSON.stringify(toValue(source), (key, value) => key.startsWith('_') ? undefined : value)
  const baseline = ref<string>()
  watch(() => toValue(source), value => { if (value != null && baseline.value === undefined) baseline.value = snapshot() }, { deep: true, immediate: true, flush: 'sync' })
  const dirty = computed(() => baseline.value !== undefined && snapshot() !== baseline.value)
  const markSaved = () => { baseline.value = snapshot() }
  useQQDirtyGuard(dirty)
  return { dirty, markSaved }
}

export function useQQDirtyGuard(dirty: Readonly<{ value: boolean }>) {
  const { t } = useI18n()
  const router = inject(routerKey, undefined)
  // KeepAlive drafts remain registered when their tab is not visible.
  let registry = router && registries.get(router)
  if (router && !registry) {
    registry = new Set()
    registries.set(router, registry)
    router.beforeEach((to, from) => {
      const preservesDrafts = to.path === from.path && ['/admin/qqbot/activities', '/admin/qqbot/config', '/admin/qqbot/groups'].includes(to.path)
      return preservesDrafts || ![...registries.get(router)!].some(check => check()) || requestConfirmation(t('qqbot.workspace.leaveConfirm'), { danger: true })
    })
  }
  const check = () => dirty.value
  registry?.add(check)
  const beforeUnload = (event: BeforeUnloadEvent) => { if (dirty.value) { event.preventDefault(); event.returnValue = '' } }
  window.addEventListener('beforeunload', beforeUnload)
  onBeforeUnmount(() => { registry?.delete(check); window.removeEventListener('beforeunload', beforeUnload) })
}

export function hasQQDrafts(router: Router) { return [...(registries.get(router) || [])].some(check => check()) }
