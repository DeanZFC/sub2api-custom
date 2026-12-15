<template>
  <div class="space-y-2 rounded-xl bg-gray-50 p-3 text-sm dark:bg-dark-800">
    <p class="font-medium">{{ t('qqbot.webhook') }}</p>
    <div class="flex flex-wrap items-center gap-2">
      <code ref="address" class="min-w-0 flex-1 select-all break-all text-xs leading-5">{{ webhookURL }}</code>
      <button type="button" class="btn btn-secondary px-3 py-2 text-xs" data-testid="qq-copy-webhook" @click="copy">
        <Icon :name="copied ? 'check' : 'copy'" size="xs" aria-hidden="true" />{{ t(copied ? 'common.copied' : 'common.copy') }}
      </button>
    </div>
    <p v-if="failed" role="status" class="text-xs text-amber-700 dark:text-amber-300">{{ t('qqbot.editor.copyManually') }}</p>
    <details>
      <summary class="cursor-pointer text-xs font-medium text-primary-700 dark:text-primary-300">{{ t('qqbot.editor.callbackEvents') }}</summary>
      <p class="mt-2 text-xs leading-5 text-gray-600 [overflow-wrap:anywhere] dark:text-gray-300">{{ t('qqbot.eventsHelp') }}</p>
    </details>
  </div>
</template>
<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
const { t } = useI18n()
const webhookURL = window.location.origin + '/api/v1/qqbot/webhook'
const address = ref<HTMLElement>()
const copied = ref(false)
const failed = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined
async function copy() {
  clearTimeout(timer)
  copied.value = failed.value = false
  try {
    await navigator.clipboard.writeText(webhookURL)
    copied.value = true
    timer = setTimeout(() => { copied.value = false }, 2200)
  } catch {
    failed.value = true
    if (address.value) window.getSelection()?.selectAllChildren(address.value)
  }
}
onBeforeUnmount(() => clearTimeout(timer))
</script>
