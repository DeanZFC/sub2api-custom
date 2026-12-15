<template>
  <AppLayout>
    <div class="mx-auto min-w-0 max-w-4xl space-y-4">
      <header class="flex flex-wrap items-center justify-between gap-3">
        <div class="space-y-1">
          <h2 class="text-lg font-semibold">{{ t('qqbot.simple.setup') }}</h2>
          <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('qqbot.simple.setupHelp') }}</p>
        </div>
        <RouterLink to="/admin/qqbot/config" class="btn btn-secondary">{{ t('qqbot.simple.advanced') }}</RouterLink>
      </header>
      <ol ref="stepList" class="grid scroll-mt-20 grid-cols-2 gap-2 sm:grid-cols-4" :aria-label="t('qqbot.editor.step', { current: step + 1, total: steps.length })">
        <li
          v-for="(label, index) in steps" :key="label" :aria-current="step === index ? 'step' : undefined"
          class="flex items-center gap-2 rounded-xl border bg-white p-2 text-xs font-medium dark:bg-dark-900 sm:p-3 sm:text-sm"
          :class="step === index ? 'border-primary-400 text-primary-800 dark:text-primary-200' : 'text-gray-600 dark:border-dark-700 dark:text-gray-400'"
        >
          <span class="flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-xs tabular-nums" :class="step === index ? 'bg-primary-600 text-white' : step > index ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300' : 'bg-gray-100 dark:bg-dark-800'">
            <Icon v-if="step > index" name="check" size="xs" aria-hidden="true" /><template v-else>{{ index + 1 }}</template>
          </span>
          {{ t('qqbot.simple.' + label) }}
        </li>
      </ol>
      <p v-if="!form && busy" role="status" class="text-sm text-gray-500">{{ t('common.loading') }}</p>
      <p v-if="error" ref="errorBox" role="alert" tabindex="-1" class="rounded-lg bg-red-50 p-4 text-sm text-red-700 dark:bg-red-950/40 dark:text-red-300">{{ error }} <button type="button" :disabled="busy" class="underline" @click="reload">{{ t('qqbot.simple.reload') }}</button></p>
      <p v-if="notice" role="status" class="rounded-lg bg-green-50 p-3 text-sm text-green-800 dark:bg-green-950/40 dark:text-green-300">{{ notice }}</p>
      <p v-if="saved?.enabled" class="rounded-lg bg-amber-50 p-4 text-sm text-amber-800 dark:bg-amber-950/40 dark:text-amber-300">{{ t('qqbot.simple.liveHelp') }}</p>
      <p v-if="warning" role="alert" class="rounded-lg bg-amber-50 p-4 text-amber-800 dark:bg-amber-950/40 dark:text-amber-300">{{ warning }}</p>
      <form v-if="form" ref="formElement" class="scroll-mt-20 space-y-5" @submit.prevent="next">
        <fieldset :disabled="busy" class="min-w-0 space-y-4 text-sm">
          <section v-if="step === 0" class="card space-y-4 p-4 sm:p-6">
            <h2 class="text-lg font-semibold">{{ t('qqbot.simple.credentials') }}</h2>
            <div class="grid gap-4 sm:grid-cols-2">
              <label class="block space-y-1">App ID<input v-model.trim="form.app_id" class="input" required maxlength="128" data-testid="setup-app-id" /></label>
              <label class="block space-y-1">App Secret<input v-model="form.app_secret" type="password" autocomplete="new-password" class="input" :required="!form.app_secret_set || form.app_id !== saved?.app_id" :placeholder="t(form.app_secret_set ? 'qqbot.secretStored' : 'qqbot.secretEmpty')" data-testid="setup-secret" /></label>
            </div>
            <label class="flex items-center gap-2 text-sm"><input v-model="form.sandbox" type="checkbox" />{{ t('qqbot.sandbox') }}</label>
            <p class="text-sm text-gray-500">{{ t('qqbot.simple.callbackHelp') }}</p>
            <QQWebhook />
          </section>
          <section v-if="step === 1" class="card space-y-5 p-4 sm:p-6">
            <h2 class="text-lg font-semibold">{{ t('qqbot.simple.groupsAI') }}</h2>
            <QQGroupPicker v-model="form.allowed_groups" :groups="knownGroups" :policies="form.group_policies" :names="groupNames" :label="t('qqbot.allowedGroups')" />
            <p v-if="loadingNames" role="status" class="text-xs text-gray-500">{{ t('qqbot.workspace.groupNamesLoading') }}</p>
            <p v-if="nameStatus" role="status" class="text-sm text-amber-700">{{ t(`qqbot.workspace.groupNamesStatus.${nameStatus}`) }}</p>
            <details v-if="form.allowed_groups.length">
              <summary class="cursor-pointer text-sm">{{ t('qqbot.workspace.groupLabel') }}</summary>
              <label v-for="id in form.allowed_groups" :key="id" class="mt-2 block break-all text-sm">
                {{ groupCaption(id, form.group_policies?.find(p => p.group_id === id)?.label, groupNames[id]) }}
                <input class="input" maxlength="60" :value="form.group_policies?.find(p => p.group_id === id)?.label" @input="setGroupLabel(id, ($event.target as HTMLInputElement).value)" />
              </label>
            </details>
            <p class="text-sm text-gray-500">{{ t('qqbot.simple.discoverHelp') }}</p>
            <button type="button" class="btn btn-secondary" @click="refreshGroups().then(refreshNames)">{{ t('qqbot.simple.refreshGroups') }}</button>
            <details><summary class="cursor-pointer text-sm">{{ t('qqbot.simple.manualGroups') }}</summary><textarea v-model="manualGroups" :aria-label="t('qqbot.simple.manualGroups')" :placeholder="t('qqbot.groupsPlaceholder')" class="input mt-3" rows="3" /></details>
            <label class="flex items-center justify-between gap-2 rounded-xl bg-primary-50 p-3 font-medium dark:bg-primary-950/30"><input :checked="!form.chat_disabled" type="checkbox" @change="form.chat_disabled = !($event.target as HTMLInputElement).checked" />{{ t('qqbot.simple.chatCapability') }}</label>
            <QQBotSiteAISettings v-if="!form.chat_disabled" ref="siteAISettings" v-model="form" :saved="saved" v-model:quota="quota" v-model:regenerate="regenerateSiteKey" v-model:quota-before="quotaBefore" />
          </section>
          <section v-if="step === 2" class="card space-y-5 p-4 sm:p-6">
            <h2 class="text-lg font-semibold">{{ t('qqbot.simple.capabilities') }}</h2>
            <label class="flex items-center gap-2 font-medium"><input :checked="!form.chat_disabled" type="checkbox" @change="form.chat_disabled = !($event.target as HTMLInputElement).checked" />{{ t('qqbot.simple.chatCapability') }}</label>
            <label class="flex items-center gap-2"><input v-model="form.image_enabled" type="checkbox" />{{ t('qqbot.images') }}</label>
            <QQBotImageAISettings v-if="form.image_enabled" ref="imageAISettings" v-model="form" :saved="saved" />
            <label v-if="form.autonomous" class="flex items-center gap-2"><input v-model="autoChatEnabled" type="checkbox" :disabled="form.chat_disabled" />{{ t('qqbot.autonomous.title') }}</label>
            <p v-if="form.autonomous?.enabled" class="text-sm text-gray-500">{{ t('qqbot.autonomous.simpleHelp') }} <RouterLink to="/admin/qqbot/config?tab=autonomous" class="text-primary-600 underline">{{ t('qqbot.autonomous.workspaceTitle') }}</RouterLink></p>
            <label v-if="form.moderation" class="flex items-center gap-2"><input v-model="form.moderation.enabled" type="checkbox" />{{ t('qqbot.moderation.title') }}</label>
            <label v-if="form.moderation?.enabled" class="flex items-center gap-2 text-sm"><input v-model="form.moderation.inherit_groups" type="checkbox" />{{ t('qqbot.simple.inheritGroups') }}</label>
            <QQGroupPicker v-if="form.moderation?.enabled && !form.moderation.inherit_groups" v-model="form.moderation.groups" :groups="form.allowed_groups" :policies="form.group_policies" :names="groupNames" :label="t('qqbot.moderation.groups')" />
            <p class="text-sm text-gray-500">{{ t('qqbot.simple.permissions') }}</p>
            <details><summary class="cursor-pointer text-sm">{{ t('qqbot.simple.usageLimits') }}</summary><div class="mt-3 grid gap-3 sm:grid-cols-2"><QQQuotaInput v-for="item in limits" :key="item.key" :label="t('qqbot.' + item.label)" :model-value="form[item.key]" :max="100000" @update:model-value="form[item.key] = $event ?? 0" /></div></details>
            <p class="rounded-lg bg-gray-50 p-3 text-sm dark:bg-dark-800">{{ t('qqbot.simple.activitiesLater') }} <RouterLink to="/admin/qqbot/activities?tab=templates" class="text-primary-600 underline">{{ t('qqbot.simple.templates') }}</RouterLink></p>
            <p v-if="excludedConnections" class="text-xs text-amber-700 dark:text-amber-300" data-testid="setup-excluded">{{ t('qqbot.editor.disabledSetup') }}</p>
            <details v-if="saved && reviewConfig && (pendingSections.length || regenerateSiteKey)" class="border-t pt-3">
              <summary class="cursor-pointer font-medium">{{ t('qqbot.workspace.changes') }}</summary>
              <QQConfigChanges :before="saved" :after="reviewConfig" :sections="pendingSections" :regenerate="regenerateSiteKey" :quota="pendingQuota" />
            </details>
          </section>
          <section v-if="step === 3 && saved" class="space-y-4">
            <div class="card space-y-3 p-4 sm:p-5">
              <h2 class="text-base font-semibold">{{ t('qqbot.editor.review') }}</h2>
              <dl class="grid gap-3 sm:grid-cols-3">
                <div><dt class="text-xs text-gray-500">{{ t('qqbot.allowedGroups') }}</dt><dd class="mt-1 font-medium">{{ saved.allowed_groups.length }}</dd></div>
                <div><dt class="text-xs text-gray-500">{{ t('qqbot.chatModel') }}</dt><dd class="mt-1 break-all font-medium">{{ saved.chat_disabled ? t('common.disabled') : saved.chat_model || '—' }}</dd></div>
                <div><dt class="text-xs text-gray-500">{{ t('qqbot.imageModel') }}</dt><dd class="mt-1 break-all font-medium">{{ saved.image_enabled ? saved.image_model || '—' : t('common.disabled') }}</dd></div>
              </dl>
              <p v-if="!saved.enabled" class="text-xs text-gray-500">{{ t('qqbot.editor.setupRemaining') }}</p>
            </div>
            <QQBotDiagnostics :key="diagnosticRevision" @ready="setReadiness" @busy="probing = $event" />
            <label class="flex items-start gap-2 text-sm"><input v-model="reviewed" type="checkbox" :disabled="probing || !ready" class="mt-1" />{{ t('qqbot.simple.reviewWarnings') }}</label>
            <button v-if="!saved?.enabled" type="button" class="btn btn-primary" :disabled="!ready || probing || !reviewed" data-testid="setup-enable" @click="enable">{{ t('qqbot.simple.enable') }}</button>
            <RouterLink v-else to="/admin/qqbot/overview" class="btn btn-primary">{{ t('qqbot.workspace.overview') }}</RouterLink>
          </section>
          <footer class="flex flex-wrap items-center justify-between gap-2" :class="step < 3 ? 'sticky bottom-[calc(var(--console-bottom-offset,0px)+0.625rem)] z-10 rounded-2xl border bg-white p-3 shadow-lg dark:bg-dark-900' : ''">
            <button v-if="step > 0" type="button" class="btn btn-secondary" data-testid="setup-back" :disabled="probing" @click="back">{{ t('qqbot.simple.back') }}</button>
            <span v-else class="text-xs text-gray-500">{{ t('qqbot.editor.step', { current: step + 1, total: steps.length }) }}</span>
            <button v-if="step < 3" type="submit" class="btn btn-primary" data-testid="setup-next">{{ t(busy ? 'common.saving' : step === 0 ? 'qqbot.simple.saveCredentials' : step === 2 ? 'qqbot.simple.saveCheck' : 'qqbot.simple.next') }}</button>
          </footer>
        </fieldset>
      </form>
    </div>
  </AppLayout>
