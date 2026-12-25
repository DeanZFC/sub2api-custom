<template>
  <div class="console-frame console-bar">
    <div class="sidebar-panel" :class="{ 'is-docked': desktop && items.length, 'is-compact': compact }">
      <div class="sidebar-brand">
        <router-link :to="homePath" class="flex min-w-0 items-center gap-2" :aria-label="siteName" :title="siteName">
          <img v-if="settingsLoaded" :src="siteLogo || '/logo.svg'" alt="" class="h-8 w-8 shrink-0 object-contain" />
          <span class="truncate text-xl font-bold tracking-tight">{{ siteName }}</span>
        </router-link>
        <VersionBadge v-if="isAdminWorkspace || !authStore.isAdmin" :version="siteVersion" />
        <span v-else-if="siteVersion" class="truncate text-xs text-gray-500 dark:text-dark-400">v{{ siteVersion }}</span>
      </div>

      <div v-if="moreOpen && overflowItems.length" class="fixed inset-0 z-10 touch-none bg-black/10" aria-hidden="true" @click="closeMore" />
      <nav v-if="items.length" id="console-navigation" class="console-navigation" :aria-label="siteName">
        <router-link
          v-for="item in primaryItems"
          :key="item.path"
          :id="tourIds[item.path]"
          :data-tour="item.path === '/keys' ? 'sidebar-my-keys' : undefined"
          :to="item.path"
          class="console-link"
          :class="{ selected: !moreOpen && isActive(item.path) }"
          :title="item.label"
          :aria-label="item.label"
          @click="closeMore"
        >
          <component :is="item.icon" class="h-5 w-5 shrink-0" aria-hidden="true" />
          <span>{{ item.shortLabel || item.label }}</span>
        </router-link>

        <div v-if="sections.length" ref="moreMenuRef" class="nav-more">
          <button
            v-if="!desktop"
            ref="moreButton"
            type="button"
            data-testid="nav-more"
            class="console-link w-full"
            :class="{ selected: moreOpen || overflowActive }"
            :aria-expanded="moreOpen"
            aria-controls="console-more"
            @click="toggleMore"
          >
            <Icon name="more" class="rounded-full border border-current" aria-hidden="true" />
            <span>{{ t('common.more') }}</span>
          </button>
          <div
            v-if="desktop || moreOpen"
            ref="sidebarNavRef"
            :id="desktop ? 'sidebar-list' : 'console-more'"
            :data-testid="desktop ? 'sidebar-list' : 'nav-more-menu'"
            :class="desktop ? 'sidebar-list' : 'nav-more-menu'"
            @scroll="handleScroll"
          >
            <div v-for="section in sections" :key="section.label" class="nav-section">
              <h2>{{ section.label }}</h2>
              <div
                v-for="item in section.items"
                :key="item.path"
                class="nav-entry"
                @mouseenter="showLabel($event, item)"
                @mouseleave="tooltip = ''"
                @focusin="showLabel($event, item)"
                @focusout="tooltip = ''"
              >
                <template v-if="item.expandOnly && item.children?.length">
                  <button
                    type="button"
                    class="nav-item"
                    :class="{ current: isGroupActive(item) && (compact || !isGroupExpanded(item)), 'has-current': isGroupActive(item) }"
                    :aria-label="item.label"
                    :aria-expanded="isGroupExpanded(item)"
                    @click="toggleGroup(item, $event)"
                  >
                    <component :is="item.icon" class="nav-icon" aria-hidden="true" />
                    <span class="nav-label">{{ item.label }}</span>
                    <Icon :name="compact ? 'chevronRight' : 'chevronDown'" size="xs" class="nav-chevron" :class="{ 'rotate-180': !compact && isGroupExpanded(item) }" aria-hidden="true" />
                  </button>
                  <div v-if="isGroupExpanded(item)" class="nav-submenu" :class="{ 'nav-flyout': compact }" :style="compact ? floatingStyle : undefined">
                    <h3 v-if="compact">{{ item.label }}</h3>
                    <router-link
                      v-for="child in item.children"
                      :key="child.path"
                      :to="child.path"
                      class="nav-item"
                      :class="{ current: isChildActive(child) }"
                      @click="closeMenus"
                    >
                      <component v-if="!desktop || compact" :is="child.icon" class="nav-icon" aria-hidden="true" />
                      <span>{{ child.label }}</span>
                    </router-link>
                  </div>
                </template>
                <router-link
                  v-else
                  :id="tourIds[item.path]"
                  :data-tour="item.path === '/keys' ? 'sidebar-my-keys' : undefined"
                  :to="item.path"
                  class="nav-item"
                  :class="{ current: isActive(item.path) }"
                  :aria-label="item.label"
                  @click="closeMenus"
                >
                  <span v-if="item.iconSvg" class="sidebar-svg-icon nav-icon" aria-hidden="true" v-html="sanitizeSvg(item.iconSvg)"></span>
                  <component v-else :is="item.icon || ChannelIcon" class="nav-icon" aria-hidden="true" />
                  <span class="nav-label">{{ item.label }}</span>
                </router-link>
              </div>
            </div>
          </div>
        </div>
      </nav>
      <div v-if="tooltip" class="sidebar-tooltip" :style="floatingStyle" aria-hidden="true">{{ tooltip }}</div>
    </div>

    <div v-if="desktop && items.length" class="sidebar-controls">
      <button
        type="button"
        class="sidebar-toggle"
        :title="toggleLabel"
        :aria-label="toggleLabel"
        :aria-expanded="!compact"
        aria-controls="console-navigation"
        @click="appStore.toggleSidebar()"
      >
        <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">
          <rect x="2.75" y="4" width="18.5" height="16" rx="3" />
          <path d="M9 4v16" />
          <path :d="compact ? 'm14 10 2 2-2 2' : 'm16 10-2 2 2 2'" />
        </svg>
      </button>
      <span class="workspace-name">{{ t(isAdminWorkspace ? 'nav.adminWorkspace' : 'nav.personalWorkspace') }}</span>
    </div>
    <div class="console-actions">
      <slot />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, h, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useMediaQuery } from '@vueuse/core'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useIntelligenceGroupsStore } from '@/stores/intelligenceGroups'
import { useAdminSettingsStore, useAppStore, useAuthStore } from '@/stores'
import VersionBadge from '@/components/common/VersionBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import { getTooltipPosition } from '@/utils/floatingPanel'
import { sanitizeSvg } from '@/utils/sanitize'
import { sanitizeUrl } from '@/utils/url'
import { FeatureFlags, makeSidebarFlag } from '@/utils/featureFlags'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'
import { useAdminWorkspace } from '@/composables/useAdminWorkspace'
import { useBatchImageAccess } from '@/composables/useBatchImageAccess'

