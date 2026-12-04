<template>
  <section class="space-y-4">
    <p v-if="loading" role="status">{{ t('common.loading') }}</p>
    <div ref="mountPoint" class="min-h-32" />
    <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <button type="button" class="btn btn-primary w-full" :disabled="!ready || submitting || submitted" @click="pay">
      {{ t(submitting || submitted ? 'payment.qqCheckout.confirming' : 'payment.stripePay') }}
    </button>
  </section>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Stripe, StripeElements, StripePaymentElement } from '@stripe/stripe-js'

const props = defineProps<{ clientSecret: string; publishableKey: string; returnUrl: string }>()
const emit = defineEmits<{ submitted: [] }>()
const { t } = useI18n()
const mountPoint = ref<HTMLElement | null>(null)
const loading = ref(true)
const ready = ref(false)
const submitting = ref(false)
const submitted = ref(false)
const error = ref('')
let disposed = false
let stripe: Stripe | null = null
let elements: StripeElements | null = null
let element: StripePaymentElement | null = null

onMounted(async () => {
  try {
    const { loadStripe } = await import('@stripe/stripe-js/pure')
    if (disposed) return
    const instance = await loadStripe(props.publishableKey)
    if (disposed) return
    if (!instance || !mountPoint.value) throw new Error('unavailable')
    stripe = instance
    elements = instance.elements({ clientSecret: props.clientSecret })
    element = elements.create('payment', { layout: 'tabs' })
    element.on('ready', () => { if (!disposed) ready.value = true })
    element.on('loaderror', () => { if (!disposed) error.value = t('payment.stripeLoadFailed') })
    element.mount(mountPoint.value)
  } catch {
    if (!disposed) error.value = t('payment.stripeLoadFailed')
  } finally {
    if (!disposed) loading.value = false
  }
})

async function pay() {
  if (!stripe || !elements || !ready.value || submitting.value || submitted.value || disposed) return
  submitting.value = true
  error.value = ''
  try {
    const result = await stripe.confirmPayment({
      elements,
      confirmParams: { return_url: props.returnUrl },
      redirect: 'if_required',
    })
    if (disposed) return
    if (result.error) {
      error.value = result.error.message || t('payment.result.failed')
    } else {
      submitted.value = true
      emit('submitted')
    }
  } catch {
    if (!disposed) error.value = t('payment.result.failed')
  } finally {
    if (!disposed) submitting.value = false
  }
}

onUnmounted(() => {
  disposed = true
  element?.destroy()
})
</script>
