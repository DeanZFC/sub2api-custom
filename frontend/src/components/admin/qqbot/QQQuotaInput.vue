<template>
  <div class="space-y-2">
    <label :for="modeID" class="block text-sm">{{ label }}</label>
    <select :id="modeID" class="input" :value="mode" @change="changeMode(($event.target as HTMLSelectElement).value)">
      <option v-if="inherit" value="inherit">{{ t('qqbot.workspace.inherit') }}</option>
      <option value="off">{{ zeroLabel || t('qqbot.simplified.quotaOff') }}</option>
      <option value="custom">{{ t('qqbot.simplified.customLimit') }}</option>
    </select>
    <input
      v-if="mode === 'custom'"
      class="input"
      type="number"
      :aria-label="label"
      :min="step"
      :max="max"
      :step="step"
      :value="modelValue"
      required
      @input="changeLimit($event)"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'

const props = withDefaults(defineProps<{
  modelValue: number | null | undefined
  label: string
  inherit?: boolean
  zeroLabel?: string
  defaultValue?: number
  max: number
  step?: number
}>(), { step: 1, defaultValue: 1 })
const emit = defineEmits<{ 'update:modelValue': [value: number | null] }>()
const { t } = useI18n()
const modeID = useId()
const previousLimit = ref<number>()
watch(() => props.modelValue, value => {
  if (value != null && value > 0) previousLimit.value = value
}, { immediate: true })
const mode = computed(() => props.modelValue == null && props.inherit ? 'inherit' : props.modelValue ? 'custom' : 'off')
function changeLimit(event: Event) {
  const input = event.target as HTMLInputElement
  if (input.validity.valid) emit('update:modelValue', input.valueAsNumber)
}
function changeMode(value: string) {
  if (value === 'inherit') emit('update:modelValue', null)
  else if (value === 'off') emit('update:modelValue', 0)
  else emit('update:modelValue', previousLimit.value ?? Math.min(props.max, Math.max(props.step, props.defaultValue)))
}
</script>