interface NavItem {
  path: string
  activePaths?: string[]
  label: string
  shortLabel?: string
  icon: unknown
  iconSvg?: string
  hideInSimpleMode?: boolean
  children?: NavItem[]
  /**
   * When true, the parent item only toggles the expand/collapse state and
   * does NOT navigate to its `path`. The `path` is purely a stable key.
   */
  expandOnly?: boolean
  /**
   * 可选的功能开关 getter。返回 false 时菜单项被隐藏；返回 undefined/true 时显示。
   * 宽容策略（undefined → 显示）避免 public settings 未加载完成时菜单闪烁消失。
   * Getter 里访问的 reactive 来源（store / composable）会被 computed 自动追踪，
   * 开关切换时菜单自动更新。
   */
  featureFlag?: () => boolean | undefined
}

// applyFeatureFlags 递归过滤掉 featureFlag() === false 的节点（含子节点）。
// 使用 `!== false` 宽容语义：undefined（设置未加载）或 true 都视为显示。
function applyFeatureFlags(items: NavItem[]): NavItem[] {
  const out: NavItem[] = []
  for (const item of items) {
    if (item.featureFlag && item.featureFlag() === false) continue
    if (item.children) {
      out.push({ ...item, children: applyFeatureFlags(item.children) })
    } else {
      out.push(item)
    }
  }
  return out
}

const { t } = useI18n()

const route = useRoute()
const appStore = useAppStore()
const authStore = useAuthStore()
const adminSettingsStore = useAdminSettingsStore()
const { canUseBatchImage, refreshBatchImageAccess } = useBatchImageAccess()

const isAdminWorkspace = useAdminWorkspace()
const homePath = computed(() => (isAdminWorkspace.value ? '/admin/dashboard' : '/dashboard'))

// Per-group expand/collapse overrides. A group with no entry follows the
// automatic behavior (expanded while the active route is one of its children);
// a chevron click records the user's choice, which wins over the automatic
// state so an active group can still be collapsed manually.
const groupExpandOverrides = ref<Map<string, boolean>>(new Map())

// Site settings from appStore (cached, no flicker)
const siteName = computed(() => appStore.siteName)
const siteLogo = computed(() => sanitizeUrl(appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const siteVersion = computed(() => appStore.siteVersion)
const settingsLoaded = computed(() => appStore.publicSettingsLoaded)

// SVG Icon Components
const DashboardIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M3.75 6A2.25 2.25 0 016 3.75h2.25A2.25 2.25 0 0110.5 6v2.25a2.25 2.25 0 01-2.25 2.25H6a2.25 2.25 0 01-2.25-2.25V6zM3.75 15.75A2.25 2.25 0 016 13.5h2.25a2.25 2.25 0 012.25 2.25V18a2.25 2.25 0 01-2.25 2.25H6A2.25 2.25 0 013.75 18v-2.25zM13.5 6a2.25 2.25 0 012.25-2.25H18A2.25 2.25 0 0120.25 6v2.25A2.25 2.25 0 0118 10.5h-2.25a2.25 2.25 0 01-2.25-2.25V6zM13.5 15.75a2.25 2.25 0 012.25-2.25H18a2.25 2.25 0 012.25 2.25V18A2.25 2.25 0 0118 20.25h-2.25A2.25 2.25 0 0113.5 18v-2.25z'
        })
      ]
    )
}

const KeyIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M15.75 5.25a3 3 0 013 3m3 0a6 6 0 01-7.029 5.912c-.563-.097-1.159.026-1.563.43L10.5 17.25H8.25v2.25H6v2.25H2.25v-2.818c0-.597.237-1.17.659-1.591l6.499-6.499c.404-.404.527-1 .43-1.563A6 6 0 1121.75 8.25z'
        })
      ]
    )
}

const BatchImageIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M6.827 6.175A2.31 2.31 0 015.186 7.23c-.38.054-.757.112-1.134.175C2.999 7.58 2.25 8.507 2.25 9.574V18a2.25 2.25 0 002.25 2.25h15A2.25 2.25 0 0021.75 18V9.574c0-1.067-.75-1.994-1.802-2.169a47.865 47.865 0 00-1.134-.175 2.31 2.31 0 01-1.64-1.055l-.822-1.316a2.25 2.25 0 00-1.906-1.059H9.554a2.25 2.25 0 00-1.906 1.059l-.821 1.316z'
        }),
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M16.5 12.75a4.5 4.5 0 11-9 0 4.5 4.5 0 019 0zM18.75 10.5h.008v.008h-.008V10.5z'
        })
      ]
    )
}

const ChartIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M3 13.125C3 12.504 3.504 12 4.125 12h2.25c.621 0 1.125.504 1.125 1.125v6.75C7.5 20.496 6.996 21 6.375 21h-2.25A1.125 1.125 0 013 19.875v-6.75zM9.75 8.625c0-.621.504-1.125 1.125-1.125h2.25c.621 0 1.125.504 1.125 1.125v11.25c0 .621-.504 1.125-1.125 1.125h-2.25a1.125 1.125 0 01-1.125-1.125V8.625zM16.5 4.125c0-.621.504-1.125 1.125-1.125h2.25C20.496 3 21 3.504 21 4.125v15.75c0 .621-.504 1.125-1.125 1.125h-2.25a1.125 1.125 0 01-1.125-1.125V4.125z'
        })
      ]
    )
}

const TestIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M9.75 3.75h4.5M9 3.75v2.1a2.25 2.25 0 01-.659 1.591L6.75 9.032A6.75 6.75 0 0012 20.25a6.75 6.75 0 005.25-11.218l-1.591-1.591A2.25 2.25 0 0115 5.85v-2.1M8.25 13.5h7.5M9.75 16.5h4.5'
        })
      ]
    )
}

const GiftIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M21 11.25v8.25a1.5 1.5 0 01-1.5 1.5H5.25a1.5 1.5 0 01-1.5-1.5v-8.25M12 4.875A2.625 2.625 0 109.375 7.5H12m0-2.625V7.5m0-2.625A2.625 2.625 0 1114.625 7.5H12m0 0V21m-8.625-9.75h18c.621 0 1.125-.504 1.125-1.125v-1.5c0-.621-.504-1.125-1.125-1.125h-18c-.621 0-1.125.504-1.125 1.125v1.5c0 .621.504 1.125 1.125 1.125z'
        })
      ]
    )
}

const UserIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M15.75 6a3.75 3.75 0 11-7.5 0 3.75 3.75 0 017.5 0zM4.501 20.118a7.5 7.5 0 0114.998 0A17.933 17.933 0 0112 21.75c-2.676 0-5.216-.584-7.499-1.632z'
        })
      ]
    )
}

const UsersIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M15 19.128a9.38 9.38 0 002.625.372 9.337 9.337 0 004.121-.952 4.125 4.125 0 00-7.533-2.493M15 19.128v-.003c0-1.113-.285-2.16-.786-3.07M15 19.128v.106A12.318 12.318 0 018.624 21c-2.331 0-4.512-.645-6.374-1.766l-.001-.109a6.375 6.375 0 0111.964-3.07M12 6.375a3.375 3.375 0 11-6.75 0 3.375 3.375 0 016.75 0zm8.25 2.25a2.625 2.625 0 11-5.25 0 2.625 2.625 0 015.25 0z'
        })
      ]
    )
}

const FolderIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M2.25 12.75V12A2.25 2.25 0 014.5 9.75h15A2.25 2.25 0 0121.75 12v.75m-8.69-6.44l-2.12-2.12a1.5 1.5 0 00-1.061-.44H4.5A2.25 2.25 0 002.25 6v12a2.25 2.25 0 002.25 2.25h15A2.25 2.25 0 0021.75 18V9a2.25 2.25 0 00-2.25-2.25h-5.379a1.5 1.5 0 01-1.06-.44z'
        })
      ]
    )
}

const ChannelIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M6.429 9.75L2.25 12l4.179 2.25m0-4.5l5.571 3 5.571-3m-11.142 0L2.25 7.5 12 2.25l9.75 5.25-4.179 2.25m0 0l4.179 2.25L12 17.25 2.25 12m15.321-2.25l4.179 2.25L12 17.25l-9.75-5.25'
        })
      ]
    )
}

const CreditCardIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M2.25 8.25h19.5M2.25 9h19.5m-16.5 5.25h6m-6 2.25h3m-3.75 3h15a2.25 2.25 0 002.25-2.25V6.75A2.25 2.25 0 0019.5 4.5h-15a2.25 2.25 0 00-2.25 2.25v10.5A2.25 2.25 0 004.5 19.5z'
        })
      ]
    )
}

const RechargeSubscriptionIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'currentColor', viewBox: '0 0 1024 1024' },
      [
        h('path', {
          d: 'M512 992C247.3 992 32 776.7 32 512S247.3 32 512 32s480 215.3 480 480c0 84.4-22.2 167.4-64.2 240-8.9 15.3-28.4 20.6-43.7 11.7-15.3-8.8-20.5-28.4-11.7-43.7 36.4-62.9 55.6-134.8 55.6-208 0-229.4-186.6-416-416-416S96 282.6 96 512s186.6 416 416 416c17.7 0 32 14.3 32 32s-14.3 32-32 32z'
        }),
        h('path', {
          d: 'M640 512H384c-17.7 0-32-14.3-32-32s14.3-32 32-32h256c17.7 0 32 14.3 32 32s-14.3 32-32 32zM640 640H384c-17.7 0-32-14.3-32-32s14.3-32 32-32h256c17.7 0 32 14.3 32 32s-14.3 32-32 32z'
        }),
        h('path', {
          d: 'M512 480c-8.2 0-16.4-3.1-22.6-9.4l-128-128c-12.5-12.5-12.5-32.8 0-45.3s32.8-12.5 45.3 0l128 128c12.5 12.5 12.5 32.8 0 45.3-6.3 6.3-14.5 9.4-22.7 9.4z'
        }),
        h('path', {
          d: 'M512 480c-8.2 0-16.4-3.1-22.6-9.4-12.5-12.5-12.5-32.8 0-45.3l128-128c12.5-12.5 32.8-12.5 45.3 0s12.5 32.8 0 45.3l-128 128c-6.3 6.3-14.5 9.4-22.7 9.4z'
        }),
        h('path', {
          d: 'M512 736c-17.7 0-32-14.3-32-32V448c0-17.7 14.3-32 32-32s32 14.3 32 32v256c0 17.7-14.3 32-32 32zM896 992H512c-17.7 0-32-14.3-32-32s14.3-32 32-32h306.8l-73.4-73.4c-12.5-12.5-12.5-32.8 0-45.3s32.8-12.5 45.3 0l128 128c9.2 9.2 11.9 22.9 6.9 34.9S908.9 992 896 992z'
        })
      ]
    )
}

const GlobeIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M12 21a9.004 9.004 0 008.716-6.747M12 21a9.004 9.004 0 01-8.716-6.747M12 21c2.485 0 4.5-4.03 4.5-9S14.485 3 12 3m0 18c-2.485 0-4.5-4.03-4.5-9S9.515 3 12 3m0 0a8.997 8.997 0 017.843 4.582M12 3a8.997 8.997 0 00-7.843 4.582m15.686 0A11.953 11.953 0 0112 10.5c-2.998 0-5.74-1.1-7.843-2.918m15.686 0A8.959 8.959 0 0121 12c0 .778-.099 1.533-.284 2.253m0 0A17.919 17.919 0 0112 16.5c-3.162 0-6.133-.815-8.716-2.247m0 0A9.015 9.015 0 013 12c0-1.605.42-3.113 1.157-4.418'
        })
      ]
    )
}

const ServerIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M5.25 14.25h13.5m-13.5 0a3 3 0 01-3-3m3 3a3 3 0 100 6h13.5a3 3 0 100-6m-16.5-3a3 3 0 013-3h13.5a3 3 0 013 3m-19.5 0a4.5 4.5 0 01.9-2.7L5.737 5.1a3.375 3.375 0 012.7-1.35h7.126c1.062 0 2.062.5 2.7 1.35l2.587 3.45a4.5 4.5 0 01.9 2.7m0 0a3 3 0 01-3 3m0 3h.008v.008h-.008v-.008zm0-6h.008v.008h-.008v-.008zm-3 6h.008v.008h-.008v-.008zm0-6h.008v.008h-.008v-.008z'
        })
      ]
    )
}

const CalendarIcon = { render: () => h(Icon, { name: 'calendar' }) }
const ActivityIcon = { render: () => h(Icon, { name: 'trendingUp' }) }
const WarningIcon = { render: () => h(Icon, { name: 'exclamationTriangle' }) }
const LogIcon = { render: () => h(Icon, { name: 'document' }) }
const ChatIcon = { render: () => h(Icon, { name: 'chatBubble' }) }
const InviteIcon = { render: () => h(Icon, { name: 'userPlus' }) }
const FlowIcon = { render: () => h(Icon, { name: 'swap' }) }

const PluginIcon = {
  render: () => h(Icon, { name: 'cube' })
}

const MCPIcon = {
  render: () => h(Icon, { name: 'mcp' })
}

const BellIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M14.857 17.082a23.848 23.848 0 005.454-1.31A8.967 8.967 0 0118 9.75V9a6 6 0 10-12 0v.75a8.967 8.967 0 01-2.312 6.022c1.733.64 3.56 1.085 5.455 1.31m5.714 0a24.255 24.255 0 01-5.714 0m5.714 0a3 3 0 11-5.714 0'
        })
      ]
    )
}

const TicketIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M16.5 6v.75m0 3v.75m0 3v.75m0 3V18m-9-5.25h5.25M7.5 15h3M3.375 5.25c-.621 0-1.125.504-1.125 1.125v3.026a2.999 2.999 0 010 5.198v3.026c0 .621.504 1.125 1.125 1.125h17.25c.621 0 1.125-.504 1.125-1.125v-3.026a2.999 2.999 0 010-5.198V6.375c0-.621-.504-1.125-1.125-1.125H3.375z'
        })
      ]
    )
}

const CogIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M9.594 3.94c.09-.542.56-.94 1.11-.94h2.593c.55 0 1.02.398 1.11.94l.213 1.281c.063.374.313.686.645.87.074.04.147.083.22.127.324.196.72.257 1.075.124l1.217-.456a1.125 1.125 0 011.37.49l1.296 2.247a1.125 1.125 0 01-.26 1.431l-1.003.827c-.293.24-.438.613-.431.992a6.759 6.759 0 010 .255c-.007.378.138.75.43.99l1.005.828c.424.35.534.954.26 1.43l-1.298 2.247a1.125 1.125 0 01-1.369.491l-1.217-.456c-.355-.133-.75-.072-1.076.124a6.57 6.57 0 01-.22.128c-.331.183-.581.495-.644.869l-.213 1.28c-.09.543-.56.941-1.11.941h-2.594c-.55 0-1.02-.398-1.11-.94l-.213-1.281c-.062-.374-.312-.686-.644-.87a6.52 6.52 0 01-.22-.127c-.325-.196-.72-.257-1.076-.124l-1.217.456a1.125 1.125 0 01-1.369-.49l-1.297-2.247a1.125 1.125 0 01.26-1.431l1.004-.827c.292-.24.437-.613.43-.992a6.932 6.932 0 010-.255c.007-.378-.138-.75-.43-.99l-1.004-.828a1.125 1.125 0 01-.26-1.43l1.297-2.247a1.125 1.125 0 011.37-.491l1.216.456c.356.133.751.072 1.076-.124.072-.044.146-.087.22-.128.332-.183.582-.495.644-.869l.214-1.281z'
        }),
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M15 12a3 3 0 11-6 0 3 3 0 016 0z'
        })
      ]
    )
}

const OrderIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M9 12h3.75M9 15h3.75M9 18h3.75m3 .75H18a2.25 2.25 0 002.25-2.25V6.108c0-1.135-.845-2.098-1.976-2.192a48.424 48.424 0 00-1.123-.08m-5.801 0c-.065.21-.1.433-.1.664 0 .414.336.75.75.75h4.5a.75.75 0 00.75-.75 2.25 2.25 0 00-.1-.664m-5.8 0A2.251 2.251 0 0113.5 2.25H15a2.25 2.25 0 012.15 1.586m-5.8 0c-.376.023-.75.05-1.124.08C9.095 4.01 8.25 4.973 8.25 6.108V8.25m0 0H4.875c-.621 0-1.125.504-1.125 1.125v11.25c0 .621.504 1.125 1.125 1.125h9.75c.621 0 1.125-.504 1.125-1.125V9.375c0-.621-.504-1.125-1.125-1.125H8.25zM6.75 12h.008v.008H6.75V12zm0 3h.008v.008H6.75V15zm0 3h.008v.008H6.75V18z'
        })
      ]
    )
}

const OrderListIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M19.5 14.25v-2.625a3.375 3.375 0 00-3.375-3.375h-1.5A1.125 1.125 0 0113.5 7.125v-1.5a3.375 3.375 0 00-3.375-3.375H8.25m0 12.75h7.5m-7.5 3H12M10.5 2.25H5.625c-.621 0-1.125.504-1.125 1.125v17.25c0 .621.504 1.125 1.125 1.125h12.75c.621 0 1.125-.504 1.125-1.125V11.25a9 9 0 00-9-9z'
        })
      ]
    )
}

const SignalIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M9.348 14.651a3.75 3.75 0 010-5.303m5.304 0a3.75 3.75 0 010 5.303m-7.425 2.122a6.75 6.75 0 010-9.546m9.546 0a6.75 6.75 0 010 9.546M5.106 18.894c-3.808-3.807-3.808-9.98 0-13.788m13.788 0c3.808 3.807 3.808 9.98 0 13.788M12 12h.008v.008H12V12zm.375 0a.375.375 0 11-.75 0 .375.375 0 01.75 0z'
        })
      ]
    )
}

const ShieldIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M9 12.75L11.25 15 15 9.75m-3-7.036A11.959 11.959 0 013.598 6 11.99 11.99 0 003 9.749c0 5.592 3.824 10.29 9 11.623 5.176-1.332 9-6.03 9-11.622 0-1.31-.21-2.571-.598-3.751h-.152c-3.196 0-6.1-1.248-8.25-3.285z'
        })
      ]
    )
}

const PriceTagIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M9.568 3H5.25A2.25 2.25 0 003 5.25v4.318c0 .597.237 1.17.659 1.591l9.581 9.581c.699.699 1.78.872 2.607.33a18.095 18.095 0 005.223-5.223c.542-.827.369-1.908-.33-2.607L11.16 3.66A2.25 2.25 0 009.568 3z'
        }),
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'M6 6h.008v.008H6V6z'
        })
      ]
    )
}

// Public-settings flags go through the registry in utils/featureFlags.ts,
// which handles the opt-in vs opt-out fallback when settings haven't loaded
// yet. Admin-only flags (not in public settings) stay inline below.
const intelligence = useIntelligenceGroupsStore()
const flagChannelMonitor = makeSidebarFlag(FeatureFlags.channelMonitor)
const flagUserChannelStatus = () => flagChannelMonitor() || (!authStore.isSimpleMode && intelligence.groups.length > 0)
watch([() => authStore.user?.id, flagChannelMonitor], ([userId, monitor]) => {
  if (userId && !monitor && !authStore.isSimpleMode) void intelligence.load()
}, { immediate: true })
const flagPayment = makeSidebarFlag(FeatureFlags.payment)
const flagAvailableChannels = makeSidebarFlag(FeatureFlags.availableChannels)
const flagSubscription = makeSidebarFlag(FeatureFlags.subscription)

// 购买入口文案随站点计费模式切换：仅充值 → 「充值」，仅订阅 → 「订阅」，否则「充值/订阅」。
const purchaseNav = computed(() => {
  switch (resolveSiteBillingMode(appStore.cachedPublicSettings)) {
    case 'recharge_only':
      return { label: t('nav.recharge'), shortLabel: t('nav.rechargeShortcut') }
    case 'subscription_only':
      return { label: t('nav.subscribe'), shortLabel: t('nav.subscribeShortcut') }
    default:
      return { label: t('nav.buySubscription'), shortLabel: t('nav.purchaseShortcut') }
  }
})
const flagAffiliate = makeSidebarFlag(FeatureFlags.affiliate)
const flagRiskControl = makeSidebarFlag(FeatureFlags.riskControl)
const flagPluginManagement = makeSidebarFlag(FeatureFlags.pluginManagement)
const flagCodexTicket = makeSidebarFlag(FeatureFlags.codexTicket)
const flagMCP = makeSidebarFlag(FeatureFlags.mcp)
const flagOpsMonitoring = () => adminSettingsStore.opsMonitoringEnabled
const flagAdminPayment = () => adminSettingsStore.paymentEnabled
const flagBatchImageAccess = () => canUseBatchImage.value

