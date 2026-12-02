<template>
  <main class="min-h-screen bg-gray-50 px-4 py-8 text-gray-900 dark:bg-dark-950 dark:text-gray-100">
    <section class="mx-auto max-w-3xl overflow-hidden rounded-2xl border border-gray-200 bg-white shadow-sm dark:border-dark-700 dark:bg-dark-900">
      <header class="flex items-center justify-between gap-4 border-b border-gray-100 px-6 py-5 dark:border-dark-700">
        <div class="flex items-center gap-3"><span class="rounded-xl bg-emerald-600 px-3 py-2 font-bold text-white">₮</span><h1 class="text-xl font-semibold">{{ t('payment.usdt.title') }}</h1></div>
        <RouterLink to="/purchase" class="text-sm text-gray-500 dark:text-gray-400">{{ t('payment.usdt.back') }}</RouterLink>
      </header>
      <div class="p-6">
        <p v-if="loading" role="status">{{ t('common.loading') }}</p>
        <template v-else-if="order?.usdt">
          <div v-if="complete" role="status" class="rounded-xl bg-emerald-50 p-5 font-semibold text-emerald-800 dark:bg-emerald-950 dark:text-emerald-200">{{ t('payment.usdt.success') }}</div>
          <div v-else-if="expired" role="status" class="rounded-xl bg-amber-50 p-5 text-amber-900 dark:bg-amber-950 dark:text-amber-100">{{ t('payment.usdt.expired') }}</div>
          <div v-else-if="progress === 'review' || progress === 'confirming'" role="status" class="rounded-xl bg-amber-50 p-5 text-amber-900 dark:bg-amber-950 dark:text-amber-100">{{ t(`payment.usdt.${progress}`) }}</div>
          <p v-else-if="progress === 'creditPending'" role="status">{{ t('payment.usdt.creditPending') }}</p>
          <p v-else-if="order.status !== 'PENDING'" role="status">{{ t(`payment.status.${order.status.toLowerCase()}`) }}</p>
          <template v-if="canPay">
            <div class="mb-6 flex flex-wrap items-center justify-between gap-3 rounded-xl bg-amber-50 px-4 py-3 text-sm text-amber-900 dark:bg-amber-950 dark:text-amber-100">
              <p>{{ t('payment.usdt.networkWarning', { network: networkName }) }}</p>
              <span class="font-mono text-lg font-semibold" role="timer">{{ countdown }}</span>
            </div>
            <p class="mb-6 text-sm leading-6 text-amber-700 dark:text-amber-300">{{ t('payment.usdt.deadlineNotice') }}</p>
            <div class="grid gap-6 sm:grid-cols-[210px_minmax(0,1fr)]">
              <div class="text-center">
                <div class="mx-auto flex h-[210px] w-[210px] items-center justify-center rounded-xl border border-gray-200 bg-white p-2">
                  <img v-if="qr" :src="qr" :alt="t('payment.usdt.qrAlt')" width="194" height="194" data-testid="usdt-qr" />
                </div>
                <p class="mt-3 text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('payment.usdt.qrNotice') }}</p>
              </div>
              <div class="min-w-0 space-y-5">
                <div>
                  <p class="mb-1 text-sm text-gray-500 dark:text-gray-400">{{ t('payment.usdt.exactAmount') }}</p>
                  <div class="flex flex-wrap items-center justify-between gap-2">
                    <p class="font-mono text-3xl font-bold text-emerald-700 dark:text-emerald-300" data-testid="usdt-amount">{{ order.usdt.exact_amount }} <span class="text-lg">USDT</span></p>
                    <button class="btn btn-secondary btn-sm" @click="copy(order.usdt.exact_amount)">{{ t('payment.usdt.copy') }}</button>
                  </div>
                </div>
                <div>
                  <p class="mb-2 text-sm text-gray-500 dark:text-gray-400">{{ t('payment.usdt.address') }}</p>
                  <p class="break-all rounded-lg bg-gray-50 p-3 font-mono text-sm dark:bg-dark-800" data-testid="usdt-address">{{ order.usdt.address }}</p>
                  <button class="btn btn-secondary btn-sm mt-2" @click="copy(order.usdt.address)">{{ t('payment.usdt.copyAddress') }}</button>
                </div>
                <p class="text-sm leading-6 text-amber-700 dark:text-amber-300">{{ t('payment.usdt.exactNotice') }}</p>
              </div>
            </div>
            <p role="status" class="mt-6 rounded-lg bg-gray-50 p-3 text-center text-sm text-gray-500 dark:bg-dark-800 dark:text-gray-400">{{ t('payment.usdt.waiting') }}</p>
          </template>
          <dl class="my-6 space-y-2 border-t border-gray-100 pt-4 text-sm dark:border-dark-700">
            <div class="flex justify-between gap-4"><dt>{{ t('payment.usdt.orderAmount') }}</dt><dd>¥{{ order.usdt.cny_amount }}</dd></div>
            <div class="flex justify-between gap-4"><dt>{{ t('payment.usdt.cnyPay') }}</dt><dd>¥{{ order.usdt.cny_pay_amount }}</dd></div>
            <div class="flex justify-between gap-4"><dt>{{ t('payment.usdt.rate') }}</dt><dd>1 USDT = ¥{{ order.usdt.rate }}</dd></div>
            <div class="flex justify-between gap-4"><dt>{{ t('payment.usdt.network') }}</dt><dd>{{ networkName }}</dd></div>
            <div class="flex justify-between gap-4"><dt>{{ t('payment.orders.orderId') }}</dt><dd class="break-all font-mono">{{ order.out_trade_no }}</dd></div>
          </dl>
          <div v-if="!complete" class="flex flex-wrap gap-3">
            <button class="btn btn-primary grow" :disabled="checking || cancelling" @click="checkPayment">{{ t('payment.usdt.check') }}</button>
            <button v-if="canPay" class="btn btn-secondary" :disabled="checking || cancelling" @click="cancelOrder">{{ t('payment.usdt.cancel') }}</button>
          </div>
        </template>
        <p v-else-if="!loading" role="alert">{{ t('payment.usdt.invalid') }}</p>
        <p v-if="error" role="alert" class="mt-4 text-sm text-red-600 dark:text-red-400">{{ error }}</p>
        <p v-if="copyNotice" role="status" class="mt-3 text-sm">{{ copyNotice }}</p>
      </div>
    </section>
  </main>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import QRCode from 'qrcode'
