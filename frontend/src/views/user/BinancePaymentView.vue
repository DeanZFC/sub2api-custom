<template>
  <USDTCheckoutFrame
    :embedded="props.orderId !== undefined"
    :title="t('payment.binancePay.title')"
    @close="close"
  >
    <p v-if="loading" role="status">{{ t('common.loading') }}</p>
    <div v-else-if="order?.binance_pay" class="space-y-5">
      <template v-if="canPay">
        <section class="rounded-2xl border-2 border-amber-400 bg-amber-50 px-5 py-4 dark:border-amber-600 dark:bg-amber-950/50">
          <div class="flex items-center justify-between gap-3 text-sm font-semibold text-amber-800 dark:text-amber-200">
            <span>{{ t('payment.orders.paymentMethod') }}</span>
            <span role="timer" :aria-label="t('payment.qr.expiresIn')" class="rounded-full bg-amber-100 px-3 py-1 font-mono tabular-nums dark:bg-amber-900">{{ countdown }}</span>
          </div>
          <h2 class="mt-1 text-2xl font-bold text-gray-900 dark:text-white">{{ t('payment.binancePay.uidTransfer') }}</h2>
          <p class="mt-2 text-sm leading-6 text-amber-900 dark:text-amber-100">{{ t('payment.binancePay.instructions') }}</p>
        </section>
        <p role="status" class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('payment.binancePay.waiting') }}</p>
        <div class="space-y-4">
          <p class="rounded-lg bg-amber-50 px-4 py-3 text-sm leading-6 text-amber-800 dark:bg-amber-950/50 dark:text-amber-200">{{ t('payment.binancePay.amountNote') }}</p>
          <div class="rounded-xl bg-gray-50 p-4 dark:bg-dark-800">
            <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('payment.binancePay.amount') }}</p>
            <div class="mt-1 flex flex-wrap items-center justify-between gap-2">
              <p data-testid="binance-exact-amount" class="break-all font-mono text-2xl font-bold text-gray-900 dark:text-white">
                {{ order.binance_pay.exact_amount }} <span class="text-base">USDT</span>
              </p>
              <button type="button" class="btn btn-secondary btn-sm" @click="copy(order.binance_pay.exact_amount)">{{ t('payment.binancePay.copy') }}</button>
            </div>
            <p class="mt-2 text-sm font-medium text-emerald-700 dark:text-emerald-300">{{ t('payment.binancePay.expectedCredit') }} {{ credit }}</p>
          </div>
          <div>
            <p class="mb-2 text-sm text-gray-500 dark:text-gray-400">{{ t('payment.binancePay.receiver') }}</p>
            <div class="flex items-center justify-between gap-2 rounded-xl border border-gray-200 px-4 py-3 dark:border-dark-700">
              <p class="break-all font-mono text-lg font-semibold">{{ order.binance_pay.receiver_id }}</p>
              <button type="button" class="btn btn-secondary btn-sm" @click="copy(order.binance_pay.receiver_id)">{{ t('payment.binancePay.copy') }}</button>
            </div>
          </div>
        </div>
      </template>
      <p v-else role="status" class="rounded-xl bg-gray-50 p-4 font-medium text-gray-900 dark:bg-dark-800 dark:text-gray-100">{{ statusMessage }}</p>
      <dl class="space-y-2 border-t border-gray-100 pt-4 text-sm text-gray-600 dark:border-dark-700 dark:text-gray-300">
        <template v-if="order.binance_pay.rate">
          <div class="flex justify-between gap-3"><dt>{{ t('payment.usdt.orderAmount') }}</dt><dd>¥{{ order.binance_pay.cny_amount }}</dd></div>
          <div class="flex justify-between gap-3"><dt>{{ t('payment.usdt.rate') }}</dt><dd>1 USDT = {{ order.binance_pay.rate }} CNY</dd></div>
          <div v-if="order.binance_pay.cny_pay_amount !== order.binance_pay.cny_amount" class="flex justify-between gap-3"><dt>{{ t('payment.usdt.cnyPay') }}</dt><dd>¥{{ order.binance_pay.cny_pay_amount }}</dd></div>
        </template>
        <div v-if="!canPay" class="flex justify-between gap-3"><dt>{{ t('payment.binancePay.credited') }}</dt><dd>{{ credit }}</dd></div>
        <div class="flex justify-between gap-3"><dt>{{ t('payment.binancePay.expires') }}</dt><dd>{{ new Date(order.expires_at).toLocaleString() }}</dd></div>
        <div class="flex justify-between gap-3"><dt>{{ t('payment.orders.orderNo') }}</dt><dd class="break-all text-right font-mono">{{ order.out_trade_no }}</dd></div>
      </dl>
    </div>
    <p v-else role="alert" class="text-red-600 dark:text-red-400">{{ t('payment.binancePay.invalid') }}</p>
    <p v-if="error" class="mt-4 text-sm text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
    <p v-if="copyNotice" class="mt-3 text-sm" role="status">{{ copyNotice }}</p>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-2">
        <button v-if="canPay" type="button" class="btn btn-secondary text-red-600 dark:text-red-400" :disabled="busy" @click="cancelOrder">{{ t('payment.usdt.cancel') }}</button>
        <button v-if="props.orderId !== undefined" type="button" class="btn btn-secondary" @click="close">{{ t('common.close') }}</button>
        <button v-if="!loading && order?.status !== 'COMPLETED'" type="button" class="btn btn-primary" :disabled="busy" @click="checkPayment">{{ t(order ? 'payment.binancePay.check' : 'common.retry') }}</button>
      </div>
    </template>
  </USDTCheckoutFrame>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { paymentAPI } from '@/api/payment'
