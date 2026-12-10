<template>
  <section class="space-y-3 rounded-lg border border-gray-200 p-3 dark:border-dark-600">
    <h4 class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('admin.userTags.groupRateTags') }}</h4>
    <div v-if="loading" role="status" class="text-sm text-gray-500">{{ t('common.loading') }}</div>
    <div v-else-if="loadError" role="alert" class="space-x-2 text-sm">
      <span>{{ loadError }}</span>
      <button type="button" class="btn btn-secondary btn-sm" @click="load">{{ t('common.retry') }}</button>
    </div>
    <TagRateEditor v-else :choices="choices" :disabled="disabled" :save-rate="saveRate" :confirm-discard="confirmDiscard"
      :search-label="t('admin.userTags.groupRateSearch')" :empty-message="t('admin.userTags.groupRateEmpty')"
      @dirty="emit('dirty', $event)" @pending="emit('pending', $event)" @saved="rateSaved" />
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import TagRateEditor from '@/components/admin/user/TagRateEditor.vue'
import { listTags, setTagRate, type UserTagConfig } from '@/api/admin/userTags'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{
  groupId: number
  defaultRate: number
  disabled: boolean
  confirmDiscard: () => Promise<boolean>
}>()
const emit = defineEmits<{ dirty: [dirty: boolean]; pending: [busy: boolean] }>()
const { t } = useI18n()
const tags = ref<UserTagConfig[]>([])
const loading = ref(true)
const loadError = ref('')
let active = true
const choices = computed(() => tags.value.map(tag => ({
  value: tag.id, label: tag.name, color: tag.color, rate: tag.rates[props.groupId], defaultRate: props.defaultRate,
})))

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const items = await listTags()
    if (active) tags.value = items
  } catch (error) {
    if (active) loadError.value = extractApiErrorMessage(error, t('admin.userTags.failed'))
  } finally {
    if (active) loading.value = false
  }
}

function saveRate(tagId: number, rate: number | null) {
  return setTagRate(tagId, props.groupId, rate)
}
function rateSaved(tagId: number, rate: number | null) {
  const tag = tags.value.find(tag => tag.id === tagId)
  if (!tag) return
  if (rate === null) delete tag.rates[props.groupId]
  else tag.rates[props.groupId] = rate
}

onMounted(load)
onUnmounted(() => { active = false })
</script>
