<template>
  <div class="mt-3">
    <label :for="id" class="input-label">{{ t('admin.groups.openaiFast.routing') }}</label>
    <Select
      :id="id"
      v-model="policy"
      :options="options"
      :aria-label="t('admin.groups.openaiFast.routing')"
      :aria-describedby="`${id}-hint`"
      :searchable="false"
      data-testid="openai-fast-routing-policy"
    />
    <p :id="`${id}-hint`" class="input-hint" aria-live="polite">
      {{ t('admin.groups.openaiFast.routingScope') }}
      {{ options.find(option => option.value === policy)?.hint }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import type { GroupOpenAIFastRoutingPolicy } from '@/types'

const { t } = useI18n()
const id = useId()
const policy = defineModel<GroupOpenAIFastRoutingPolicy>({ required: true })
const options = computed(() => [
  {
    value: 'preserve',
    label: t('admin.groups.openaiFast.preserve'),
    hint: t('admin.groups.openaiFast.preserveHint')
  },
  {
    value: 'prefer_free',
    label: t('admin.groups.openaiFast.preferFree'),
    hint: t('admin.groups.openaiFast.preferFreeHint')
  },
  {
    value: 'free_only',
    label: t('admin.groups.openaiFast.freeOnly'),
    hint: t('admin.groups.openaiFast.freeOnlyHint')
  }
] satisfies { value: GroupOpenAIFastRoutingPolicy; label: string; hint: string }[])
</script>
