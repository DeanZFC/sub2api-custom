<template>
  <button
    v-if="unavailable"
    type="button"
    class="inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs text-gray-600 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700"
    @click="refresh"
  >
    <Icon name="refresh" size="xs" />{{ t('keys.direct.retry') }}
  </button>
  <template v-if="state?.enabled">
    <button
      v-if="active && state.endpoint"
      type="button"
      data-test="direct-copy"
      class="inline-flex max-w-full flex-wrap items-center gap-1.5 rounded-lg border border-emerald-200 bg-white px-2.5 py-1.5 text-xs transition-colors hover:border-emerald-400 dark:border-emerald-800 dark:bg-dark-800"
      :title="t(copied ? 'keys.endpoints.copiedHint' : 'keys.endpoints.clickToCopy')"
      @click="copyToClipboard(state.endpoint, t('keys.endpoints.copied'))"
    >
      <span class="font-medium text-emerald-700 dark:text-emerald-400">{{ t('keys.direct.title') }}</span>
      <code class="min-w-0 break-all border-l border-gray-200 pl-2 text-gray-500 dark:border-dark-500 dark:text-gray-400">{{ state.endpoint }}</code>
      <Icon :name="copied ? 'check' : 'copy'" size="xs" class="text-emerald-600 dark:text-emerald-400" />
    </button>
    <button
      type="button"
      data-test="direct-action"
      class="inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition-colors"
      :class="pending
        ? 'border-amber-200 bg-amber-50 text-amber-800 hover:bg-amber-100 dark:border-amber-800 dark:bg-amber-900/20 dark:text-amber-300'
        : 'border-primary-200 bg-primary-50 text-primary-700 hover:bg-primary-100 dark:border-primary-800 dark:bg-primary-900/20 dark:text-primary-300'"
      @click="open"
    >
      <Icon :name="pending ? 'clock' : active ? 'cog' : latest ? 'infoCircle' : 'plus'" size="xs" />
      {{ actionLabel }}
    </button>

    <BaseDialog
      :show="mode !== null"
      :title="dialogTitle"
      :show-close-button="!busy"
      :close-on-escape="!busy"
      @close="close"
    >
      <form v-if="mode === 'edit'" id="direct-request-form" class="space-y-4" @submit.prevent="submit">
        <p v-if="state.instructions" class="whitespace-pre-wrap break-words rounded-xl bg-primary-50 p-3 text-sm text-primary-800 dark:bg-primary-900/20 dark:text-primary-200">{{ state.instructions }}</p>
        <fieldset class="space-y-2" :disabled="busy">
          <legend class="input-label w-full">
            {{ t('keys.direct.ips') }}
            <span class="float-right text-xs tabular-nums text-gray-500">{{ ips.length }} / {{ state.max_ips }}</span>
          </legend>
          <div v-for="(_, index) in ips" :key="index" class="flex items-center gap-2">
            <input
              v-model="ips[index]"
              class="input min-w-0 flex-1 font-mono"
              :aria-label="t('keys.direct.ipRow', { n: index + 1 })"
              :autofocus="index === 0"
              autocomplete="off"
              spellcheck="false"
              placeholder="IPv4"
              @paste="pasteIPs($event, index)"
              @input="error = ''"
            />
            <button
              v-if="ips.length > 1"
              type="button"
              class="rounded-lg p-2 text-gray-500 hover:bg-gray-100 hover:text-red-600 dark:hover:bg-dark-700"
              :aria-label="t('keys.direct.remove', { n: index + 1 })"
              @click="ips.splice(index, 1); error = ''"
            ><Icon name="x" size="sm" /></button>
          </div>
          <button
            type="button"
            data-test="direct-add"
            class="inline-flex items-center gap-1 py-1 text-sm text-primary-600 disabled:opacity-50 dark:text-primary-400"
            :disabled="ips.length >= state.max_ips"
            @click="ips.push(''); error = ''"
          >
            <Icon name="plus" size="sm" />{{ t('keys.direct.add') }}
          </button>
          <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('keys.direct.ipHint', { max: state.max_ips }) }}</p>
        </fieldset>
        <label class="block">
          <span class="input-label">{{ t(active ? 'keys.direct.changeReason' : 'keys.direct.reason') }}</span>
          <textarea v-model="reason" :disabled="busy" class="input" rows="3" maxlength="200" :placeholder="t('keys.direct.placeholder')" @input="error = ''" />
        </label>
        <p class="rounded-xl bg-gray-50 p-3 text-xs leading-5 text-gray-600 dark:bg-dark-700 dark:text-gray-300">{{ t('keys.direct.scope') }} {{ active ? t('keys.direct.changeHint') : '' }}</p>
      </form>

      <dl v-else class="space-y-4 text-sm text-gray-800 dark:text-gray-200">
        <div v-if="active">
          <dt class="input-label">{{ t('keys.direct.current') }}</dt>
          <dd class="flex flex-wrap gap-1.5">
            <code v-for="ip in active.ips" :key="ip" class="rounded-md bg-emerald-50 px-2 py-1 text-emerald-700 dark:bg-emerald-900/20 dark:text-emerald-300">{{ ip }}</code>
          </dd>
        </div>
        <template v-if="latest">
          <div>
            <dt class="input-label">{{ t(latest.status === 'revoked' ? 'keys.direct.previous' : 'keys.direct.requested') }}</dt>
            <dd class="flex flex-wrap gap-1.5">
              <code v-for="ip in latest.ips" :key="ip" class="rounded-md bg-gray-100 px-2 py-1 dark:bg-dark-700">{{ ip }}</code>
            </dd>
          </div>
          <div>
            <dt class="input-label">{{ t('keys.direct.reason') }}</dt>
            <dd class="whitespace-pre-wrap break-words">{{ latest.reason }}</dd>
          </div>
          <div>
            <dt class="input-label">{{ t('keys.direct.sentAt') }}</dt>
            <dd>{{ formatDateTime(latest.created_at) }}</dd>
          </div>
          <div v-if="latest.status === 'rejected' || latest.status === 'revoked'" class="rounded-xl bg-red-50 p-3 text-red-800 dark:bg-red-900/20 dark:text-red-300">
            <dt class="mb-1 font-medium">{{ t(latest.status === 'revoked' ? 'keys.direct.revokedReason' : 'keys.direct.rejectedReason') }}</dt>
            <dd class="whitespace-pre-wrap break-words">{{ latest.status === 'revoked' ? latest.revoke_reason : latest.note }}</dd>
          </div>
        </template>
      </dl>
      <p v-if="mode === 'detail' && active && pending" class="mt-4 text-sm text-gray-500 dark:text-gray-400">{{ t('keys.direct.changeHint') }}</p>
      <p v-if="error" role="alert" class="mt-3 text-sm text-red-600 dark:text-red-400">{{ error }}</p>

      <template #footer>
        <div class="flex flex-wrap justify-end gap-3">
          <button type="button" class="btn btn-secondary" :disabled="busy" @click="close">
            {{ t(mode === 'edit' ? 'common.cancel' : 'common.close') }}
          </button>
          <button v-if="mode === 'edit'" type="submit" form="direct-request-form" class="btn btn-primary" :disabled="busy">
            {{ t(busy ? 'common.submitting' : active ? 'keys.direct.submitChange' : 'keys.direct.submit') }}
          </button>
          <button v-else-if="pending" type="button" data-test="direct-withdraw" class="btn btn-danger" :disabled="busy" @click="withdraw">
            {{ t('keys.direct.withdraw') }}
          </button>
          <button v-else type="button" data-test="direct-edit" class="btn btn-primary" @click="edit">
            {{ t(active ? 'keys.direct.change' : 'keys.direct.reapply') }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </template>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { directAccessAPI, isPublicDirectIPv4, type DirectAccessState } from '@/api/directAccess'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { useAppStore } from '@/stores/app'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'

const { t } = useI18n()
const app = useAppStore()
const { copied, copyToClipboard } = useClipboard()
const state = ref<DirectAccessState | null>(null)
const unavailable = ref(false)
const mode = ref<'detail' | 'edit' | null>(null)
const busy = ref(false)
const error = ref('')
const ips = ref<string[]>([])
const reason = ref('')

const active = computed(() => {
  const grant = state.value?.active
  return grant?.status === 'approved' && !grant.revoked_at && grant.ips.length ? grant : null
})
const latest = computed(() => {
  const request = state.value?.latest
  return request && ['pending', 'rejected', 'revoked'].includes(request.status) ? request : null
})
const pending = computed(() => latest.value?.status === 'pending')
const actionLabel = computed(() => {
  if (pending.value) return t(active.value ? 'keys.direct.pendingChange' : 'keys.direct.pending')
  if (latest.value?.status === 'rejected') return t(active.value ? 'keys.direct.changeRejected' : 'keys.direct.rejected')
  if (latest.value?.status === 'revoked') return t('keys.direct.revoked')
  if (active.value) return t('keys.direct.manage', { count: active.value.ips.length })
  return t('keys.direct.apply')
})
const dialogTitle = computed(() => {
  if (mode.value === 'edit') return t(active.value ? 'keys.direct.change' : 'keys.direct.apply')
  return t('keys.direct.details')
})

let version = 0
let pollTimer: number | undefined
let disposed = false

function close() {
  mode.value = null
  error.value = ''
  ips.value = []
  reason.value = ''
}

function open() {
  if (active.value || latest.value) mode.value = 'detail'
  else edit()
}

function edit() {
  const retry = latest.value?.status === 'rejected' ? latest.value : null
  ips.value = [...(retry?.ips ?? active.value?.ips ?? [''])]
  reason.value = retry?.reason ?? ''
  error.value = ''
  mode.value = 'edit'
}

function pasteIPs(event: ClipboardEvent, index: number) {
  const values = event.clipboardData?.getData('text').trim().split(/[\s,，;；]+/).filter(Boolean)
  if (!values || values.length < 2 || !state.value) return
  event.preventDefault()
  if (ips.value.length - 1 + values.length > state.value.max_ips) {
    error.value = t('keys.direct.limit', { max: state.value.max_ips })
    return
  }
  ips.value.splice(index, 1, ...values)
  error.value = ''
}

async function refresh() {
  if (busy.value || disposed) return
  const current = ++version
  window.clearTimeout(pollTimer)
  const wasPending = pending.value
  try {
    const { data } = await directAccessAPI.getState()
    if (current !== version) return
    if (!data.enabled || state.value?.active?.id !== data.active?.id ||
        state.value?.latest?.id !== data.latest?.id || state.value?.latest?.status !== data.latest?.status) close()
    unavailable.value = false
    state.value = data.enabled ? data : null
    if (wasPending && active.value && active.value.id === data.latest?.id && data.endpoint) {
      app.showSuccess(t('keys.direct.approved'))
    }
  } catch {
    if (current !== version) return
    unavailable.value = unavailable.value || !!state.value
    state.value = null
    close()
  }
  if (pending.value || (wasPending && unavailable.value)) pollTimer = window.setTimeout(onForeground, 15_000)
}

function onForeground() {
  if (!document.hidden) void refresh()
}

onMounted(() => {
  void refresh()
  window.addEventListener('focus', onForeground)
  document.addEventListener('visibilitychange', onForeground)
})
onBeforeUnmount(() => {
  disposed = true
  version++
  window.clearTimeout(pollTimer)
  window.removeEventListener('focus', onForeground)
  document.removeEventListener('visibilitychange', onForeground)
})
defineExpose({ refresh })

async function mutate(operation: () => Promise<unknown>, success: string) {
  busy.value = true
  version++
  window.clearTimeout(pollTimer)
  try {
    await operation()
    if (disposed) return
    close()
    app.showSuccess(success)
  } catch (err) {
    if (disposed) return
    app.showError(extractI18nErrorMessage(err, t, 'keys.direct.errors', t('keys.direct.failed')))
  } finally {
    busy.value = false
    await refresh()
  }
}

function submit() {
  if (busy.value || pending.value || !state.value) return
  const values = ips.value.map(ip => ip.trim())
  if (values.length > state.value.max_ips) {
    error.value = t('keys.direct.limit', { max: state.value.max_ips })
    return
  }
  const invalid = values.findIndex(ip => !isPublicDirectIPv4(ip))
  if (invalid !== -1) {
    error.value = t('keys.direct.invalid', { n: invalid + 1 })
    return
  }
  if (new Set(values).size !== values.length) {
    error.value = t('keys.direct.duplicate')
    return
  }
  if (active.value && active.value.ips.length === values.length && values.every(ip => active.value?.ips.includes(ip))) {
    error.value = t('keys.direct.unchanged')
    return
  }
  const text = reason.value.trim()
  if (!text || [...text].length > 200) {
    error.value = t('keys.direct.reasonRequired')
    return
  }
  void mutate(() => directAccessAPI.submit({ ips: values, reason: text }), t('keys.direct.submitted'))
}

function withdraw() {
  const request = latest.value
  if (busy.value || request?.status !== 'pending') return
  void mutate(() => directAccessAPI.withdraw(request.id), t('keys.direct.withdrawn'))
}
</script>
