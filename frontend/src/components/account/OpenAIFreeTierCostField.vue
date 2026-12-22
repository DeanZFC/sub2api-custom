<script setup lang="ts">
import { useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import type { OpenAIFreeTierCost } from './openaiServiceTierBilling'

defineProps<{ bulk?: boolean }>()
const model = defineModel<OpenAIFreeTierCost>({ required: true })
const { t } = useI18n()
const descriptionId = useId()
const tiers = [
  { key: 'openai_free_fast_cost_enabled', id: 'openai-free-fast-cost', label: 'admin.accounts.openai.freeFastCost' },
  { key: 'openai_free_ultrafast_cost_enabled', id: 'openai-free-ultrafast-cost', label: 'admin.accounts.openai.freeUltrafastCost' }
] as const

// Absent keys preserve existing values on imports and bulk edits. False explicitly clears a tier.
function update(key: keyof OpenAIFreeTierCost, value?: boolean) {
  const next = { ...model.value }
  if (value === undefined) delete next[key]
  else next[key] = value
  model.value = next
}
</script>

<template>
  <div class="space-y-3 border-t border-gray-200 pt-4 dark:border-dark-600">
    <div
      v-for="{ key, id, label } in tiers"
      :key="key"
      class="flex items-center justify-between gap-x-4 gap-y-2"
      :class="{ 'flex-wrap': bulk }"
    >
      <label
        class="input-label mb-0"
        :for="bulk ? `bulk-edit-${id}-enabled` : `${descriptionId}-${id}`"
      >
        {{ t(label) }}
      </label>
      <input
        v-if="bulk"
        :id="`bulk-edit-${id}-enabled`"
        type="checkbox"
        :checked="model[key] !== undefined"
        :aria-controls="`${descriptionId}-${id}`"
        class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
        @change="update(key, ($event.target as HTMLInputElement).checked ? false : undefined)"
      />
      <div :class="{ 'w-full': bulk }">
        <Toggle
          :id="`${descriptionId}-${id}`"
          :data-testid="`${bulk ? 'bulk-edit-' : ''}${id}-toggle`"
          :model-value="model[key] === true"
          :disabled="bulk && model[key] === undefined"
          :aria-label="t(label)"
          :aria-describedby="descriptionId"
          class="disabled:cursor-not-allowed disabled:opacity-50"
          @update:model-value="update(key, $event)"
        />
      </div>
    </div>
    <p :id="descriptionId" class="text-xs text-gray-500 dark:text-gray-400">
      {{ t('admin.accounts.openai.freeTierCostDesc') }}
    </p>
  </div>
</template>
