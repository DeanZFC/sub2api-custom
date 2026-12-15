<template>
  <section class="space-y-3 border-y py-4 text-sm dark:border-dark-700" data-testid="qq-group-dialogue">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h4 class="font-semibold">{{ t('qqbot.dialogue.title') }}</h4>
      <button type="button" class="text-xs text-primary-700 disabled:text-gray-400 dark:text-primary-300" :disabled="!customized" @click="reset">{{ t('qqbot.dialogue.reset') }}</button>
    </div>
    <p class="text-xs leading-5 text-gray-500">{{ t('qqbot.dialogue.help') }}</p>
    <div class="flex flex-wrap gap-2">
      <button v-for="preset in presets" :key="preset" type="button" class="btn btn-secondary px-3 py-2 text-xs" :data-testid="'qq-preset-' + preset" @click="applyPreset(preset)">
        {{ t('qqbot.dialogue.' + preset) }}
      </button>
    </div>
    <label class="block space-y-1">
      <span class="flex justify-between gap-2">{{ t('qqbot.dialogue.persona') }}<span class="tabular-nums text-gray-500">{{ Array.from(policy.persona || '').length }} / 800</span></span>
      <textarea :value="policy.persona" class="input" rows="3" maxlength="800" data-testid="qq-group-persona" :placeholder="t('qqbot.dialogue.personaHint')" @input="emit('patch', { persona: ($event.target as HTMLTextAreaElement).value })" />
    </label>
    <div class="grid gap-3 sm:grid-cols-2">
      <label v-for="field in fields" :key="field.key" class="min-w-0 space-y-1">
        <span>{{ t('qqbot.dialogue.' + field.key) }}</span>
        <select :value="policy[field.key] || ''" class="input" :data-testid="'qq-group-' + field.key" @change="choose(field.key, ($event.target as HTMLSelectElement).value)">
          <option value="">{{ t('qqbot.dialogue.inherit') }}</option>
          <option v-for="option in field.options" :key="option" :value="option">{{ t((field.key === 'reply_mode' ? 'qqbot.autonomous.modes.' : 'qqbot.dialogue.') + option) }}</option>
        </select>
      </label>
    </div>
    <label class="block space-y-1">
      <span>{{ t('qqbot.dialogue.scope') }}</span>
      <select v-validity="policy.knowledge_scope === 'categories' && !selected.length ? t('qqbot.dialogue.requireCategory') : ''" :value="policy.knowledge_scope || ''" class="input" data-testid="qq-group-knowledge" @change="scopeChanged">
        <option value="">{{ t('qqbot.dialogue.inherit') }}</option>
        <option value="categories">{{ t('qqbot.dialogue.categories') }}</option>
        <option value="off">{{ t('qqbot.dialogue.off') }}</option>
      </select>
    </label>
    <div v-if="policy.knowledge_scope === 'categories'" class="space-y-2 rounded-lg bg-gray-50 p-3 dark:bg-dark-800">
      <p class="text-xs leading-5 text-gray-500">{{ t('qqbot.dialogue.categoryHelp') }}</p>
      <div class="flex flex-wrap gap-x-4 gap-y-2">
        <label v-for="category in categories" :key="category" class="flex items-center gap-2 break-all" :class="{ 'text-amber-700 dark:text-amber-300': !available.includes(category) }">
          <input type="checkbox" :checked="selected.includes(category)" @change="toggle(category)" />{{ category }}
          <span v-if="!available.includes(category)" class="text-xs">{{ t('qqbot.dialogue.removed') }}</span>
        </label>
      </div>
      <p v-if="!selected.length || !config.site_knowledge?.enabled || !available.length" role="alert" class="text-xs text-amber-700 dark:text-amber-300">
        {{ t(!available.length ? 'qqbot.dialogue.noCategories' : !selected.length ? 'qqbot.dialogue.requireCategory' : 'qqbot.dialogue.knowledgeOff') }}
      </p>
    </div>
    <p v-if="policy.reply_mode && (!config.autonomous?.enabled || policy.disable_autonomous || policy.disable_chat || config.chat_disabled)" class="text-xs text-amber-700 dark:text-amber-300">{{ t('qqbot.dialogue.modeInactive') }}</p>
  </section>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { vValidity } from './fieldValidity'
import type { QQBotConfig, QQGroupPolicy } from '@/api/qqbot'
const props = defineProps<{ policy: QQGroupPolicy; config: QQBotConfig }>()
const emit = defineEmits<{ patch: [patch: Partial<QQGroupPolicy>] }>()
const { t } = useI18n()
const presets = ['tech', 'support', 'social'] as const
const fields = [
  { key: 'reply_length', options: ['short', 'detailed'] },
  { key: 'emoji_style', options: ['none', 'casual'] },
  { key: 'reply_mode', options: ['assistant', 'quiet', 'natural', 'active', 'always'] },
  { key: 'name_policy', options: ['direct', 'any'] }
] as const
const available = computed(() => [...new Set((props.config.site_knowledge?.entries ?? []).filter(item => item.enabled && item.category.trim()).map(item => item.category))])
const selected = computed(() => props.policy.knowledge_categories || [])
const categories = computed(() => [...new Set([...available.value, ...selected.value])])
const customized = computed(() => !!props.policy.persona || !!props.policy.knowledge_scope || fields.some(field => props.policy[field.key]))
function applyPreset(preset: typeof presets[number]) {
  emit('patch', {
    persona: t('qqbot.dialogue.' + preset + 'Prompt'), name_policy: 'direct',
    reply_length: preset === 'tech' ? 'detailed' : 'short',
    emoji_style: preset === 'social' ? 'casual' : 'none',
    reply_mode: preset === 'social' ? 'quiet' : 'assistant'
  })
}
function reset() {
  emit('patch', { persona: undefined, name_policy: undefined, reply_length: undefined, emoji_style: undefined, reply_mode: undefined, knowledge_scope: undefined, knowledge_categories: undefined })
}
function choose(key: typeof fields[number]['key'], value: string) { emit('patch', { [key]: value || undefined }) }
function scopeChanged(event: Event) {
  const scope = (event.target as HTMLSelectElement).value as QQGroupPolicy['knowledge_scope']
  emit('patch', { knowledge_scope: scope || undefined, knowledge_categories: scope === 'categories' ? selected.value : undefined })
}
function toggle(category: string) {
  emit('patch', { knowledge_categories: selected.value.includes(category) ? selected.value.filter(value => value !== category) : [...selected.value, category] })
}
</script>
