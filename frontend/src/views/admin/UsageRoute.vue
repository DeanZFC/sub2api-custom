<template>
  <!-- The route guard runs on navigation. Also discard the whole view if the live session changes. -->
  <UsageView v-if="auth.isAuthenticated && auth.isAdmin && auth.user" :key="auth.user.id" />
</template>

<script setup lang="ts">
import { useAuthStore } from '@/stores/auth'
import UsageView from './UsageView.vue'

const auth = useAuthStore()
</script>
