<template>
  <section class="space-y-3 border-t pt-4">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h3 class="text-base font-semibold">{{ t('qqbot.workspace.commandInventory') }}</h3>
      <span v-if="items.length" class="text-xs tabular-nums text-gray-500">{{ t('qqbot.editor.commandCount', { count: matches.length }) }}</span>
    </div>
    <p class="text-xs leading-5 text-gray-500">{{ t('qqbot.workspace.commandHelp') }}</p>
    <p v-if="error" role="alert" class="text-red-600 dark:text-red-400">
      {{ error }} <button type="button" class="underline" @click="load">{{ t('common.retry') }}</button>
    </p>
    <p v-else-if="loading" role="status" class="text-xs text-gray-500">{{ t('common.loading') }}</p>
    <template v-else>
      <div v-if="items.length" class="flex flex-wrap gap-2">
        <input v-model="query" class="input flex-1 basis-48" type="search" data-testid="qq-command-search" :aria-label="t('qqbot.editor.commandSearch')" :placeholder="t('qqbot.editor.commandSearch')" @keydown.enter.prevent />
        <select v-model="type" class="input w-auto max-w-full" data-testid="qq-command-filter" :aria-label="t('qqbot.editor.commandType')">
          <option value="all">{{ t('common.all') }}</option>
          <option value="builtin">{{ t('qqbot.workspace.builtin') }}</option>
          <option value="custom">{{ t('qqbot.workspace.custom') }}</option>
        </select>
      </div>
      <p v-if="!matches.length" class="text-sm text-gray-500">{{ t(items.length ? 'qqbot.editor.noMatches' : 'common.noData') }}</p>
      <div v-else class="grid max-h-[32rem] gap-2 overflow-y-auto pr-1 sm:grid-cols-2">
        <article v-for="command in matches" :key="command.command" class="min-w-0 space-y-1 rounded-xl border p-3 text-sm [overflow-wrap:anywhere] dark:border-dark-700" data-testid="qq-command-inventory-item">
          <div class="flex flex-wrap items-start justify-between gap-2">
            <code class="font-medium text-primary-700 dark:text-primary-300">{{ (command.usage || command.command).replace(/^\//, '') }}</code>
            <span class="rounded-md bg-gray-50 px-2 py-0.5 text-xs text-gray-500 dark:bg-dark-800">{{ t(command.builtin ? 'qqbot.workspace.builtin' : 'qqbot.workspace.custom') }}</span>
          </div>
          <p>{{ command.description }}</p>
          <p v-if="command.enabled === false && !command.builtin" class="text-xs text-amber-700 dark:text-amber-300">{{ t('common.disabled') }}</p>
          <p v-if="command.reply" class="mt-2 whitespace-pre-wrap rounded-lg bg-gray-50 p-2 text-xs leading-5 dark:bg-dark-800">{{ command.reply }}</p>
        </article>
      </div>
    </template>
  </section>
</template>
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { qqbotAPI, type QQCommandInfo } from '@/api/qqbot'
const { t } = useI18n()
const items = ref<QQCommandInfo[]>([]), error = ref(''), loading = ref(false)
const query = ref(''), type = ref('all')
const matches = computed(() => {
  const term = query.value.trim().toLowerCase()
  return items.value.filter(item => {
    if (type.value === 'builtin' && !item.builtin) return false
    if (type.value === 'custom' && item.builtin) return false
    return [item.command, item.description, item.usage].join(' ').toLowerCase().includes(term)
  })
})
async function load() {
  loading.value = true
  error.value = ''
  try { items.value = await qqbotAPI.commands() }
  catch (e) { error.value = (e as Error).message || t('common.error') }
  finally { loading.value = false }
}
onMounted(load)
</script>
