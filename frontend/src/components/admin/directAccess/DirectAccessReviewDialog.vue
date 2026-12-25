<template>
  <BaseDialog
    show :title="t('admin.directAccess.details', { id: request.id })"
    :close-on-escape="!busy" :show-close-button="!busy" @close="emit('close')"
  >
    <div class="space-y-4 text-sm">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <p class="break-all font-medium">{{ request.user_email }} <span class="text-xs text-gray-500 dark:text-gray-400">#{{ request.user_id }}</span></p>
        <span class="badge badge-gray">{{ t('admin.directAccess.status.' + request.status) }}</span>
      </div>
      <dl class="grid grid-cols-[minmax(5em,auto)_minmax(0,1fr)] gap-x-4 gap-y-3">
        <dt>{{ t('admin.directAccess.submitted') }}</dt>
        <dd>{{ formatDateTime(request.created_at) }}</dd>
        <dt>{{ t('admin.directAccess.reason') }}</dt>
        <dd class="whitespace-pre-line break-words">{{ request.reason }}</dd>
        <template v-if="request.previous_ips?.length">
          <dt>{{ t('admin.directAccess.previous') }}</dt>
          <dd class="flex flex-wrap gap-1">
            <code v-for="ip in request.previous_ips" :key="ip" class="rounded bg-gray-100 px-1.5 text-xs leading-6 dark:bg-dark-700">{{ ip }}</code>
          </dd>
        </template>
        <dt>{{ t('admin.directAccess.ips') }}</dt>
        <dd class="space-y-1">
          <div v-for="ip in request.ips" :key="ip" class="flex flex-wrap items-center gap-x-2">
            <code class="text-xs leading-6">{{ ip }}</code>
            <span v-if="request.previous_ips?.length && !request.previous_ips.includes(ip)" class="badge badge-success">
              {{ t('admin.directAccess.added') }}
            </span>
            <span v-if="request.shared_ip_counts?.[ip]" class="text-xs text-amber-700 dark:text-amber-400">
              {{ t('admin.directAccess.sharedCount', request.shared_ip_counts[ip]) }}
            </span>
          </div>
        </dd>
        <template v-if="removed.length">
          <dt>{{ t('admin.directAccess.removed') }}</dt>
          <dd class="flex flex-wrap gap-2 text-red-600 dark:text-red-400">
            <code v-for="ip in removed" :key="ip" class="text-xs leading-6">{{ ip }}</code>
          </dd>
        </template>
        <template v-if="request.reviewed_at">
          <dt>{{ t('admin.directAccess.processed') }}</dt>
          <dd>{{ formatDateTime(request.reviewed_at) }}
            <span v-if="request.reviewer_id" class="block text-xs text-gray-500 dark:text-gray-400">
              {{ t(request.status === 'withdrawn' && request.user_id === request.reviewer_id
                ? 'admin.directAccess.withdrawnByApplicant' : 'admin.directAccess.operator', { id: request.reviewer_id }) }}
            </span>
          </dd>
        </template>
        <template v-if="request.note">
          <dt>{{ t('admin.directAccess.note') }}</dt><dd class="whitespace-pre-line break-words">{{ request.note }}</dd>
        </template>
        <template v-if="request.revoked_at">
          <dt>{{ t('admin.directAccess.revokedAt') }}</dt>
          <dd>{{ formatDateTime(request.revoked_at) }}
            <span v-if="request.revoked_by" class="block text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.directAccess.operator', { id: request.revoked_by }) }}
            </span>
          </dd>
          <dt>{{ t('admin.directAccess.revokeReason') }}</dt><dd class="whitespace-pre-line break-words">{{ request.revoke_reason }}</dd>
        </template>
      </dl>
      <p v-if="!action && pending && approvalBlock" role="status" class="text-amber-700 dark:text-amber-400">{{ approvalBlock }}</p>
      <form v-if="action" id="direct-access-review" class="space-y-3" @submit.prevent="submit">
        <p class="rounded-xl p-3 leading-6"
          :class="action === 'approve'
            ? 'bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300'
            : 'bg-red-50 text-red-700 dark:bg-red-900/30 dark:text-red-300'"
        >{{ t('admin.directAccess.impact.' + action) }}</p>
        <label v-if="action !== 'approve'" class="block">
          <span class="input-label">{{ t('admin.directAccess.publicReason') }}</span>
          <textarea v-model="note" class="input mt-1" rows="3" required maxlength="200" :disabled="busy" />
        </label>
        <p v-if="error" role="alert" class="text-red-600 dark:text-red-400">{{ error }}</p>
      </form>
    </div>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-2">
        <template v-if="action">
          <button type="button" class="btn btn-secondary" :disabled="busy" @click="cancelAction">{{ t('common.cancel') }}</button>
          <button
            type="submit" form="direct-access-review" class="btn"
            :class="action === 'approve' ? 'btn-primary' : 'btn-danger'"
            :disabled="busy || (action !== 'approve' && !note.trim())"
          >
            {{ busy ? t('common.submitting') : t('admin.directAccess.confirm.' + action) }}
          </button>
        </template>
        <template v-else>
          <button type="button" class="btn btn-secondary" @click="emit('close')">{{ t('common.close') }}</button>
          <template v-if="pending">
            <button type="button" class="btn btn-danger" data-action="reject" @click="action = 'reject'">{{ t('admin.directAccess.reject') }}</button>
            <button type="button" class="btn btn-primary" data-action="approve" :disabled="!!approvalBlock" @click="action = 'approve'">{{ t('admin.directAccess.approve') }}</button>
          </template>
          <button v-if="canRevoke" type="button" class="btn btn-danger" data-action="revoke" @click="action = 'revoke'">
            {{ t('admin.directAccess.revoke') }}
          </button>
        </template>
      </div>
    </template>
  </BaseDialog>
  <TotpStepUpDialog :controller="stepUp" />
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminDirectAccessAPI, type DirectAccessConfig, type DirectAccessRequest } from '@/api/directAccess'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useAppStore } from '@/stores/app'
import { extractApiErrorCode } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { isStepUpCancelled } from '@/composables/useStepUp'
import { useDirectAccessWrite } from './useDirectAccessWrite'

