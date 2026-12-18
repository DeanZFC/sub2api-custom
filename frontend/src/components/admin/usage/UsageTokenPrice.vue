<template>
  <span class="flex flex-wrap items-baseline justify-end gap-x-1 text-right font-medium">
    <del v-if="originalPrice !== price && originalCost > cost" class="text-[#6b7280] line-through">{{ originalPrice }}</del>
    <span>{{ price }} {{ t('usage.perMillionTokens') }}</span>
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatTokenPricePerMillion } from '@/utils/usagePricing'

const props = defineProps<{ tokens: number; originalCost: number; cost: number }>()
const { t } = useI18n()
const price = computed(() => formatTokenPricePerMillion(props.cost, props.tokens))
const originalPrice = computed(() => formatTokenPricePerMillion(props.originalCost, props.tokens))
</script>
