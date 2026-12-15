<template>
  <div class="space-y-5 text-sm" data-testid="qq-answer-quality">
    <div class="space-y-2">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h3 class="font-semibold">{{ t('qqbot.lab.ratings', { count: data.answers }) }}</h3>
        <button type="button" class="text-xs font-medium text-primary-700 dark:text-primary-300" @click="emit('lab')">{{ t('qqbot.editor.views.lab') }} →</button>
      </div>
      <p class="text-xs leading-5 text-gray-500">{{ t('qqbot.lab.rateHelp') }}</p>
    </div>
    <div class="grid grid-cols-2 gap-2 sm:grid-cols-3 xl:grid-cols-6">
      <button v-for="key in ratingKeys" :key="key" type="button" class="min-w-0 rounded-xl border p-3 text-left transition-colors dark:border-dark-700" :class="filter === key ? 'border-primary-400 bg-primary-50 dark:border-primary-600 dark:bg-primary-950' : 'hover:bg-gray-50 dark:hover:bg-dark-800'" :aria-pressed="filter === key" @click="filter = filter === key ? '' : key">
        <span class="block text-xs text-gray-500 dark:text-gray-400">{{ t('qqbot.lab.rating.' + key) }}</span>
        <span class="mt-2 block text-xl font-semibold tabular-nums" :class="key === 'helpful' ? 'text-emerald-700 dark:text-emerald-300' : ''">{{ data.counts[key] || 0 }}</span>
      </button>
    </div>
    <div class="space-y-3 border-t pt-4 dark:border-dark-700">
      <div class="flex flex-wrap gap-2">
        <button v-for="key in ['reviews', 'failures'] as const" :key="key" type="button" class="rounded-lg px-3 py-2 text-sm" :class="section === key ? 'bg-gray-100 font-semibold dark:bg-dark-700' : 'text-gray-500'" :aria-pressed="section === key" @click="section = key; filter = ''">{{ t('qqbot.lab.' + key) }} · {{ data[key].length }}</button>
      </div>
      <p class="text-xs leading-5 text-gray-500">{{ t('qqbot.lab.retention') }}</p>
      <div v-if="filter && section === 'reviews'" class="flex flex-wrap items-center gap-3 text-xs">
        {{ t('qqbot.lab.rating.' + filter) }} <button class="text-primary-600" type="button" @click="filter = ''">{{ t('common.reset') }}</button>
      </div>
      <div v-if="!items.length" class="rounded-xl border border-dashed px-4 py-8 text-center text-sm text-gray-500 dark:border-dark-700">{{ t('qqbot.lab.noReviews') }}</div>
      <article v-for="(item, index) in items" :key="item.id + index" class="space-y-3 rounded-xl border p-4 dark:border-dark-700">
        <header class="flex flex-wrap items-center gap-2 text-xs">
          <span class="rounded-full bg-gray-100 px-2.5 py-1 font-medium dark:bg-dark-700">{{ section === 'reviews' ? t('qqbot.lab.rating.' + item.reason) : item.reason === 'failed' ? t('qqbot.lab.failed') : item.reason }}</span>
          <span class="min-w-0 break-all text-gray-500">{{ item.model }} {{ routeLabel(item.route) }}</span>
          <time class="text-gray-500 sm:ml-auto" :datetime="item.at">{{ new Date(item.at).toLocaleString() }}</time>
        </header>
        <p class="break-words font-medium [overflow-wrap:anywhere]">{{ item.question || t('qqbot.lab.hidden') }}</p>
        <div v-if="item.answer" class="whitespace-pre-wrap break-words rounded-lg bg-gray-50 p-3 leading-6 text-gray-700 [overflow-wrap:anywhere] dark:bg-dark-800 dark:text-gray-200">{{ item.answer }}</div>
        <p v-if="item.knowledge?.length" class="break-words text-xs text-gray-500">{{ t('qqbot.lab.knowledge') }} · {{ item.knowledge.join(' · ') }}</p>
        <footer v-if="item.question" class="flex flex-wrap gap-x-4 gap-y-2 text-xs font-medium text-primary-700 dark:text-primary-300">
          <button type="button" data-testid="qq-review-replay" @click="emit('replay', item, false)">{{ t('qqbot.lab.replay') }}</button>
          <button type="button" data-testid="qq-review-add" @click="emit('replay', item, true)">{{ t('qqbot.lab.toCase') }}</button>
          <button type="button" data-testid="qq-review-knowledge" @click="emit('knowledge', item.question)">{{ t('qqbot.lab.toKnowledge') }}</button>
        </footer>
      </article>
    </div>
  </div>
</template>
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QQAnswerQuality, QQAnswerReview } from '@/api/qqbot'
import { ratingKeys } from './assistantLab'
const props = defineProps<{ data: QQAnswerQuality }>()
const emit = defineEmits<{ replay: [review: QQAnswerReview, add: boolean]; knowledge: [question: string]; lab: [] }>()
const { t, te } = useI18n()
function routeLabel(route: string) {
  const key = 'qqbot.assistant.routes.' + route
  return route && te(key) ? t(key) : route
}
const section = ref<'reviews' | 'failures'>('reviews')
const filter = ref('')
watch(filter, key => { if (key) section.value = 'reviews' })
const items = computed(() => props.data[section.value].filter(item => !filter.value || item.reason === filter.value))
</script>
