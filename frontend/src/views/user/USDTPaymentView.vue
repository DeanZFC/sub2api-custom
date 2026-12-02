<template>
  <USDTCheckout
    :key="id"
    :order-id="id"
    :embedded="orderId !== undefined"
    @close="emit('close')"
    @settled="emit('settled', $event)"
  />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import USDTCheckout from '@/components/payment/USDTCheckout.vue'
import type { PaymentOrder } from '@/types/payment'

const props = defineProps<{ orderId?: number }>()
const emit = defineEmits<{ close: []; settled: [order: PaymentOrder] }>()
const route = useRoute()
const id = computed(() => props.orderId ?? Number(route.query.order_id))
</script>
