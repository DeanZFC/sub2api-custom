<template>
  <div :class="flat ? '' : 'card overflow-hidden'">
    <div
      v-if="showIpGeoToolbar"
      class="flex items-center justify-end gap-2 border-b border-gray-200 px-4 py-2 dark:border-dark-700"
    >
      <span v-if="pendingIpCount > 0" class="text-xs text-gray-500 dark:text-gray-400">
        {{ t('usage.ipGeo.pending', { count: pendingIpCount }) }}
      </span>
      <button
        type="button"
        class="inline-flex items-center gap-1 rounded px-2 py-1 text-xs font-medium text-primary-600 transition-colors hover:bg-primary-50 disabled:cursor-not-allowed disabled:opacity-50 dark:text-primary-400 dark:hover:bg-primary-900/30"
        :disabled="ipGeoBatchLoading || pendingIpCount === 0"
        @click="handleBatchFetchIpGeo"
      >
        {{ ipGeoBatchLoading ? t('usage.ipGeo.batchFetching') : t('usage.ipGeo.batchFetch') }}
      </button>
    </div>
    <div class="overflow-auto">
      <DataTable
        :columns="columns"
        :data="data"
        :loading="loading"
        :server-side-sort="serverSideSort"
        :default-sort-key="defaultSortKey"
        :default-sort-order="defaultSortOrder"
        @sort="(key, order) => $emit('sort', key, order)"
      >
        <template #cell-user="{ row }">
          <span v-if="row.inbound_endpoint === '/internal/channel-quality' && !row.user_id" class="badge badge-primary">{{ t('admin.tests.experience.scheduled') }}</span>
          <span v-else-if="row.inbound_endpoint === '/internal/group-probe' && !row.user_id" class="badge badge-primary">{{ t('channelMonitorV2.probes.title') }}</span>
          <div v-else class="text-sm">
            <button
              v-if="row.user?.email"
              class="font-medium text-primary-600 underline decoration-dashed underline-offset-2 transition-colors hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300"
              @click="$emit('userClick', row.user_id, row.user?.email)"
              :title="t('admin.usage.clickToViewBalance')"
            >
              {{ row.user.email }}
            </button>
            <span v-else class="font-medium text-gray-900 dark:text-white">-</span>
            <span v-if="row.user?.deleted_at" class="ml-1 inline-flex items-center rounded px-1 py-px text-[10px] font-medium leading-tight bg-rose-100 text-rose-600 ring-1 ring-inset ring-rose-200 dark:bg-rose-500/20 dark:text-rose-400 dark:ring-rose-500/30">
              {{ t('admin.usage.userDeletedBadge') }}
            </span>
            <span class="ml-1 text-gray-500 dark:text-gray-400">#{{ row.user_id }}</span>
          </div>
        </template>

        <template #cell-username="{ row }">
          <span v-if="row.user?.username?.trim()" class="text-sm text-gray-900 dark:text-white">{{ row.user.username.trim() }}</span>
          <span v-else class="text-sm text-gray-400 dark:text-gray-500">-</span>
        </template>

        <template #cell-api_key="{ row }">
          <span class="text-sm text-gray-900 dark:text-white">{{ row.api_key?.name || '-' }}</span>
        </template>

        <template #cell-account="{ row }">
          <span class="text-sm text-gray-900 dark:text-white">{{ row.account?.name || '-' }}</span>
        </template>

        <template v-if="$slots['cell-channel_tag']" #cell-channel_tag="{ row }">
          <slot name="cell-channel_tag" :row="row" />
        </template>

        <template #cell-model="{ row }">
          <div class="space-y-0.5 text-xs">
            <div v-if="row.model_mapping_chain && row.model_mapping_chain.includes('→')" class="space-y-0.5">
              <div v-for="(step, i) in row.model_mapping_chain.split('→')" :key="i"
                   class="break-all"
                   :class="i === 0 ? 'font-medium text-gray-900 dark:text-white' : 'text-gray-500 dark:text-gray-400'"
                   :style="i > 0 ? `padding-left: ${i * 0.75}rem` : ''">
                <span v-if="i > 0" class="mr-0.5">↳</span>{{ step }}
              </div>
            </div>
            <div v-else-if="row.upstream_model && row.upstream_model !== row.model" class="space-y-0.5">
              <div class="break-all font-medium text-gray-900 dark:text-white">
                {{ row.model }}
              </div>
              <div class="break-all text-gray-500 dark:text-gray-400">
                <span class="mr-0.5">↳</span>{{ row.upstream_model }}
              </div>
            </div>
            <div v-else-if="row.response_model && row.response_model !== row.model" class="space-y-0.5">
              <div class="break-all font-medium text-gray-900 dark:text-white">
                {{ row.model }}
              </div>
              <div class="break-all text-gray-500 dark:text-gray-400" :title="t('usage.responseModel')">
                <span class="mr-0.5">↳</span>{{ row.response_model }}
              </div>
            </div>
            <span v-else class="font-medium text-gray-900 dark:text-white">{{ row.model }}</span>
            <div
              v-if="row.upstream_model_mismatch === true && row.upstream_response_model"
              class="break-all pl-3 text-[11px]"
              :class="isLikelyModelVariant(row) ? 'text-amber-600 dark:text-amber-400' : 'text-orange-600 dark:text-orange-400'"
              :title="modelAuditTitle(row)"
            >
              <span class="mr-1">↳ {{ t('usage.upstreamResponseModel') }}:</span>{{ row.upstream_response_model }}
              <span
                class="ml-1 inline-flex rounded px-1 py-px text-[10px] font-medium ring-1 ring-inset"
                :class="isLikelyModelVariant(row)
                  ? 'bg-amber-50 text-amber-700 ring-amber-200 dark:bg-amber-500/10 dark:text-amber-300 dark:ring-amber-500/30'
                  : 'bg-orange-50 text-orange-700 ring-orange-200 dark:bg-orange-500/10 dark:text-orange-300 dark:ring-orange-500/30'"
              >
                {{ isLikelyModelVariant(row) ? t('usage.modelVariant') : t('usage.modelMismatch') }}
              </span>
            </div>
          </div>
        </template>

        <template #cell-reasoning_effort="{ row }">
          <div v-if="hasReasoningEffortMapping(row)" data-testid="reasoning-effort-cell" class="space-y-0.5 text-xs">
            <div class="font-medium text-gray-900 dark:text-white">
              {{ formatReasoningEffort(row.reasoning_effort) }}
            </div>
            <div class="text-gray-500 dark:text-gray-400">
              <span class="mr-0.5">↳</span>{{ formatReasoningEffort(row.upstream_reasoning_effort) }}
            </div>
          </div>
          <span v-else data-testid="reasoning-effort-cell" class="text-sm text-gray-900 dark:text-white">
            {{ formatReasoningEffort(row.reasoning_effort) }}
          </span>
        </template>

        <template #cell-endpoint="{ row }">
          <div class="max-w-[320px] space-y-1 text-xs">
            <div class="break-all text-gray-700 dark:text-gray-300">
              <span class="font-medium text-gray-500 dark:text-gray-400">{{ t('usage.inbound') }}:</span>
              <span class="ml-1">{{ row.inbound_endpoint?.trim() || '-' }}</span>
            </div>
            <div v-if="showUpstreamEndpoint" class="break-all text-gray-700 dark:text-gray-300">
              <span class="font-medium text-gray-500 dark:text-gray-400">{{ t('usage.upstream') }}:</span>
              <span class="ml-1">{{ row.upstream_endpoint?.trim() || '-' }}</span>
            </div>
          </div>
        </template>

        <template #cell-group="{ row }">
          <span v-if="row.group" class="inline-flex items-center rounded px-2 py-0.5 text-xs font-medium bg-indigo-100 text-indigo-800 dark:bg-indigo-900 dark:text-indigo-200">
            {{ row.group.name }}
          </span>
          <span v-else class="text-sm text-gray-400 dark:text-gray-500">-</span>
        </template>

        <template #cell-stream="{ row }">
          <div class="flex flex-wrap items-center gap-1">
            <span data-testid="request-type-badge" class="inline-flex items-center rounded px-2 py-0.5 text-xs font-medium" :class="getRequestTypeBadgeClass(row)">
              {{ getRequestTypeLabel(row) }}
            </span>
            <span
              v-if="row.native_compaction_v2"
              data-testid="native-compaction-badge"
              class="inline-flex items-center rounded bg-teal-100 px-2 py-0.5 text-xs font-medium text-teal-800 dark:bg-teal-900 dark:text-teal-200"
            >
              {{ t('usage.nativeCompactionV2') }}
            </span>
          </div>
        </template>

        <template #cell-billing_mode="{ row }">
          <span class="inline-flex items-center rounded px-2 py-0.5 text-xs font-medium" :class="getBillingModeBadgeClass(getDisplayBillingMode(row))">
            {{ getBillingModeLabel(getDisplayBillingMode(row), t) }}
          </span>
        </template>

        <template #cell-tokens="{ row }">
          <!-- 图片生成请求（仅按次计费时显示图片格式） -->
          <div v-if="isImageUsage(row)" class="flex items-center gap-1.5">
            <svg class="h-4 w-4 text-indigo-500" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16l4.586-4.586a2 2 0 012.828 0L16 16m-2-2l1.586-1.586a2 2 0 012.828 0L20 14m-6-6h.01M6 20h12a2 2 0 002-2V6a2 2 0 00-2-2H6a2 2 0 00-2 2v12a2 2 0 002 2z" />
            </svg>
            <span class="font-medium text-gray-900 dark:text-white">{{ row.image_count }}{{ t('usage.imageUnit') }}</span>
            <span class="text-gray-400">({{ formatImageBillingSize(row, t) }})</span>
          </div>
          <!-- Token 请求 -->
          <div v-else class="flex items-center gap-1.5">
            <div class="space-y-1 text-sm">
              <div class="flex items-center gap-2">
                <div class="inline-flex items-center gap-1">
                  <Icon name="arrowDown" size="sm" class="h-3.5 w-3.5 text-emerald-500" />
                  <span class="font-medium text-gray-900 dark:text-white">{{ formatQualityToken(row, 'input_tokens') }}</span>
                </div>
                <div class="inline-flex items-center gap-1">
                  <Icon name="arrowUp" size="sm" class="h-3.5 w-3.5 text-violet-500" />
                  <span class="font-medium text-gray-900 dark:text-white">{{ formatQualityToken(row, 'output_tokens') }}</span>
                </div>
              </div>
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1 md:flex-nowrap">
                <div
                  data-testid="cache-hit-rate-cell"
                  class="inline-flex cursor-help items-center gap-1"
                  :title="`${t('usage.cacheHitRate')}: ${formatRowCacheHitRate(row, 2)}`"
                >
                  <svg class="h-3.5 w-3.5 text-sky-500" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 8h14M5 8a2 2 0 110-4h14a2 2 0 110 4M5 8v10a2 2 0 002 2h10a2 2 0 002-2V8m-9 4h4" /></svg>
                  <span class="font-medium text-sky-600 dark:text-sky-400">{{ formatRowCacheHitRate(row) }}</span>
                </div>
                <slot name="cache-action" :row="row" />
                <div v-if="row.cache_read_tokens > 0" data-testid="cache-read-tokens-cell" class="inline-flex items-center gap-1">
                  <svg class="h-3.5 w-3.5 text-sky-500" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 8h14M5 8a2 2 0 110-4h14a2 2 0 110 4M5 8v10a2 2 0 002 2h10a2 2 0 002-2V8m-9 4h4" /></svg>
                  <span class="font-medium text-sky-600 dark:text-sky-400">{{ formatCacheTokens(row.cache_read_tokens) }}</span>
                </div>
                <div v-if="row.cache_creation_tokens > 0" data-testid="cache-creation-tokens-cell" class="inline-flex items-center gap-1">
                  <svg class="h-3.5 w-3.5 text-amber-500" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M11 5H6a2 2 0 00-2 2v11a2 2 0 002 2h11a2 2 0 002-2v-5m-1.414-9.414a2 2 0 112.828 2.828L11.828 15H9v-2.828l8.586-8.586z" /></svg>
                  <span class="font-medium text-amber-600 dark:text-amber-400">{{ formatCacheTokens(row.cache_creation_tokens) }}</span>
                  <span v-if="row.cache_creation_1h_tokens > 0" class="inline-flex items-center rounded px-1 py-px text-[10px] font-medium leading-tight bg-orange-100 text-orange-600 ring-1 ring-inset ring-orange-200 dark:bg-orange-500/20 dark:text-orange-400 dark:ring-orange-500/30">1h</span>
                  <span v-if="(row.cache_creation_12h_tokens ?? 0) > 0" class="inline-flex items-center rounded px-1 py-px text-[10px] font-medium leading-tight bg-orange-100 text-orange-600 ring-1 ring-inset ring-orange-200 dark:bg-orange-500/20 dark:text-orange-400 dark:ring-orange-500/30">12h</span>
                  <span v-if="row.cache_ttl_overridden" :title="t('usage.cacheTtlOverriddenHint')" class="inline-flex items-center rounded px-1 py-px text-[10px] font-medium leading-tight bg-rose-100 text-rose-600 ring-1 ring-inset ring-rose-200 dark:bg-rose-500/20 dark:text-rose-400 dark:ring-rose-500/30 cursor-help">R</span>
                </div>
              </div>
              <div v-if="hasImageInputTokens(row)" class="flex items-center gap-2">
                <div class="inline-flex items-center gap-1">
                  <svg class="h-3.5 w-3.5 text-fuchsia-500" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16l4.586-4.586a2 2 0 012.828 0L16 16m-2-2l1.586-1.586a2 2 0 012.828 0L20 14m-6-6h.01M6 20h12a2 2 0 002-2V6a2 2 0 00-2-2H6a2 2 0 00-2 2v12a2 2 0 002 2z" /></svg>
                  <span class="font-medium text-fuchsia-600 dark:text-fuchsia-400">{{ row.image_input_tokens.toLocaleString() }}</span>
                </div>
              </div>
              <div v-if="hasImageOutputTokens(row)" class="flex items-center gap-2">
                <div class="inline-flex items-center gap-1">
                  <svg class="h-3.5 w-3.5 text-pink-500" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M4 16l4.586-4.586a2 2 0 012.828 0L16 16m-2-2l1.586-1.586a2 2 0 012.828 0L20 14m-6-6h.01M6 20h12a2 2 0 002-2V6a2 2 0 00-2-2H6a2 2 0 00-2 2v12a2 2 0 002 2z" /></svg>
                  <span class="font-medium text-pink-600 dark:text-pink-400">{{ row.image_output_tokens.toLocaleString() }}</span>
                </div>
              </div>
            </div>
            <!-- Token Detail Tooltip -->
            <button
              type="button"
              class="group relative"
              :aria-label="hasCacheAdjustment(row) ? `${t('usage.tokenDetails')} · ${cacheAdjustmentLabel(row)}` : t('usage.tokenDetails')"
              :aria-expanded="tokenTooltipVisible && tokenTooltipData === row"
              @mouseenter="showTokenTooltip($event, row)"
              @mouseleave="hideTokenTooltip"
              @click.stop="toggleDetailsTooltip($event, row, 'token')"
            >
              <span
                v-if="hasCacheAdjustment(row)"
                data-testid="cache-adjustment-badge"
                class="inline-flex cursor-help whitespace-nowrap rounded bg-indigo-100 px-1.5 py-0.5 text-[11px] font-medium text-indigo-700 group-hover:bg-indigo-200 dark:bg-indigo-500/20 dark:text-indigo-300 dark:group-hover:bg-indigo-500/30"
              >{{ cacheAdjustmentLabel(row) }}</span>
              <div v-else class="flex h-4 w-4 cursor-help items-center justify-center rounded-full bg-gray-100 transition-colors group-hover:bg-blue-100 dark:bg-gray-700 dark:group-hover:bg-blue-900/50">
                <Icon name="infoCircle" size="xs" class="text-gray-400 group-hover:text-blue-500 dark:text-gray-500 dark:group-hover:text-blue-400" />
              </div>
            </button>
          </div>
        </template>

        <template #cell-cost="{ row }">
          <div class="text-sm">
            <div class="flex items-center gap-1.5">
              <span v-if="showAccountBilling && row.quality_usage" class="font-medium text-orange-600 dark:text-orange-400" :title="t('usage.accountBilled')">
                {{ formatAccountCost(row, 6) }}
              </span>
              <span v-else class="font-medium text-green-600 dark:text-green-400">${{ row.actual_cost?.toFixed(6) || '0.000000' }}</span>
              <span
                v-if="row.service_tier_surcharge_waived"
                :title="t('usage.freeFastBillingHint')"
                class="inline-flex whitespace-nowrap rounded bg-emerald-100 px-1.5 py-0.5 text-[10px] font-semibold leading-tight text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300"
              >{{ freeTierLabel(row) }}</span>
              <span
                v-if="row.long_context_billing_applied"
                data-testid="long-context-billing-marker"
                :title="t('admin.usage.longContextPricingTooltip')"
                class="inline-flex items-center rounded px-1 py-px text-[10px] font-semibold leading-tight bg-amber-100 text-amber-700 ring-1 ring-inset ring-amber-200 dark:bg-amber-500/20 dark:text-amber-300 dark:ring-amber-500/30"
              >{{ t('admin.usage.longContext') }}</span>
              <!-- Cost Detail Tooltip -->
              <button
                type="button"
                class="group relative"
                :aria-label="t('usage.costDetails')"
                :aria-expanded="tooltipVisible && tooltipData === row"
                @mouseenter="showTooltip($event, row)"
                @mouseleave="hideTooltip"
                @click.stop="toggleDetailsTooltip($event, row, 'cost')"
              >
                <div class="flex h-4 w-4 cursor-help items-center justify-center rounded-full bg-gray-100 transition-colors group-hover:bg-blue-100 dark:bg-gray-700 dark:group-hover:bg-blue-900/50">
                  <Icon name="infoCircle" size="xs" class="text-gray-400 group-hover:text-blue-500 dark:text-gray-500 dark:group-hover:text-blue-400" />
                </div>
              </button>
            </div>
            <div v-if="showAccountBilling && !row.quality_usage && row.account_rate_multiplier != null" class="mt-0.5 text-[11px] text-orange-500 dark:text-orange-400">
              A {{ formatAccountCost(row, 6) }}
            </div>
          </div>
        </template>

        <!-- 色条上端随首字档、下端随转发耗时档，保持与原有延迟指标一致。 -->
        <template #cell-latency="{ row }">
          <div class="flex items-stretch gap-2">
            <span
              class="w-1 shrink-0 rounded-full"
              :class="row.first_token_ms != null
                ? ['bg-gradient-to-b from-40% to-60%', LATENCY_BAR_FROM_CLASSES[firstTokenSeverity(row.first_token_ms)], LATENCY_BAR_TO_CLASSES[durationSeverity(row.duration_ms ?? 0)]]
                : LATENCY_BAR_CLASSES[durationSeverity(row.duration_ms ?? 0)]"
              aria-hidden="true"
            ></span>
            <div class="grid grid-cols-[max-content_max-content] items-baseline gap-x-2 gap-y-0.5 text-xs">
              <span class="text-gray-400 dark:text-gray-500">{{ t('usage.latencyFirstToken') }}</span>
              <span v-if="row.first_token_ms != null" class="font-medium tabular-nums" :class="LATENCY_TEXT_CLASSES[firstTokenSeverity(row.first_token_ms)]">{{ formatDuration(row.first_token_ms) }}</span>
              <span v-else class="text-gray-400 dark:text-gray-500">-</span>
              <span class="text-gray-400 dark:text-gray-500">{{ showRequestDuration ? t('admin.usage.forwardDuration') : t('usage.latencyDuration') }}</span>
              <span class="font-medium tabular-nums" :class="LATENCY_TEXT_CLASSES[durationSeverity(row.duration_ms ?? 0)]">{{ formatDuration(row.duration_ms) }}</span>
              <template v-if="showRequestDuration">
                <span class="cursor-help text-gray-400 dark:text-gray-500" :title="t('admin.usage.requestDurationHint')">{{ t('admin.usage.requestDuration') }}</span>
                <span
                  data-testid="request-duration"
                  class="font-medium tabular-nums"
                  :class="row.request_duration_ms == null ? 'text-gray-400 dark:text-gray-500' : LATENCY_TEXT_CLASSES[durationSeverity(row.request_duration_ms)]"
                >{{ formatDuration(row.request_duration_ms) }}</span>
              </template>
              <span class="text-gray-400 dark:text-gray-500" :title="showRequestDuration ? t('admin.usage.outputTpsHint') : t('usage.outputTpsHint')">{{ t('usage.outputTps') }}</span>
              <span data-testid="output-tps" class="font-medium tabular-nums text-gray-700 dark:text-gray-300">{{ formatUsageOutputRate(row) }}</span>
            </div>
          </div>
        </template>

        <template #cell-http_status="{ value }">{{ value ?? '—' }}</template>

        <template #cell-created_at="{ value }">
          <span class="text-sm text-gray-600 dark:text-gray-400">{{ formatDateTime(value) }}</span>
        </template>

        <template #cell-request_id="{ row }">
          <div v-if="row.request_id" class="flex max-w-[160px] items-center gap-1.5">
            <span class="truncate font-mono text-xs text-gray-500 dark:text-gray-400" :title="row.request_id">
              {{ row.request_id }}
            </span>
            <button
              type="button"
              class="shrink-0 rounded p-0.5 text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700 dark:hover:text-gray-300"
              :class="copiedRequestId === row.request_id ? 'text-green-500 hover:text-green-500' : ''"
              :title="copiedRequestId === row.request_id ? t('keys.copied') : t('keys.copyToClipboard')"
              @click="copyRequestId(row.request_id)"
            >
              <Icon :name="copiedRequestId === row.request_id ? 'check' : 'copy'" size="sm" class="h-3.5 w-3.5" />
            </button>
          </div>
          <span v-else class="text-sm text-gray-400 dark:text-gray-500">-</span>
        </template>

        <template #cell-upstream_request_id="{ row }">
          <div v-if="row.upstream_request_id" class="flex max-w-[160px] items-center gap-1.5">
            <span class="truncate font-mono text-xs text-gray-500 dark:text-gray-400" :title="row.upstream_request_id">
              {{ row.upstream_request_id }}
            </span>
            <button
              type="button"
              class="shrink-0 rounded p-0.5 text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700 dark:hover:text-gray-300"
              :class="copiedRequestId === row.upstream_request_id ? 'text-green-500 hover:text-green-500' : ''"
              :title="copiedRequestId === row.upstream_request_id ? t('keys.copied') : t('keys.copyToClipboard')"
              @click="copyUpstreamRequestId(row.upstream_request_id)"
            >
              <Icon :name="copiedRequestId === row.upstream_request_id ? 'check' : 'copy'" size="sm" class="h-3.5 w-3.5" />
            </button>
          </div>
          <span v-else class="text-sm text-gray-400 dark:text-gray-500">-</span>
        </template>

        <template #cell-user_agent="{ row }">
          <span v-if="row.user_agent" class="text-sm text-gray-600 dark:text-gray-400 block max-w-[320px] truncate" :title="row.user_agent">{{ formatUserAgent(row.user_agent) }}</span>
          <span v-else class="text-sm text-gray-400 dark:text-gray-500">-</span>
        </template>

        <template #cell-ip_address="{ row }">
          <div v-if="row.ip_address">
            <span class="text-sm font-mono text-gray-600 dark:text-gray-400">{{ row.ip_address }}</span>
            <IpGeoCell :ip="row.ip_address" />
          </div>
          <span v-else class="text-sm text-gray-400 dark:text-gray-500">-</span>
        </template>

        <template #empty><EmptyState :message="t('usage.noRecords')" /></template>
      </DataTable>
    </div>
  </div>

  <!-- Token Tooltip Portal -->
  <Teleport to="body">
    <div
      v-if="tokenTooltipVisible"
      ref="tokenTooltipElement"
      role="tooltip"
      data-testid="token-details-tooltip"
      class="fixed z-[9999] overflow-y-auto overscroll-contain rounded-lg border border-gray-700 bg-gray-900 text-xs text-white shadow-xl dark:border-gray-600 dark:bg-gray-800"
      :style="tooltipStyle"
      @mouseleave="hideTokenTooltip"
    >
      <div class="break-words px-3 py-2.5 [overflow-wrap:anywhere]">
        <div class="space-y-1.5">
          <div>
            <table
              v-if="cacheComparison"
              data-testid="cache-adjustment-comparison"
              class="mb-1.5 w-full border-b border-gray-700 text-right tabular-nums [&_td]:pl-3 [&_th:first-child]:text-left"
            >
              <thead class="text-gray-300">
                <tr>
                  <th scope="col" class="pb-1">{{ t('usage.tokenDetails') }}</th>
                  <th scope="col" class="pb-1 pl-3">{{ t('usage.upstream') }}</th>
                  <th scope="col" class="pb-1 pl-3">{{ t('usage.billed') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="item in cacheComparison" :key="item.label" class="last:[&>*]:pb-1.5">
                  <th scope="row" class="font-normal text-gray-400">{{ item.label }}</th>
                  <td class="font-medium text-sky-300">{{ item.upstream }}</td>
                  <td class="font-medium text-violet-300">{{ item.billed }}</td>
                </tr>
              </tbody>
            </table>
            <div v-else class="text-xs font-semibold text-gray-300 mb-1">{{ t('usage.tokenDetails') }}</div>
            <div v-if="!cacheComparison && tokenTooltipData && tokenTooltipData.input_tokens > 0 && !hasImageInputTokens(tokenTooltipData)" class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('admin.usage.inputTokens') }}</span>
              <span class="font-medium text-white">{{ tokenTooltipData.input_tokens.toLocaleString() }}</span>
            </div>
            <div v-if="tokenTooltipData && hasImageInputTokens(tokenTooltipData) && textInputTokens(tokenTooltipData) > 0" class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('admin.usage.inputTokens') }}</span>
              <span class="font-medium text-white">{{ textInputTokens(tokenTooltipData).toLocaleString() }}</span>
            </div>
            <div v-if="tokenTooltipData && hasImageInputTokens(tokenTooltipData)" class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('usage.imageInputTokens') }}</span>
              <span class="font-medium text-fuchsia-300">{{ tokenTooltipData.image_input_tokens.toLocaleString() }}</span>
            </div>
            <div v-if="tokenTooltipData && tokenTooltipData.output_tokens > 0 && !hasImageOutputTokens(tokenTooltipData)" class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('admin.usage.outputTokens') }}</span>
              <span class="font-medium text-white">{{ tokenTooltipData.output_tokens.toLocaleString() }}</span>
            </div>
            <div v-if="tokenTooltipData && hasImageOutputTokens(tokenTooltipData) && textOutputTokens(tokenTooltipData) > 0" class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('admin.usage.outputTokens') }}</span>
              <span class="font-medium text-white">{{ textOutputTokens(tokenTooltipData).toLocaleString() }}</span>
            </div>
            <div v-if="tokenTooltipData && hasImageOutputTokens(tokenTooltipData)" class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('usage.imageOutputTokens') }}</span>
              <span class="font-medium text-pink-300">{{ tokenTooltipData.image_output_tokens.toLocaleString() }}</span>
            </div>
            <div v-if="tokenTooltipData && tokenTooltipData.cache_creation_tokens > 0">
              <!-- Expand only the lifetimes reported by the upstream. -->
              <template v-if="tokenTooltipData.cache_creation_5m_tokens > 0 || tokenTooltipData.cache_creation_1h_tokens > 0 || (tokenTooltipData.cache_creation_30m_tokens ?? 0) > 0 || (tokenTooltipData.cache_creation_12h_tokens ?? 0) > 0">
                <div v-if="tokenTooltipData.cache_creation_5m_tokens > 0" class="flex items-center justify-between gap-4">
                  <span class="text-gray-400 flex items-center gap-1.5">
                    {{ t('admin.usage.cacheCreation5mTokens') }}
                    <span class="inline-flex items-center rounded px-1 py-px text-[10px] font-medium leading-tight bg-amber-500/20 text-amber-400 ring-1 ring-inset ring-amber-500/30">5m</span>
                  </span>
                  <span class="font-medium text-white">{{ tokenTooltipData.cache_creation_5m_tokens.toLocaleString() }}</span>
                </div>
                <div v-if="tokenTooltipData.cache_creation_1h_tokens > 0" class="flex items-center justify-between gap-4">
                  <span class="text-gray-400 flex items-center gap-1.5">
                    {{ t('admin.usage.cacheCreation1hTokens') }}
                    <span class="inline-flex items-center rounded px-1 py-px text-[10px] font-medium leading-tight bg-orange-500/20 text-orange-400 ring-1 ring-inset ring-orange-500/30">1h</span>
                  </span>
                  <span class="font-medium text-white">{{ tokenTooltipData.cache_creation_1h_tokens.toLocaleString() }}</span>
                </div>
                <template v-for="bucket in [{ ttl: '30m', tokens: tokenTooltipData.cache_creation_30m_tokens ?? 0 }, { ttl: '12h', tokens: tokenTooltipData.cache_creation_12h_tokens ?? 0 }]" :key="bucket.ttl">
                  <div v-if="bucket.tokens > 0" class="flex items-center justify-between gap-4">
                    <span class="text-gray-400 flex items-center gap-1.5">
                      {{ t('admin.usage.cacheCreationTokens') }}
                      <span class="inline-flex items-center rounded px-1 py-px text-[10px] font-medium leading-tight bg-amber-500/20 text-amber-400 ring-1 ring-inset ring-amber-500/30">{{ bucket.ttl }}</span>
                    </span>
                    <span class="font-medium text-white">{{ bucket.tokens.toLocaleString() }}</span>
                  </div>
                </template>
              </template>
              <!-- 无明细时，只显示聚合值 -->
              <div v-else class="flex items-center justify-between gap-4">
                <span class="text-gray-400">{{ t('admin.usage.cacheCreationTokens') }}</span>
                <span class="font-medium text-white">{{ tokenTooltipData.cache_creation_tokens.toLocaleString() }}</span>
              </div>
            </div>
            <div v-if="tokenTooltipData && tokenTooltipData.cache_ttl_overridden" class="flex items-center justify-between gap-4">
              <span class="text-gray-400 flex items-center gap-1.5">
                {{ t('usage.cacheTtlOverriddenLabel') }}
                <span class="inline-flex items-center rounded px-1 py-px text-[10px] font-medium leading-tight bg-rose-500/20 text-rose-400 ring-1 ring-inset ring-rose-500/30">R-{{ tokenTooltipData.cache_creation_1h_tokens > 0 ? '5m' : '1H' }}</span>
              </span>
              <span class="font-medium text-rose-400">{{ tokenTooltipData.cache_creation_1h_tokens > 0 ? t('usage.cacheTtlOverridden1h') : t('usage.cacheTtlOverridden5m') }}</span>
            </div>
            <div v-if="!cacheComparison && tokenTooltipData && tokenTooltipData.cache_read_tokens > 0" class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('admin.usage.cacheReadTokens') }}</span>
              <span class="font-medium text-white">{{ tokenTooltipData.cache_read_tokens.toLocaleString() }}</span>
            </div>
            <div
              v-if="!cacheComparison && tokenTooltipData"
              data-testid="token-cache-hit-rate-tooltip"
              class="flex items-center justify-between gap-4"
            >
              <span class="text-gray-400">{{ t('usage.cacheHitRate') }}</span>
              <span class="font-semibold text-violet-300">{{ formatRowCacheHitRate(tokenTooltipData, 2) }}</span>
            </div>
          </div>
          <div class="flex items-center justify-between gap-6 border-t border-gray-700 pt-1.5">
            <span class="text-gray-400">{{ t('usage.totalTokens') }}</span>
            <span class="font-semibold text-blue-400">{{ tokenTooltipData?.quality_usage && (tokenTooltipData.quality_usage.input_tokens == null || tokenTooltipData.quality_usage.output_tokens == null) ? '—' : ((tokenTooltipData?.input_tokens || 0) + (tokenTooltipData?.output_tokens || 0) + (tokenTooltipData?.cache_creation_tokens || 0) + (tokenTooltipData?.cache_read_tokens || 0)).toLocaleString() }}</span>
          </div>
        </div>
      </div>
    </div>
  </Teleport>

  <!-- Cost Tooltip Portal -->
  <Teleport to="body">
    <div
      v-if="tooltipVisible"
      ref="costTooltipElement"
      role="tooltip"
      data-testid="cost-details-tooltip"
      class="fixed z-[9999] overflow-y-auto overscroll-contain rounded-lg border text-xs text-white shadow-xl"
      :class="waivedCosts
        ? 'border-[#374151] bg-[#111827] [&_.border-gray-700]:border-[#374151] [&_.text-gray-400]:text-[#9ca3af]'
        : 'border-gray-700 bg-gray-900 dark:border-gray-600 dark:bg-gray-800'"
      :style="tooltipStyle"
      @mouseleave="hideTooltip"
    >
      <div class="break-words px-3 py-2.5 [overflow-wrap:anywhere]">
        <div class="space-y-1.5">
          <!-- Cost Breakdown -->
          <div v-if="tooltipCosts && !isUnpricedQualityUsage(tooltipData)" class="mb-2 border-b border-gray-700 pb-1.5">
            <div class="text-xs font-semibold text-gray-300 mb-1">{{ t('usage.costDetails') }}</div>
            <div v-if="tooltipCosts.input_cost > 0" class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('admin.usage.inputCost') }}</span>
              <span class="font-medium text-white">${{ tooltipCosts.input_cost.toFixed(8) }}</span>
            </div>
            <div v-if="hasImageInputCost(tooltipCosts)" class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('usage.imageInputCost') }}</span>
              <span class="font-medium text-fuchsia-300">${{ tooltipCosts.image_input_cost.toFixed(8) }}</span>
            </div>
            <div v-if="tooltipCosts.output_cost > 0" class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('admin.usage.outputCost') }}</span>
              <span class="font-medium text-white">${{ tooltipCosts.output_cost.toFixed(8) }}</span>
            </div>
            <div v-if="hasImageOutputCost(tooltipCosts)" class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('usage.imageOutputCost') }}</span>
              <span class="font-medium text-pink-300">${{ tooltipCosts.image_output_cost.toFixed(8) }}</span>
            </div>
            <!-- Token billing: show unit prices per 1M tokens -->
            <template v-if="tooltipData && !isImageUsage(tooltipData) && (!tooltipData.billing_mode || tooltipData.billing_mode === BILLING_MODE_TOKEN)">
              <div v-if="textInputTokens(tooltipData) > 0" class="flex items-center justify-between gap-4">
                <span class="shrink-0 text-gray-400">{{ t('usage.inputTokenPrice') }}</span>
                <UsageTokenPrice class="text-sky-300" :tokens="textInputTokens(tooltipData)" :original-cost="tooltipData.input_cost" :cost="tooltipCosts.input_cost" />
              </div>
              <div v-if="hasImageInputTokens(tooltipData)" class="flex items-center justify-between gap-4">
                <span class="shrink-0 text-gray-400">{{ t('usage.imageInputTokenPrice') }}</span>
                <UsageTokenPrice class="text-fuchsia-300" :tokens="tooltipData.image_input_tokens" :original-cost="tooltipData.image_input_cost ?? 0" :cost="tooltipCosts.image_input_cost ?? 0" />
              </div>
              <div v-if="tooltipData.output_cost > 0 && textOutputTokens(tooltipData) > 0" class="flex items-center justify-between gap-4">
                <span class="shrink-0 text-gray-400">{{ t('usage.outputTokenPrice') }}</span>
                <UsageTokenPrice class="text-violet-300" :tokens="textOutputTokens(tooltipData)" :original-cost="tooltipData.output_cost" :cost="tooltipCosts.output_cost" />
              </div>
              <div v-if="hasImageOutputTokens(tooltipData)" class="flex items-center justify-between gap-4">
                <span class="shrink-0 text-gray-400">{{ t('usage.imageOutputTokenPrice') }}</span>
                <UsageTokenPrice class="text-pink-300" :tokens="tooltipData.image_output_tokens" :original-cost="tooltipData.image_output_cost ?? 0" :cost="tooltipCosts.image_output_cost ?? 0" />
              </div>
            </template>
            <template v-else-if="tooltipData && isImageUsage(tooltipData)">
              <div class="flex items-center justify-between gap-4">
                <span class="text-gray-400">{{ t('usage.imageCount') }}</span>
                <span class="font-medium text-white">{{ tooltipData.image_count }}{{ t('usage.imageUnit') }}</span>
              </div>
              <div class="flex items-center justify-between gap-4">
                <span class="text-gray-400">{{ t('usage.imageBillingSize') }}</span>
                <span class="font-medium text-white">{{ formatImageBillingSize(tooltipData, t) }}</span>
              </div>
              <div class="flex items-center justify-between gap-4">
                <span class="text-gray-400">{{ t('usage.imageSizeSource') }}</span>
                <span class="font-medium text-white">{{ formatImageSizeSource(tooltipData, t) }}</span>
              </div>
              <div class="flex items-center justify-between gap-4">
                <span class="text-gray-400">{{ t('usage.imageInputSize') }}</span>
                <span class="font-medium text-white">{{ formatImageInputSize(tooltipData, t) }}</span>
              </div>
              <div class="flex items-center justify-between gap-4">
                <span class="text-gray-400">{{ t('usage.imageOutputSize') }}</span>
                <span class="font-medium text-white">{{ formatImageOutputSize(tooltipData, t) }}</span>
              </div>
              <div v-if="formatImageSizeBreakdown(tooltipData)" class="flex items-center justify-between gap-4">
                <span class="text-gray-400">{{ t('usage.imageSizeBreakdown') }}</span>
                <span class="font-medium text-white">{{ formatImageSizeBreakdown(tooltipData) }}</span>
              </div>
              <div class="flex items-center justify-between gap-4">
                <span class="text-gray-400">{{ t('usage.imageUnitPrice') }}</span>
                <span class="font-medium text-sky-300">${{ imageUnitPrice(tooltipData).toFixed(8) }}</span>
              </div>
              <div class="flex items-center justify-between gap-4">
                <span class="text-gray-400">{{ t('usage.imageTotalPrice') }}</span>
                <span class="font-medium text-white">${{ tooltipData.total_cost?.toFixed(8) || '0.00000000' }}</span>
              </div>
            </template>
            <div v-else class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('usage.unitPrice') }}</span>
              <span class="font-medium text-sky-300">${{ tooltipData?.total_cost?.toFixed(8) || '0.00000000' }}</span>
            </div>
            <div v-if="tooltipCosts.cache_creation_cost > 0" class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('admin.usage.cacheCreationCost') }}</span>
              <span class="font-medium text-white">${{ tooltipCosts.cache_creation_cost.toFixed(8) }}</span>
            </div>
            <div v-if="tooltipCosts.cache_read_cost > 0" class="flex items-center justify-between gap-4">
              <span class="text-gray-400">{{ t('admin.usage.cacheReadCost') }}</span>
              <span class="font-medium text-white">${{ tooltipCosts.cache_read_cost.toFixed(8) }}</span>
            </div>
          </div>
          <div v-if="tooltipData?.group_price" class="flex items-center justify-between gap-6">
            <span class="text-gray-400">{{ t('admin.userTags.snapshot') }}</span>
            <span class="font-medium text-white">{{ tooltipData.group_price.tag_name ?? t('admin.userTags.' + tooltipData.group_price.source) }} · {{ formatMultiplier(tooltipData.group_price.rate) }}×</span>
          </div>
          <!-- Rate and Summary -->
          <div class="flex items-center justify-between gap-6">
            <span class="text-gray-400">{{ t('usage.serviceTier') }}</span>
            <span class="font-semibold text-cyan-300">{{ getUsageServiceTierLabel(tooltipData?.service_tier, t) }}</span>
          </div>
          <div class="flex items-center justify-between gap-6">
            <span class="text-gray-400">{{ t('usage.rate') }}</span>
            <span class="font-semibold text-blue-400">{{ formatMultiplier(tooltipData?.rate_multiplier ?? 1) }}x</span>
          </div>
          <div class="flex items-center justify-between gap-6">
            <span class="text-gray-400">{{ t('usage.original') }}</span>
            <span v-if="isUnpricedQualityUsage(tooltipData)" class="font-medium text-gray-400">{{ t('usage.notPriced') }}</span>
            <span v-else class="font-medium text-white">${{ tooltipCosts?.total_cost?.toFixed(8) || '0.00000000' }}</span>
          </div>
          <div class="flex items-center justify-between gap-6">
            <span class="text-gray-400">{{ t('usage.userBilled') }}</span>
            <span class="font-semibold text-green-400">${{ tooltipData?.actual_cost?.toFixed(8) || '0.00000000' }}</span>
          </div>
          <p v-if="waivedCosts && !tooltipData?.service_tier_waiver" class="max-w-[17rem] text-[11px] text-gray-400">{{ t('usage.estimatedTierCosts') }}</p>
          <!-- Account billing (separated from user billing) -->
          <template v-if="showAccountBilling">
            <div class="flex items-center justify-between gap-6 border-t border-gray-700 pt-1.5">
              <span class="text-gray-400">{{ t('usage.accountMultiplier') }}</span>
              <span v-if="tooltipData?.quality_usage && tooltipData.account_rate_multiplier == null" class="font-medium text-gray-400">—</span>
              <span v-else class="font-semibold text-blue-400">{{ formatMultiplier(tooltipData?.account_rate_multiplier ?? 1) }}x</span>
            </div>
            <div class="flex items-center justify-between gap-6">
              <span class="text-gray-400">{{ t('usage.accountBilled') }}</span>
              <span v-if="tooltipData" class="font-semibold text-green-400">{{ formatAccountCost(tooltipData, 8) }}</span>
            </div>
          </template>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, type CSSProperties } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { formatDateTime, formatReasoningEffort, reasoningEffortValuesEqual } from '@/utils/format'