function buildSelfNavItems(): NavItem[] {
  const items: NavItem[] = [
    { path: '/dashboard', label: t('nav.dashboard'), shortLabel: t('nav.dashboardShortcut'), icon: DashboardIcon },
    { path: '/keys', label: t('nav.apiKeys'), shortLabel: t('nav.keysShortcut'), icon: KeyIcon },
    { path: '/batch-image', label: t('nav.batchImage'), icon: BatchImageIcon, hideInSimpleMode: true, featureFlag: flagBatchImageAccess },
    { path: '/usage', label: t('nav.usage'), icon: ChartIcon, hideInSimpleMode: true },
    { path: '/available-channels', label: t('nav.availableChannels'), icon: ChannelIcon, featureFlag: flagAvailableChannels },
    { path: '/monitor', label: t('nav.channelStatus'), shortLabel: t('nav.monitorShortcut'), icon: SignalIcon, featureFlag: flagUserChannelStatus },
    { path: '/activities', label: t('activities.title'), icon: CalendarIcon },
    { path: '/subscriptions', label: t('nav.mySubscriptions'), icon: CreditCardIcon, hideInSimpleMode: true, featureFlag: flagSubscription },
    { path: '/purchase', ...purchaseNav.value, icon: RechargeSubscriptionIcon, hideInSimpleMode: true, featureFlag: flagPayment },
    { path: '/orders', label: t('nav.myOrders'), icon: OrderListIcon, hideInSimpleMode: true, featureFlag: flagPayment },
    { path: '/redeem', label: t('nav.redeem'), icon: GiftIcon, hideInSimpleMode: true },
    { path: '/affiliate', label: t('nav.affiliate'), icon: UsersIcon, hideInSimpleMode: true, featureFlag: flagAffiliate },
    { path: '/profile', label: t('nav.profile'), icon: UserIcon },
    { path: '/settings/mcp', label: t('mcp.title'), icon: MCPIcon, featureFlag: flagMCP },
    ...customMenuItemsForUser.value.map((item): NavItem => ({
      path: `/custom/${item.id}`,
      label: item.label,
      icon: null,
      iconSvg: item.icon_svg,
    })),
  ]
  return items
}

// finalizeNav 合并：featureFlag 过滤 + simple 模式过滤。
function finalizeNav(items: NavItem[]): NavItem[] {
  const visible = applyFeatureFlags(items)
  return authStore.isSimpleMode ? visible.filter(item => !item.hideInSimpleMode) : visible
}

// User navigation items (for regular users)
const userNavItems = computed((): NavItem[] => finalizeNav(buildSelfNavItems()))
// Custom menu items filtered by visibility
const customMenuItemsForUser = computed(() => {
  const items = appStore.cachedPublicSettings?.custom_menu_items ?? []
  return items
    .filter((item) => item.visibility === 'user')
    .sort((a, b) => a.sort_order - b.sort_order)
})

const customMenuItemsForAdmin = computed(() => {
  return adminSettingsStore.customMenuItems
    .filter((item) => item.visibility === 'admin')
    .sort((a, b) => a.sort_order - b.sort_order)
})

// Admin navigation items
const adminNavItems = computed((): NavItem[] => {
  const monitor: NavItem = {
    path: '/admin/channels/monitor', label: t('nav.channelMonitor'), icon: SignalIcon, featureFlag: flagChannelMonitor
  }
  const baseItems: NavItem[] = [
    { path: '/admin/dashboard', label: t('nav.dashboard'), shortLabel: t('nav.dashboardShortcut'), icon: DashboardIcon },
    { path: '/admin/ops', label: t('nav.ops'), icon: ActivityIcon, featureFlag: flagOpsMonitoring },
    { path: '/admin/users', label: t('nav.users'), icon: UsersIcon, hideInSimpleMode: true },
    { path: '/admin/direct-access', label: t('admin.directAccess.title'), icon: KeyIcon },
    { path: '/admin/user-tags', label: t('admin.userTags.title'), icon: PriceTagIcon, hideInSimpleMode: true },
    { path: '/admin/groups', label: t('nav.groups'), icon: FolderIcon },
    {
      path: '/admin/channels',
      label: t('nav.channelManagement'),
      icon: ChannelIcon,
      hideInSimpleMode: true,
      expandOnly: true,
      children: [
        { path: '/admin/channels/pricing', label: t('nav.channelPricing'), icon: PriceTagIcon },
        monitor,
        { path: '/admin/channels/cache-control', label: t('admin.cacheReport.title'), icon: ChartIcon },
        { path: '/admin/tests', label: t('nav.tests'), icon: TestIcon },
      ],
    },
    // 「仅充值」站点连管理端的「订阅管理」入口也一并收起（路由本身不拦截）。
    { path: '/admin/subscriptions', label: t('nav.subscriptions'), icon: CreditCardIcon, hideInSimpleMode: true, featureFlag: flagSubscription },
    { path: '/admin/accounts', label: t('nav.accounts'), icon: GlobeIcon },
    { path: '/admin/harvest-flow', label: t('admin.harvestFlow.title'), icon: FlowIcon, featureFlag: flagCodexTicket },
    { path: '/admin/plugins', label: t('nav.plugins'), icon: PluginIcon, featureFlag: flagPluginManagement },
    {
      path: '/admin/activities',
      label: t('nav.activityManagement'),
      icon: CalendarIcon,
      expandOnly: true,
      children: [
        { path: '/admin/activities', label: t('qqbot.activitiesTitle'), icon: CogIcon },
        { path: '/admin/activities/records', label: t('qqbot.recordsTitle'), icon: OrderListIcon },
        { path: '/admin/activities/reports', label: t('qqbot.reports.title'), icon: ChartIcon },
      ],
    },
    {
      path: '/admin/qqbot', label: t('qqbot.title'), icon: ChatIcon, expandOnly: true,
      children: [
        { path: '/admin/qqbot/overview', label: t('qqbot.workspace.overview'), icon: BellIcon },
        { path: '/admin/qqbot/config', activePaths: ['/admin/qqbot/setup'], label: t('qqbot.basicConfig'), icon: BellIcon },
        { path: '/admin/qqbot/groups', label: t('qqbot.workspace.groups'), icon: UsersIcon },
        { path: '/admin/qqbot/bindings', label: t('qqbot.workspace.members'), icon: UserIcon },
        { path: '/admin/qqbot/runtime', label: t('qqbot.workspace.records'), icon: OrderIcon },
      ],
    },
    { path: '/admin/announcements', label: t('nav.announcements'), icon: BellIcon },
    { path: '/admin/proxies', label: t('nav.proxies'), icon: ServerIcon },
    {
      path: '/admin/security-audit',
      label: t('nav.securityAudit'),
      icon: ShieldIcon,
      expandOnly: true,
      featureFlag: flagRiskControl,
      children: [
        { path: '/admin/risk-control', label: t('nav.contentModeration'), icon: ShieldIcon },
        { path: '/admin/prompt-audit', label: t('nav.promptAudit'), icon: ShieldIcon },
      ],
    },
    { path: '/admin/redeem', label: t('nav.redeemCodes'), icon: TicketIcon, hideInSimpleMode: true },
    { path: '/admin/promo-codes', label: t('nav.promoCodes'), icon: GiftIcon, hideInSimpleMode: true },
    {
      path: '/admin/affiliates',
      label: t('nav.affiliateManagement'),
      icon: InviteIcon,
      hideInSimpleMode: true,
      expandOnly: true,
      featureFlag: flagAffiliate,
      children: [
        { path: '/admin/affiliates/invites', label: t('nav.affiliateInviteRecords'), icon: UsersIcon },
        { path: '/admin/affiliates/rebates', label: t('nav.affiliateRebateRecords'), icon: OrderIcon },
        { path: '/admin/affiliates/transfers', label: t('nav.affiliateTransferRecords'), icon: CreditCardIcon },
      ],
    },
    {
      path: '/admin/orders',
      label: t('nav.orderManagement'),
      icon: OrderIcon,
      hideInSimpleMode: true,
      expandOnly: true,
      featureFlag: flagAdminPayment,
      children: [
        { path: '/admin/orders/dashboard', label: t('nav.paymentDashboard'), icon: ChartIcon },
        { path: '/admin/orders', label: t('nav.orderManagement'), icon: OrderIcon },
        { path: '/admin/orders/coupons', label: t('coupon.adminTitle'), icon: GiftIcon },
        { path: '/admin/orders/invoices', label: t('invoice.adminTitle'), icon: OrderListIcon },
        { path: '/admin/orders/plans', label: t('nav.paymentPlans'), icon: CreditCardIcon },
      ],
    },
    { path: '/admin/usage', label: t('nav.usage'), icon: ChartIcon },
    { path: '/admin/call-errors', label: t('nav.callErrors'), icon: WarningIcon },
    { path: '/admin/audit-logs', label: t('nav.auditLogs'), icon: LogIcon, hideInSimpleMode: true }
  ]

  // 简易模式隐藏渠道管理分组，单独保留监控配置。个人渠道入口仍在个人工作区。
  if (authStore.isSimpleMode) baseItems.push(monitor)
  baseItems.push({ path: '/admin/settings', label: t('nav.settings'), icon: CogIcon })
  for (const cm of customMenuItemsForAdmin.value) {
    baseItems.push({ path: `/custom/${cm.id}`, label: cm.label, icon: null, iconSvg: cm.icon_svg })
  }
  return finalizeNav(baseItems)
})

