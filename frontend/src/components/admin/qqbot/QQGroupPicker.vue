<template>
  <fieldset class="space-y-2">
    <legend class="text-sm font-medium">{{ label }}</legend>
    <label v-if="allowAll" class="flex items-center gap-2 text-sm"><input :checked="!model.length" type="checkbox" @change="selectAllMode" />{{ t('qqbot.workspace.allGroups') }}</label>
    <input v-model="search" type="search" class="input" @keydown.enter.prevent :placeholder="t('qqbot.workspace.searchGroup')" :aria-label="t('qqbot.workspace.searchGroup')" />
    <div class="grid max-h-48 gap-2 overflow-auto rounded-xl border p-2 dark:border-dark-700">
      <label v-for="group in filtered" :key="group" class="flex cursor-pointer items-start gap-2 rounded-lg p-2 text-sm hover:bg-gray-50 dark:hover:bg-dark-800" :class="model.includes(group) ? 'bg-primary-50/70 dark:bg-primary-900/20' : ''">
        <input type="checkbox" class="mt-0.5" :checked="model.includes(group)" @change="toggle(group, $event)" />
        <QQGroupIdentity :id="group" :label="displayName(group)" />
      </label>
      <p v-if="!filtered.length" class="text-sm text-gray-500">{{ t('common.noData') }}</p>
    </div>
    <p class="text-xs text-gray-500">{{ allowAll && !model.length ? t('qqbot.workspace.allGroupsHelp') : t('qqbot.workspace.selectedGroups', { count: model.length }) }}</p>
  </fieldset>
</template>
<script setup lang="ts">
import QQGroupIdentity from '@/components/admin/qqbot/QQGroupIdentity.vue'
import { useQQIdentityLabels } from '@/composables/useQQIdentityLabels'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QQGroupPolicy } from '@/api/qqbot'
const model = defineModel<string[]>({ required: true })
const props = defineProps<{ groups: string[]; policies?: QQGroupPolicy[]; names?: Record<string, string>; label: string; allowAll?: boolean }>()
const { groupName } = useQQIdentityLabels()
const { t } = useI18n()
const search = ref('')
function displayName(group: string) { return groupName(group, props.policies?.find(p => p.group_id === group)?.label, props.names?.[group]) }
const filtered = computed(() => [...new Set([...props.groups, ...model.value])].filter(g => `${g} ${displayName(g)} ${props.names?.[g] || ''}`.toLowerCase().includes(search.value.toLowerCase())))
function toggle(group: string, event: Event) { if (props.allowAll && model.value.length === 1 && model.value[0] === group) { (event.target as HTMLInputElement).checked = true; return } model.value = model.value.includes(group) ? model.value.filter(g => g !== group) : [...model.value, group] }
function selectAllMode(event: Event) { model.value = (event.target as HTMLInputElement).checked ? [] : [...props.groups] }
</script>
