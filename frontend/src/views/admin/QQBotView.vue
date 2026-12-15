<template>
  <AppLayout>
    <div class="qq-settings mx-auto min-w-0 max-w-[1440px] space-y-3 md:space-y-4">
      <QQSettingsStatus
        v-if="baseline" :saved="baseline" :runtime="runtime" :key-status="keyStatus"
        :group-mode="groupMode" :busy="busy" :refreshing="refreshingRuntime"
        @select="selectTab" @refresh="refreshStatus"
      />
      <div v-if="!form" class="card p-6 text-center text-sm">
        <div v-if="error" role="alert" class="space-y-3">
          <p class="text-red-700 dark:text-red-300">{{ error }}</p>
          <button type="button" class="btn btn-secondary" :disabled="busy" @click="loadConfig">{{ t('common.retry') }}</button>
        </div>
        <p v-else role="status" class="text-gray-500">{{ t('common.loading') }}</p>
      </div>
      <form v-if="form && baseline" ref="settingsForm" novalidate @keydown.enter="preventImplicitSave" @submit.prevent="save">
        <fieldset :disabled="busy" class="grid min-w-0 items-start gap-3 md:grid-cols-[minmax(12.5rem,22%)_minmax(0,1fr)] xl:gap-5">
          <QQSettingsNav
            class="qq-nav" :active="activeTab" :group-mode="groupMode" :dirty="dirtyTabs"
            @select="returnToTab"
          />
          <div class="min-w-0 space-y-3 text-sm md:space-y-4">
            <div v-if="views.length" class="flex flex-wrap gap-1 rounded-xl border bg-white p-1 dark:bg-dark-900" role="group" :aria-label="t(tabLabel(activeTab))">
              <button
                v-for="view in views" :key="view" type="button" class="min-h-10 min-w-0 flex-auto rounded-lg px-2 py-2 text-xs font-medium transition-colors sm:flex-1 lg:text-sm"
                :data-testid="'qq-view-' + view" :aria-pressed="activeView === view"
                :class="activeView === view ? 'bg-primary-50 text-primary-700 dark:bg-primary-900/40 dark:text-primary-300' : 'text-gray-600 hover:bg-gray-50 dark:text-gray-300 dark:hover:bg-dark-800'"
                @click="selectTab(activeTab, view)"
              >
                {{ t('qqbot.editor.views.' + view) }}
              </button>
            </div>
            <div v-if="error" ref="errorBox" role="alert" tabindex="-1" class="flex items-start justify-between gap-2 rounded-xl bg-red-50 p-3 text-red-700 dark:bg-red-950/40 dark:text-red-300">
              <span class="[overflow-wrap:anywhere]">{{ error }}</span>
              <button type="button" :aria-label="t('common.close')" @click="error = ''"><Icon name="x" size="sm" /></button>
            </div>
            <p v-if="notice && !showActions" role="status" class="rounded-lg bg-emerald-50 p-3 text-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-300">{{ notice }}</p>
            <section v-show="activeTab === groupListTab" :id="'qqbot-settings-panel-' + groupListTab" role="tabpanel" :aria-labelledby="'qqbot-settings-tab-' + groupListTab" class="card space-y-4 p-4 sm:p-5">
              <div class="flex flex-wrap items-center justify-between gap-3">
                <h2 class="text-lg font-semibold">{{ t(tabLabel(groupListTab)) }}</h2>
                <label v-if="!groupMode" class="flex items-center gap-2 font-medium"><input v-model="form.enabled" type="checkbox" role="switch" />{{ t('qqbot.editor.enableBot') }}</label>
                <RouterLink v-else to="/admin/qqbot/config?tab=autonomous" class="text-xs text-primary-700 dark:text-primary-300">{{ t('qqbot.autonomous.title') }} →</RouterLink>
              </div>
              <template v-if="!groupMode">
                <p v-if="runtime && !runtime.encryption_ready" class="text-sm text-amber-700 dark:text-amber-300">{{ t('qqbot.encryptionRequired') }}</p>
                <div class="grid gap-4 sm:grid-cols-2">
                  <label class="block space-y-1">AppID<input v-model.trim="form.app_id" class="input" autocomplete="off" maxlength="128" :required="form.enabled" /></label>
                  <div class="space-y-2">
                    <label class="block space-y-1">AppSecret
                      <input v-model="form.app_secret" type="password" class="input" autocomplete="new-password" :disabled="form.clear_app_secret" :placeholder="secretHint(form.app_secret_set)" :required="form.enabled && (!form.app_secret_set || form.app_id !== baseline.app_id)" />
                    </label>
                    <label v-if="form.app_secret_set" class="flex items-center gap-2 text-xs"><input v-model="form.clear_app_secret" type="checkbox" :disabled="!!form.app_secret" />{{ t('qqbot.clearSecret') }}</label>
                  </div>
                </div>
                <label class="flex items-center gap-2"><input v-model="form.sandbox" type="checkbox" />{{ t('qqbot.sandbox') }}</label>
                <QQWebhook />
                <div class="flex justify-end">
                  <RouterLink to="/admin/qqbot/groups" class="text-xs font-medium text-primary-700 dark:text-primary-300">{{ t('qqbot.editor.groupRules') }} →</RouterLink>
                </div>
              </template>
              <QQGroupPicker v-model="selectedGroups" :groups="knownGroups" :policies="groupPolicies" :names="groupNames" :label="t('qqbot.allowedGroups')" />
              <details><summary class="cursor-pointer text-sm">{{ t('qqbot.workspace.manualGroups') }}</summary><textarea v-model="groupsText" :placeholder="t('qqbot.groupsPlaceholder')" rows="3" class="input mt-2 font-mono" :aria-label="t('qqbot.allowedGroups')" /></details>
              <p v-if="!knownGroups.length" class="text-sm text-gray-500">{{ t('qqbot.groupsHelp') }}</p>
              <p v-if="groupNamesLoading" role="status" class="text-sm text-gray-500">{{ t('qqbot.workspace.groupNamesLoading') }}</p>
              <p v-if="groupNamesStatus" role="status" class="text-sm text-amber-700 dark:text-amber-300">{{ t(`qqbot.workspace.groupNamesStatus.${groupNamesStatus}`) }}</p>
              <template v-if="groupMode">
                <p class="text-xs text-gray-500">{{ t('qqbot.workspace.groupNamesHelp') }}</p>
                <QQGroupPolicies ref="policiesSettings" v-model="groupPolicies" :groups="allowedGroups" :names="groupNames" :config="currentDraft!" :saved="baseline" :active="activeTab === 'groups'" />
              </template>
              <div v-if="groupMode && discoveredGroups.length" class="space-y-2">
                <p class="text-sm font-medium">{{ t('qqbot.discoveredGroups') }}</p>
                <p class="text-xs text-gray-500">{{ t('qqbot.discoveredGroupsHelp') }}</p>
                <div v-for="group in discoveredGroups" :key="group.id" class="flex flex-wrap items-center justify-between gap-2 rounded-lg border p-2 dark:border-dark-700">
                  <div class="min-w-0 break-all"><QQGroupIdentity :id="group.id" :label="groupLabels[group.id]" /></div>
                  <div class="flex shrink-0 gap-2">
                    <button type="button" class="btn btn-secondary text-xs" :disabled="allowedGroups.includes(group.id)" @click="addGroup(group.id)">{{ t('common.add') }}</button>
                    <button type="button" class="btn btn-secondary text-xs" :disabled="busy || refreshingRuntime" :aria-label="t('qqbot.deleteDiscoveredGroup', { id: groupCaption(group.id, groupLabels[group.id]) })" @click="deleteDiscoveredGroup(group.id)">{{ t('common.delete') }}</button>
                  </div>
                </div>
              </div>
            </section>
            <section v-if="groupMode" v-show="activeTab === 'pets'" id="qqbot-settings-panel-pets" role="tabpanel" aria-labelledby="qqbot-settings-tab-pets">
              <KeepAlive v-if="baseline" :key="JSON.stringify([baseline.app_id, baseline.sandbox])">
                <QQGroupPetSettings v-if="activeTab === 'pets'"
                  :config="baseline" :names="groupNames" @set-interaction="savePetInteraction" @manage-groups="selectTab('groups')" />
              </KeepAlive>
            </section>
            <section v-if="groupMode" v-show="activeTab === 'moderation'" id="qqbot-settings-panel-moderation" role="tabpanel" aria-labelledby="qqbot-settings-tab-moderation">
              <QQBotModerationSettings v-if="visited.has('moderation')" v-model="moderation" :app-id="form.app_id" :group-labels="groupLabels" :groups="allowedGroups" :runtime="form.app_id === savedAppId ? runtime : null" :disabled="busy" />
            </section>
            <template v-if="!groupMode">
              <section v-show="activeTab === 'notifications'" id="qqbot-settings-panel-notifications" role="tabpanel" aria-labelledby="qqbot-settings-tab-notifications">
                <QQBotNotificationSettings
                  v-if="visited.has('notifications')" v-model="form" v-model:price="priceNotifications" v-model:health="healthNotifications"
                  :view="activeView" :baseline="baseline" :group-names="groupNames" :group-labels="groupLabels"
                  :group-policies="groupPolicies" :allowed-groups="allowedGroups" :runtime="runtime" :busy="busy" @refresh="refreshRuntime"
                />
              </section>
              <section v-show="activeTab === 'commands'" id="qqbot-settings-panel-commands" role="tabpanel" aria-labelledby="qqbot-settings-tab-commands" class="card space-y-4 p-4 sm:p-5" :aria-label="t('qqbot.customCommands')">
                <div class="flex flex-wrap items-center justify-between gap-3">
                  <h2 class="text-lg font-semibold">{{ t('qqbot.customCommands') }}</h2>
                  <button type="button" class="btn btn-secondary" data-testid="qq-add-command" :disabled="busy || form.custom_commands.length >= 20" @click="addCustomCommand">{{ t('qqbot.addCustomCommand') }}</button>
                </div>
                <p class="text-sm text-gray-500">{{ t('qqbot.customCommandsHelp') }}</p>
                <p v-if="!form.custom_commands.length" class="text-sm text-gray-500">{{ t('qqbot.noCustomCommands') }}</p>
                <fieldset v-for="(custom, index) in form.custom_commands" :key="index" :disabled="busy" class="space-y-3 rounded-lg border p-4 dark:border-dark-700">
                  <legend class="px-1 text-sm font-medium">{{ t('qqbot.customCommandEntry', { index: index + 1 }) }}</legend>
                  <div class="flex flex-wrap items-center justify-between gap-3">
                    <label class="flex items-center gap-2"><input v-model="custom.enabled" type="checkbox" />{{ t('common.enabled') }}</label>
                    <button type="button" class="btn btn-secondary text-sm" @click="form.custom_commands.splice(index, 1)">{{ t('common.delete') }}</button>
                  </div>
                  <label class="block space-y-1">
                    {{ t('qqbot.customCommandName') }}
                    <input v-model.trim="custom.command" v-validity="commandError(index)" class="input font-mono" placeholder="a" required maxlength="33" :aria-invalid="!!commandError(index)" />
                    <span v-if="commandError(index)" class="block text-xs text-red-600 dark:text-red-400">{{ commandError(index) }}</span>
                  </label>
                  <label class="block space-y-1">
                    {{ t('qqbot.customCommandReply') }}
                    <textarea v-model="custom.reply" v-validity="invalidReply(custom.reply) ? t('qqbot.editor.commandLength') : ''" rows="4" class="input" :placeholder="t('qqbot.customReplyPlaceholder')" required />
                    <span class="block text-right text-xs" :class="invalidReply(custom.reply) ? 'text-red-600 dark:text-red-400' : 'text-gray-500'">{{ Array.from(custom.reply.trim()).length }} / 2000</span>
                  </label>
                </fieldset>
                <QQCommandInventory v-if="activeTab === 'commands'" :key="baseline.section_versions?.commands" />
              </section>
              <section v-show="activeTab === 'service'" id="qqbot-settings-panel-service" role="tabpanel" aria-labelledby="qqbot-settings-tab-service" class="space-y-3">
                <h2 class="text-lg font-semibold">{{ t('qqbot.serviceHelp.title') }}</h2>
                <p class="text-sm text-gray-500">{{ t('qqbot.serviceHelp.help') }}</p>
                <QQBotRecommendationSettings v-if="visited.has('service')" @dirty="serviceDirty = $event" />
              </section>
              <section v-show="activeTab === 'chat'" id="qqbot-settings-panel-chat" role="tabpanel" aria-labelledby="qqbot-settings-tab-chat" class="card space-y-4 p-4 sm:p-5">
                <div class="flex flex-wrap items-center justify-between gap-3">
                  <h2 class="text-lg font-semibold">{{ t('qqbot.simple.chatCapability') }}</h2>
                  <label class="flex items-center gap-2"><input v-model="form.chat_disabled" type="checkbox" />{{ t('qqbot.workspace.chatDisabled') }}</label>
                </div>
                <p v-if="form.chat_disabled" class="rounded-xl bg-amber-50 p-3 text-xs leading-5 text-amber-800 dark:bg-amber-950/40 dark:text-amber-200">{{ t('qqbot.workspace.chatDisabledHelp') }}</p>
                <div v-show="activeView === 'provider'" data-qq-view="provider">
                  <QQBotSiteAISettings
                    v-if="visited.has('chat') || baseline.ai_connection === 'site'" ref="siteAISettings"
                    v-model="form" v-model:quota="siteQuota" v-model:regenerate="regenerateSiteKey" v-model:quota-before="quotaBefore"
                    :saved="baseline" :load-options="loadOptions" @key-status="keyStatus = $event"
                  />
                </div>
                <QQAssistantSettings
                  v-if="visited.has('chat')" v-model="form" :view="activeView" :saved="baseline"
                  :runtime="runtime" :candidates="siteAISettings?.modelNames" @persona="selectTab('chat', 'persona')"
                  @conversation="selectTab('autonomous', $event)"
                />
              </section>
              <section v-show="activeTab === 'autonomous'" id="qqbot-settings-panel-autonomous" role="tabpanel" aria-labelledby="qqbot-settings-tab-autonomous">
                <template v-if="visited.has('autonomous')">
                  <QQBotAutonomousSettings v-show="activeView === 'participation'" data-qq-view="participation" v-model="autonomous" :runtime="runtime" :groups="allowedGroups" :policies="groupPolicies" :names="groupNames" :total-daily-chat-limit="form.total_daily_chat_limit" :chat-disabled="form.chat_disabled" />
                  <QQBotKnowledgeSettings v-show="activeView === 'knowledge'" ref="knowledgeSettings" data-qq-view="knowledge" v-model="siteKnowledge" />
                  <QQBotChatPreview v-show="activeView === 'preview'" :config="baseline" :names="groupNames" :has-drafts="dirty" />
                  <QQAssistantLab
                    :view="activeTab === 'autonomous' ? activeView : undefined" :preferred-group="route?.query.group"
                    :saved="baseline" :draft="currentDraft!" :names="groupNames"
                    @view="selectTab('autonomous', $event)" @knowledge="createKnowledgeDraft"
                  />
                </template>
              </section>
              <section v-show="activeTab === 'images'" id="qqbot-settings-panel-images" role="tabpanel" aria-labelledby="qqbot-settings-tab-images" class="card space-y-4 p-4 sm:p-5">
                <div class="flex items-center justify-between"><h2 class="text-lg font-semibold">{{ t('qqbot.images') }}</h2><label class="flex items-center gap-2"><input v-model="form.image_enabled" type="checkbox" />{{ t('common.enabled') }}</label></div>
                <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('qqbot.chatImageHelp') }}</p>
                <QQBotImageAISettings v-if="visited.has('images')" ref="imageAISettings" v-model="form" :saved="baseline" :load-options="loadOptions" />
                <div class="grid gap-4 md:grid-cols-2">
                  <label class="space-y-1">{{ t('qqbot.imageSize') }}<select v-model="form.image_size" class="input"><option>1024x1024</option><option>1536x1024</option><option>1024x1536</option><option>auto</option></select></label>
                  <label class="space-y-1">{{ t('qqbot.imageOutputFormat') }}<select v-model="form.image_output_format" data-testid="image-output-format" class="input"><option value="">{{ t('qqbot.imageOutputDefault') }}</option><option value="png">PNG</option><option value="jpeg">JPEG</option><option value="webp">WebP</option><option value="gif">GIF</option></select></label>
                </div>
                <p class="text-sm text-gray-500">{{ t('qqbot.imageHelp') }}</p>
                <details class="border-t pt-3"><summary class="cursor-pointer text-sm font-medium">{{ t('qqbot.editor.gifHelp') }}</summary><p class="mt-2 text-xs leading-5 text-gray-500">{{ t('qqbot.imageGIFHelp') }}</p></details>
              </section>
              <section v-show="activeTab === 'limits'" id="qqbot-settings-panel-limits" role="tabpanel" aria-labelledby="qqbot-settings-tab-limits" class="card space-y-4 p-4 sm:p-5">
                <h2 class="text-lg font-semibold">{{ t('qqbot.limits') }}</h2>
                <p class="text-gray-500 dark:text-gray-400">{{ t('qqbot.limitsHelp') }}</p>
                <div class="grid gap-4 sm:grid-cols-2">
                  <QQQuotaInput v-for="field in limitFields" :key="field.key" :label="t('qqbot.' + field.label)" :model-value="form[field.key]" :max="field.max" @update:model-value="form[field.key] = $event ?? 0" />
                  <label class="space-y-1">{{ t('qqbot.cooldown') }}<input v-model.number="form.cooldown_seconds" type="number" min="0" max="3600" required class="input" /><span class="block text-xs text-gray-500">{{ t('qqbot.simplified.cooldownHelp') }}</span></label>
                  <div class="space-y-1">
                    <QQQuotaInput :label="t('qqbot.workspace.rewardAlert')" :model-value="form.reward_alert_daily" :zero-label="t('qqbot.simplified.alertOff')" :max="1000000" :step="0.01" @update:model-value="form.reward_alert_daily = $event ?? 0" />
                    <p class="text-xs text-gray-500">{{ t('qqbot.workspace.rewardAlertHelp') }}</p>
                  </div>
                </div>
              </section>
            </template>
            <template v-if="showActions">
              <details v-if="visibleProbeKinds.length" :key="activeTab" class="card p-4">
                <summary class="cursor-pointer font-medium">{{ t('qqbot.workspace.capabilityTests') }}</summary>
                <p class="mt-3 text-xs leading-5 text-gray-500 dark:text-gray-400">{{ dirty ? t('qqbot.saveBeforeTest') : t(activeTab === 'connection' ? 'qqbot.workspace.credentialsTestHelp' : 'qqbot.testCost') }}</p>
                <div class="mt-3 flex flex-wrap gap-2">
                  <button v-for="kind in visibleProbeKinds" :key="kind" type="button" class="btn btn-secondary" :disabled="busy || dirty" @click="probe(kind)">{{ t(probeLabels[kind]) }}</button>
                </div>
              </details>
              <div class="card divide-y px-4 dark:divide-dark-700">
                <details ref="changesBox" class="py-3">
                  <summary class="cursor-pointer font-medium">{{ t('qqbot.workspace.changes') }}</summary>
                  <QQConfigChanges
                    v-if="currentDraft" :before="baseline" :after="currentDraft" :sections="tabSections(activeTab)"
                    :regenerate="activeTab === 'chat' && regenerateSiteKey" :quota="pendingQuota"
                  />
                </details>
                <details :key="historyRevision" class="py-3" @toggle="historyOpen = ($event.target as HTMLDetailsElement).open">
                  <summary class="cursor-pointer font-medium">{{ t('qqbot.workspace.history') }}</summary>
                  <QQBotConfigHistory v-if="historyOpen" :scope="groupMode ? 'groups' : 'config'" @restore="restoreDraft" />
                </details>
              </div>
              <div class="qq-actions sticky z-10 space-y-2 rounded-2xl border bg-white p-2.5 shadow-lg dark:border-dark-700 dark:bg-dark-900 sm:p-3" data-testid="qq-settings-actions">
                <p v-if="notice" role="status" class="break-words text-xs font-medium text-emerald-700 dark:text-emerald-300">{{ notice }}</p>
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <button
                    type="button" class="flex min-h-8 items-center gap-1.5 text-xs font-medium"
                    :class="isTabDirty(activeTab) ? 'text-amber-700 dark:text-amber-300' : 'text-gray-500 dark:text-gray-400'"
                    @click="reviewChanges"
                  >
                    <Icon :name="isTabDirty(activeTab) ? 'edit' : 'checkCircle'" size="sm" aria-hidden="true" />
                    {{ t(isTabDirty(activeTab) ? 'qqbot.workspace.unsaved' : 'qqbot.workspace.saved') }}
                  </button>
                  <div class="flex min-w-0 flex-wrap gap-2">
                    <button type="button" :disabled="busy" class="btn btn-secondary px-3 py-2 text-xs sm:text-sm" :title="t('qqbot.workspace.reloadModule')" @click="reloadModule">
                      <Icon name="refresh" size="sm" aria-hidden="true" /><span class="sr-only xl:not-sr-only">{{ t('qqbot.workspace.reloadModule') }}</span>
                    </button>
                    <button type="submit" :disabled="busy || (!isTabDirty(activeTab) && !canMigrateImages)" :title="saveLabel" class="btn btn-primary px-3 py-2 text-xs sm:text-sm">
                      <span class="hidden xl:inline">{{ saveLabel }}</span>
                      <span class="xl:hidden">{{ t(saving ? 'common.saving' : canMigrateImages ? 'qqbot.editor.migrateShort' : 'common.save') }}</span>
                    </button>
                  </div>
                </div>
              </div>
            </template>
          </div>
        </fieldset>
      </form>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import QQGroupIdentity from '@/components/admin/qqbot/QQGroupIdentity.vue'