import { formatCacheTokens, formatMultiplier } from '@/utils/formatters'
import { calculateCacheHitRate, formatCacheRate, isCacheEligibleRequest } from '@/utils/cacheHitRate'
import { accountBilledCost, getWaivedTierCosts, isUnpricedQualityUsage } from '@/utils/usagePricing'
import { getUsageServiceTierLabel, normalizeUsageServiceTier } from '@/utils/usageServiceTier'
import { resolveUsageRequestType } from '@/utils/usageRequestType'
import { getFloatingPanelPosition, getTooltipPosition } from '@/utils/floatingPanel'
import {
  LATENCY_BAR_CLASSES,
  LATENCY_BAR_FROM_CLASSES,
  LATENCY_BAR_TO_CLASSES,
  LATENCY_TEXT_CLASSES,
  durationSeverity,
  firstTokenSeverity,
  formatUsageOutputRate,
} from '@/utils/latencyHealth'
import {
  BILLING_MODE_TOKEN,
  getBillingModeLabel,
  getBillingModeBadgeClass,
  isImageUsage,
  getDisplayBillingMode,
  imageUnitPrice,
} from '@/utils/billingMode'
import {
  formatImageBillingSize,
  formatImageInputSize,
  formatImageOutputSize,
  formatImageSizeBreakdown,
  formatImageSizeSource,
  hasImageOutputTokens,
  textOutputTokens,
  hasImageOutputCost,
  hasImageInputTokens,
  textInputTokens,
  hasImageInputCost,
} from '@/utils/imageUsage'

