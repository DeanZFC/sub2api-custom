<template>
  <aside class="min-w-0 space-y-3">
    <div class="card grid grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)] gap-2 p-2 md:block md:p-3">
      <select
        :value="active" class="input min-h-10 w-full px-2 py-2 text-xs md:hidden" data-testid="qq-mobile-module"
        :aria-label="t('qqbot.basicConfig')" @change="choose({ tab: ($event.target as HTMLSelectElement).value as SettingsTab })"
      >
        <optgroup v-for="category in sections" :key="category.label" :label="t(category.label)">
          <option v-for="tab in category.tabs" :key="tab" :value="tab">{{ t(te('qqbot.editor.shortTabs.' + tab) ? 'qqbot.editor.shortTabs.' + tab : tabLabel(tab)) }}{{ dirty.includes(tab) ? ' •' : '' }}</option>
        </optgroup>
      </select>
      <div class="relative min-w-0 md:mb-2">
        <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-3 text-gray-400" aria-hidden="true" />
        <input
          ref="search"
          v-model="query"
          type="search"
          class="input min-h-10 bg-gray-50 py-2 pl-9 pr-2 text-xs md:text-sm"
          autocomplete="off"
          data-testid="qq-settings-search"
          :aria-label="t('qqbot.editor.search')"
          :placeholder="t('qqbot.editor.search')"
          @keydown.enter.prevent="openFirst"
          @keydown.esc.prevent="clear"
        />
      </div>
      <div v-if="term" class="col-span-full space-y-1" data-testid="qq-search-results">
        <div class="flex items-center justify-between px-2 text-xs text-gray-500">
          <span role="status">{{ t('qqbot.editor.matches', { count: results.length }) }}</span>
          <button type="button" class="py-2 text-primary-600 dark:text-primary-400" @click="clear">{{ t('common.clear') }}</button>
        </div>
        <div class="max-h-[44vh] overflow-y-auto">
          <button v-for="item in results" :key="item.tab + item.view" type="button" class="block w-full rounded-xl px-3 py-2 text-left text-sm hover:bg-gray-50 dark:hover:bg-dark-800" @click="choose(item)">
            <span class="block font-medium">{{ item.title }}</span>
            <span v-if="item.view" class="block text-xs text-gray-500">{{ t(tabLabel(item.tab)) }}</span>
          </button>
        </div>
      </div>
      <div v-show="!term" class="hidden md:block">
        <template v-for="(category, index) in sections" :key="category.label">
          <button
            v-if="!groupMode"
            type="button"
            class="qq-category flex min-h-11 min-w-0 items-center justify-center gap-1 rounded-lg px-1 py-2 text-xs font-medium md:w-full md:justify-between md:px-2 md:text-sm"
            :class="category === current ? 'text-primary-700 dark:text-primary-300' : 'text-gray-600 hover:bg-gray-50 dark:text-gray-300 dark:hover:bg-dark-800'"
            :aria-expanded="category === current"
            :aria-controls="'qq-category-' + index"
            @click="emit('select', category.tabs[0]!)"
          >
            {{ t(category.label) }}
            <span v-if="category.tabs.some(tab => dirty.includes(tab))" class="h-1.5 w-1.5 shrink-0 rounded-full bg-amber-500" :aria-label="t('qqbot.workspace.unsaved')" />
            <Icon :name="category === current ? 'chevronDown' : 'chevronRight'" size="xs" class="hidden md:block" aria-hidden="true" />
          </button>
          <div :id="'qq-category-' + index" class="min-w-0">
            <nav
              v-if="category === current"
              role="tablist"
              aria-orientation="vertical"
              :aria-label="t('qqbot.basicConfig')"
              class="flex gap-1 rounded-xl bg-gray-50 p-1 md:flex-col md:bg-transparent md:p-0 dark:bg-dark-800 md:dark:bg-transparent"
            >
              <button
                v-for="tab in visibleTabs"
                :id="'qqbot-settings-tab-' + tab.key"
                :key="tab.key"
                type="button"
                role="tab"
                :aria-selected="active === tab.key"
                :aria-controls="'qqbot-settings-panel-' + tab.key"
                :tabindex="active === tab.key ? 0 : -1"
                class="flex min-h-11 min-w-0 flex-1 items-center justify-center gap-1 rounded-lg px-1.5 py-2 text-xs font-medium transition-colors sm:text-sm md:justify-start md:gap-2.5 md:rounded-xl md:px-3 md:py-3 md:text-left"
                :class="active === tab.key
                  ? 'bg-white text-primary-700 shadow-sm md:bg-primary-50 md:shadow-none dark:bg-dark-700 dark:text-primary-300 md:dark:bg-primary-900/30'
                  : 'text-gray-600 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-800'"
                @click="emit('select', tab.key)"
                @keydown="navigate($event, tab.key)"
              >
                <Icon :name="tab.icon" size="sm" class="hidden shrink-0 md:block" aria-hidden="true" />
                <span>{{ t(tab.label) }}</span>
                <span v-if="dirty.includes(tab.key)" class="text-amber-600 md:ml-auto dark:text-amber-400" :aria-label="t('qqbot.workspace.unsaved')">•</span>
              </button>
            </nav>
          </div>
        </template>
      </div>
    </div>
    <div v-if="dirty.length" :class="{ 'hidden md:block': dirty.length === 1 && dirty[0] === active }" class="rounded-xl border border-amber-200 bg-amber-50/80 px-3 py-2 text-xs text-amber-900 dark:border-amber-900 dark:bg-amber-950/30 dark:text-amber-200" data-testid="qq-draft-list">
      <p class="font-medium">{{ t('qqbot.editor.pending', { count: dirty.length }) }}</p>
      <div class="mt-1 flex flex-wrap gap-x-3 gap-y-1">
        <button v-for="tab in dirty" :key="tab" type="button" class="py-1 underline underline-offset-2" @click="choose({ tab })">{{ t(tabLabel(tab)) }}</button>
      </div>
    </div>
    <p class="hidden px-2 text-xs leading-5 text-gray-500 dark:text-gray-400 md:block">{{ t('qqbot.editor.saveScope') }}</p>
  </aside>
