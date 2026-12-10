<template>
  <TagRateEditor :choices="choices" :disabled="disabled" :save-rate="saveRate" :confirm-discard="confirmDiscard"
    :search-label="t('keys.searchGroup')" :empty-message="t('admin.userTags.tagRateEmpty')"
    @dirty="emit('dirty', $event)" @pending="emit('pending', $event)"
    @saved="(groupId, rate) => emit('saved', tag.id, groupId, rate)" />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { setTagRate, type UserTagConfig } from '@/api/admin/userTags'
import type { AdminGroup } from '@/types'
import TagRateEditor from './TagRateEditor.vue'

const props = defineProps<{
  tag: UserTagConfig
  groups: AdminGroup[]
  disabled: boolean
  confirmDiscard: () => Promise<boolean> | boolean
}>()
const emit = defineEmits<{
  dirty: [dirty: boolean]
  pending: [busy: boolean]
  saved: [tagId: number, groupId: number, rate: number | null]
}>()
const { t } = useI18n()
const choices = computed(() => props.groups.map(group => ({
  value: group.id, label: group.name, defaultRate: group.rate_multiplier, rate: props.tag.rates[group.id],
})))
function saveRate(groupId: number, rate: number | null) {
  return setTagRate(props.tag.id, groupId, rate)
}
</script>
