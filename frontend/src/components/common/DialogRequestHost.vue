<template>
  <BaseDialog
    :show="!!request"
    :title="request?.options.title || t('common.confirm')"
    :z-index="180"
    width="narrow"
    @close="answerDialog(null)"
  >
    <p v-if="request?.message" class="whitespace-pre-line break-words text-sm leading-6 text-gray-600 dark:text-dark-300">{{ request.message }}</p>
    <form v-if="request?.kind === 'text'" id="dialog-request-form" :class="{ 'mt-4': request.message }" @submit.prevent="submitText">
      <label for="dialog-request-input" class="input-label">{{ request.options.label }}</label>
      <input
        id="dialog-request-input"
        v-model="value"
        class="input"
        :type="request.options.type || 'text'"
        :autocomplete="request.options.type === 'password' ? 'current-password' : 'off'"
        :required="request.options.required"
        :maxlength="request.options.maxlength"
        autofocus
      />
    </form>
    <template #footer>
      <button type="button" class="btn btn-secondary" :autofocus="request?.kind === 'confirm'" @click="answerDialog(null)">{{ t('common.cancel') }}</button>
      <button
        v-if="request?.kind === 'text'"
        type="submit"
        form="dialog-request-form"
        class="btn"
        :class="request.options.danger ? 'btn-danger' : 'btn-primary'"
        :disabled="request.options.required && !value"
      >
        {{ request.options.confirmText || t('common.confirm') }}
      </button>
      <button v-else type="button" class="btn" :class="request?.options.danger ? 'btn-danger' : 'btn-primary'" @click="answerDialog(true)">
        {{ request?.options.confirmText || t('common.confirm') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { answerDialog, currentDialogRequest as request } from '@/composables/useDialogRequest'
import BaseDialog from './BaseDialog.vue'

const { t } = useI18n()
const value = ref('')

watch(request, next => {
  value.value = next?.kind === 'text' ? next.options.initialValue || '' : ''
}, { immediate: true })

function submitText(): void {
  if (request.value?.kind !== 'text' || (request.value.options.required && !value.value)) return
  const entered = value.value
  value.value = ''
  answerDialog(entered)
}

onBeforeUnmount(() => answerDialog(null))
</script>
