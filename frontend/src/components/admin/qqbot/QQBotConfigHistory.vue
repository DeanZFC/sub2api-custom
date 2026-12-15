<template>
  <section :class="scope ? 'mt-3 space-y-3' : 'card space-y-4 p-4 sm:p-5'">
    <div v-if="!scope" class="flex flex-wrap items-center justify-between gap-2">
      <h2 class="text-lg font-semibold">{{ t('qqbot.workspace.history') }}</h2>
      <button type="button" class="btn btn-secondary" :disabled="loading" @click="load">{{ t('common.refresh') }}</button>
    </div>
    <p v-if="scope" class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ t('qqbot.workspace.restoreHelp') }}</p>
    <p v-if="error" role="alert" class="text-sm text-red-600">
      {{ error }} <button type="button" class="underline" @click="load">{{ t('common.retry') }}</button>
    </p>
    <p v-else-if="loading" role="status" class="text-sm text-gray-500">{{ t('common.loading') }}</p>
    <p v-else-if="!items.length" class="text-sm text-gray-500">{{ t('common.noData') }}</p>
    <article v-for="(item, index) in items" :key="item.at + item.section + index" class="flex flex-wrap items-start justify-between gap-3 border-t pt-3 text-sm">
      <details class="min-w-0 flex-auto">
        <summary class="cursor-pointer py-2 font-medium">
          {{ t(item.section === 'knowledge' ? 'qqbot.knowledge.title' : tabLabel(item.section)) }}
          <time :datetime="item.at" class="ml-2 text-xs font-normal text-gray-500">{{ new Date(item.at).toLocaleString() }}</time>
        </summary>
        <QQConfigChanges :sections="[item.section]" :before="item.before" :after="item.after || {}" />
      </details>
      <button v-if="scope" type="button" class="btn btn-secondary px-3 py-2 text-xs" @click="emit('restore', item)">{{ t('qqbot.workspace.restoreDraft') }}</button>
    </article>
  </section>
</template>
<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { qqbotAPI, type QQConfigChange } from '@/api/qqbot'
import { configSections, type ConfigSection } from './configSections'
import { tabLabel } from './settingsNavigation'
import QQConfigChanges from './QQConfigChanges.vue'
const props = defineProps<{ scope?: 'groups' | 'config' }>()
type Change = QQConfigChange & { section: ConfigSection }
const emit = defineEmits<{ restore: [item: Change] }>()
const { t } = useI18n()
const items = ref<Change[]>([]), error = ref(''), loading = ref(false)
async function load() {
  if (loading.value) return
  loading.value = true
  error.value = ''
  try {
    items.value = (await qqbotAPI.configHistory()).filter((item): item is Change =>
      Object.prototype.hasOwnProperty.call(configSections, item.section) &&
      (!props.scope || (props.scope === 'groups') === ['groups', 'moderation'].includes(item.section)))
  } catch (e) {
    error.value = (e as Error).message || t('common.error')
  } finally {
    loading.value = false
  }
}
onMounted(load)
</script>
