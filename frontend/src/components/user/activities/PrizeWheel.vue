<template>
  <div
    class="wheel"
    :class="{ 'wheel-guaranteed': guaranteed, 'wheel-moving': moving }"
    :style="{ '--turn': rotation + 'deg', '--duration': duration + 'ms', '--step': step + 'deg' }"
  >
    <div class="wheel-frame" aria-hidden="true">
      <div class="rotor" :style="{ background: faces }" @transitionend.self="finish">
        <div
          v-for="(prize, i) in prizes"
          :key="i"
          class="sector"
          :style="{ transform: 'rotate(' + (i + 0.5) * step + 'deg)' }"
        >
          <div class="label-anchor" :style="{ transform: 'rotate(' + -(i + 0.5) * step + 'deg)' }">
            <span class="sector-label" :class="{ dense: prizes.length > 9 }">
              {{ sectorLabel(prize, i, prizes.length) }}
            </span>
          </div>
        </div>
      </div>
    </div>
    <svg class="pointer" viewBox="0 0 32 40" aria-hidden="true">
      <path d="M4 13Q0 3 11 3H21Q32 3 28 13L20 33Q16 42 12 33Z" fill="currentColor" />
    </svg>
    <button
      type="button"
      class="hub btn btn-primary"
      :disabled="disabled || moving"
      :aria-label="label"
      @click="emit('activate')"
    >
      <Icon name="sparkles" :class="{ 'motion-safe:animate-pulse': moving }" />
      <span>{{ caption }}</span>
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import type { ActivityPrize } from '@/api/activities'
import Icon from '@/components/icons/Icon.vue'
import { sectorLabel } from './lottery'

const props = defineProps<{
  prizes: ActivityPrize[]
  guaranteed: boolean
  disabled: boolean
  label: string
  caption: string
}>()
const emit = defineEmits<{ activate: [] }>()
const rotation = ref(0)
const moving = ref(false)
const duration = 2400
const step = computed(() => 360 / Math.max(1, props.prizes.length))
// Equal sectors keep even the smallest prizes legible. Actual odds are in the pool.
const faces = computed(() => {
  if (props.prizes.length < 2) return 'var(--tint)'
  const sectors = props.prizes.map((_, i) => {
    const tone = i % 2 ? 'var(--surface)' : 'var(--tint)'
    return tone + ' ' + i * step.value + 'deg ' + (i + 1) * step.value + 'deg'
  })
  return 'conic-gradient(' + sectors.join(',') + ')'
})

let resolveMotion: (() => void) | undefined
let timer: ReturnType<typeof setTimeout> | undefined
function finish() {
  clearTimeout(timer)
  moving.value = false
  resolveMotion?.()
  resolveMotion = undefined
}

function spin(index: number): Promise<void> {
  if (moving.value || !props.prizes[index]) return Promise.resolve()
  // The fixed pointer faces north. Move the selected sector's midpoint to it.
  const target = 360 - (index + 0.5) * step.value
  const delta = (target - rotation.value % 360 + 360) % 360
  const animate = !document.hidden && !window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
  moving.value = animate
  rotation.value += delta + (animate ? 4 * 360 : 0)
  if (!animate) return Promise.resolve()
  return new Promise(resolve => {
    resolveMotion = resolve
    // A hidden tab or interrupted transition might never emit transitionend.
    timer = setTimeout(finish, duration + 150)
  })
}

onBeforeUnmount(finish)
defineExpose({ spin })
</script>

<style scoped>
.wheel {
  @apply relative mx-auto aspect-square w-full max-w-xs select-none;
  container-type: inline-size;
}
.wheel-frame {
  @apply absolute inset-[2%] rounded-full border border-primary-200 bg-white shadow-card dark:border-primary-800 dark:bg-dark-800;
  --surface: theme(colors.white);
  --tint: theme(colors.primary.100);
  --line: theme(colors.primary.200);
  @apply dark:[--surface:theme(colors.dark.900)] dark:[--tint:theme(colors.primary.950)] dark:[--line:theme(colors.primary.800)];
}
.wheel-guaranteed .wheel-frame {
  --tint: theme(colors.primary.200);
  @apply dark:[--tint:theme(colors.primary.900)];
}
.rotor {
  @apply absolute inset-[3%] rounded-full border border-primary-200 dark:border-primary-800;
  transform: rotate(var(--turn));
}
.rotor:has(.sector + .sector)::after {
  content: '';
  @apply absolute inset-0 rounded-full;
  background: repeating-conic-gradient(var(--line) 0deg .4deg, transparent .5deg var(--step));
}
.sector { @apply absolute inset-0; }
.label-anchor { @apply absolute left-1/2 top-[16%]; }
.sector-label {
  @apply absolute whitespace-nowrap font-semibold text-primary-800 dark:text-primary-100;
  translate: -50% -50%;
  transform: rotate(calc(-1 * var(--turn)));
  font-size: 5cqw;
}
.sector-label.dense { font-size: 4cqw; }
.wheel-moving .rotor, .wheel-moving .sector-label {
  transition: transform var(--duration) cubic-bezier(.15,.63,.14,1);
}
.pointer {
  @apply absolute left-[45%] top-0 w-[10%] text-primary-500 drop-shadow-sm dark:text-primary-300;
}
.hub {
  @apply absolute inset-[36%] flex-col gap-1 rounded-full border-4 border-white p-0 font-semibold shadow-card dark:border-dark-800;
  @apply disabled:bg-primary-100 disabled:text-primary-600 disabled:opacity-100 dark:disabled:bg-dark-700 dark:disabled:text-dark-300;
  font-size: 5cqw;
}
.hub :deep(svg) { width: 5cqw; height: 5cqw; }
</style>
