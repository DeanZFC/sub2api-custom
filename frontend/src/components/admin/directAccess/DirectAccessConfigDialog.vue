<template>
  <BaseDialog
    show :title="t('admin.directAccess.configure')" :close-on-escape="!saving"
    :show-close-button="!saving" @close="emit('close')"
  >
    <form id="direct-access-config" class="space-y-5 text-sm" @submit.prevent="save">
      <fieldset :disabled="saving" class="space-y-4">
        <div class="flex items-center justify-between gap-4 rounded-xl bg-gray-50 p-4 dark:bg-dark-800">
          <div>
            <p class="font-medium">{{ t('admin.directAccess.enable') }}</p>
            <p class="mt-1 text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('admin.directAccess.disableImpact') }}</p>
          </div>
          <Toggle v-model="draft.enabled" :aria-label="t('admin.directAccess.enable')" />
        </div>
        <label class="block">
          <span class="input-label">{{ t('admin.directAccess.endpoint') }}</span>
          <input
            v-model="draft.endpoint" type="url" :required="draft.enabled" autocomplete="off" spellcheck="false"
            placeholder="https://direct.example.com" class="input mt-1 font-mono text-sm"
          />
          <span class="mt-1 block text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('admin.directAccess.endpointHint') }}</span>
        </label>
        <label class="block">
          <span class="input-label">{{ t('admin.directAccess.maxIPs') }}</span>
          <input v-model.number="draft.max_ips" class="input mt-1 w-28" type="number" min="1" max="20" step="1" required />
        </label>
        <label class="block">
          <span class="input-label">{{ t('admin.directAccess.instructions') }}</span>
          <textarea v-model="draft.instructions" class="input mt-1" rows="3" maxlength="2000" :placeholder="t('admin.directAccess.instructionsHint')" />
        </label>
      </fieldset>
      <p v-if="error" role="alert" class="text-red-600 dark:text-red-400">{{ error }}</p>
    </form>
    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button form="direct-access-config" type="submit" class="btn btn-primary" :disabled="saving">
          {{ t(saving ? 'common.saving' : 'common.save') }}
        </button>
      </div>
    </template>
  </BaseDialog>
  <TotpStepUpDialog :controller="stepUp" />
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminDirectAccessAPI, type DirectAccessConfig } from '@/api/directAccess'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Toggle from '@/components/common/Toggle.vue'
import { useAppStore } from '@/stores/app'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { isStepUpCancelled } from '@/composables/useStepUp'
import { useDirectAccessWrite } from './useDirectAccessWrite'

const props = defineProps<{ config: DirectAccessConfig }>()
const emit = defineEmits<{ close: []; saved: [config: DirectAccessConfig] }>()
const { t } = useI18n()
const app = useAppStore()
const { stepUp, run, message } = useDirectAccessWrite()
const draft = ref({ ...props.config })
const error = ref('')
const saving = ref(false)

async function save() {
  if (saving.value) return
  const { enabled, max_ips, instructions } = draft.value
  const endpoint = draft.value.endpoint.trim().replace(/\/$/, '')
  if ((enabled || endpoint) && !/^https:\/\/[a-z\d.-]+\.[a-z\d-]+$/i.test(endpoint)) {
    error.value = t('admin.directAccess.errors.INVALID_DIRECT_ACCESS_ENDPOINT')
    return
  }
  if (!Number.isInteger(max_ips) || max_ips < 1 || max_ips > 20) {
    error.value = t('admin.directAccess.errors.INVALID_DIRECT_ACCESS_LIMIT')
    return
  }
  error.value = ''
  saving.value = true
  try {
    const payload = { enabled, endpoint, max_ips, instructions: instructions.trim() }
    const { data } = await run(() => adminDirectAccessAPI.updateConfig(payload))
    app.showSuccess(t('common.saved'))
    emit('saved', data)
  } catch (err) {
    if (!isStepUpCancelled(err)) error.value = message(err, t('admin.directAccess.errors.updateConfig'))
  } finally {
    saving.value = false
  }
}
</script>
