<template>
  <USDTCheckoutFrame :embedded="embedded" :title="t('payment.usdt.title')" @close="emit('close')">
    <p v-if="loading" role="status">{{ t('common.loading') }}</p>
    <template v-else-if="order?.usdt">
      <template v-if="canPay">
        <div class="rounded-2xl border-2 border-amber-400 bg-amber-50 px-4 py-4 dark:bg-amber-950/40 sm:px-5">
          <div class="flex items-center justify-between gap-3">
            <p class="text-xs font-semibold text-amber-800 dark:text-amber-300">{{ t('payment.usdt.networkLabel') }}</p>
            <span class="rounded-full bg-amber-100 px-3 py-1 font-mono text-sm font-semibold leading-none text-amber-800 dark:bg-amber-900 dark:text-amber-100" role="timer">{{ countdown }}</span>
          </div>
          <p class="mt-1 text-2xl font-bold text-gray-900 dark:text-white sm:text-3xl">{{ networkName }}</p>
          <p class="mt-2 text-sm font-semibold text-red-600 dark:text-red-400">{{ t('payment.usdt.networkWarning', { network: networkName }) }}</p>
        </div>
        <h2 class="my-5 text-lg font-semibold text-gray-900 dark:text-white" role="status">{{ t('payment.usdt.waiting') }}</h2>
        <div class="grid items-start gap-5 sm:grid-cols-[minmax(0,28%)_minmax(0,1fr)]">
          <div class="order-2 mx-auto w-full max-w-60 text-center sm:order-1">
            <p class="mb-2 rounded-full bg-red-600 px-4 py-1.5 text-sm font-semibold text-white">{{ t('payment.usdt.qrNetwork', { network: networkName }) }}</p>
            <div class="flex aspect-square items-center justify-center rounded-2xl border border-gray-200 bg-white p-3">
              <img v-if="qr" :src="qr" :alt="t('payment.usdt.qrAlt')" width="240" height="240" class="h-full w-full object-contain" data-testid="usdt-qr" />
            </div>
            <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">{{ t('payment.usdt.qrNotice') }}</p>
          </div>
          <div class="order-1 min-w-0 space-y-4 sm:order-2">
            <p class="rounded-lg bg-amber-50 px-3 py-2 text-xs leading-5 text-amber-900 dark:bg-amber-950/40 dark:text-amber-200">{{ t('payment.usdt.exactNotice', { amount: order.usdt.exact_amount }) }}</p>
            <div class="rounded-xl bg-gray-50 p-4 dark:bg-dark-700">
              <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.usdt.exactAmount') }}</p>
              <div class="mt-1 flex flex-wrap items-center justify-between gap-2">
                <p class="font-mono text-2xl font-bold text-gray-900 dark:text-gray-100" data-testid="usdt-amount">{{ order.usdt.exact_amount }} <span class="text-sm">USDT</span></p>
                <button type="button" class="btn btn-secondary btn-sm" @click="copy(order.usdt.exact_amount)">{{ t('payment.usdt.copy') }}</button>
              </div>
              <dl v-if="order.usdt.base_amount && Number(order.usdt.discount_amount) > 0" class="mt-3 space-y-1 text-xs text-gray-500 dark:text-gray-400" data-testid="usdt-discount">
                <div class="flex justify-between gap-3"><dt>{{ t('payment.usdt.baseAmount') }}</dt><dd>{{ order.usdt.base_amount }} USDT</dd></div>
                <div class="flex justify-between gap-3 text-emerald-700 dark:text-emerald-300"><dt>{{ t('payment.usdt.discountAmount') }}</dt><dd>−{{ order.usdt.discount_amount }} USDT</dd></div>
              </dl>
              <p class="mt-2 text-sm text-emerald-700 dark:text-emerald-300">{{ t('payment.usdt.expectedCredit', { amount: order.amount.toFixed(2) }) }}</p>
            </div>
            <div>
              <p class="mb-2 text-xs text-gray-500 dark:text-gray-400">{{ t('payment.usdt.address') }}</p>
              <div class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-gray-200 px-3 py-2 dark:border-dark-600">
                <p class="min-w-0 break-all font-mono text-sm text-gray-900 dark:text-gray-100" data-testid="usdt-address">{{ order.usdt.address }}</p>
                <button type="button" class="btn btn-secondary btn-sm" @click="copy(order.usdt.address)">{{ t('payment.usdt.copyAddress') }}</button>
              </div>
            </div>
          </div>
        </div>
      </template>
      <div v-else-if="complete" role="status" class="rounded-xl bg-emerald-50 p-5 font-semibold text-emerald-800 dark:bg-emerald-950 dark:text-emerald-200">{{ t('payment.usdt.success') }}</div>
      <div v-else-if="expired" role="status" class="rounded-xl bg-amber-50 p-5 text-amber-900 dark:bg-amber-950 dark:text-amber-100">{{ t('payment.usdt.expired') }}</div>
      <div v-else-if="progress" role="status" class="rounded-xl bg-amber-50 p-5 text-amber-900 dark:bg-amber-950 dark:text-amber-100">{{ t(`payment.usdt.${progress}`) }}</div>
      <p v-else role="status">{{ t(`payment.status.${order.status.toLowerCase()}`) }}</p>
      <dl class="mt-5 flex flex-wrap gap-x-6 gap-y-1 text-xs leading-5 text-gray-500 dark:text-gray-400">
        <div class="flex gap-2"><dt>{{ t('payment.orders.orderId') }}</dt><dd class="break-all font-mono">{{ order.out_trade_no }}</dd></div>
        <div class="flex gap-2"><dt>{{ t('payment.usdt.orderAmount') }}</dt><dd>¥{{ order.usdt.cny_amount }}</dd></div>
        <div v-if="order.usdt.cny_pay_amount !== order.usdt.cny_amount" class="flex gap-2"><dt>{{ t('payment.usdt.cnyPay') }}</dt><dd>¥{{ order.usdt.cny_pay_amount }}</dd></div>
        <div class="flex gap-2"><dt>{{ t('payment.usdt.rate') }}</dt><dd>1 USDT = ¥{{ order.usdt.rate }}</dd></div>
        <div class="flex gap-2"><dt>{{ t('payment.usdt.convertedAmount') }}</dt><dd>¥{{ quotedUSDTInCNY(order.usdt.exact_amount, order.usdt.rate) }}</dd></div>
        <div v-if="!canPay" class="flex gap-2"><dt>{{ t('payment.usdt.network') }}</dt><dd>{{ networkName }}</dd></div>
      </dl>
      <p v-if="canPay" class="mt-2 text-xs leading-5 text-amber-800 dark:text-amber-300">{{ t('payment.usdt.deadlineNotice') }}</p>
    </template>
    <p v-else role="alert">{{ t('payment.usdt.invalid') }}</p>
    <p v-if="error" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <p v-if="copyNotice" role="status" class="mt-2 text-sm">{{ copyNotice }}</p>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-2">
        <button v-if="canPay" type="button" class="btn btn-secondary text-red-600 dark:text-red-400" :disabled="checking || cancelling" @click="cancelOrder">{{ t('payment.usdt.cancel') }}</button>
        <button v-if="embedded" type="button" class="btn btn-secondary" @click="emit('close')">{{ t('common.close') }}</button>
        <button v-if="order && !complete" type="button" class="btn btn-primary" :disabled="checking || cancelling" @click="checkPayment">{{ t('payment.usdt.check') }}</button>
        <button v-else-if="!order && !loading" type="button" class="btn btn-primary" @click="loadOrder">{{ t('common.retry') }}</button>
      </div>
    </template>
  </USDTCheckoutFrame>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import QRCode from 'qrcode'