const tourIds: Record<string, string> = {
  '/admin/groups': 'sidebar-group-manage',
  '/admin/accounts': 'sidebar-channel-manage',
  '/admin/redeem': 'sidebar-wallet'
}

const items = computed(() => {
  if (isAdminWorkspace.value) return adminNavItems.value
  if (appStore.backendModeEnabled && !authStore.isAdmin) return []
  return userNavItems.value
})

// A single navigation tree keeps the onboarding targets unique across breakpoints.
const desktop = useMediaQuery('(min-width: 1024px)')
const compact = computed(() => desktop.value && items.value.length > 0 && appStore.sidebarCollapsed)
const toggleLabel = computed(() => t(compact.value ? 'nav.expandSidebar' : 'nav.collapseSidebar'))

// Pin only visible items. A disabled feature must not promote an unrelated link.
const primaryPaths = computed(() => isAdminWorkspace.value
  ? ['/admin/dashboard', '/admin/users', '/admin/groups', '/admin/accounts']
  : ['/dashboard', '/keys', '/usage', '/monitor', '/purchase'])
const primaryItems = computed(() => desktop.value ? [] : items.value.filter(item => primaryPaths.value.includes(item.path)))
const overflowItems = computed(() => items.value.filter(item => !primaryItems.value.includes(item)))
const overflowActive = computed(() => overflowItems.value.some(
  item => item.children ? isGroupActive(item) : isActive(item.path)
))

// On desktop the full menu is always visible. On mobile only unpinned links go in More.
const sections = computed(() => {
  const groups = isAdminWorkspace.value
    ? [
        { label: t('nav.workspaceSection'), paths: [...primaryPaths.value, '/admin/direct-access', '/admin/activities'] },
        { label: t('nav.operationsSection'), paths: ['/admin/ops', '/admin/channels', '/admin/channels/monitor', '/admin/proxies', '/admin/usage', '/admin/call-errors', '/admin/security-audit', '/admin/audit-logs'] },
        { label: t('nav.businessSection'), paths: ['/admin/user-tags', '/admin/subscriptions', '/admin/orders', '/admin/redeem', '/admin/promo-codes', '/admin/affiliates'] }
      ]
    : [
        { label: t('nav.workspaceSection'), paths: ['/dashboard', '/keys', '/usage', '/monitor', '/available-channels', '/batch-image', '/activities'] },
        { label: t('nav.billingSection'), paths: ['/purchase', '/subscriptions', '/orders', '/redeem', '/affiliate'] }
      ]
  // Keep custom links in their configured order and give new routes a safe default.
  const remaining = new Map(overflowItems.value.map(item => [item.path, item]))
  const result = groups.map(({ label, paths }) => {
    const entries: NavItem[] = []
    for (const path of paths) {
      const item = remaining.get(path)
      if (item) entries.push(item)
      remaining.delete(path)
    }
    return { label, items: entries }
  })
  result.push({ label: t('nav.settingsSection'), items: [...remaining.values()] })
  return result.filter(group => group.items.length)
})

const moreOpen = ref(false)
const moreButton = ref<HTMLElement | null>(null)
const moreMenuRef = ref<HTMLElement | null>(null)
const sidebarNavRef = ref<HTMLElement | null>(null)
const flyoutButton = ref<HTMLElement | null>(null)
const flyoutPath = ref('')
const tooltip = ref('')
const floatingStyle = ref({ top: '0px', left: '0px' })

function handleScroll() {
  if (desktop.value && sidebarNavRef.value) appStore.sidebarScrollTop = sidebarNavRef.value.scrollTop
  closeFloating()
}

function closeMore() {
  if (moreOpen.value && sidebarNavRef.value) appStore.mobileMenuScrollTop = sidebarNavRef.value.scrollTop
  moreOpen.value = false
}

async function toggleMore() {
  if (moreOpen.value) return closeMore()
  moreOpen.value = true
  await nextTick()
  if (sidebarNavRef.value) sidebarNavRef.value.scrollTop = appStore.mobileMenuScrollTop
}

function closeFloating() {
  tooltip.value = ''
  flyoutPath.value = ''
  flyoutButton.value = null
}

function closeMenus() {
  closeMore()
  closeFloating()
}

async function placeFloating(button: HTMLElement, selector: string) {
  await nextTick()
  const panel = button.closest('.sidebar-panel')?.querySelector(selector)
  if (!panel) return
  const { left, top } = getTooltipPosition(
    button.getBoundingClientRect(), panel.getBoundingClientRect(),
    window.innerWidth, window.innerHeight, 'right', 20
  )
  floatingStyle.value = { top: `${top}px`, left: `${left}px` }
}

