import type { Directive } from 'vue'

// Apply cross-field rules to the same native validation path that locates
// and focuses an invalid control, even when its settings panel is collapsed.
export const vValidity: Directive<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement, string | undefined> =
  (element, binding) => { element.setCustomValidity(binding.value || '') }

const encoder = new TextEncoder()
export function byteLength(value: string) { return encoder.encode(value).length }

export function validServiceURL(value?: string, maxBytes?: number) {
  if (!value) return true
  if ((maxBytes && byteLength(value) > maxBytes) || !/^https?:\/\//i.test(value) || /[\s?#]/u.test(value)) return false
  try {
    const url = new URL(value)
    return !!url.hostname && !url.username && !url.password
  } catch { return false }
}

export function validRoutingModel(value: string) {
  return byteLength(value) <= 200 && !/[\s\p{Cc}]/u.test(value)
}
