<template>
  <main class="min-h-screen bg-gray-50 px-4 py-8 text-gray-900 dark:bg-dark-950 dark:text-gray-100 sm:py-12">
    <div class="mx-auto max-w-xl space-y-5">
      <header>
        <p class="text-sm font-semibold text-primary-600 dark:text-primary-400">QQ</p>
        <h1 class="mt-1 text-2xl font-bold">{{ t('payment.qqCheckout.title') }}</h1>
        <p class="mt-2 text-sm leading-6 text-gray-500 dark:text-gray-400">{{ t('payment.qqCheckout.intro') }}</p>
      </header>

      <section class="rounded-2xl border border-gray-200 bg-white p-5 shadow-sm dark:border-dark-700 dark:bg-dark-900 sm:p-6">
        <p v-if="loading" role="status">{{ t('common.loading') }}</p>
        <template v-else-if="order">
          <div class="flex items-start justify-between gap-3">
            <div>
              <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('payment.actualPay') }}</p>
              <p class="mt-1 text-3xl font-bold" data-testid="pay-amount">{{ order.usdt?.exact_amount || order.pay_amount.toFixed(2) }} <span class="text-base">{{ order.usdt ? 'USDT' : order.currency }}</span></p>
            </div>
            <span v-if="canPay" role="timer" class="rounded-full bg-amber-50 px-3 py-1 font-mono text-sm text-amber-800 dark:bg-amber-950 dark:text-amber-200">{{ countdown }}</span>
          </div>
          <dl class="mt-5 space-y-2 text-sm">
            <div class="flex justify-between gap-4"><dt>{{ t('payment.qqCheckout.credit') }}</dt><dd class="font-semibold">{{ order.amount.toFixed(2) }} USD</dd></div>
            <div v-if="order.bonus_amount > 0" class="flex justify-between gap-4"><dt>{{ t('payment.qqCheckout.bonus') }}</dt><dd>{{ order.bonus_amount.toFixed(2) }} USD</dd></div>
            <div class="flex justify-between gap-4"><dt>{{ t('payment.qqCheckout.fee') }}</dt><dd>{{ order.fee_rate }}%</dd></div>
            <div v-if="order.usdt" class="flex justify-between gap-4"><dt>{{ t('payment.usdt.cnyPay') }}</dt><dd>{{ order.usdt.cny_pay_amount }} CNY</dd></div>
            <div class="flex justify-between gap-4"><dt>{{ t('payment.qqCheckout.expires') }}</dt><dd class="text-right">{{ new Date(order.expires_at).toLocaleString() }}</dd></div>
            <div class="flex justify-between gap-4"><dt>{{ t('payment.orders.orderId') }}</dt><dd>#{{ order.order_id }}</dd></div>
          </dl>

          <p role="status" class="mt-5 rounded-xl bg-gray-50 p-4 text-sm leading-6 dark:bg-dark-800" data-testid="order-status">{{ statusMessage }}</p>

          <div v-if="canPay" class="mt-5 space-y-5">
            <template v-if="order.usdt">
              <div class="rounded-xl border-2 border-amber-400 bg-amber-50 p-4 dark:bg-amber-950/40">
                <p class="text-sm">{{ t('payment.usdt.network') }}</p>
                <p class="mt-1 text-xl font-bold">{{ networkName }}</p>
                <p class="mt-2 text-sm font-semibold text-red-600 dark:text-red-400">{{ t('payment.usdt.networkWarning', { network: networkName }) }}</p>
              </div>
              <p class="text-sm leading-6">{{ t('payment.usdt.exactNotice', { amount: order.usdt.exact_amount }) }}</p>
              <div class="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-gray-50 p-4 dark:bg-dark-800">
                <div><p class="text-xs text-gray-500">{{ t('payment.usdt.exactAmount') }}</p><p class="mt-1 font-mono text-xl font-bold" data-testid="usdt-amount">{{ order.usdt.exact_amount }} USDT</p></div>
                <button type="button" class="btn btn-secondary btn-sm" @click="copy(order.usdt.exact_amount)">{{ t('payment.usdt.copy') }}</button>
              </div>
              <div>
                <p class="mb-2 text-sm">{{ t('payment.usdt.address') }}</p>
                <p class="break-all rounded-xl border border-gray-200 p-3 font-mono text-sm dark:border-dark-700" data-testid="usdt-address">{{ order.usdt.address }}</p>
                <button type="button" class="btn btn-secondary btn-sm mt-2" @click="copy(order.usdt.address)">{{ t('payment.usdt.copyAddress') }}</button>
              </div>
              <p class="text-xs text-gray-500 dark:text-gray-400">1 USDT = {{ order.usdt.rate }} CNY · {{ t('payment.usdt.qrNotice') }}</p>
              <p class="text-sm text-amber-800 dark:text-amber-300">{{ t('payment.usdt.deadlineNotice') }}</p>
            </template>

            <div v-if="qrImage" class="text-center">
              <img :src="qrImage" :alt="t(order.usdt ? 'payment.usdt.qrAlt' : 'payment.qr.scanToPay')" width="256" height="256" class="mx-auto max-w-full rounded-xl bg-white" data-testid="payment-qr" />
              <p v-if="!order.usdt" class="mt-2 text-sm">{{ t('payment.qr.scanToPay') }}</p>
            </div>
            <a v-if="payURL" :href="payURL" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer" class="btn btn-primary block w-full text-center" data-testid="pay-link">{{ t('payment.qqCheckout.openPayment') }}</a>
            <QQStripeCheckout
              v-if="order.client_secret && order.stripe_publishable_key && !order.intent_id"
              :key="order.order_id"
              :client-secret="order.client_secret"
              :publishable-key="order.stripe_publishable_key"
              :return-url="returnURL"
              @submitted="confirmSubmitted"
            />
            <button v-if="order.client_secret && order.intent_id" type="button" class="btn btn-primary w-full" :disabled="opening" @click="openAirwallex">{{ t(opening ? 'common.processing' : 'payment.qqCheckout.openPayment') }}</button>
            <p v-if="!hasPaymentDetails" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ t('payment.qqCheckout.unavailable') }}</p>
          </div>
        </template>
        <p v-if="error" role="alert" class="mt-4 text-sm leading-6 text-red-600 dark:text-red-400">{{ error }}</p>
        <p v-if="copyNotice" role="status" class="mt-3 text-sm">{{ copyNotice }}</p>
        <button v-if="token && !fatal && !loading && order?.status !== 'COMPLETED'" type="button" class="btn btn-secondary mt-5 w-full" :disabled="busy" @click="refresh">{{ t(busy ? 'common.processing' : 'payment.qqCheckout.refresh') }}</button>
      </section>
      <p class="text-center text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('payment.qqCheckout.footer') }}</p>
    </div>
  </main>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import QRCode from 'qrcode'