function showLabel(event: Event, item: NavItem) {
  if (!compact.value || flyoutPath.value) return
  const anchor = (event.currentTarget as HTMLElement).firstElementChild
  if (!(anchor instanceof HTMLElement)) return
  tooltip.value = item.label
  void placeFloating(anchor, '.sidebar-tooltip')
}

function handleKeydown(event: KeyboardEvent) {
  if (event.key !== 'Escape') return
  if (moreOpen.value) moreButton.value?.focus()
  if (flyoutButton.value) flyoutButton.value.focus()
  closeMenus()
}

function handleOutside(event: Event) {
  const target = event.target as Node
  if (moreOpen.value && !moreMenuRef.value?.contains(target)) closeMore()
  if (flyoutButton.value && !flyoutButton.value.parentElement?.contains(target)) closeFloating()
}

// Pages remount AppLayout. Restore the sidebar without scrolling the document.
function restoreSidebar() {
  const list = sidebarNavRef.value
  if (!desktop.value || !list) return
  list.scrollTop = appStore.sidebarScrollTop
  const current = list.querySelector('.current')
  if (current) revealEntry(current)
}

function revealEntry(entry: Element) {
  const list = sidebarNavRef.value
  if (!list) return
  const bounds = list.getBoundingClientRect()
  const rect = entry.getBoundingClientRect()
  if (rect.top < bounds.top) list.scrollTop -= bounds.top - rect.top + 12
  else if (rect.bottom > bounds.bottom) {
    list.scrollTop += Math.min(rect.bottom - bounds.bottom + 12, rect.top - bounds.top)
  }
}

watch([() => route.fullPath, isAdminWorkspace, desktop], () => {
  closeMenus()
  groupExpandOverrides.value.clear()
})

watch(compact, closeFloating)
watch([desktop, compact, () => route.path, items], restoreSidebar, { flush: 'post' })

watch(() => authStore.isAdmin, admin => {
  if (admin) void adminSettingsStore.fetch()
}, { immediate: true })

onMounted(() => {
  document.addEventListener('keydown', handleKeydown)
  document.addEventListener('click', handleOutside)
  document.addEventListener('focusin', handleOutside)
  window.addEventListener('resize', closeFloating)
  restoreSidebar()
  void refreshBatchImageAccess()
})

onBeforeUnmount(() => {
  if (desktop.value && sidebarNavRef.value) appStore.sidebarScrollTop = sidebarNavRef.value.scrollTop
  closeMenus()
  document.removeEventListener('keydown', handleKeydown)
  document.removeEventListener('click', handleOutside)
  document.removeEventListener('focusin', handleOutside)
  window.removeEventListener('resize', closeFloating)
})

function isActive(path: string): boolean {
  return route.path === path || route.path.startsWith(path + '/')
}

function isChildActive(item: NavItem): boolean {
  return route.path === item.path || Boolean(item.activePaths?.includes(route.path))
}

function isGroupActive(item: NavItem): boolean {
  return !!item.children?.some(isChildActive)
}

function isGroupExpanded(item: NavItem): boolean {
  if (compact.value) return flyoutPath.value === item.path
  return groupExpandOverrides.value.get(item.path) ?? isGroupActive(item)
}

function toggleGroup(item: NavItem, event: MouseEvent) {
  if (!compact.value) {
    const expanding = !isGroupExpanded(item)
    groupExpandOverrides.value.set(item.path, expanding)
    if (desktop.value && expanding) {
      const entry = (event.currentTarget as HTMLElement).parentElement
      void nextTick(() => {
        if (entry) revealEntry(entry)
      })
    }
    return
  }
  if (isGroupExpanded(item)) return closeFloating()
  tooltip.value = ''
  flyoutPath.value = item.path
  flyoutButton.value = event.currentTarget as HTMLElement
  void placeFloating(flyoutButton.value, '.nav-flyout')
}
</script>