</template>
<script setup lang="ts">
import { useQQIdentityLabels } from '@/composables/useQQIdentityLabels'
import { computed, nextTick, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { requestConfirmation } from '@/composables/useDialogRequest'
import AppLayout from '@/components/layout/AppLayout.vue'
import QQGroupPicker from '@/components/admin/qqbot/QQGroupPicker.vue'
import QQBotSiteAISettings from '@/components/admin/qqbot/QQBotSiteAISettings.vue'
import QQBotImageAISettings from '@/components/admin/qqbot/QQBotImageAISettings.vue'
import QQQuotaInput from '@/components/admin/qqbot/QQQuotaInput.vue'
import QQBotDiagnostics from '@/components/admin/qqbot/QQBotDiagnostics.vue'
import { enableAutonomousChat } from '@/components/admin/qqbot/autonomousDefaults'
import { useQQGroupNames } from '@/composables/useQQGroupNames'
import QQConfigChanges from '@/components/admin/qqbot/QQConfigChanges.vue'
import QQWebhook from '@/components/admin/qqbot/QQWebhook.vue'
import Icon from '@/components/icons/Icon.vue'
import { useQQDirtyGuard } from '@/components/admin/qqbot/useQQDraft'
import { cloneConfig, defaultGroupPolicy, configSections, usesLegacySiteImageKey, pickSection, type ConfigSection } from '@/components/admin/qqbot/configSections'
import { qqbotAPI, defaultAutonomousConfig, defaultModerationConfig, type QQBotConfig } from '@/api/qqbot'
const { groupCaption } = useQQIdentityLabels()
const { t } = useI18n()
const form = ref<QQBotConfig>(), saved = ref<QQBotConfig>(), formElement = ref<HTMLFormElement>()
const siteAISettings = ref<InstanceType<typeof QQBotSiteAISettings>>()
const imageAISettings = ref<InstanceType<typeof QQBotImageAISettings>>()
const autoChatEnabled = computed({
 get: () => form.value?.autonomous?.enabled ?? false,
 set: enabled => {
  if (!form.value?.autonomous) return
  form.value.autonomous = enabled ? enableAutonomousChat(form.value.autonomous) : { ...form.value.autonomous, enabled: false }
 }
})
const quotaBefore = ref<number>()
const budgetChanged = computed(() => quotaBefore.value !== undefined && quotaBefore.value !== quota.value && !regenerateSiteKey.value)
const regenerateSiteKey = ref(false)
const step = ref(0), quota = ref(0), busy = ref(false), probing = ref(false), ready = ref(false), reviewed = ref(false), diagnosticRevision = ref(0)
const error = ref(''), notice = ref(''), warning = ref(''), discovered = ref<string[]>([])
const errorBox = ref<HTMLElement>()
const stepList = ref<HTMLOListElement>()
const sectionKeys = Object.keys(configSections) as ConfigSection[]
function changedSections(draft?: QQBotConfig, baseline = saved.value) {
  if (!draft || !baseline) return []
  return sectionKeys.filter(section => configSections[section].some(key =>
    JSON.stringify(draft[key]) !== JSON.stringify(baseline[key])))
}
// A disabled feature hides its connection fields. Keep the draft available
// until the review step, but never provision a key from the hidden inputs.
const reviewConfig = computed(() => {
  const draft = form.value, baseline = saved.value
  if (!draft || !baseline) return
  const reviewed = { ...draft }
  if (draft.chat_disabled) {
    Object.assign(reviewed, pickSection(baseline, 'chat'), { chat_disabled: true })
    if (!reviewed.ai_connection && !reviewed.site_api_key_id) reviewed.ai_connection = 'external'
  }
  if (!draft.image_enabled) Object.assign(reviewed, pickSection(baseline, 'images'), { image_enabled: false })
  return reviewed
})
const excludedConnections = computed(() => changedSections(form.value, reviewConfig.value).some(section => section === 'chat' || section === 'images'))
const pendingSections = computed(() => {
  const sections = changedSections(reviewConfig.value)
  if (budgetChanged.value && !form.value?.chat_disabled && !sections.includes('chat')) sections.push('chat')
  return sections
})
const pendingQuota = computed(() => {
  if (form.value?.ai_connection !== 'site' || form.value.chat_disabled) return undefined
  if (budgetChanged.value || regenerateSiteKey.value || !form.value.site_api_key_id || form.value.site_group_id !== saved.value?.site_group_id) return quota.value
  return undefined
})
const dirty = computed(() => budgetChanged.value || regenerateSiteKey.value || !!changedSections(form.value).length)
useQQDirtyGuard(dirty)
watch(error, async message => {
  if (message) { await nextTick(); errorBox.value?.focus() }
})
function setReadiness(value: boolean) {
  ready.value = value
  if (!value) reviewed.value = false
}
function back() {
  if (busy.value || probing.value || step.value <= 0) return
  step.value--
  ready.value = reviewed.value = false
  notice.value = error.value = ''
}
watch(step, async () => {
  await nextTick()
  if (!error.value) stepList.value?.scrollIntoView?.({ block: 'start' })
})
const steps = ['credentials', 'groupsAI', 'capabilities', 'verify']
const limits = [{ key: 'daily_chat_limit', label: 'dailyChat' }, { key: 'total_daily_chat_limit', label: 'totalChat' }, { key: 'daily_image_limit', label: 'dailyImage' }, { key: 'total_daily_image_limit', label: 'totalImage' }] as const
const knownGroups = computed(() => [...new Set([...(form.value?.allowed_groups || []), ...discovered.value])])
const { names: groupNames, status: nameStatus, loading: loadingNames, refresh: refreshNames } = useQQGroupNames(() => {
  const c = saved.value
  if (step.value === 0 || !c || form.value?.app_id !== c.app_id || form.value.sandbox !== c.sandbox) return null
  return { appID: c.app_id, sandbox: c.sandbox, revision: c.section_versions?.connection || '', groups: [...new Set([...c.allowed_groups, ...discovered.value])] }
})
function setGroupLabel(id: string, label: string) {
  if (!form.value) return
  const policies = form.value.group_policies ??= []
  const policy = policies.find(p => p.group_id === id)
  if (policy) policy.label = label
  else if (label.trim()) policies.push({ ...defaultGroupPolicy(id), label })
}
const manualGroups = computed({ get: () => form.value?.allowed_groups.join('\n') || '', set: value => { if (form.value) form.value.allowed_groups = [...new Set(value.split(/[\s,，]+/).filter(Boolean))] } })
let alive = true, groupsRequest = 0
function normalize(c: QQBotConfig): QQBotConfig {
  return {
    ...c,
    chat_disabled: c.chat_disabled ?? false,
    autonomous: { ...defaultAutonomousConfig(), ...c.autonomous },
    moderation: { ...defaultModerationConfig(), ...c.moderation }
  }
}
async function reload() {
  if (busy.value || probing.value) return
  if (dirty.value && !await requestConfirmation(t('qqbot.workspace.leaveConfirm'), { danger: true })) return
  if (!alive || busy.value || probing.value) return
  busy.value = true
  error.value = ''
  try {
    const c = normalize(await qqbotAPI.config())
    if (!alive) return
    saved.value = cloneConfig(c)
    form.value = cloneConfig(c)
    regenerateSiteKey.value = false
    quotaBefore.value = undefined
    quota.value = 0
    warning.value = notice.value = ''
    if (!c.app_id) {
      form.value.ai_connection = 'site'
      form.value.autonomous!.inherit_groups = true
      form.value.moderation!.inherit_groups = true
    }
    setReadiness(false)
    step.value = 0
    discovered.value = []
    await refreshGroups()
  } catch (e) {
    if (alive) error.value = (e as Error).message || t('common.error')
  } finally {
    if (alive) busy.value = false
  }
}
async function refreshGroups() {
  const identity = saved.value
  const request = ++groupsRequest
  const current = () => alive && identity === saved.value && request === groupsRequest
  error.value = ''
  try {
    const runtime = await qqbotAPI.runtime()
    if (current()) discovered.value = runtime.groups.map(g => g.id)
  } catch (e) {
    if (current()) error.value = (e as Error).message || t('common.error')
  }
}
async function saveSections(sections: ConfigSection[]) {
  const pending = cloneConfig(step.value === 2 ? reviewConfig.value! : form.value!)
  if (sections.includes('groups') && pending.group_policies) pending.group_policies = pending.group_policies.filter(p => pending.allowed_groups.includes(p.group_id))
  const previous = cloneConfig(saved.value!)
  const unsaved = changedSections(pending, previous).filter(section => !sections.includes(section))
  const submission = cloneConfig(previous)
  for (const section of sections) Object.assign(submission, pickSection(pending, section))
  const savingChat = sections.includes('chat') && !pending.chat_disabled && pending.ai_connection === 'site'
  const result = normalize(await qqbotAPI.saveSetup({
    config: submission, sections, versions: previous.section_versions || {},
    site_quota: savingChat ? quota.value : 0,
    regenerate_site_key: savingChat && regenerateSiteKey.value,
    ...(savingChat && budgetChanged.value ? { expected_site_quota: quotaBefore.value } : {})
  }))
  if (!alive) return
  warning.value = result.setup_warning || ''
  if (sections.includes('chat')) { regenerateSiteKey.value = false; quotaBefore.value = undefined }
  if (previous.app_id !== result.app_id || previous.sandbox !== result.sandbox) discovered.value = []
  saved.value = cloneConfig(result)
  form.value = cloneConfig(result)
  for (const section of unsaved) {
    Object.assign(form.value, pickSection(pending, section))
    if (previous.app_id === result.app_id && saved.value.section_versions) saved.value.section_versions[section] = previous.section_versions?.[section] || ''
  }
}
async function next() {
  if (busy.value || step.value === 3 || !form.value || !formElement.value?.reportValidity()) return
  if (step.value === 1 && siteAISettings.value && !siteAISettings.value.validate()) return
  if (step.value === 2 && imageAISettings.value && !imageAISettings.value.validate()) return
  error.value = ''; notice.value = ''; busy.value = true
  try {
    if (step.value === 0) {
      await saveSections(['connection'])
      if (!alive) return
      await refreshGroups()
      notice.value = t('qqbot.simple.credentialsSaved')
    }
    if (step.value === 1 && !form.value.allowed_groups.length) throw new Error(t('qqbot.simple.selectGroups'))
    if (step.value === 2) {
      if (!form.value.chat_disabled && (!form.value.chat_model.trim() || (form.value.ai_connection === 'site' && !form.value.site_group_id))) {
        step.value = 1
        throw new Error(t('qqbot.editor.chatMissing'))
      }
      const sections = [...pendingSections.value]
      if (regenerateSiteKey.value && !sections.includes('chat')) sections.push('chat')
      if (form.value.image_enabled && usesLegacySiteImageKey(form.value) && !sections.includes('images')) sections.push('images')
      if (sections.length) await saveSections(sections)
      else form.value = cloneConfig(saved.value!)
      setReadiness(false)
      diagnosticRevision.value++
      notice.value = t('qqbot.simple.savedCheck')
    }
    if (alive) step.value++
  } catch (e) { if (alive) error.value = (e as Error).message } finally { if (alive) busy.value = false }
}
async function enable() {
  if (!ready.value || !reviewed.value || probing.value || busy.value || !form.value) return
  busy.value = true; error.value = ''
  try { form.value.enabled = true; await saveSections(['connection']); notice.value = t('qqbot.simple.enabled') }
  catch (e) { form.value.enabled = saved.value?.enabled || false; error.value = (e as Error).message; ready.value = false; diagnosticRevision.value++ }
  finally { busy.value = false }
}
watch(() => form.value?.chat_disabled, (disabled, previous) => {
  if (disabled && previous === false && form.value?.autonomous) {
    form.value.autonomous.enabled = false
    regenerateSiteKey.value = false
    quotaBefore.value = undefined
  }
})
onMounted(reload)
onBeforeUnmount(() => { alive = false })
</script>