const props = defineProps<{ request: DirectAccessRequest; config: DirectAccessConfig | null; history: boolean }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const { t } = useI18n()
const app = useAppStore()
const { stepUp, run, message } = useDirectAccessWrite()
const pending = computed(() => !props.history && props.request.status === 'pending')
const canRevoke = computed(() => !props.history && props.request.status === 'approved' && !props.request.revoked_at)
const removed = computed(() => (props.request.previous_ips ?? []).filter(ip => !props.request.ips.includes(ip)))
const approvalBlock = computed(() => {
  if (!props.config) return t('admin.directAccess.errors.loadConfig')
  if (!props.config.enabled) return t('admin.directAccess.errors.DIRECT_ACCESS_DISABLED')
  if (props.request.ips.length > props.config.max_ips) return t('admin.directAccess.errors.DIRECT_ACCESS_IP_LIMIT')
  return ''
})
const action = ref<'approve' | 'reject' | 'revoke' | null>(null)
const note = ref('')
const busy = ref(false)
const error = ref('')

function cancelAction() {
  action.value = null
  note.value = ''
  error.value = ''
}

async function submit() {
  const mode = action.value
  if (busy.value || !mode || (mode === 'revoke' ? !canRevoke.value : !pending.value)) return
  if (mode === 'approve' ? approvalBlock.value : !note.value.trim()) return
  busy.value = true
  error.value = ''
  try {
    const { id } = props.request
    const reason = note.value.trim()
    await run(() => mode === 'approve'
      ? adminDirectAccessAPI.approve(id)
      : adminDirectAccessAPI[mode](id, reason))
    app.showSuccess(t('admin.directAccess.success.' + mode))
    emit('changed')
  } catch (err) {
    if (isStepUpCancelled(err)) return
    const code = extractApiErrorCode(err)
    error.value = message(err, t('admin.directAccess.errors.update'))
    if (code === 'DIRECT_ACCESS_CONFLICT' || code === 'DIRECT_ACCESS_NOT_FOUND') {
      app.showError(error.value)
      emit('changed')
    }
  } finally {
    busy.value = false
  }
}
</script>

<style scoped>
dt {
  @apply text-gray-500 dark:text-gray-400;
}
</style>