<style scoped>
.console-bar {
  @apply flex items-center justify-between gap-3;
  height: var(--console-bar-height);
}
.sidebar-panel {
  @apply min-w-0;
}
.sidebar-brand {
  @apply flex min-w-0 items-center gap-3 text-gray-900 dark:text-white;
}
.sidebar-brand :deep(.version-badge) {
  @apply min-w-0 whitespace-nowrap;
}
.sidebar-brand :deep(.version-badge > span),
.sidebar-brand :deep(.version-badge > button),
.sidebar-brand :deep(.version-badge > button > span:first-child) {
  @apply block max-w-full truncate;
}
.sidebar-brand :deep(.version-badge > button) {
  @apply flex items-center;
}
.sidebar-brand :deep(.version-badge-panel) {
  max-height: calc(100dvh - 6rem);
  overflow-y: auto;
}
.console-actions {
  @apply ml-auto flex shrink-0 items-center justify-end gap-1 sm:gap-2;
}
.sidebar-controls {
  @apply flex min-w-0 items-center gap-3;
}
.sidebar-toggle {
  @apply -ml-2 flex h-9 w-9 shrink-0 items-center justify-center rounded-lg text-gray-600 transition-colors hover:bg-gray-100 hover:text-gray-900 dark:text-dark-300 dark:hover:bg-dark-800 dark:hover:text-white;
}
.workspace-name {
  @apply hidden truncate border-l border-gray-200 pl-4 text-sm font-medium leading-4 text-gray-600 dark:border-dark-700 dark:text-dark-300 xl:block;
}
.nav-item {
  @apply flex w-full items-center gap-2.5 rounded-[10px] px-3 text-left text-sm font-medium text-gray-700 transition-colors hover:bg-gray-100/70 hover:text-gray-900 dark:text-dark-200 dark:hover:bg-dark-800 dark:hover:text-white;
  min-height: 2.375rem;
  padding-block: 0.375rem;
  overflow-wrap: anywhere;
}
.nav-icon {
  @apply h-[18px] w-[18px] shrink-0 text-gray-500 dark:text-dark-400;
}
.nav-chevron {
  @apply ml-auto shrink-0 text-gray-400 motion-safe:transition-transform;
}
.nav-item.has-current {
  @apply text-primary-700 dark:text-primary-300;
}
.nav-item.current {
  @apply bg-primary-50 font-semibold text-primary-700 dark:bg-primary-500/15 dark:text-primary-300;
}
.nav-item:is(.current, .has-current) .nav-icon,
.nav-item:hover .nav-icon,
.sidebar-svg-icon {
  color: inherit;
}
.sidebar-svg-icon :deep(svg) {
  display: block;
  width: 100%;
  height: 100%;
}
.nav-section {
  min-width: 0;
}
.nav-section h2,
.nav-flyout h3 {
  @apply mb-1.5 px-3 text-xs font-medium leading-5 text-gray-500 dark:text-dark-400;
}
.is-docked {
  @apply fixed inset-y-0 left-0 z-30 flex flex-col border-r border-gray-200/80 bg-white dark:border-dark-700/80 dark:bg-dark-900;
  width: var(--console-sidebar-width);
}
.is-docked .sidebar-brand {
  @apply shrink-0 border-b border-gray-200/80 px-5 dark:border-dark-700/80;
  height: var(--console-bar-height);
}
.is-docked .console-navigation,
.is-docked .nav-more {
  @apply flex min-h-0 flex-1 flex-col;
}
.sidebar-list {
  @apply min-h-0 flex-1 overflow-y-auto overscroll-contain px-3 pb-6 pt-4;
  scrollbar-width: thin;
}
.sidebar-list .nav-section + .nav-section {
  margin-top: 1.25rem;
}
.sidebar-list .nav-entry + .nav-entry,
.sidebar-list .nav-submenu .nav-item + .nav-item {
  margin-top: 2px;
}
.sidebar-list .nav-submenu:not(.nav-flyout) {
  @apply ml-5 mt-0.5 border-l border-gray-200 pl-2.5 dark:border-dark-700;
}
.sidebar-list .nav-submenu .nav-item {
  @apply min-h-[34px] px-2.5 text-[13px];
}
.is-compact .sidebar-brand {
  @apply justify-start px-4;
}
.is-compact .sidebar-brand > a span,
.is-compact .sidebar-brand > span,
.is-compact h2,
.is-compact .nav-label {
  @apply sr-only;
}
.is-compact .sidebar-brand :deep(.version-badge) {
  display: none;
}
.is-compact .sidebar-list {
  @apply px-2 pt-3;
}
.is-compact .nav-section + .nav-section {
  @apply mt-2.5 border-t border-gray-100 pt-2.5 dark:border-dark-800;
}
.is-compact .nav-entry > .nav-item {
  @apply relative h-10 w-10 justify-center p-0;
  margin-left: 4px;
}
.is-compact .nav-entry > .nav-item .nav-icon {
  @apply h-5 w-5;
}
.is-compact .nav-chevron {
  @apply absolute right-px h-2.5 w-2.5;
}
.sidebar-tooltip,
.nav-flyout {
  @apply fixed z-50;
}
.sidebar-tooltip {
  @apply pointer-events-none max-w-xs break-words rounded-lg bg-gray-900 px-2.5 py-1.5 text-xs font-medium text-white shadow-lg dark:bg-dark-700;
}
.nav-flyout {
  @apply w-56 overflow-y-auto overscroll-contain rounded-2xl border border-gray-200/80 bg-white p-2 shadow-lg dark:border-dark-700 dark:bg-dark-900;
  max-height: calc(100dvh - 2.5rem);
}
.nav-flyout h3 {
  @apply mb-1 px-2.5 pt-1;
}
@media (prefers-reduced-motion: no-preference) {
  .is-docked {
    transition: width 180ms ease;
  }
  /* Keep text at its final measure while the sidebar slides open. */
  .is-docked:not(.is-compact) .nav-section {
    min-width: calc(var(--console-sidebar-width) - 2rem);
  }
  .is-docked:not(.is-compact) .sidebar-list {
    overflow-x: hidden;
  }
}
@media (max-width: 1023px) {
  .console-bar:has(.console-navigation)::before {
    @apply pointer-events-none fixed inset-x-0 bottom-0 bg-gradient-to-t from-gray-50 via-gray-50/80 to-transparent dark:from-dark-950 dark:via-dark-950/80;
    content: '';
    height: calc(var(--console-bottom-offset) + 0.5rem);
  }
  .console-navigation {
    @apply fixed z-20 mx-auto flex max-w-lg items-stretch rounded-full border border-white/80 bg-white/95 p-1.5 backdrop-blur-xl dark:border-dark-600/80 dark:bg-dark-900/95;
    inset-inline: var(--console-gutter);
    bottom: var(--console-nav-gap);
    height: var(--console-nav-height);
    box-shadow: 0 6px 24px rgb(15 23 42 / 0.12), 0 1px 5px rgb(15 23 42 / 0.06);
  }
  .console-navigation > * {
    flex: 1 1 0;
    min-width: 0;
  }
  .nav-more {
    display: flex;
  }
  .console-link {
    @apply flex flex-col items-center justify-center gap-0.5 rounded-full py-1 text-[11px] font-medium leading-4 text-gray-600 transition-colors dark:text-dark-300;
  }
  .console-link span {
    @apply max-w-full truncate;
  }
  .console-link.selected {
    @apply bg-primary-50 font-semibold text-primary-600 dark:bg-primary-400/15 dark:text-primary-300;
  }
  .nav-more-menu {
    @apply absolute -inset-x-px bottom-full mb-2.5 grid grid-cols-3 items-start gap-2 overflow-y-auto overscroll-contain rounded-3xl border border-gray-200/80 bg-white p-3.5 shadow-xl dark:border-dark-700 dark:bg-dark-800;
    max-height: calc(100dvh - var(--console-bar-height) - var(--console-bottom-offset) - 1.25rem);
  }
  .nav-item {
    @apply min-h-11 gap-2 px-2.5 py-2.5 text-[13px] leading-5;
  }
  .nav-icon {
    @apply h-4 w-4;
  }
  .nav-submenu {
    @apply ml-3 border-l pl-1;
  }
}
@media (max-width: 359px) {
  .console-navigation {
    inset-inline: 0.5rem;
  }
  .console-link {
    font-size: 10px;
  }
}
@media (max-width: 639px) {
  .console-bar {
    @apply gap-x-1;
  }
  .nav-more-menu {
    @apply grid-cols-1 gap-2 p-3;
  }
  .nav-section + .nav-section {
    @apply border-t border-gray-100 pt-3 dark:border-dark-700;
  }
  .nav-section, .nav-submenu {
    @apply grid grid-cols-2 gap-x-1;
  }
  .nav-entry {
    display: contents;
  }
  .nav-section > h2, .nav-submenu {
    @apply col-span-full;
  }
  .nav-item {
    @apply gap-1.5 px-2;
  }
}
@media (max-width: 639px), (min-width: 1024px) {
  .sidebar-brand {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    column-gap: 0.625rem;
    row-gap: 0;
    align-content: center;
  }
  .sidebar-brand > a {
    display: contents;
  }
  .sidebar-brand > a:focus-visible img {
    @apply rounded-lg outline outline-2 outline-offset-2 outline-primary-500;
  }
  .sidebar-brand img {
    grid-row: 1 / 3;
  }
  .sidebar-brand > a span {
    @apply col-start-2 text-lg leading-5;
  }
  .sidebar-brand > span,
  .sidebar-brand :deep(.version-badge) {
    @apply static col-start-2 min-w-0 text-[11px] leading-[14px];
  }
  .sidebar-brand :deep(.version-badge > button),
  .sidebar-brand :deep(.version-badge > span) {
    @apply max-w-full rounded bg-transparent p-0 text-left text-[11px] leading-[14px];
  }
  .sidebar-brand :deep(.version-badge-panel) {
    top: calc(var(--console-bar-height) - 0.25rem);
    left: 0.75rem;
    width: min(20rem, 100vw - 1.5rem);
  }
  .is-compact .sidebar-brand {
    display: flex;
  }
}
</style>
