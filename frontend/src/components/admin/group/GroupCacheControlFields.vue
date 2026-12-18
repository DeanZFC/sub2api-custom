<template>
  <section class="border-t border-gray-200 pt-4 dark:border-dark-600">
    <div class="flex items-start justify-between gap-3">
      <div>
        <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300">
          {{ t('admin.groups.cacheControl.enable') }}
        </h4>
        <p class="input-hint">{{ t('admin.groups.cacheControl.hint') }}</p>
      </div>
      <Toggle
        v-model="enabled"
        :aria-label="t('admin.groups.cacheControl.enable')"
        data-testid="cache-control-toggle"
      />
    </div>
    <div v-if="enabled" class="mt-3">
      <label class="block sm:w-1/2">
        <span class="input-label">{{ t('admin.groups.cacheControl.limit') }}</span>
        <input
          v-model.number="limit"
          type="number"
          class="input"
          required
          min="0"
          max="100"
          step="0.01"
          placeholder="80"
          data-testid="cache-hit-rate-limit"
        />
      </label>
      <p class="input-hint">{{ rangeHint }}</p>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import { parseCacheHitRateLimit } from '@/utils/cacheHitRate'

const { t } = useI18n()
const enabled = defineModel<boolean>('enabled', { required: true })
const limit = defineModel<number | ''>('limit', { required: true })
const rangeHint = computed(() => {
  const min = parseCacheHitRateLimit(limit.value)
  if (min === undefined) return t('admin.groups.cacheControl.limitHint')
  if (min === 100) return t('admin.groups.cacheControl.fullRate')
  const max = Math.min(100, Number((min + 1).toFixed(2)))
  return t('admin.groups.cacheControl.range', { min, max })
})
</script>
