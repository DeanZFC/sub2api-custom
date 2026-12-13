import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { useAdminSettingsStore, useAuthStore } from '@/stores'

// Derive the workspace from the URL so refresh, history and separate tabs agree.
export function useAdminWorkspace() {
  const route = useRoute()
  const auth = useAuthStore()
  const settings = useAdminSettingsStore()

  return computed(() => {
    if (!auth.isAdmin) return false
    if (route.meta.requiresAdmin || route.path.startsWith('/admin/')) return true
    // Custom pages in both workspaces share the same /custom/:id route.
    return route.name === 'CustomPage' && settings.customMenuItems.some(
      item => item.id === route.params.id && item.visibility === 'admin'
    )
  })
}
