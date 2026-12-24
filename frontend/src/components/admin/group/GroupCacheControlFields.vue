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
    <div v-if="enabled" class="mt-3 space-y-3">
      <div class="grid gap-3 sm:grid-cols-2">
        <div>
          <label>
            <span class="input-label">{{ t('admin.groups.cacheControl.floor') }}</span>
            <input
              v-model.number="floor"
              type="number"
              class="input"
              min="0"
              max="100"
              step="0.01"
              placeholder="0"
              data-testid="cache-hit-rate-floor"
            />
          </label>
          <p v-if="floorHint" class="input-hint">{{ floorHint }}</p>
        </div>
        <div>
          <label>
            <span class="input-label">{{ t('admin.groups.cacheControl.limit') }}</span>
            <input
              v-model.number="limit"
              type="number"
              class="input"
              :required="!rates.floor"
              min="0"
              max="100"
              step="0.01"
              placeholder="100"
              data-testid="cache-hit-rate-limit"
            />
          </label>
          <p v-if="limitHint" class="input-hint">{{ limitHint }}</p>
        </div>
      </div>
      <p v-if="rates.invalidRange" class="input-error-text" role="alert">
        {{ t('admin.groups.cacheControl.invalidRange') }}
      </p>
      <div class="grid items-center gap-3 sm:grid-cols-2">
        <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
          <input
            v-model="jitterEnabled"
            type="checkbox"
            class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
            data-testid="cache-jitter-enabled"
          />
          {{ t('admin.groups.cacheControl.jitterEnabled') }}
        </label>
        <label v-if="jitterEnabled">
          <span class="input-label">{{ t('admin.groups.cacheControl.jitter') }}</span>
          <input
            v-model.number="jitter"
            type="number"
            class="input"
            required
            min="0"
            max="100"
            step="0.01"
            placeholder="1"
            data-testid="cache-hit-rate-jitter"
          />
        </label>
      </div>
      <div>
        <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
          <input
            v-model="compensateZero"
            type="checkbox"
            class="rounded border-gray-300 text-blue-600 focus:ring-blue-500 disabled:opacity-50"
            :disabled="!rates.floor"
            data-testid="cache-compensate-zero"
          />
          {{ t('admin.groups.cacheControl.compensateZero') }}
        </label>
        <p class="input-hint">{{ t('admin.groups.cacheControl.compensateZeroHint') }}</p>
      </div>
      <p class="input-hint">{{ t('admin.groups.cacheControl.scope') }}</p>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import { parseCacheControlRates } from '@/utils/cacheHitRate'

const { t } = useI18n()
const enabled = defineModel<boolean>('enabled', { required: true })
const floor = defineModel<number | ''>('floor', { required: true })
const limit = defineModel<number | ''>('limit', { required: true })
const jitterEnabled = defineModel<boolean>('jitterEnabled', { required: true })
const jitter = defineModel<number | ''>('jitter', { required: true })
const compensateZero = defineModel<boolean>('compensateZero', { required: true })

const rates = computed(() => parseCacheControlRates(floor.value, limit.value, jitterEnabled.value ? jitter.value : 0))
const floorHint = computed(() => {
  const { floor: min, limit, jitter, invalidRange } = rates.value
  if (min === 0) return t('admin.groups.cacheControl.floorHint')
  if (min === undefined || limit === undefined || jitter === undefined || invalidRange) return ''
  const max = Math.min(limit, Number((min + jitter).toFixed(2)))
  return max === min
    ? t('admin.groups.cacheControl.fixedFloor', { min })
    : t('admin.groups.cacheControl.floorRange', { min, max })
})
const limitHint = computed(() => {
  const { limit: min, jitter, invalidRange } = rates.value
  if (invalidRange || jitter === undefined) return ''
  if (min === undefined) return t('admin.groups.cacheControl.limitHint')
  if (min === 100) return t('admin.groups.cacheControl.fullRate')
  if (jitter === 0) return t('admin.groups.cacheControl.fixedLimit', { min })
  const max = Math.min(100, Number((min + jitter).toFixed(2)))
  return t('admin.groups.cacheControl.range', { min, max })
})
</script>