import DataTable from '@/components/common/DataTable.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import IpGeoCell from '@/components/common/IpGeoCell.vue'
import Icon from '@/components/icons/Icon.vue'
import UsageTokenPrice from './UsageTokenPrice.vue'
import { fetchBatch, getEntry } from '@/utils/ipGeoLookup'
import type { AdminUsageLog } from '@/types'
import type { Column } from '@/components/common/types'

interface Props {
  data: AdminUsageLog[]
  loading?: boolean
  columns: Column[]
  serverSideSort?: boolean
  defaultSortKey?: string
  defaultSortOrder?: 'asc' | 'desc'
  showAccountBilling?: boolean
  showUpstreamEndpoint?: boolean
  showRequestDuration?: boolean
  /** 嵌入统一卡片内使用：去掉自身卡片外观 */
  flat?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  loading: false,
  serverSideSort: false,
  defaultSortKey: '',
  defaultSortOrder: 'asc',
  showAccountBilling: true,
  showUpstreamEndpoint: true,
  flat: false
})
const emit = defineEmits<{
  userClick: [userID: number, email?: string]
  sort: [key: string, order: 'asc' | 'desc']
  ipGeoBatchFailed: []
}>()
const { t } = useI18n()
const appStore = useAppStore()
const copiedRequestId = ref<string | null>(null)
const showAccountBilling = props.showAccountBilling
const showUpstreamEndpoint = props.showUpstreamEndpoint
const ipGeoBatchLoading = ref(false)