import { paymentAPI } from '@/api/payment'
import { usdtOrderProgress } from '@/components/payment/usdt'
import type { PaymentOrder } from '@/types/payment'
import { extractApiErrorCode, extractI18nErrorMessage } from '@/utils/apiError'

const route = useRoute()
const { t } = useI18n()
const order = ref<PaymentOrder | null>(null)
const loading = ref(true), checking = ref(false), cancelling = ref(false), error = ref(''), copyNotice = ref(''), qr = ref('')
const now = ref(Date.now())
const networks: Record<string, string> = { BSC: 'BNB Smart Chain (BEP20)', MATIC: 'Polygon', TRX: 'TRON (TRC20)', ETH: 'Ethereum (ERC20)' }
const networkName = computed(() => networks[order.value?.usdt?.network ?? ''] ?? '')
const complete = computed(() => order.value?.status === 'COMPLETED')
const expired = computed(() => !order.value?.paid_at && (order.value?.status === 'EXPIRED' || (order.value?.status === 'PENDING' && Date.parse(order.value.expires_at) <= now.value)))
const progress = computed(() => usdtOrderProgress(order.value, now.value))
const canPay = computed(() => order.value?.status === 'PENDING' && !expired.value && !progress.value)
const countdown = computed(() => {
  const remaining = Math.max(0, Math.floor((Date.parse(order.value?.expires_at ?? '') - now.value) / 1000))
  return `${Math.floor(remaining / 60).toString().padStart(2, '0')}:${(remaining % 60).toString().padStart(2, '0')}`
})
let disposed = false
let poll: ReturnType<typeof setTimeout> | undefined
let clock: ReturnType<typeof setInterval> | undefined

async function acceptOrder(value: PaymentOrder) {
  const d = value.usdt
  if (value.payment_type !== 'binance_usdt' || !d || !networks[d.network] || !/^\d+\.\d{2}$/.test(d.exact_amount) || Number(d.exact_amount) <= 0 || !Number.isFinite(Date.parse(value.expires_at))) throw new Error('invalid order')
  const validAddress = d.network === 'TRX' ? /^T[1-9A-HJ-NP-Za-km-z]{33}$/.test(d.address) : /^0x[0-9a-fA-F]{40}$/.test(d.address)
  if (!validAddress) throw new Error('invalid address')
  if (disposed) return
  // Once the server has observed a deposit, a stale pending read must never show payment instructions again.
  const previous = order.value
  order.value = previous?.id === value.id && previous.usdt?.deposit_detected && value.status === 'PENDING' && !d.deposit_detected
    ? { ...value, usdt: { ...d, deposit_detected: true } }
    : value
  // QR contains the real address only. The user must select the shown network and amount.
  if (canPay.value && !qr.value) {
    const result = await QRCode.toDataURL(d.address, { width: 194, margin: 2, errorCorrectionLevel: 'M' })
    if (!disposed) qr.value = result
  }
}
function schedulePoll() {
  clearTimeout(poll)
  if (disposed || !order.value || complete.value || progress.value === 'review') return
  if (progress.value === 'creditPending' || progress.value === 'confirming') {
    poll = setTimeout(checkPayment, 30_000)
    return
  }
  if (['FAILED', 'CANCELLED', 'EXPIRED', 'REFUNDED'].includes(order.value.status)) return
  if (now.value > Date.parse(order.value.expires_at) + 5 * 60_000) return
  poll = setTimeout(checkPayment, 10_000)
}
async function checkPayment() {
  if (!order.value || checking.value || cancelling.value || disposed) return
  checking.value = true; error.value = ''
  try { const { data } = await paymentAPI.verifyOrder(order.value.out_trade_no); await acceptOrder(data) }
  catch { if (!disposed) error.value = t('payment.usdt.error') }
  finally { if (!disposed) { checking.value = false; schedulePoll() } }
}
async function cancelOrder() {
  if (!order.value || !canPay.value || checking.value || cancelling.value) return
  cancelling.value = true; error.value = ''; clearTimeout(poll)
  try {
    const result = await paymentAPI.cancelOrder(order.value.id)
    if (disposed) return
    if (result.data.message === 'cancelled') order.value = { ...order.value, status: 'CANCELLED' }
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
  }
  finally { if (!disposed) { cancelling.value = false; schedulePoll() } }
}
async function copy(value: string) {
  try { await navigator.clipboard.writeText(value); copyNotice.value = t('payment.usdt.copied') }
  catch { copyNotice.value = t('payment.usdt.copyError') }
}
onMounted(async () => {
  clock = setInterval(() => { now.value = Date.now() }, 1000)
  try {
    const id = Number(route.query.order_id)
    if (!Number.isSafeInteger(id) || id <= 0) throw new Error('invalid order id')
    const { data } = await paymentAPI.getOrder(id)
    await acceptOrder(data); schedulePoll()
  } catch { if (!disposed) error.value = t('payment.usdt.error') }
  finally { if (!disposed) loading.value = false }
})
onUnmounted(() => { disposed = true; clearTimeout(poll); clearInterval(clock) })
</script>
