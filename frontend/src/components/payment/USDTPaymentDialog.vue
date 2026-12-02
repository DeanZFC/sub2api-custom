<template>
  <component
    :is="views[paymentType]"
    :key="orderId"
    :order-id="orderId"
    @close="emit('close')"
    @settled="emit('settled', $event)"
  />
</template>

<script setup lang="ts">
import { defineAsyncComponent } from 'vue'
import type { PaymentOrder } from '@/types/payment'

const views = {
  binance_usdt: defineAsyncComponent(() => import('@/views/user/USDTPaymentView.vue')),
  binance_pay: defineAsyncComponent(() => import('@/views/user/BinancePaymentView.vue')),
}

defineProps<{ paymentType: keyof typeof views; orderId: number }>()
const emit = defineEmits<{ close: []; settled: [order: PaymentOrder] }>()
</script>
