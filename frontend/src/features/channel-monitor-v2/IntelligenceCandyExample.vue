<template>
  <details class="group mb-5 overflow-hidden rounded-2xl border border-rose-100 bg-gradient-to-r from-rose-50 to-orange-50 text-sm dark:border-rose-900/50 dark:from-rose-950/40 dark:to-orange-950/30">
    <summary class="flex cursor-pointer list-none flex-col gap-4 p-4 focus-visible:outline-offset-[-3px] md:flex-row md:items-center md:justify-between md:gap-8 md:p-5">
      <div class="space-y-2">
        <h4 class="flex items-center gap-2 font-semibold">
          <svg aria-hidden="true" viewBox="0 0 32 32" class="h-6 w-6 shrink-0 -rotate-[28deg] text-rose-500 dark:text-rose-400" fill="currentColor">
            <path d="M7 13 2 10l1 6-1 6 5-3a10 10 0 0 1 0-6Zm18 0 5-3-1 6 1 6-5-3a10 10 0 0 0 0-6Z"/>
            <circle cx="16" cy="16" r="8"/>
            <path d="M12 10q0 9 6 13m-1-14q0 8 5 10" stroke="white" stroke-width="2.5" fill="none"/>
          </svg>
          {{ tr('example') }}
        </h4>
        <p class="max-w-xl leading-6 text-gray-700 dark:text-dark-200">{{ tr('question') }}</p>
        <span class="inline-flex items-center gap-1 text-xs font-medium text-rose-700 dark:text-rose-300">
          <span class="group-open:hidden">{{ tr('explain') }}</span>
          <span class="hidden group-open:inline">{{ tr('collapse') }}</span>
          <Icon name="chevronDown" size="xs" class="transition-transform group-open:rotate-180" aria-hidden="true" />
        </span>
      </div>
      <div class="flex shrink-0 items-center justify-evenly gap-2 rounded-xl bg-white/80 px-2 py-3 text-center tabular-nums dark:bg-dark-900/70 sm:gap-6 sm:px-6">
        <div>
          <div class="mx-auto mb-2 grid w-fit grid-cols-3 gap-1" aria-hidden="true">
            <i v-for="i in 9" :key="i" class="h-3 w-3 rounded-full bg-gradient-to-br from-rose-300 to-rose-500 shadow-sm" />
          </div>
          <p class="text-xs font-medium">{{ tr('roundCount') }}</p>
        </div>
        <span class="text-lg text-gray-400">+</span>
        <div>
          <div class="mx-auto mb-2 grid w-fit grid-cols-4 gap-1" aria-hidden="true">
            <svg v-for="i in 12" :key="i" viewBox="0 0 20 20" class="h-3 w-3 fill-amber-400 stroke-amber-500">
              <path d="m10 1 2.7 5.6 6.2.9-4.5 4.4 1.1 6.2L10 15.2 4.5 18l1.1-6.2-4.5-4.4 6.2-.9Z" />
            </svg>
          </div>
          <p class="text-xs font-medium">{{ tr('starCount') }}</p>
        </div>
        <span class="text-lg text-gray-400">=</span>
        <div class="flex flex-col items-center gap-2">
          <strong class="text-3xl leading-[2.75rem] text-rose-600 dark:text-rose-300">21</strong>
          <span class="text-xs font-medium">{{ tr('total') }}</span>
        </div>
      </div>
    </summary>
    <div class="grid items-center gap-4 border-t border-rose-200/60 p-4 dark:border-rose-900/50 md:grid-cols-[2fr_3fr] md:p-5">
      <table class="w-full text-center text-xs tabular-nums sm:text-sm">
        <thead class="text-gray-600 dark:text-dark-300">
          <tr>
            <th v-for="key in ['shape', 'apple', 'peach', 'watermelon']" :key="key" class="break-words pb-2 font-medium" scope="col">{{ tr(key) }}</th>
          </tr>
        </thead>
        <tbody class="bg-white/80 dark:bg-dark-900/70">
          <tr><th class="py-2 font-medium" scope="row">{{ tr('round') }}</th><td>7</td><td>9</td><td>8</td></tr>
          <tr class="border-t"><th class="py-2 font-medium" scope="row">{{ tr('star') }}</th><td>7</td><td>6</td><td>4</td></tr>
        </tbody>
      </table>
      <div class="space-y-2 text-sm leading-6 text-gray-700 dark:text-dark-200">
        <p>{{ tr('roundReason') }}</p>
        <p>{{ tr('starReason') }}</p>
        <p>{{ tr('minimum') }}</p>
      </div>
    </div>
  </details>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()
const tr = (key: string) => t('channelMonitorV2.intelligence.candyExample.' + key)
</script>

<style scoped>
summary::-webkit-details-marker { display: none; }
</style>
