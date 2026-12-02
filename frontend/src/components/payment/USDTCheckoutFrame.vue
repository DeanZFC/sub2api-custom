<template>
  <BaseDialog v-if="embedded" :show="true" :title="title" width="wide" @close="emit('close')">
    <slot />
    <template #footer><slot name="footer" /></template>
  </BaseDialog>
  <main v-else class="min-h-screen bg-gray-50 px-4 py-8 text-gray-900 dark:bg-dark-950 dark:text-gray-100">
    <section class="mx-auto max-w-4xl overflow-hidden rounded-2xl border border-gray-200 bg-white shadow-sm dark:border-dark-700 dark:bg-dark-900">
      <header class="modal-header">
        <h1 class="modal-title">{{ title }}</h1>
        <RouterLink to="/purchase" class="text-sm text-gray-500 dark:text-gray-400">{{ t('payment.usdt.back') }}</RouterLink>
      </header>
      <div class="px-4 py-3 sm:px-6 sm:py-4"><slot /></div>
      <div class="modal-footer"><slot name="footer" /></div>
    </section>
  </main>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'

defineProps<{ embedded: boolean; title: string }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
</script>
