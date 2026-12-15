<template>
  <div class="space-y-3 border-t pt-4 dark:border-dark-700" data-testid="qq-lab-suite">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h3 class="font-semibold">{{ t('qqbot.lab.suite') }}</h3>
        <p class="mt-1 text-xs text-gray-500">{{ t('qqbot.lab.caseCount', { builtin: regressionExamples.length, custom: custom.length }) }}</p>
      </div>
      <button class="btn btn-secondary" type="button" data-testid="qq-run-suite" :disabled="busy" @click="emit('run', cases)">{{ t('qqbot.lab.checkAll') }}</button>
    </div>
    <p class="text-xs leading-5 text-gray-500">{{ t('qqbot.lab.checkHelp') }}</p>
    <div v-if="results.length" class="space-y-2 rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-800" role="status">
      <p v-for="item in summaries" :key="item.name" class="flex flex-wrap gap-x-4 gap-y-1 tabular-nums">
        <strong>{{ t('qqbot.lab.' + item.name) }}</strong>
        <span class="font-medium text-emerald-700 dark:text-emerald-300">{{ t('qqbot.lab.passed', { count: item.passed, total: cases.length }) }}</span>
        <span>{{ t('qqbot.lab.interruptions', { count: item.interruptions }) }}</span>
        <span>{{ t('qqbot.lab.commandErrors', { count: item.commandErrors }) }}</span>
      </p>
      <label class="flex items-center gap-2"><input v-model="onlyMisses" type="checkbox" />{{ t('qqbot.lab.onlyMisses') }}</label>
    </div>
    <p v-if="!visible.length" class="text-sm text-emerald-700 dark:text-emerald-300">{{ t('qqbot.lab.allPassed') }}</p>
    <div class="max-h-[35rem] overflow-auto rounded-xl border dark:border-dark-700">
      <details v-for="{ item, result, index } in visible" :key="item.id || item.question" class="border-b last:border-0 dark:border-dark-700">
        <summary class="cursor-pointer px-3 py-3 hover:bg-gray-50 dark:hover:bg-dark-800">
          <span class="break-words text-sm [overflow-wrap:anywhere]">{{ index + 1 }}. {{ item.question }}</span>
          <span class="mt-1 flex flex-wrap gap-x-3 gap-y-1 pl-4 text-xs text-gray-500">
            <span v-if="item.id" class="text-primary-600 dark:text-primary-300">{{ t('qqbot.lab.custom') }}</span>
            <span>{{ t('qqbot.lab.scenes.' + item.scene) }} · {{ t('qqbot.lab.expected') }} {{ t('qqbot.lab.actions.' + item.expected) }}</span>
            <template v-if="result">
              <span v-for="(trace, key) in result" :key="key" :class="trace?.match ? 'text-emerald-700 dark:text-emerald-300' : 'font-medium text-amber-700 dark:text-amber-300'">
                {{ trace?.match ? '✓' : '△' }} {{ t('qqbot.lab.' + key) }} {{ t('qqbot.lab.actions.' + trace?.action) }}
              </span>
            </template>
          </span>
        </summary>
        <div class="space-y-3 px-3 pb-3">
          <div v-if="result" class="grid min-w-0 gap-3" :class="result.draft ? 'xl:grid-cols-2' : ''">
            <QQLabTrace :trace="result.saved" />
            <QQLabTrace v-if="result.draft" :trace="result.draft" draft />
          </div>
          <div class="flex gap-4 text-xs font-medium">
            <button type="button" class="text-primary-700 dark:text-primary-300" :disabled="busy" @click="emit('load', item)">{{ t('qqbot.lab.load') }}</button>
            <button v-if="item.id" type="button" class="text-red-600" data-testid="qq-remove-case" :disabled="busy" @click="emit('remove', item.id)">{{ t('common.delete') }}</button>
          </div>
        </div>
      </details>
    </div>
  </div>
</template>
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QQLabComparison, QQReviewCase } from '@/api/qqbot'
import { regressionExamples } from './assistantLab'
import QQLabTrace from './QQLabTrace.vue'

const props = defineProps<{ custom: QQReviewCase[]; results: QQLabComparison[]; busy: boolean }>()
const emit = defineEmits<{ run: [cases: QQReviewCase[]]; load: [item: QQReviewCase]; remove: [id: string] }>()
const { t } = useI18n()
const cases = computed(() => [...props.custom, ...regressionExamples])
const onlyMisses = ref(false)
watch(() => props.results, () => { onlyMisses.value = false })
const rows = computed(() => cases.value.map((item, index) => ({ item, index, result: props.results[index] })))
const visible = computed(() => rows.value.filter(({ result }) => !onlyMisses.value || !result?.saved.match || result?.draft?.match === false))
const summaries = computed(() => (['saved', 'draft'] as const).filter(name => props.results[0]?.[name]).map(name => ({
  name,
  passed: rows.value.filter(({ result }) => result?.[name]?.match).length,
  interruptions: rows.value.filter(({ item, result }) => item.expected === 'silence' && result?.[name]?.action !== 'silence').length,
  commandErrors: rows.value.filter(({ item, result }) => (item.expected === 'command') !== (result?.[name]?.action === 'command')).length
})))
</script>