const showIpGeoToolbar = computed(() => props.columns.some((col) => col.key === 'ip_address'))

const hasReasoningEffortMapping = (row: AdminUsageLog): boolean => {
  const requested = row.reasoning_effort?.trim() || ''
  const forwarded = row.upstream_reasoning_effort?.trim() || ''
  return requested !== '' && forwarded !== '' && !reasoningEffortValuesEqual(requested, forwarded)
}

const sentUpstreamModel = (row: AdminUsageLog): string => row.upstream_model?.trim() || row.model?.trim() || ''

const normalizeModelVariant = (model: string): string => model
  .trim()
  .toLowerCase()
  .replace(/-latest$/, '')
  .replace(/-\d{4}-\d{2}-\d{2}$/, '')
  .replace(/-\d{8}$/, '')

const GEMINI_THINKING_TIER_SUFFIX = /-(minimal|low|medium|high|xhigh|max|tiered)$/

const normalizeAuditModelName = (model: string): string => model.trim().toLowerCase().replace(/^models\//, '')

// Antigravity reports the base Gemini model (gemini-4-neon) for tier IDs such as
// gemini-4-neon-high. The backend no longer flags this pair; this keeps rows recorded
// before that fix classified as a variant rather than a different model.
const isGeminiThinkingTierBaseResponse = (sent: string, response: string): boolean => {
  const sentName = normalizeAuditModelName(sent)
  if (!sentName.startsWith('gemini-') || !GEMINI_THINKING_TIER_SUFFIX.test(sentName)) return false
  const base = sentName.replace(GEMINI_THINKING_TIER_SUFFIX, '')
  return base !== 'gemini' && base === normalizeAuditModelName(response)
}

const isLikelyModelVariant = (row: AdminUsageLog): boolean => {
  const sent = sentUpstreamModel(row)
  const response = row.upstream_response_model?.trim() || ''
  if (sent === '' || response === '') return false
  return normalizeModelVariant(sent) === normalizeModelVariant(response) ||
    isGeminiThinkingTierBaseResponse(sent, response)
}

const modelAuditTitle = (row: AdminUsageLog): string => [
  `${t('usage.requestedModel')}: ${row.model || '-'}`,
  `${t('usage.sentUpstreamModel')}: ${sentUpstreamModel(row) || '-'}`,
  `${t('usage.upstreamResponseModel')}: ${row.upstream_response_model || '-'}`,
].join('\n')

const currentPageIps = computed(() =>
  Array.from(new Set(props.data.map((row) => row.ip_address).filter((ip): ip is string => Boolean(ip))))
)

const pendingIpCount = computed(() => {
  if (!showIpGeoToolbar.value) return 0
  return currentPageIps.value.filter((ip) => {
    const status = getEntry(ip).status
    return status === 'idle' || status === 'error'
  }).length
})

const handleBatchFetchIpGeo = async () => {
  ipGeoBatchLoading.value = true
  try {
    const ok = await fetchBatch(currentPageIps.value)
    if (!ok) emit('ipGeoBatchFailed')
  } finally {
    ipGeoBatchLoading.value = false
  }
}

const copyIdentifier = async (value: string, copiedMessage: string) => {
  try {
    await navigator.clipboard.writeText(value)
    copiedRequestId.value = value
    appStore.showSuccess(copiedMessage)
    window.setTimeout(() => {
      if (copiedRequestId.value === value) copiedRequestId.value = null
    }, 2000)
  } catch {
    appStore.showError(t('common.copyFailed'))
  }
}

const copyRequestId = (requestId: string) => copyIdentifier(requestId, t('admin.usage.requestIdCopied'))
const copyUpstreamRequestId = (upstreamRequestId: string) =>
  copyIdentifier(upstreamRequestId, t('admin.usage.upstreamRequestIdCopied'))

type DetailsTooltipKind = 'cost' | 'token'
const activeTooltip = shallowRef<{
  kind: DetailsTooltipKind
  row: AdminUsageLog
  target: HTMLElement
  pinned: boolean
} | null>(null)
const tooltipStyle = ref<CSSProperties>({})
const costTooltipElement = ref<HTMLElement | null>(null)
const tokenTooltipElement = ref<HTMLElement | null>(null)
const tooltipVisible = computed(() => activeTooltip.value?.kind === 'cost')
function formatAccountCost(row: AdminUsageLog, digits: number): string {
  const cost = accountBilledCost(row)
  return cost == null ? t('usage.notPriced') : `$${cost.toFixed(digits)}`
}

const tooltipData = computed(() => tooltipVisible.value ? activeTooltip.value!.row : null)
const waivedCosts = computed(() => getWaivedTierCosts(tooltipData.value))
const tooltipCosts = computed(() => waivedCosts.value ?? tooltipData.value)

function freeTierLabel(row: AdminUsageLog): string {
  const tier = normalizeUsageServiceTier(row.service_tier_waiver?.tier ?? row.service_tier)
  if (tier === 'ultrafast') return t('usage.freeUltrafast')
  if (tier === 'priority') return t('usage.freeFast')
  return t('usage.freeMixedTiers')
}

const tokenTooltipVisible = computed(() => activeTooltip.value?.kind === 'token')
const tokenTooltipData = computed(() => tokenTooltipVisible.value ? activeTooltip.value!.row : null)

const formatQualityToken = (row: AdminUsageLog, field: 'input_tokens' | 'output_tokens'): string =>
  row.quality_usage && row.quality_usage[field] == null ? '—' : (row[field] ?? 0).toLocaleString()

const cacheHitRate = (row: AdminUsageLog, input = textInputTokens(row), reads = row.cache_read_tokens): number | null =>
  row.quality_usage && (row.quality_usage.input_tokens == null || row.quality_usage.cache_read_tokens == null) ? null :
  isCacheEligibleRequest(row) ? calculateCacheHitRate(input, reads, row.cache_creation_tokens) : null

const formatRowCacheHitRate = (
  row: AdminUsageLog,
  fractionDigits = 1,
): string => formatCacheRate(cacheHitRate(row), fractionDigits)

// The user view shares this table. Upstream usage belongs only to the admin billing view.
type AdjustedCacheLog = AdminUsageLog & {
  upstream_input_tokens: number
  upstream_cache_read_tokens: number
}
const hasCacheAdjustment = (row: AdminUsageLog): row is AdjustedCacheLog =>
  props.showAccountBilling && row.upstream_input_tokens != null && row.upstream_cache_read_tokens != null

const cacheAdjustmentLabel = (row: AdjustedCacheLog): string =>
  row.cache_read_tokens > row.upstream_cache_read_tokens
    ? t('admin.usage.cacheFloorApplied')
    : t('admin.usage.cacheLimitApplied')

const cacheComparison = computed(() => {
  const row = tokenTooltipData.value
  if (!row || !hasCacheAdjustment(row)) return null
  const upstreamRate = cacheHitRate(row, row.upstream_input_tokens, row.upstream_cache_read_tokens)
  return [
    { label: t('admin.usage.regularInputTokens'), upstream: row.upstream_input_tokens.toLocaleString(), billed: row.input_tokens.toLocaleString() },
    { label: t('admin.usage.cacheReadTokens'), upstream: row.upstream_cache_read_tokens.toLocaleString(), billed: row.cache_read_tokens.toLocaleString() },
    { label: t('usage.cacheHitRate'), upstream: formatCacheRate(upstreamRate, 2), billed: formatRowCacheHitRate(row, 2) },
  ]
})

const getRequestTypeLabel = (row: AdminUsageLog): string => {
  const requestType = resolveUsageRequestType(row)
  if (requestType === 'cyber') return t('usage.cyber')
  if (requestType === 'live') return t('usage.live')
  if (requestType === 'ws_v2') return t('usage.ws')
  if (requestType === 'stream') return t('usage.stream')
  if (requestType === 'sync') return t('usage.sync')
  return t('usage.unknown')
}

const getRequestTypeBadgeClass = (row: AdminUsageLog): string => {
  const requestType = resolveUsageRequestType(row)
  if (requestType === 'cyber') return 'bg-red-100 text-red-800 dark:bg-red-900 dark:text-red-200'
  if (requestType === 'live') return 'bg-emerald-100 text-emerald-800 dark:bg-emerald-900 dark:text-emerald-200'
  if (requestType === 'ws_v2') return 'bg-violet-100 text-violet-800 dark:bg-violet-900 dark:text-violet-200'
  if (requestType === 'stream') return 'bg-blue-100 text-blue-800 dark:bg-blue-900 dark:text-blue-200'
  if (requestType === 'sync') return 'bg-gray-100 text-gray-800 dark:bg-gray-700 dark:text-gray-200'
  return 'bg-amber-100 text-amber-800 dark:bg-amber-900 dark:text-amber-200'
}



const formatUserAgent = (ua: string): string => {
  return ua
}

// 超过 1 分钟简化为 "Xm Ys"，免去人工换算（超过 1 小时再进位为 "Xh Ym"）
const formatDuration = (ms: number | null | undefined): string => {
  if (ms == null) return '-'
  if (ms < 1000) return `${ms}ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(2)}s`
  const totalSec = Math.round(ms / 1000)
  if (totalSec < 3600) return `${Math.floor(totalSec / 60)}m ${totalSec % 60}s`
  return `${Math.floor(totalSec / 3600)}h ${Math.floor((totalSec % 3600) / 60)}m`
}

const showDetailsTooltip = async (event: MouseEvent, row: AdminUsageLog, kind: DetailsTooltipKind, pinned = false) => {
  const target = event.currentTarget as HTMLElement
  if (!pinned && activeTooltip.value?.pinned) return
  const details = { kind, row, target, pinned }
  activeTooltip.value = details
  const rect = target.getBoundingClientRect()
  const viewportWidth = document.documentElement.clientWidth || window.innerWidth

  if (!pinned) {
    tooltipStyle.value = { left: '0px', top: '0px', maxWidth: 'min(320px, calc(100vw - 16px))', maxHeight: '70vh' }
    await nextTick()
    const panel = currentTooltipElement()
    if (!panel || activeTooltip.value !== details) return
    const box = panel.getBoundingClientRect()
    const { left, top } = getTooltipPosition(rect, box, viewportWidth, window.innerHeight, 'right')
    // A wide price comparison must leave the trigger clickable on narrow screens.
    if (left >= rect.right || left + box.width <= rect.left) {
      tooltipStyle.value = { ...tooltipStyle.value, left: `${left}px`, top: `${top}px` }
      return
    }
  }

  const position = getFloatingPanelPosition(rect, viewportWidth, window.innerHeight, { viewportPadding: 8 })
  tooltipStyle.value = {
    left: `${position.left}px`,
    top: position.top == null ? undefined : `${position.top}px`,
    bottom: position.bottom == null ? undefined : `${position.bottom}px`,
    width: `${position.width}px`,
    maxHeight: `${position.maxHeight}px`,
  }
}

const closeDetailsTooltip = () => {
  activeTooltip.value = null
}

const currentTooltipElement = () => tooltipVisible.value ? costTooltipElement.value : tokenTooltipElement.value

const hideDetailsTooltip = (event: MouseEvent) => {
  if (activeTooltip.value?.pinned) return
  const nextTarget = event.relatedTarget
  if (nextTarget instanceof Node && (
    currentTooltipElement()?.contains(nextTarget) || activeTooltip.value?.target.contains(nextTarget)
  )) return
  closeDetailsTooltip()
}

const showTooltip = (event: MouseEvent, row: AdminUsageLog) => showDetailsTooltip(event, row, 'cost')
const showTokenTooltip = (event: MouseEvent, row: AdminUsageLog) => showDetailsTooltip(event, row, 'token')
const hideTooltip = hideDetailsTooltip
const hideTokenTooltip = hideDetailsTooltip

const toggleDetailsTooltip = (event: MouseEvent, row: AdminUsageLog, kind: DetailsTooltipKind) => {
  if (activeTooltip.value?.pinned && activeTooltip.value.target === event.currentTarget) {
    closeDetailsTooltip()
    return
  }
  showDetailsTooltip(event, row, kind, true)
}

const onDocumentClick = (event: MouseEvent) => {
  const target = event.target
  if (target instanceof Node && (
    activeTooltip.value?.target.contains(target) || currentTooltipElement()?.contains(target)
  )) return
  closeDetailsTooltip()
}

const onDocumentKeydown = (event: KeyboardEvent) => {
  if (event.key === 'Escape') closeDetailsTooltip()
}

const onViewportScroll = (event: Event) => {
  // Keep long details open while scrolling inside the panel itself.
  if (event.target instanceof Node && currentTooltipElement()?.contains(event.target)) return
  closeDetailsTooltip()
}

onMounted(() => {
  document.addEventListener('click', onDocumentClick, true)
  document.addEventListener('keydown', onDocumentKeydown)
  window.addEventListener('resize', closeDetailsTooltip)
  window.addEventListener('scroll', onViewportScroll, true)
})

onBeforeUnmount(() => {
  document.removeEventListener('click', onDocumentClick, true)
  document.removeEventListener('keydown', onDocumentKeydown)
  window.removeEventListener('resize', closeDetailsTooltip)
  window.removeEventListener('scroll', onViewportScroll, true)
})
</script>
