<template>
  <div v-if="loading" class="flex justify-center py-10"><LoadingSpinner /></div>
  <div v-else-if="error" role="alert" class="flex flex-wrap items-center gap-3 text-sm text-red-600 dark:text-red-400">
    {{ error }}
    <button type="button" class="btn btn-secondary btn-sm" @click="load">{{ t('common.retry') }}</button>
  </div>
  <template v-else-if="rankings">
    <p class="mb-3 text-sm text-gray-500 dark:text-dark-300">{{ t('activities.date', { date: rankings.date }) }}</p>
    <div class="grid gap-6 md:grid-cols-2">
      <section v-for="kind in ['tokens', 'amount'] as const" :key="kind">
        <h2 class="flex items-center gap-2 font-semibold">
          <Icon name="trophy" size="sm" class="text-primary-600 dark:text-primary-400" />
          {{ t(`activities.${kind}`) }}
        </h2>
        <ol v-if="rankings[kind]?.length" class="mt-2 divide-y divide-gray-100 dark:divide-dark-700">
          <li v-for="row in rankings[kind]" :key="row.rank" class="flex items-center gap-3 py-2 text-sm">
            <span
              class="flex h-7 w-7 shrink-0 items-center justify-center rounded-full font-semibold tabular-nums"
              :class="row.rank <= 3
                ? 'bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                : 'bg-gray-100 text-gray-600 dark:bg-dark-800 dark:text-dark-300'"
            >{{ row.rank }}</span>
            {{ row.email }}
          </li>
        </ol>
        <p v-else class="pt-4 text-sm text-gray-500 dark:text-dark-300">{{ t('activities.emptyRankings') }}</p>
      </section>
    </div>
  </template>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { activitiesAPI, type ActivityRankings } from '@/api/activities'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import { extractApiErrorMessage } from '@/utils/apiError'

const { t } = useI18n()
const rankings = ref<ActivityRankings>()
const loading = ref(true)
const error = ref('')

async function load() {
  loading.value = true
  error.value = ''
  try {
    rankings.value = await activitiesAPI.rankings()
  } catch (e) {
    error.value = extractApiErrorMessage(e, t('activities.loadError'))
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>