import { paymentAPI } from '@/api/payment'
import USDTCheckoutFrame from '@/components/payment/USDTCheckoutFrame.vue'
import { quotedUSDTInCNY, usdtOrderProgress } from '@/components/payment/usdt'
import type { PaymentOrder } from '@/types/payment'
import { extractApiErrorCode, extractI18nErrorMessage } from '@/utils/apiError'

const props = defineProps<{ orderId: number; embedded: boolean }>()
const emit = defineEmits<{ close: []; settled: [order: PaymentOrder] }>()
const { t } = useI18n()
const order = ref<PaymentOrder | null>(null)
const loading = ref(true)
const checking = ref(false)
const cancelling = ref(false)
const error = ref('')
const copyNotice = ref('')
const qr = ref('')
const now = ref(Date.now())
const networks: Record<string, string> = { BSC: 'BNB Smart Chain / BSC (BEP20)', MATIC: 'Polygon', TRX: 'TRON (TRC20)', ETH: 'Ethereum (ERC20)' }
const networkName = computed(() => networks[order.value?.usdt?.network ?? ''] ?? '')
const complete = computed(() => order.value?.status === 'COMPLETED')
const expired = computed(() => !order.value?.paid_at && (order.value?.status === 'EXPIRED' || (order.value?.status === 'PENDING' && Date.parse(order.value.expires_at) <= now.value)))
const progress = computed(() => usdtOrderProgress(order.value, now.value))
const canPay = computed(() => order.value?.status === 'PENDING' && !order.value.paid_at && !expired.value && !progress.value)
const settled = computed(() => !!order.value && progress.value !== 'creditPending' && progress.value !== 'confirming' &&
  ['COMPLETED', 'CANCELLED', 'EXPIRED', 'FAILED', 'REFUNDED'].includes(order.value.status))
const countdown = computed(() => {
  const remaining = Math.max(0, Math.floor((Date.parse(order.value?.expires_at ?? '') - now.value) / 1000))
  return `${Math.floor(remaining / 60).toString().padStart(2, '0')}:${(remaining % 60).toString().padStart(2, '0')}`
})
let disposed = false
let notifiedStatus: PaymentOrder['status'] | undefined
let poll: ReturnType<typeof setTimeout> | undefined
let clock: ReturnType<typeof setInterval> | undefined

function notifySettled() {
  if (order.value && settled.value && notifiedStatus !== order.value.status) {
    notifiedStatus = order.value.status
    emit('settled', order.value)
  }
}

