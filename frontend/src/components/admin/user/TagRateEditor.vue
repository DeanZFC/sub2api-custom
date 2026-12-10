<template>
  <div class="space-y-3">
    <form class="flex flex-wrap items-end gap-2" @submit.prevent="save">
      <Select :model-value="selectedId" :options="choices" searchable clearable
        class="min-w-36 flex-1" :aria-label="searchLabel" :placeholder="searchLabel" :search-placeholder="searchLabel"
        :disabled="busy" @change="selectTarget" />
      <input ref="rateInput" v-model="draft" type="number" step="0.0001" min="0.0001" max="999999.9999" required
        :placeholder="selected?.defaultRate?.toString() ?? '1.0'" :aria-label="t('admin.groups.columns.rateMultiplier')"
        class="input w-24" :disabled="busy || !selected" />
      <button type="submit" class="btn btn-primary shrink-0" :disabled="busy || !canSave">
        {{ selected?.rate == null ? t('common.add') : t('common.save') }}
      </button>
    </form>
    <p v-if="selected?.defaultRate != null" class="text-sm text-gray-500 dark:text-gray-400">
      {{ t('admin.userTags.defaultRate', { rate: selected.defaultRate }) }}
    </p>
    <ul v-if="configured.length" class="max-h-72 divide-y divide-gray-100 overflow-y-auto border-t border-gray-100 text-sm dark:divide-dark-600 dark:border-dark-600">
      <li v-for="target in configured" :key="target.value" class="flex flex-wrap items-center gap-2 py-2">
        <span v-if="target.color" aria-hidden="true" class="h-2 w-2 shrink-0 rounded-full" :style="{ backgroundColor: target.color }"></span>
        <span class="min-w-24 flex-1 break-words">{{ target.label }}</span>
        <span v-if="target.defaultRate != null" class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.userTags.defaultRate', { rate: target.defaultRate }) }}
        </span>
        <span class="tabular-nums">{{ target.rate }}×</span>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="edit(target.value)">
          {{ t('common.edit') }}
        </button>
        <button type="button" class="btn btn-secondary btn-sm text-red-600" :disabled="busy" @click="remove(target.value)">
          {{ t('common.remove') }}
        </button>
      </li>
    </ul>
    <p v-else class="text-sm text-gray-500 dark:text-gray-400">{{ emptyMessage }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'

interface RateTarget extends SelectOption {
  value: number
  rate?: number
  defaultRate?: number
  color?: string
}
const props = defineProps<{
  choices: RateTarget[]
  searchLabel: string
  emptyMessage: string
  disabled: boolean
  saveRate: (id: number, rate: number | null) => Promise<void>
  confirmDiscard: () => Promise<boolean> | boolean
}>()
const emit = defineEmits<{ pending: [busy: boolean]; dirty: [dirty: boolean]; saved: [id: number, rate: number | null] }>()
const { t } = useI18n()
const app = useAppStore()
const saving = ref(false)
const confirming = ref(false)
const selectedId = ref<number | null>(null)
const draft = ref<string | number>('')
const rateInput = ref<HTMLInputElement | null>(null)
let active = true

const busy = computed(() => saving.value || confirming.value || props.disabled)
const configured = computed(() => props.choices.filter(target => target.rate != null))
const selected = computed(() => props.choices.find(target => target.value === selectedId.value))
const rate = computed(() => draft.value === '' ? undefined : Number(draft.value))
const dirty = computed(() => selected.value != null && rate.value !== selected.value.rate)
const canSave = computed(() => dirty.value && rate.value != null && rate.value > 0 && rate.value <= 999999.9999
  && rate.value === Number(rate.value.toFixed(4)))
watch(dirty, value => emit('dirty', value), { flush: 'sync' })

function resetSelection(id: number | null) {
  selectedId.value = id
  draft.value = selected.value?.rate ?? ''
}

async function allowDiscard() {
  if (!dirty.value) return true
  confirming.value = true
  try {
    return await props.confirmDiscard()
  } finally {
    confirming.value = false
  }
}

async function selectTarget(value: SelectOption['value']) {
  const id = typeof value === 'number' ? value : null
  if (busy.value) return false
  if (id === selectedId.value) return true
  if (!await allowDiscard() || !active || busy.value) return false
  resetSelection(id)
  return true
}

async function edit(id: number) {
  if (await selectTarget(id)) {
    await nextTick()
    rateInput.value?.focus()
  }
}

function save() {
  if (selected.value && canSave.value && rate.value != null) void persist(selected.value.value, rate.value)
}

async function remove(id: number) {
  if (busy.value) return
  if (id === selectedId.value && !await allowDiscard()) return
  if (active) await persist(id, null)
}

async function persist(id: number, value: number | null) {
  if (busy.value) return
  saving.value = true
  emit('pending', true)
  try {
    await props.saveRate(id, value)
    if (!active) return
    if (id === selectedId.value) resetSelection(null)
    emit('saved', id, value)
    app.showSuccess(t('admin.userTags.saved'))
  } catch (error) {
    if (active) app.showError(extractApiErrorMessage(error, t('admin.userTags.failed')))
  } finally {
    if (active) {
      saving.value = false
      emit('pending', false)
    }
  }
}

onUnmounted(() => { active = false })
</script>
