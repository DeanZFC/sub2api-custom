<template>
  <div class="card">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('dashboard.quickActions') }}</h2>
    </div>
    <div class="divide-y divide-gray-100 px-4 dark:divide-dark-700">
      <router-link to="/keys" class="group flex w-full items-center gap-3 px-2 py-4 text-left transition-colors hover:bg-gray-50 focus-visible:ring-2 focus-visible:ring-primary-500 dark:hover:bg-dark-800/50">
        <div class="flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-xl bg-primary-50 transition-transform group-hover:scale-105 dark:bg-primary-900/30">
          <Icon name="key" size="md" class="text-primary-600 dark:text-primary-400" />
        </div>
        <div class="min-w-0 flex-1">
          <p class="text-sm font-medium text-gray-900 dark:text-white">{{ t('dashboard.createApiKey') }}</p>
          <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('dashboard.generateNewKey') }}</p>
        </div>
        <Icon
          name="chevronRight"
          size="md"
          class="text-gray-400 transition-colors group-hover:text-primary-500 dark:text-dark-500"
        />
      </router-link>

      <router-link to="/usage" class="group flex w-full items-center gap-3 px-2 py-4 text-left transition-colors hover:bg-gray-50 focus-visible:ring-2 focus-visible:ring-primary-500 dark:hover:bg-dark-800/50">
        <div class="flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-xl bg-primary-50 transition-transform group-hover:scale-105 dark:bg-primary-900/30">
          <Icon name="chart" size="md" class="text-primary-600 dark:text-primary-400" />
        </div>
        <div class="min-w-0 flex-1">
          <p class="text-sm font-medium text-gray-900 dark:text-white">{{ t('dashboard.viewUsage') }}</p>
          <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('dashboard.checkDetailedLogs') }}</p>
        </div>
        <Icon
          name="chevronRight"
          size="md"
          class="text-gray-400 transition-colors group-hover:text-primary-500 dark:text-dark-500"
        />
      </router-link>

      <router-link v-if="canUseBatchImage" to="/batch-image" class="group flex w-full items-center gap-3 px-2 py-4 text-left transition-colors hover:bg-gray-50 focus-visible:ring-2 focus-visible:ring-primary-500 dark:hover:bg-dark-800/50">
        <div class="flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-xl bg-primary-50 transition-transform group-hover:scale-105 dark:bg-primary-900/30">
          <Icon name="sparkles" size="md" class="text-primary-600 dark:text-primary-400" />
        </div>
        <div class="min-w-0 flex-1">
          <p class="text-sm font-medium text-gray-900 dark:text-white">{{ t('dashboard.batchImageAgent') }}</p>
          <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('dashboard.batchImageAgentDesc') }}</p>
        </div>
        <Icon
          name="chevronRight"
          size="md"
          class="text-gray-400 transition-colors group-hover:text-primary-500 dark:text-dark-500"
        />
      </router-link>

      <router-link to="/redeem" class="group flex w-full items-center gap-3 px-2 py-4 text-left transition-colors hover:bg-gray-50 focus-visible:ring-2 focus-visible:ring-primary-500 dark:hover:bg-dark-800/50">
        <div class="flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-xl bg-primary-50 transition-transform group-hover:scale-105 dark:bg-primary-900/30">
          <Icon name="gift" size="md" class="text-primary-600 dark:text-primary-400" />
        </div>
        <div class="min-w-0 flex-1">
          <p class="text-sm font-medium text-gray-900 dark:text-white">{{ t('dashboard.redeemCode') }}</p>
          <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('dashboard.addBalanceWithCode') }}</p>
        </div>
        <Icon
          name="chevronRight"
          size="md"
          class="text-gray-400 transition-colors group-hover:text-primary-500 dark:text-dark-500"
        />
      </router-link>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useBatchImageAccess } from '@/composables/useBatchImageAccess'
const { t } = useI18n()
const { canUseBatchImage, refreshBatchImageAccess } = useBatchImageAccess()

onMounted(() => {
  void refreshBatchImageAccess()
})
</script>
