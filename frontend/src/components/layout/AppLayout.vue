<template>
  <div
    class="app-shell bg-gray-50 dark:bg-dark-950"
    :class="[
      contained ? 'app-layout-contained flex h-dvh flex-col overflow-hidden' : 'min-h-screen',
      { 'sidebar-collapsed': appStore.sidebarCollapsed }
    ]"
  >
    <AppHeader />
    <main
      class="console-frame console-main"
      :class="{ 'min-h-0 flex-1 overflow-hidden': contained }"
    >
      <slot />
    </main>
  </div>
</template>

<script setup lang="ts">
import '@/styles/onboarding.css'
import { onMounted } from 'vue'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useAdminWorkspace } from '@/composables/useAdminWorkspace'
import { useOnboardingTour } from '@/composables/useOnboardingTour'
import { useOnboardingStore } from '@/stores/onboarding'
import AppHeader from './AppHeader.vue'

// Contained pages own their scrolling, while other pages scroll with the document.
withDefaults(defineProps<{ contained?: boolean }>(), { contained: false })

const appStore = useAppStore()
const authStore = useAuthStore()
const isAdminWorkspace = useAdminWorkspace()
const { replayTour } = useOnboardingTour({
  storageKey: authStore.isAdmin ? 'admin_guide' : 'user_guide',
  autoStart: isAdminWorkspace.value
})

const onboardingStore = useOnboardingStore()
onMounted(() => {
  onboardingStore.setReplayCallback(replayTour)
})

defineExpose({ replayTour })
</script>

<style scoped>
.app-shell {
  --console-gutter: 1rem;
  --console-bar-height: 3.5rem;
  --console-nav-height: 3.875rem;
  --console-nav-gap: max(0.75rem, env(safe-area-inset-bottom, 0px));
  --console-bottom-offset: calc(var(--console-nav-height) + var(--console-nav-gap));
  --console-heading-height: 5rem;
  --console-content-height: calc(100dvh - var(--console-bar-height) - var(--console-heading-height) - var(--console-gutter) - var(--console-bottom-offset));
}
/* Some backend-only sessions have no navigation links. */
.app-shell:not(:has(.console-navigation)) {
  --console-bottom-offset: 0px;
}
.console-main {
  padding-bottom: calc(var(--console-gutter) + var(--console-bottom-offset));
}
@media (max-width: 1023px) {
  .console-main :deep(:focus) {
    scroll-margin-bottom: calc(var(--console-bottom-offset) + 0.5rem);
  }
}
@media (min-width: 768px) {
  .app-shell {
    --console-gutter: 1.5rem;
    --console-heading-height: 6rem;
  }
}
@media (min-width: 1024px) {
  .app-shell {
    --console-sidebar-width: 220px;
    --console-bottom-offset: 0px;
    --console-gutter: clamp(1.25rem, 2vw, 2rem);
  }
  .app-shell.sidebar-collapsed {
    --console-sidebar-width: 64px;
  }
  .app-shell:has(.console-navigation) {
    padding-inline-start: var(--console-sidebar-width);
  }
}
@media (min-width: 1024px) and (prefers-reduced-motion: no-preference) {
  .app-shell {
    transition: padding-inline-start 180ms ease;
  }
}
:global(body:has(.app-layout-contained)) {
  min-height: 100dvh;
}
</style>