import { getQQPaymentCheckout, QQCheckoutError } from '@/api/qqPayment'
import QQStripeCheckout from '@/components/payment/QQStripeCheckout.vue'
import type { QQPaymentCheckout } from '@/types/payment'

const route = useRoute()
const router = useRouter()
const { t, locale } = useI18n()
const token = computed(() => {
  const value = new URLSearchParams(route.hash.replace(/^#/, '')).get('token') || ''
  return value.length <= 8192 && /^[A-Za-z0-9_.-]+$/.test(value) ? value : ''
})
const order = ref<QQPaymentCheckout | null>(null)
const loading = ref(true)
const busy = ref(false)
const fatal = ref(false)
const error = ref('')
const copyNotice = ref('')
const qrImage = ref('')
const opening = ref(false)
const submitted = ref(false)
const now = ref(Date.now())
const networks: Record<string, string> = { BSC: 'BNB Smart Chain (BEP20)', MATIC: 'Polygon', TRX: 'TRON (TRC20)', ETH: 'Ethereum (ERC20)' }
const networkName = computed(() => networks[order.value?.usdt?.network || ''] || '')
const expired = computed(() => order.value?.status === 'EXPIRED' || (order.value?.status === 'PENDING' && Date.parse(order.value.expires_at) <= now.value))
const canPay = computed(() => !!order.value && order.value.status === 'PENDING' && !expired.value && !fatal.value && !submitted.value && !order.value.usdt?.review_required && !order.value.usdt?.deposit_detected)
const returnURL = computed(() => `${window.location.origin}${route.path}#${new URLSearchParams({ token: token.value })}`)
const payURL = computed(() => {
  if (!order.value?.pay_url || order.value.usdt) return ''
  try {
    const value = new URL(order.value.pay_url, window.location.origin)
    return ['http:', 'https:'].includes(value.protocol) && !value.username && !value.password ? value.toString() : ''
  } catch { return '' }
})
const hasPaymentDetails = computed(() => !!(order.value?.usdt || qrImage.value || payURL.value || (order.value?.client_secret && (order.value.stripe_publishable_key || order.value.intent_id))))
const countdown = computed(() => {
  const seconds = Math.max(0, Math.floor((Date.parse(order.value?.expires_at || '') - now.value) / 1000))
  return `${Math.floor(seconds / 60).toString().padStart(2, '0')}:${(seconds % 60).toString().padStart(2, '0')}`
})
const statusMessage = computed(() => {
  if (order.value?.status === 'COMPLETED') return t('payment.qqCheckout.completed')
  if (order.value?.usdt?.review_required) return t('payment.usdt.review')
  if (expired.value) return t('payment.qqCheckout.expired')
  if (order.value?.usdt?.deposit_detected) return t('payment.usdt.confirming')
  if (submitted.value || ['PAID', 'RECHARGING'].includes(order.value?.status || '')) return t('payment.qqCheckout.confirming')
  if (order.value?.status === 'PENDING') return t('payment.qqCheckout.pending')
  return t('payment.qqCheckout.closed', { status: t(`payment.status.${order.value?.status.toLowerCase()}`) })
})

let generation = 0
let disposed = false
let controller: AbortController | undefined
let poll: ReturnType<typeof setTimeout> | undefined
const clock = setInterval(() => { now.value = Date.now() }, 1000)

function validateOrder(value: QQPaymentCheckout) {
  if (!Number.isSafeInteger(value.order_id) || value.order_id <= 0 ||
      !Number.isFinite(value.amount) || value.amount < 0 || !Number.isFinite(value.pay_amount) || value.pay_amount < 0 ||
      !Number.isFinite(value.fee_rate) || !Number.isFinite(value.bonus_amount) ||
      typeof value.status !== 'string' || typeof value.currency !== 'string' || !Number.isFinite(Date.parse(value.expires_at))) throw new Error('invalid checkout')
  if (value.usdt && value.status === 'PENDING') {
    const d = value.usdt
    const addressOK = d.network === 'TRX' ? /^T[1-9A-HJ-NP-Za-km-z]{33}$/.test(d.address) : /^0x[0-9a-fA-F]{40}$/.test(d.address)
    if (!networks[d.network] || !addressOK || !/^\d+\.\d{2}$/.test(d.exact_amount) || Number(d.exact_amount) <= 0 ||
        !/^\d+(\.\d+)?$/.test(d.rate) || Number(d.rate) <= 0) throw new Error('invalid deposit')
  }
}

async function refresh() {
  if (!token.value || busy.value || fatal.value || disposed) return
  clearTimeout(poll)
  const current = generation
  const requestToken = token.value
  controller = new AbortController()
  busy.value = true
  error.value = ''
  try {
    const result = await getQQPaymentCheckout(requestToken, controller.signal)
    if (disposed || current !== generation) return
    validateOrder(result)
    if (order.value && order.value.order_id !== result.order_id) throw new Error('order changed')
    // Paid or detected deposits must never become payable again on a stale read.
    if (order.value && result.status === 'PENDING' && (order.value.status !== 'PENDING' || order.value.usdt?.review_required || order.value.usdt?.deposit_detected)) return
    const oldQR = order.value?.usdt?.address || order.value?.qr_code
    order.value = result
    now.value = Date.now()
    const content = result.usdt?.address || result.qr_code
    if (!canPay.value || !content) qrImage.value = ''
    else if (content !== oldQR || !qrImage.value) {
      qrImage.value = ''
      const image = await QRCode.toDataURL(content, { width: 256, margin: 4, errorCorrectionLevel: 'M' })
      if (!disposed && current === generation && canPay.value) qrImage.value = image
    }
  } catch (failure) {
    if (disposed || current !== generation) return
    if (failure instanceof QQCheckoutError && [400, 401, 403, 404, 410].includes(failure.status)) {
      fatal.value = true
      order.value = null
      qrImage.value = ''
      error.value = t('payment.qqCheckout.invalid')
    } else {
      error.value = t('payment.qqCheckout.loadFailed')
    }
  } finally {
    if (!disposed && current === generation) {
      busy.value = false
      loading.value = false
      if (!fatal.value && order.value && ['PENDING', 'PAID', 'RECHARGING'].includes(order.value.status) && now.value < Date.parse(order.value.expires_at) + 5 * 60_000) {
        poll = setTimeout(refresh, 10_000)
      }
    }
  }
}

function confirmSubmitted() {
  submitted.value = true
  void refresh()
}

async function copy(value: string) {
  try {
    await navigator.clipboard.writeText(value)
    copyNotice.value = t('payment.qqCheckout.copied')
  } catch { copyNotice.value = t('payment.qqCheckout.copyFailed') }
}

async function openAirwallex() {
  const current = generation
  const checkout = order.value
  if (!canPay.value || !checkout?.client_secret || !checkout.intent_id || opening.value) return
  opening.value = true
  error.value = ''
  try {
    const sdk = await import('@airwallex/components-sdk')
    if (disposed || current !== generation || !canPay.value) return
    const result = await sdk.init({ env: checkout.payment_env === 'prod' ? 'prod' : 'demo', enabledElements: ['payments'], locale: locale.value.startsWith('zh') ? 'zh' : 'en' })
    if (disposed || current !== generation || !canPay.value) return
    if (!result.payments) throw new Error('unavailable')
    const redirect = result.payments.redirectToCheckout({ intent_id: checkout.intent_id, client_secret: checkout.client_secret, currency: checkout.currency, country_code: checkout.country_code || 'CN', successUrl: returnURL.value })
    if (typeof redirect === 'string' && /^https:\/\//.test(redirect)) window.location.assign(redirect)
  } catch {
    if (!disposed && current === generation) error.value = t('payment.airwallexLoadFailed')
  } finally {
    if (!disposed && current === generation) opening.value = false
  }
}

watch(token, () => {
  generation++
  controller?.abort()
  clearTimeout(poll)
  order.value = null
  qrImage.value = ''
  copyNotice.value = ''
  fatal.value = false
  busy.value = false
  opening.value = false
  submitted.value = false
  loading.value = !!token.value
  error.value = token.value ? '' : t('payment.qqCheckout.missing')
  void refresh()
}, { immediate: true })

// Stripe may append its client secret on return. Recover only through the
// scoped fragment token and remove provider query parameters from history.
watch(() => route.query, query => {
  if (['payment_intent', 'payment_intent_client_secret', 'redirect_status'].some(key => key in query)) {
    void router.replace({ path: route.path, hash: route.hash })
  }
}, { immediate: true })

onUnmounted(() => {
  disposed = true
  generation++
  controller?.abort()
  clearTimeout(poll)
  clearInterval(clock)
})
</script>
