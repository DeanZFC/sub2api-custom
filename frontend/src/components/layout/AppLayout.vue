<template>
  <div
    class="app-shell bg-gray-50 dark:bg-dark-950"
    :class="[
      contained ? 'app-layout-contained flex h-dvh flex-col overflow-hidden' : 'min-h-screen',
      { 'personal-dashboard': route.path === '/dashboard' }
    ]"
  >
    <AppHeader />
    <main
      class="mx-auto w-full min-w-0 px-4 pb-4 md:px-6 md:pb-6 lg:px-8 lg:pb-8"
      :class="{ 'min-h-0 flex-1 overflow-hidden': contained }"
    >
      <slot />
    </main>
  </div>
</template>

<script setup lang="ts">
import '@/styles/onboarding.css'
import { onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useAdminWorkspace } from '@/composables/useAdminWorkspace'
import { useOnboardingTour } from '@/composables/useOnboardingTour'
import { useOnboardingStore } from '@/stores/onboarding'
import AppHeader from './AppHeader.vue'

// Contained pages own their scrolling, while other pages scroll with the document.
withDefaults(defineProps<{ contained?: boolean }>(), { contained: false })

const route = useRoute()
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
  --console-width: 100%;
  --console-bar-height: 7.5rem;
  --console-heading-height: 5rem;
  --console-bottom: 1rem;
  --console-content-height: calc(100dvh - var(--console-bar-height) - var(--console-heading-height) - var(--console-bottom));
}
.personal-dashboard {
  --console-width: 78rem;
}
main {
  max-width: var(--console-width);
}
@media (min-width: 768px) {
  .app-shell {
    --console-bottom: 1.5rem;
    --console-heading-height: 6rem;
  }
}
@media (min-width: 1024px) {
  .app-shell {
    --console-bar-height: 4.875rem;
    --console-heading-height: 6.5rem;
    --console-bottom: 2rem;
  }
}
:global(body:has(.app-layout-contained)) {
  min-height: 100dvh;
}
</style>
