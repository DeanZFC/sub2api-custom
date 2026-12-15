<template>
  <section class="card space-y-4 p-4 sm:p-5" :aria-label="t('qqbot.simple.diagnostics')" :aria-busy="busy">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-lg font-semibold">{{ t('qqbot.simple.diagnostics') }}</h2>
      <button type="button" class="btn btn-secondary px-3 py-2 text-sm" :disabled="busy" @click="load">
        <Icon name="refresh" size="sm" :class="{ 'animate-spin': busy && !running }" aria-hidden="true" />
        {{ t(error ? 'common.retry' : 'common.refresh') }}
      </button>
    </div>
    <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('qqbot.simple.checksHelp') }}</p>
    <p v-if="error" role="alert" class="rounded-lg bg-red-50 p-3 text-sm text-red-700 dark:bg-red-950/40 dark:text-red-300">{{ error }}</p>
    <p v-if="busy" role="status" class="text-sm text-primary-700 dark:text-primary-300">{{ running ? t('qqbot.simple.probing', { name: probeLabel(running) }) : t('common.loading') }}</p>
    <template v-if="readiness">
      <div class="flex flex-wrap items-center gap-2 text-sm" role="status" data-testid="qq-check-summary">
        <span class="font-medium" :class="readiness.ready ? 'text-emerald-700 dark:text-emerald-300' : 'text-amber-800 dark:text-amber-300'">{{ t(readiness.ready ? 'qqbot.editor.checksReady' : 'qqbot.editor.checksRemaining') }}</span>
        <span v-for="item in totals" :key="item.status" class="rounded-md px-2 py-1 text-xs tabular-nums" :class="styles[item.status]">{{ t('qqbot.simple.status.' + item.status) }} · {{ item.count }}</span>
      </div>
      <ul class="divide-y border-t dark:divide-dark-700 dark:border-dark-700">
        <li v-for="check in checks" :key="check.code" class="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-x-3 gap-y-1 py-3 text-sm sm:grid-cols-[auto_minmax(0,1fr)_auto]">
          <span class="rounded-md px-2 py-1 text-xs" :class="styles[check.status]">{{ t('qqbot.simple.status.' + check.status) }}</span>
          <span class="pt-0.5 leading-5 [overflow-wrap:anywhere]">{{ check.message }}</span>
          <button v-if="check.code.startsWith('probe_')" type="button" class="col-start-2 justify-self-start py-1 text-xs text-primary-700 underline dark:text-primary-300 sm:col-start-3" :disabled="busy" @click="run([check.code.slice(6)])">
            {{ t('qqbot.simple.testAgain') }} · {{ probeLabel(check.code.slice(6)) }}
          </button>
          <RouterLink v-else-if="check.action" :to="check.action" class="col-start-2 justify-self-start py-1 text-xs text-primary-700 underline dark:text-primary-300 sm:col-start-3">{{ t('qqbot.simple.inspect') }}</RouterLink>
        </li>
      </ul>
      <div v-if="pending.length" class="space-y-3 rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
        <p class="text-xs leading-5 text-gray-600 dark:text-gray-300">{{ t('qqbot.simple.testCost') }}</p>
        <button type="button" class="btn btn-primary" :disabled="busy" @click="run(pending)">{{ t('qqbot.simple.runChecks') }}</button>
      </div>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { requestConfirmation } from '@/composables/useDialogRequest'
import { qqbotAPI, type QQSetupCheck, type QQSetupReadiness } from '@/api/qqbot'

const emit = defineEmits<{ ready: [value: boolean]; busy: [value: boolean] }>()
const { t, te, locale } = useI18n()
const readiness = ref<QQSetupReadiness>(), busy = ref(false), running = ref(''), error = ref('')
const priority: QQSetupCheck['status'][] = ['blocked', 'pending', 'warning', 'ready']
const styles = {
  ready: 'bg-emerald-50 text-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300',
  blocked: 'bg-red-50 text-red-800 dark:bg-red-950/50 dark:text-red-300',
  pending: 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-gray-200',
  warning: 'bg-amber-50 text-amber-800 dark:bg-amber-950/50 dark:text-amber-300'
}
const checks = computed(() => [...(readiness.value?.checks || [])].sort((a, b) => priority.indexOf(a.status) - priority.indexOf(b.status)))
const totals = computed(() => priority.map(status => ({ status, count: checks.value.filter(c => c.status === status).length })).filter(item => item.count))
// Present blocking items first while keeping the server's test order (QQ before model calls).
const pending = computed(() => readiness.value?.checks.filter(c => c.code.startsWith('probe_') && c.status !== 'ready').map(c => c.code.slice(6)) || [])
let alive = true
function probeLabel(kind: string) {
  const key = 'qqbot.simple.probes.' + kind
  return te(key) ? t(key) : kind
}
async function refresh() {
  const result = await qqbotAPI.setupChecks()
  if (alive) readiness.value = result
  return result
}
async function execute(task: () => Promise<void>) {
  busy.value = true
  error.value = ''
  emit('busy', true)
  emit('ready', false)
  try {
    await task()
    if (alive) emit('ready', !!readiness.value?.ready)
  } catch (e) {
    if (alive) {
      readiness.value = undefined
      error.value = (e as Error).message || t('common.error')
    }
  } finally {
    if (alive) {
      running.value = ''
      busy.value = false
      emit('busy', false)
    }
  }
}
async function load() {
  if (busy.value) return
  await execute(async () => { await refresh() })
}
async function run(kinds: string[]) {
  const snapshot = readiness.value
  if (busy.value || !snapshot || !kinds.length) return
  const names = kinds.map(probeLabel).join(locale.value.startsWith('zh') ? '、' : ', ')
  const confirmed = await requestConfirmation(t('qqbot.simple.probeConfirm', { names }))
  if (!confirmed || !alive || busy.value || snapshot !== readiness.value) return
  await execute(async () => {
    for (const kind of kinds) {
      if (!alive) return
      running.value = kind
      const result = await qqbotAPI.setupProbe(kind)
      if (!alive) return
      const latest = await refresh()
      if (latest.version !== snapshot.version) throw new Error(t('qqbot.editor.checksChanged'))
      if (result.status !== 'ready') break
    }
  })
}
onMounted(load)
onBeforeUnmount(() => { alive = false })
defineExpose({ reload: load })
</script>
