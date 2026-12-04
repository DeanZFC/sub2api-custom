<template>
  <span v-if="id" class="min-w-0 break-all">
    <span class="block font-medium">{{ groupName(id, label, name) }}</span>
    <code class="block text-xs text-gray-500">{{ id }}</code>
  </span>
  <span v-else>—</span>
</template>

<script setup lang="ts">
import { useQQIdentityLabels } from '@/composables/useQQIdentityLabels'
defineProps<{ id: string; label?: string; name?: string }>()
const { groupName } = useQQIdentityLabels()
</script>