</template>

<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { categories, groupTabs, tabs, tabLabel, viewsFor, type SettingsTab, type SettingsView } from './settingsNavigation'

const props = defineProps<{ active: SettingsTab; groupMode: boolean; dirty: SettingsTab[] }>()
const emit = defineEmits<{ select: [tab: SettingsTab, view?: SettingsView] }>()
const { t, te } = useI18n()
const query = ref('')
const search = ref<HTMLInputElement>()
const term = computed(() => query.value.trim().toLocaleLowerCase())
const sections = computed(() => props.groupMode ? [{ label: 'qqbot.workspace.groups', tabs: groupTabs }] : categories)
const current = computed(() => sections.value.find(item => item.tabs.includes(props.active)) ?? sections.value[0]!)
const visibleTabs = computed(() => tabs.filter(tab => current.value.tabs.includes(tab.key)))
const results = computed(() => sections.value.flatMap(category => category.tabs.flatMap(tab => {
  const parts: (SettingsView | undefined)[] = [...viewsFor(tab)]
  if (!parts.length) parts.push(undefined)
  return parts.map(view => {
    const title = t(view ? 'qqbot.editor.views.' + view : tabLabel(tab))
    const text = [title, t(tabLabel(tab)), t('qqbot.editor.keywords.' + (view || tab)), tab, view].join(' ').toLocaleLowerCase()
    return { title, tab, view, text }
  })
})).filter(item => term.value.split(/\s+/).every(word => item.text.includes(word))))
function clear() { query.value = ''; search.value?.focus() }
function openFirst(event: KeyboardEvent) {
  if (!event.isComposing && results.value[0] && term.value) choose(results.value[0])
}
function choose(item: {tab: SettingsTab; view?: SettingsView}) {
  query.value = ''
  emit('select', item.tab, item.view)
  void nextTick(() => document.getElementById('qqbot-settings-tab-' + item.tab)?.focus())
}
async function navigate(event: KeyboardEvent, tab: SettingsTab) {
  const items = visibleTabs.value
  const index = items.findIndex(item => item.key === tab)
  let next: number
  switch (event.key) {
    case 'ArrowRight':
    case 'ArrowDown': next = (index + 1) % items.length; break
    case 'ArrowLeft':
    case 'ArrowUp': next = (index + items.length - 1) % items.length; break
    case 'Home': next = 0; break
    case 'End': next = items.length - 1; break
    default: return
  }
  event.preventDefault()
  emit('select', items[next]!.key)
  await nextTick()
  document.getElementById('qqbot-settings-tab-' + props.active)?.focus()
}
</script>