import { useQQIdentityLabels } from '@/composables/useQQIdentityLabels'
import { computed, nextTick, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { useQQGroupNames } from '@/composables/useQQGroupNames'
import { useRoute, useRouter } from 'vue-router'
import QQBotSiteAISettings from '@/components/admin/qqbot/QQBotSiteAISettings.vue'
import QQBotImageAISettings from '@/components/admin/qqbot/QQBotImageAISettings.vue'
import QQCommandInventory from '@/components/admin/qqbot/QQCommandInventory.vue'
import QQGroupPicker from '@/components/admin/qqbot/QQGroupPicker.vue'
import QQGroupPetSettings from '@/components/admin/qqbot/QQGroupPetSettings.vue'
import QQGroupPolicies from '@/components/admin/qqbot/QQGroupPolicies.vue'
import QQQuotaInput from '@/components/admin/qqbot/QQQuotaInput.vue'
import { configSections, defaultGroupPolicy, usesLegacySiteImageKey, needsChatSetup, pickSection, cloneConfig, type ConfigSection } from '@/components/admin/qqbot/configSections'
import type { QQConfigChange } from '@/api/qqbot'
import { useI18n } from 'vue-i18n'
import { requestConfirmation } from '@/composables/useDialogRequest'
import AppLayout from '@/components/layout/AppLayout.vue'
import QQBotAutonomousSettings from '@/components/admin/qqbot/QQBotAutonomousSettings.vue'
import QQBotKnowledgeSettings from '@/components/admin/qqbot/QQBotKnowledgeSettings.vue'
import QQBotRecommendationSettings from '@/components/admin/qqbot/QQBotRecommendationSettings.vue'
import QQAssistantSettings from '@/components/admin/qqbot/QQAssistantSettings.vue'
import QQAssistantLab from '@/components/admin/qqbot/QQAssistantLab.vue'
import QQBotChatPreview from '@/components/admin/qqbot/QQBotChatPreview.vue'
import QQBotNotificationSettings from '@/components/admin/qqbot/QQBotNotificationSettings.vue'
import QQSettingsNav from '@/components/admin/qqbot/QQSettingsNav.vue'
import QQSettingsStatus from '@/components/admin/qqbot/QQSettingsStatus.vue'
import QQBotConfigHistory from '@/components/admin/qqbot/QQBotConfigHistory.vue'
import QQConfigChanges from '@/components/admin/qqbot/QQConfigChanges.vue'
import QQWebhook from '@/components/admin/qqbot/QQWebhook.vue'
import Icon from '@/components/icons/Icon.vue'
import { groupTabs, tabs, tabLabel, tabSections, viewsFor, settingsLocation, type SettingsTab, type SettingsView } from '@/components/admin/qqbot/settingsNavigation'
import { vValidity } from '@/components/admin/qqbot/fieldValidity'
import { useQQDirtyGuard } from '@/components/admin/qqbot/useQQDraft'
import QQBotModerationSettings from '@/components/admin/qqbot/QQBotModerationSettings.vue'
import { defaultModerationConfig } from '@/api/qqbot'
import { defaultAutonomousConfig } from '@/api/qqbot'
import { defaultAssistantConfig, defaultHealthNotificationConfig, defaultSiteKnowledgeConfig, qqbotAPI, type QQBotConfig, type QQBotRuntime, type QQSetupOptions } from '@/api/qqbot'
const { groupCaption } = useQQIdentityLabels()
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const groupMode = computed(() => route?.path === '/admin/qqbot/groups')
const groupListTab = computed(() => groupMode.value ? 'groups' : 'connection')
const location = () => settingsLocation(groupMode.value, route?.query.tab, route?.query.view)
const activeTab = ref<SettingsTab>(location().tab)
const activeView = ref<SettingsView | undefined>(location().view)
const visited = ref(new Set<SettingsTab>([activeTab.value]))
const lastViews = new Map<SettingsTab, SettingsView>()
const views = computed(() => viewsFor(activeTab.value))
const showActions = computed(() => tabSections(activeTab.value).length > 0 && !['preview', 'lab', 'quality', 'announcement', 'records'].includes(activeView.value || ''))
const serviceDirty = ref(false)
const keyStatus = ref('')
const historyOpen = ref(false)
const historyRevision = ref(0)
const saving = ref(false)
const changesBox = ref<HTMLDetailsElement>()
const errorBox = ref<HTMLElement>()
const policiesSettings = ref<InstanceType<typeof QQGroupPolicies>>()
const knowledgeSettings = ref<InstanceType<typeof QQBotKnowledgeSettings>>()
function setLocation(tab: SettingsTab, view?: SettingsView) {
  visited.value.add(tab)
  if (tab !== activeTab.value) {
    error.value = ''
    notice.value = ''
    if (changesBox.value) changesBox.value.open = false
  }
  activeTab.value = tab
  activeView.value = view
  if (view && showActions.value) lastViews.set(tab, view)
}
function selectTab(tab: SettingsTab, view?: SettingsView) {
  const target = settingsLocation(groupMode.value, tab, view)
  setLocation(target.tab, target.view)
  if (router && route) {
    const query = { ...route.query, tab: target.tab, view: target.view === viewsFor(target.tab)[0] ? undefined : target.view }
    return router.replace({ query })
  }
}
async function createKnowledgeDraft(question: string) {
  await selectTab('autonomous', 'knowledge')
  await nextTick()
  if (activeView.value !== 'knowledge' || !knowledgeSettings.value) return
  if (knowledgeSettings.value.addReviewDraft(question)) notice.value = t('qqbot.lab.knowledgeCreated')
  else error.value = t('qqbot.knowledge.tooMany')
}
function returnToTab(tab: SettingsTab, view?: SettingsView) {
  selectTab(tab, view ?? lastViews.get(tab))
}
function reviewChanges() {
  if (!changesBox.value) return
  changesBox.value.open = true
  changesBox.value.querySelector('summary')?.focus()
  changesBox.value.scrollIntoView?.({ block: 'center' })
}
function resetHistory() { historyOpen.value = false; historyRevision.value++ }
const settingsForm = ref<HTMLFormElement | null>(null)
const siteAISettings = ref<InstanceType<typeof QQBotSiteAISettings>>()
const imageAISettings = ref<InstanceType<typeof QQBotImageAISettings>>()
const form = ref<QQBotConfig | null>(null)
const siteKnowledge = computed({
  get: () => form.value?.site_knowledge ?? defaultSiteKnowledgeConfig(),
  set: value => { if (form.value) form.value.site_knowledge = value }
})
const runtime = ref<QQBotRuntime | null>(null)
const savedAppId = ref('')
const savedGroupNameSource = ref<{ appID: string; sandbox: boolean; revision: string; groups: string[] } | null>(null)
const runtimeIdentity = ref('')
const discoveredGroups = computed(() => {
  const saved = savedGroupNameSource.value
  if (!saved || form.value?.app_id !== saved.appID || form.value.sandbox !== saved.sandbox) return []
  return runtimeIdentity.value === JSON.stringify([saved.appID, saved.sandbox]) ? runtime.value?.groups ?? [] : []
})
const { names: groupNames, status: groupNamesStatus, loading: groupNamesLoading, refresh: refreshGroupNames } = useQQGroupNames(() => {
  const saved = savedGroupNameSource.value
  if (!saved || form.value?.app_id !== saved.appID || form.value?.sandbox !== saved.sandbox) return null
  return { ...saved, groups: [...new Set([...saved.groups, ...discoveredGroups.value.map(g => g.id)])] }
})
const groupsText = ref('')
const allowedGroups = computed(() => [...new Set(groupsText.value.split(/[\s,，]+/).filter(Boolean))])
const groupLabels = computed(() => ({ ...groupNames.value, ...Object.fromEntries((form.value?.group_policies ?? []).filter(policy => policy.label).map(policy => [policy.group_id, policy.label])) }))
const autonomous = ref(defaultAutonomousConfig())
const moderation = ref(defaultModerationConfig())
const healthNotifications = ref(defaultHealthNotificationConfig())
const priceNotifications = ref<NonNullable<QQBotConfig['price_notifications']>>({ enabled: false, scheduled: true, mention_all: false, groups: [] })
const baseline = ref<QQBotConfig | null>(null)
const selectedGroups = computed({ get: () => allowedGroups.value, set: value => { groupsText.value = value.join('\n') } })
const knownGroups = computed(() => [...new Set([...(savedGroupNameSource.value?.groups ?? []), ...allowedGroups.value, ...discoveredGroups.value.map(g => g.id)])])
const groupPolicies = computed({ get: () => form.value?.group_policies || [], set: value => { if (form.value) form.value.group_policies = value } })
const quotaBefore = ref<number>()
const budgetChanged = computed(() => quotaBefore.value !== undefined && quotaBefore.value !== siteQuota.value && !regenerateSiteKey.value)
const siteQuota = ref(0), regenerateSiteKey = ref(false)
const canMigrateImages = computed(() => activeTab.value === 'images' && form.value && usesLegacySiteImageKey(form.value))
const saveLabel = computed(() => saving.value ? t('common.saving') : canMigrateImages.value ? t('qqbot.imageAI.migrate') : t('qqbot.workspace.saveModule', { name: t(tabLabel(activeTab.value)) }))
const busy = ref(false)
const refreshingRuntime = ref(false)
const error = ref('')
const notice = ref('')
type ProbeKind = 'qq' | 'fallback' | 'chat' | 'vision' | 'tools' | 'image' | 'image_edit'
const probeLabels: Record<ProbeKind, string> = { qq: 'qqbot.test_qq', fallback: 'qqbot.assistant.testFallback', chat: 'qqbot.test_chat', vision: 'qqbot.test_vision', tools: 'qqbot.test_tools', image: 'qqbot.test_image', image_edit: 'qqbot.test_image_edit' }
const visibleProbeKinds = computed<ProbeKind[]>(() => activeTab.value === 'connection' ? ['qq'] : activeTab.value === 'chat' ? ['chat', 'vision', 'tools', ...(baseline.value?.assistant?.fallback_model ? ['fallback' as const] : [])] : activeTab.value === 'images' ? ['image', 'image_edit'] : [])
const limitFields = [
  { key: 'daily_chat_limit', label: 'dailyChat', max: 100000 },
  { key: 'daily_image_limit', label: 'dailyImage', max: 100000 },
  { key: 'total_daily_chat_limit', label: 'totalChat', max: 100000 },
  { key: 'total_daily_image_limit', label: 'totalImage', max: 100000 }
] as const

function draft(): QQBotConfig {
  const config = form.value!
  return {
    ...config,
    custom_commands: config.custom_commands.map(command => ({
      ...command, command: command.command && !command.command.startsWith('/') ? '/' + command.command : command.command
    })),
    allowed_groups: allowedGroups.value,
    group_policies: groupPolicies.value.filter(policy => allowedGroups.value.includes(policy.group_id)),
    autonomous: autonomous.value, moderation: moderation.value,
    price_notifications: priceNotifications.value, health_notifications: healthNotifications.value
  }
}
const currentDraft = computed(() => form.value ? draft() : undefined)
const dirtySections = computed(() => {
  const saved = baseline.value, current = currentDraft.value
  if (!saved || !current) return []
  return (Object.keys(configSections) as ConfigSection[]).filter(section =>
    (section === 'chat' && budgetChanged.value) || configSections[section].some(key => JSON.stringify(current[key]) !== JSON.stringify(saved[key])))
})
const pendingQuota = computed(() => {
  const c = form.value
  if (activeTab.value !== 'chat' || c?.ai_connection !== 'site') return undefined
  if (budgetChanged.value || baseline.value?.ai_connection !== 'site' || c.site_group_id !== baseline.value.site_group_id || regenerateSiteKey.value) return siteQuota.value
  return undefined
})
function isTabDirty(tab: SettingsTab) {
  if (tab === 'service') return serviceDirty.value
  return (tab === 'chat' && regenerateSiteKey.value) || tabSections(tab).some(section => dirtySections.value.includes(section))
}
const dirtyTabs = computed(() => tabs.map(item => item.key).filter(tab => groupTabs.includes(tab) === groupMode.value && isTabDirty(tab)))
const dirty = computed(() => !!dirtySections.value.length || regenerateSiteKey.value)
useQQDirtyGuard(dirty)
watch(error, async value => {
  if (value) { await nextTick(); errorBox.value?.focus() }
})
watch(dirtySections, () => { if (!busy.value) notice.value = '' })
function secretHint(set: boolean) { return t(set ? 'qqbot.secretStored' : 'qqbot.secretEmpty') }
function message(e: unknown) { return (e as {message?: string})?.message || t('common.error') }
function apply(c: QQBotConfig, updateBaseline = true) {
  if (updateBaseline) {
    savedAppId.value = c.app_id
    savedGroupNameSource.value = { appID: c.app_id, sandbox: c.sandbox, revision: c.section_versions?.connection || '', groups: c.allowed_groups ?? [] }
  }
  form.value = cloneConfig({
    ...c,
    assistant: { ...defaultAssistantConfig(), ...c.assistant },
    image_output_format: c.image_output_format ?? '',
    notification_quiet_hours: c.notification_quiet_hours ?? { enabled: false, start_hour: 23, end_hour: 8 },
    chat_disabled: c.chat_disabled ?? false,
    group_policies: c.group_policies ?? [],
    reward_alert_daily: c.reward_alert_daily ?? 0,
    custom_commands: (c.custom_commands ?? []).map(command => ({ ...command, command: command.command.replace(/^\//, '') })),
    site_knowledge: { ...defaultSiteKnowledgeConfig(), ...c.site_knowledge }
  })
  autonomous.value = { ...defaultAutonomousConfig(), ...c.autonomous }
  moderation.value = { ...defaultModerationConfig(), ...c.moderation }
  healthNotifications.value = { ...defaultHealthNotificationConfig(), ...c.health_notifications }
  groupsText.value = (c.allowed_groups || []).join('\n')
  priceNotifications.value = { enabled: false, scheduled: true, mention_all: false, ...c.price_notifications, groups: c.price_notifications?.groups ?? [] }
  if (updateBaseline) baseline.value = cloneConfig(draft())
}
function preventImplicitSave(event: KeyboardEvent) {
  if (event.target instanceof HTMLInputElement && !event.isComposing && !['submit', 'button'].includes(event.target.type)) event.preventDefault()
}
function commandError(index: number) {
  const list = currentDraft.value?.custom_commands ?? []
  const name = list[index]?.command
  if (!name) return ''
  if (!/^\/[\p{L}\p{N}_-]{1,32}$/u.test(name)) return t('qqbot.editor.invalidName')
  return list.some((entry, i) => i < index && entry.command === name) ? t('qqbot.editor.duplicateCommand') : ''
}
function invalidReply(reply: string) { return (!!reply && !reply.trim()) || Array.from(reply.trim()).length > 2000 }
function addCustomCommand() {
  if (!form.value || busy.value || form.value.custom_commands.length >= 20) return
  form.value.custom_commands.push({ command: '', reply: '', enabled: true })
}
// Both model panels read the same group catalog. Share only concurrent
// reads on this page and invalidate them when the connection is saved.
let pendingOptions: Promise<QQSetupOptions> | undefined
function loadOptions() {
  if (pendingOptions) return pendingOptions
  const request = qqbotAPI.setupOptions().finally(() => {
    if (pendingOptions === request) pendingOptions = undefined
  })
  pendingOptions = request
  return request
}
let runtimeRequest = 0
function savedIdentity() {
  return JSON.stringify([savedGroupNameSource.value?.appID, savedGroupNameSource.value?.sandbox])
}
async function refreshRuntime() {
  // Route changes can reuse this component with the same AppID. Only the
  // latest request in the current page can update its data or errors.
  const session = configSession
  const request = ++runtimeRequest
  const identity = savedIdentity()
  const current = () => session === configSession && request === runtimeRequest && identity === savedIdentity()
  refreshingRuntime.value = true
  if (identity !== runtimeIdentity.value) runtime.value = null
  try {
    const data = await qqbotAPI.runtime()
    if (current()) {
      runtime.value = data
      runtimeIdentity.value = identity
    }
  } catch (e) {
    if (current()) error.value = message(e)
  } finally {
    if (request === runtimeRequest && session === configSession) refreshingRuntime.value = false
  }
}
async function refreshStatus() {
  const session = configSession
  error.value = notice.value = ''
  await Promise.all([refreshRuntime(), siteAISettings.value?.reload(), imageAISettings.value?.reload()])
  if (session === configSession) refreshGroupNames()
}
async function deleteDiscoveredGroup(id: string) {
  if (busy.value || refreshingRuntime.value) return
  busy.value = true; error.value = ''; notice.value = ''
  try {
    await qqbotAPI.deleteDiscoveredGroup(id)
    if (runtime.value) runtime.value.groups = runtime.value.groups.filter(group => group.id !== id)
    notice.value = t('qqbot.discoveredGroupDeleted')
  } catch (e) { error.value = message(e) } finally { busy.value = false }
}
async function savePetInteraction(group: string, enabled: boolean) {
  const saved = baseline.value
  if (busy.value || !saved?.allowed_groups.includes(group)) return
  const policies = saved.group_policies ?? []
  const existing = policies.find(p => p.group_id === group)
  const updated = existing
    ? policies.map(p => p.group_id === group ? { ...p, disable_pet: !enabled } : p)
    : [...policies, { ...defaultGroupPolicy(group), disable_pet: !enabled }]
  busy.value = true
  error.value = ''; notice.value = ''
  try {
    const result = await qqbotAPI.saveSection('groups', saved.section_versions?.groups || '', {
      allowed_groups: saved.allowed_groups, group_policies: updated
    })
    if (baseline.value !== saved) return
    const stored = result.group_policies?.find(p => p.group_id === group)
    const pending = groupPolicies.value.find(p => p.group_id === group)
    if (!dirtySections.value.includes('groups')) {
      groupPolicies.value = cloneConfig(result.group_policies ?? [])
    } else if (pending) {
      if (stored?.disable_pet === undefined) delete pending.disable_pet
      else pending.disable_pet = stored.disable_pet
    } else if (stored) {
      groupPolicies.value = [...groupPolicies.value, { ...stored }]
    }
    saved.group_policies = result.group_policies ?? []
    saved.section_versions = { ...saved.section_versions, groups: result.section_versions?.groups || '' }
    resetHistory()
    notice.value = t('common.saved')
  } catch (e) { error.value = message(e) } finally { busy.value = false }
}
function copyModule(target: QQBotConfig, source: QQBotConfig, section: ConfigSection) {
  Object.assign(target, pickSection(source, section))
  // Stored-credential flags are read-only metadata. Keep them in step with
  // local drafts and reloads without including them in a section payload.
  if (section === 'connection') target.app_secret_set = source.app_secret_set
  if (section === 'chat') {
    target.api_key_set = source.api_key_set
    target.fallback_api_key_set = source.fallback_api_key_set
  }
  if (section === 'images') target.image_api_key_set = source.image_api_key_set
}
async function showInvalid(field: HTMLElement) {
  const view = field.closest<HTMLElement>('[data-qq-view]')?.dataset.qqView as SettingsView | undefined
  const navigation = view && view !== activeView.value ? selectTab(activeTab.value, view) : undefined
  if (view === 'knowledge') {
    if (navigation) await navigation
    if (knowledgeSettings.value?.revealInvalid()) return
  }
  if (activeTab.value === 'groups') policiesSettings.value?.revealGroup(field)
  let details = field.closest('details')
  while (details) {
    details.open = true
    details = details.parentElement?.closest('details') ?? null
  }
  await nextTick()
  if (!settingsForm.value?.contains(field) || busy.value) return
  field.focus()
  if ('reportValidity' in field && typeof field.reportValidity === 'function') field.reportValidity()
  if (navigation) await navigation
  if (document.activeElement === field) field.scrollIntoView?.({ block: 'center' })
}
async function save() {
  if (!form.value || !baseline.value || busy.value || !showActions.value) return
  const section = activeTab.value
  if (section === 'service' || section === 'pets') return
  const panel = settingsForm.value?.querySelector<HTMLElement>('#qqbot-settings-panel-' + section)
  if (section === 'chat' && siteAISettings.value && !siteAISettings.value.validate()) {
    await selectTab('chat', 'provider')
    await nextTick()
    panel?.querySelector<HTMLElement>('[aria-invalid="true"], [data-testid="setup-chat-model"] button, input[data-testid="setup-chat-model"]')?.focus()
    return
  }
  if (section === 'images' && imageAISettings.value && !imageAISettings.value.validate()) {
    await nextTick()
    panel?.querySelector<HTMLElement>('[aria-invalid="true"], [data-testid="image-model"] button, input[data-testid="image-model"]')?.focus()
    return
  }
  const invalid = panel?.querySelector<HTMLElement>('input:invalid, textarea:invalid, select:invalid')
  if (invalid) { await showInvalid(invalid); return }
  const pending = cloneConfig(draft())
  const previousBaseline = cloneConfig(baseline.value!)
  const ownedSections = tabSections(section)
  const sections = ownedSections.length > 1 ? ownedSections.filter(key => dirtySections.value.includes(key)) : ownedSections
  if (!sections.length) return
  // Setup requires a full config. Keep other tabs' unsaved secrets in the
  // local draft only, including the independent backup chat credential.
  const submission = cloneConfig(previousBaseline)
  for (const key of sections) Object.assign(submission, pickSection(pending, key))
  const otherDrafts = dirtySections.value.filter(key => !sections.includes(key))
  if (regenerateSiteKey.value && section !== 'chat' && !otherDrafts.includes('chat')) otherDrafts.push('chat')
  const session = configSession
  saving.value = true
  busy.value = true; error.value = ''; notice.value = ''
  try {
    const manageChat = section === 'chat' && (budgetChanged.value || needsChatSetup(previousBaseline, pending, regenerateSiteKey.value))
    const manageImages = section === 'images' && (pending.image_ai_connection === 'site'
      || previousBaseline.image_ai_connection === 'site' || pending.image_ai_connection !== previousBaseline.image_ai_connection)
    const versions = previousBaseline.section_versions || {}
    const saved = sections.length > 1 || manageChat || manageImages
      ? await qqbotAPI.saveSetup({
          config: submission, sections, versions, site_quota: manageChat ? siteQuota.value : 0,
          ...(manageChat ? { regenerate_site_key: regenerateSiteKey.value } : {}),
          ...(manageChat && budgetChanged.value ? { expected_site_quota: quotaBefore.value } : {})
        })
      : await qqbotAPI.saveSection(sections[0]!, versions[sections[0]!] || '', pickSection(pending, sections[0]!))
    if (session !== configSession) return
    if (section === 'chat') { regenerateSiteKey.value = false; quotaBefore.value = undefined }
    resetHistory()
    apply(saved)
    const merged = cloneConfig(draft())
    for (const key of otherDrafts) {
      copyModule(merged, pending, key)
      copyModule(baseline.value!, previousBaseline, key)
      if (baseline.value!.section_versions && previousBaseline.section_versions) baseline.value!.section_versions[key] = previousBaseline.section_versions[key]!
    }
    apply(merged, false)
    notice.value = saved.setup_warning || t('common.saved')
    if (manageChat) {
      pendingOptions = undefined
      if (saved.ai_connection === 'site') await siteAISettings.value?.reload()
    }
    if (session === configSession) await refreshRuntime()
  } catch (e) {
    if (session === configSession) error.value = message(e)
  } finally {
    if (session === configSession) { busy.value = false; saving.value = false }
  }
}
async function reloadModule() {
  const tab = activeTab.value
  if (isTabDirty(tab) && !await requestConfirmation(t('qqbot.workspace.discardModule'), { danger: true })) return
  if (tab !== activeTab.value || busy.value || !form.value || !baseline.value) return
  const session = configSession
  busy.value = true
  error.value = notice.value = ''
  try {
    const fresh = await qqbotAPI.config()
    if (session !== configSession || tab !== activeTab.value) return
    const merged = draft()
    const oldBaseline = cloneConfig(baseline.value)
    const sections = tabSections(tab)
    for (const section of sections) {
      copyModule(merged, fresh, section)
      copyModule(oldBaseline, fresh, section)
      oldBaseline.section_versions = { ...oldBaseline.section_versions, [section]: fresh.section_versions?.[section] || '' }
    }
    apply(oldBaseline)
    apply(merged, false)
    if (tab === 'chat' || tab === 'images') pendingOptions = undefined
    if (tab === 'chat') {
      regenerateSiteKey.value = false
      quotaBefore.value = undefined; siteQuota.value = 0
      await nextTick()
      await siteAISettings.value?.reload()
    }
    if (tab === 'images') await imageAISettings.value?.reload()
    if (tab === 'connection' || tab === 'groups') await refreshRuntime()
    if (session !== configSession) return
    resetHistory()
    if (!error.value) notice.value = t('qqbot.editor.reloaded')
  } catch (e) {
    if (session === configSession) error.value = message(e)
  } finally {
    if (session === configSession) busy.value = false
  }
}
async function restoreDraft(item: QQConfigChange & { section: ConfigSection }) {
  const section = item.section
  const saved = baseline.value
  if (!saved || !Object.prototype.hasOwnProperty.call(configSections, section)) return
  if ((dirtySections.value.includes(section) || (section === 'chat' && regenerateSiteKey.value)) &&
    !await requestConfirmation(t('qqbot.editor.replaceDraft'), { danger: true })) return
  if (busy.value || saved !== baseline.value) return
  const merged = draft()
  copyModule(merged, cloneConfig(saved), section)
  for (const key of configSections[section]) {
    if (/secret|api_key|owner_id/.test(key) || !Object.prototype.hasOwnProperty.call(item.before, key)) continue
    Object.assign(merged, { [key]: item.before[key] })
  }
  if (section === 'chat') { regenerateSiteKey.value = false; quotaBefore.value = undefined; siteQuota.value = 0 }
  apply(merged, false)
  if (section === 'knowledge') await selectTab('autonomous', 'knowledge')
  else await selectTab(section)
  await nextTick()
  if (section === 'chat') void siteAISettings.value?.reload()
  notice.value = t('qqbot.workspace.restoreHelp')
  reviewChanges()
}
function addGroup(id: string) { groupsText.value = [...new Set([...groupsText.value.split(/[\s,，]+/).filter(Boolean), id])].join('\n') }
async function probe(kind: ProbeKind) {
  if (busy.value || dirty.value || !visibleProbeKinds.value.includes(kind)) return
  if (kind !== 'qq' && !await requestConfirmation(t('qqbot.workspace.probeConfirm'))) return
  if (busy.value || dirty.value || !visibleProbeKinds.value.includes(kind)) return
  busy.value = true; error.value = ''; notice.value = ''
  try { notice.value = (await qqbotAPI.probe(kind)).message } catch (e) { error.value = message(e) } finally { busy.value = false }
}
let configSession = 0
async function loadConfig() {
  const session = ++configSession
  pendingOptions = undefined
  busy.value = true
  saving.value = false
  error.value = notice.value = keyStatus.value = ''
  runtime.value = null
  refreshingRuntime.value = false
  regenerateSiteKey.value = serviceDirty.value = false
  quotaBefore.value = undefined; siteQuota.value = 0
  resetHistory()
  try {
    const result = await qqbotAPI.config()
    if (session !== configSession) return
    apply(result)
    await refreshRuntime()
  } catch (e) {
    if (session === configSession) error.value = message(e)
  } finally {
    if (session === configSession) busy.value = false
  }
}
function syncRoute(reload: boolean) {
  const raw = route?.query.tab
  const target = raw === 'group-admins' ? 'groups' : raw
  if (route?.path === '/admin/qqbot/config' && groupTabs.some(tab => tab === target)) {
    void router.replace({ path: '/admin/qqbot/groups', query: { ...route.query, tab: target } })
    return
  }
  if (raw === 'group-admins' && groupMode.value) void router.replace({ query: { ...route.query, tab: 'groups' } })
  const next = location()
  if (reload) {
    form.value = null
    baseline.value = null
    savedGroupNameSource.value = null
    visited.value = new Set()
    lastViews.clear()
  }
  setLocation(next.tab, next.view)
  if (reload) void loadConfig()
}
watch(() => [route?.path, route?.query.tab, route?.query.view], ([path], [previous]) => {
  if (path === '/admin/qqbot/config' || path === '/admin/qqbot/groups') syncRoute(path !== previous)
})
onMounted(() => syncRoute(true))
onBeforeUnmount(() => { configSession++ })
</script>

<style scoped>
.qq-actions {
  bottom: calc(var(--console-bottom-offset, 0px) + 0.625rem);
}
.qq-settings :deep(:is(input, textarea, select, button, details, [tabindex])) {
  scroll-margin-top: calc(var(--console-bar-height, 3.5rem) + 1rem);
  scroll-margin-bottom: calc(var(--console-bottom-offset, 0px) + 7rem);
}
.qq-settings :deep(input[type="checkbox"]) {
  width: 1rem;
  height: 1rem;
  flex-shrink: 0;
  accent-color: theme('colors.primary.600');
}
.qq-settings :deep(fieldset) {
  min-inline-size: 0;
}
.qq-settings :deep(.text-gray-500) {
  @apply dark:text-gray-400;
}
@media (max-height: 500px) {
  .qq-actions { position: static; }
}
@media (min-width: 768px) and (min-height: 720px) {
  .qq-nav {
    position: sticky;
    top: calc(var(--console-bar-height, 3.5rem) + 0.75rem);
    max-height: calc(100dvh - var(--console-bar-height, 3.5rem) - var(--console-bottom-offset, 0px) - 2rem);
    overflow-y: auto;
  }
}
</style>
