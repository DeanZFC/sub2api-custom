<template>
  <div>
    <div class="mb-1 flex items-center justify-between gap-2">
      <span class="input-label mb-0">{{ t('admin.accounts.channelTag.label') }}</span>
      <button v-if="!inherited" type="button" class="text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
        :disabled="disabled" @click="creating = true">
        + {{ t('admin.accounts.channelTag.create') }}
      </button>
    </div>
    <Select :model-value="modelValue" :aria-label="t('admin.accounts.channelTag.label')" searchable
      :options="options" :disabled="disabled || inherited" :placeholder="t('admin.accounts.channelTag.select')"
      @update:model-value="value => emit('update:modelValue', Number(value))">
      <template #option="{ option }">
        <span class="h-2.5 w-2.5 shrink-0 rounded-full" :style="{ backgroundColor: String(option.color) }"></span>
        <span class="truncate">{{ option.label }}</span>
      </template>
    </Select>
    <p v-if="inherited" class="input-hint">{{ t('admin.accounts.channelTag.inherited') }}</p>
    <ChannelTagEditor v-if="creating" :tags="tags" @saved="created" @close="creating = false" />
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import type { ChannelTag } from '@/api/admin/channelTags'
import ChannelTagEditor from './ChannelTagEditor.vue'

const props = defineProps<{
  tags: ChannelTag[]
  modelValue: number
  required?: boolean
  disabled?: boolean
  inherited?: boolean
}>()
const emit = defineEmits<{ 'update:modelValue': [value: number]; created: [tag: ChannelTag] }>()
const { t } = useI18n()
const creating = ref(false)
const options = computed(() => [
  ...(props.required ? [] : [{ value: 0, label: t('admin.accounts.channelTag.untagged'), color: '#94a3b8' }]),
  ...props.tags.filter(tag => !tag.archived).map(tag => ({ value: tag.id, label: tag.name, color: tag.color }))
])

function created(tag: ChannelTag) {
  emit('created', tag)
  emit('update:modelValue', tag.id)
}
</script>
