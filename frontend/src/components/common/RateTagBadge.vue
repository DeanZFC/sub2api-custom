<template>
  <span
    :title="name"
    :style="{ '--tag-color': color }"
    class="rate-tag inline-flex max-w-32 items-center gap-1 rounded-full px-1.5 py-px text-[10px] font-medium leading-3 text-slate-800 dark:text-slate-100"
  >
    <span aria-hidden="true" class="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--tag-color)] ring-1 ring-inset ring-black/10"></span>
    <span class="truncate">{{ name }}</span>
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useAuthStore } from '@/stores/auth'

const props = defineProps<{ name: string; tagId?: number }>()
const auth = useAuthStore()
const color = computed(() => auth.user?.tags?.find(tag => tag.id === props.tagId)?.color ?? '#94a3b8')
</script>

<style scoped>
.rate-tag {
  background-color: color-mix(in srgb, var(--tag-color) 15%, transparent);
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--tag-color) 40%, transparent);
}
</style>