async function acceptOrder(value: PaymentOrder) {
  if (disposed) return
  const d = value.usdt
  if (value.id !== props.orderId || value.payment_type !== 'binance_usdt' ||
      !d || !Object.prototype.hasOwnProperty.call(networks, d.network) ||
      !/^\d+(\.\d{1,8})?$/.test(d.rate) || Number(d.rate) <= 0 ||
      !/^\d+\.\d{2}$/.test(d.exact_amount) || Number(d.exact_amount) <= 0 ||
      !Number.isFinite(value.amount) || !Number.isFinite(Date.parse(value.expires_at))) {
    throw new Error('invalid order')
  }
  const validAddress = d.network === 'TRX' ? /^T[1-9A-HJ-NP-Za-km-z]{33}$/.test(d.address) : /^0x[0-9a-fA-F]{40}$/.test(d.address)
  if (!validAddress) throw new Error('invalid address')
  const previous = order.value
  if (previous?.status === 'CANCELLED' && value.status === 'PENDING') return
  if (previous?.usdt?.address !== d.address) qr.value = ''
  // A stale pending read must not invite a second payment after detection or manual review.
  if (previous?.usdt && value.status === 'PENDING') {
    order.value = {
      ...value,
      paid_at: value.paid_at || previous.paid_at,
      usdt: {
        ...d,
        deposit_detected: d.deposit_detected || previous.usdt.deposit_detected,
        review_required: d.review_required || previous.usdt.review_required,
      },
    }
  } else {
    order.value = value
  }
  notifySettled()
  // QR contains the real address only. The user must select the shown network and amount.
  if (canPay.value && !qr.value) {
    const result = await QRCode.toDataURL(d.address, { width: 240, margin: 4, errorCorrectionLevel: 'M' })
    if (!disposed) qr.value = result
  }
}
function schedulePoll() {
  clearTimeout(poll)
  if (disposed || !order.value || settled.value || progress.value === 'review') return
  if (progress.value === 'creditPending' || progress.value === 'confirming') {
    poll = setTimeout(checkPayment, 30_000)
    return
  }
  if (now.value > Date.parse(order.value.expires_at) + 5 * 60_000) return
  poll = setTimeout(checkPayment, 10_000)
}
async function checkPayment() {
  if (!order.value || checking.value || cancelling.value || disposed) return
  checking.value = true
  error.value = ''
  try {
    const { data } = await paymentAPI.verifyOrder(order.value.out_trade_no)
    await acceptOrder(data)
  } catch {
    if (!disposed) error.value = t('payment.usdt.error')
  } finally {
    if (!disposed) {
      checking.value = false
      schedulePoll()
    }
  }
}
async function cancelOrder() {
  if (!order.value || !canPay.value || checking.value || cancelling.value) return
  cancelling.value = true
  error.value = ''
  clearTimeout(poll)
  try {
    const result = await paymentAPI.cancelOrder(order.value.id)
    if (disposed) return
    if (result.data.message === 'cancelled') {
      order.value = { ...order.value, status: 'CANCELLED' }
      notifySettled()
    }
    if (result.data.message === 'already_paid' && order.value.usdt) {
      order.value = { ...order.value, usdt: { ...order.value.usdt, deposit_detected: true } }
    }
    const { data } = await paymentAPI.getOrder(order.value.id)
    await acceptOrder(data)
  } catch (err) {
    if (disposed) return
    const reason = extractApiErrorCode(err)
    if (reason === 'USDT_DEPOSIT_CONFIRMING' && order.value?.usdt) {
      order.value = { ...order.value, usdt: { ...order.value.usdt, deposit_detected: true } }
    } else if (reason === 'USDT_REVIEW_REQUIRED' && order.value?.usdt) {
      order.value = { ...order.value, usdt: { ...order.value.usdt, review_required: true } }
    } else {
      error.value = extractI18nErrorMessage(err, t, 'payment.usdt.errors', t('payment.usdt.error'))
    }
  } finally {
    if (!disposed) {
      cancelling.value = false
      schedulePoll()
    }
  }
}
async function copy(value: string) {
  try {
    await navigator.clipboard.writeText(value)
    if (!disposed) copyNotice.value = t('payment.usdt.copied')
  } catch {
    if (!disposed) copyNotice.value = t('payment.usdt.copyError')
  }
}
async function loadOrder() {
  loading.value = true
  error.value = ''
  try {
    const id = props.orderId
    if (!Number.isSafeInteger(id) || id <= 0) throw new Error('invalid order id')
    const { data } = await paymentAPI.getOrder(id)
    await acceptOrder(data)
    schedulePoll()
  } catch {
    if (!disposed) error.value = t('payment.usdt.error')
  } finally {
    if (!disposed) loading.value = false
  }
}
onMounted(() => {
  clock = setInterval(() => { now.value = Date.now() }, 1000)
  void loadOrder()
})
onUnmounted(() => {
  disposed = true
  clearTimeout(poll)
  clearInterval(clock)
})
</script>