import USDTCheckoutFrame from '@/components/payment/USDTCheckoutFrame.vue'
import type { PaymentOrder } from '@/types/payment'

const props = defineProps<{ orderId?: number }>()
const emit = defineEmits<{ close: []; settled: [order: PaymentOrder] }>()
const route = useRoute()
const { t } = useI18n()
const orderId = computed(() => props.orderId ?? Number(route.query.order_id))
const order = ref<PaymentOrder | null>(null)
const loading = ref(false)
const busy = ref(false)
const error = ref('')
const copyNotice = ref('')
const cancellingOrPaid = ref(false)
const now = ref(Date.now())
let generation = 0
let poll: ReturnType<typeof setTimeout> | undefined
let clock: ReturnType<typeof setInterval> | undefined

const deadline = computed(() => Date.parse(order.value?.expires_at ?? ''))
const expired = computed(() => order.value?.status === 'EXPIRED' || (order.value?.status === 'PENDING' && deadline.value <= now.value))
const canPay = computed(() => order.value?.status === 'PENDING' && !order.value.paid_at && !expired.value && !cancellingOrPaid.value)
const credit = computed(() => order.value ? 'USD ' + order.value.amount.toFixed(2) : '')
const countdown = computed(() => {
  const seconds = Math.max(0, Math.floor((deadline.value - now.value) / 1000))
  return [Math.floor(seconds / 60), seconds % 60].map(n => String(n).padStart(2, '0')).join(':')
})
const statusMessage = computed(() => {
  if (order.value?.status === 'COMPLETED') return t('payment.binancePay.success')
  if (order.value?.status === 'PENDING' && (cancellingOrPaid.value || order.value.paid_at)) return t('payment.result.processingHint')
  if (expired.value) return t('payment.binancePay.expired')
  return t(`payment.status.${order.value?.status.toLowerCase()}`)
})

function acceptOrder(value: PaymentOrder) {
  const details = value.binance_pay
  if (value.id !== orderId.value || value.payment_type !== 'binance_pay' || !details ||
      !/^\d+\.\d{8}$/.test(details.exact_amount) || Number(details.exact_amount) <= 0 ||
      !/^\d+$/.test(details.receiver_id) || !Number.isFinite(Date.parse(value.expires_at))) {
    throw new Error('invalid order')
  }
  const previousStatus = order.value?.status
  if (value.status === 'PENDING' && previousStatus && (previousStatus !== 'PENDING' || (order.value?.paid_at && !value.paid_at))) return
  order.value = value
  if (value.status !== previousStatus && !['PENDING', 'PAID', 'RECHARGING'].includes(value.status)) emit('settled', value)
}

function schedulePoll() {
  clearTimeout(poll)
  if (!order.value || !['PENDING', 'EXPIRED', 'PAID', 'RECHARGING'].includes(order.value.status)) return
  // Continue checking recently expired orders for transfers sent before the deadline.
  if (Date.now() <= deadline.value + 5 * 60_000) poll = setTimeout(checkPayment, 10_000)
}

async function checkPayment() {
  if (busy.value) return
  clearTimeout(poll)
  const current = generation
  busy.value = true
  error.value = ''
  try {
    if (!Number.isSafeInteger(orderId.value) || orderId.value <= 0) throw new Error('invalid order id')
    const { data } = order.value
      ? await paymentAPI.verifyOrder(order.value.out_trade_no)
      : await paymentAPI.getOrder(orderId.value)
    if (current === generation) acceptOrder(data)
  } catch {
    if (current === generation) error.value = t('payment.binancePay.error')
  } finally {
    if (current === generation) {
      loading.value = false
      busy.value = false
      schedulePoll()
    }
  }
}

async function cancelOrder() {
  if (!order.value || !canPay.value || busy.value) return
  clearTimeout(poll)
  const current = generation
  const id = order.value.id
  busy.value = true
  error.value = ''
  try {
    const { data } = await paymentAPI.cancelOrder(id)
    if (current !== generation) return
    if (data.message !== 'cancelled' && data.message !== 'already_paid') throw new Error('unexpected cancellation response')
    // The upstream check can detect a transfer during cancellation. Read the persisted result.
    cancellingOrPaid.value = true
    const result = await paymentAPI.getOrder(id)
    if (current === generation) acceptOrder(result.data)
  } catch {
    if (current === generation) error.value = t('payment.binancePay.error')
  } finally {
    if (current === generation) {
      busy.value = false
      schedulePoll()
    }
  }
}

async function copy(value: string) {
  const current = generation
  try {
    await navigator.clipboard.writeText(value)
    if (current === generation) copyNotice.value = t('payment.binancePay.copied')
  } catch {
    if (current === generation) copyNotice.value = t('payment.binancePay.copyError')
  }
}

function stop() {
  generation++
  clearTimeout(poll)
  clearInterval(clock)
}

function close() {
  stop()
  emit('close')
}

watch(orderId, () => {
  stop()
  loading.value = true
  busy.value = false
  cancellingOrPaid.value = false
  copyNotice.value = ''
  order.value = null
  now.value = Date.now()
  clock = setInterval(() => { now.value = Date.now() }, 1000)
  void checkPayment()
}, { immediate: true })
onUnmounted(stop)
</script>
