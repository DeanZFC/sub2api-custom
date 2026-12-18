import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import type { CacheDiagnosticPair, CacheDiagnosticRow, CacheDiagnostics } from '@/api/admin/usage'
import en from '@/i18n/locales/en'
import CacheDiagnosticsDialog from '../CacheDiagnosticsDialog.vue'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ apiClient: { get } }))

const diagnostics: CacheDiagnostics = {
  version: 1, scope_hash: 'internal-scope',
  prefix_bytes: 4096, prefix_hash: 'prefix', system_hash: 'instructions', tools_hash: 'tools',
  compaction_trigger: true, cache_usage_reported: true, cache_read_known: true
}
const current: CacheDiagnosticRow = {
  id: 42, created_at: '2026-12-18T02:00:00Z', account_id: 5, model: 'gpt-6.3-astra',
  upstream_model: 'gpt-6.3-astra', inbound_endpoint: '/v1/chat/completions', upstream_endpoint: '/v1/responses',
  input_tokens: 100, cache_creation_tokens: 0, cache_read_tokens: 0, output_tokens: 10, duration_ms: 1100,
  native_compaction_v2: true, upstream_request_id: 'upstream-42', diagnostics
}
const previous: CacheDiagnosticRow = {
  ...current, id: 41, input_tokens: 10, cache_creation_tokens: 10, cache_read_tokens: 80,
  native_compaction_v2: false, upstream_request_id: null,
  diagnostics: { ...diagnostics, compaction_trigger: false, prompt_cache_key_hash: 'key-hash', tools_hash: undefined, prefix_hash: 'previous-prefix' }
}
const pair: CacheDiagnosticPair = { current, previous, comparison_scope: 'session' }

function open() {
  return mount(CacheDiagnosticsDialog, {
    props: { usageId: 42 },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } })],
      stubs: { teleport: true }
    }
  })
}

describe('CacheDiagnosticsDialog', () => {
  afterEach(() => get.mockReset())

  it('compares only available hashes, shows explicit zero and includes cache writes in total input', async () => {
    get.mockResolvedValueOnce({ data: pair })
    const wrapper = open()
    await flushPromises()
    expect(get).toHaveBeenCalledWith('/admin/usage/42/cache-diagnostics', { signal: expect.any(AbortSignal) })
    const text = wrapper.text()
    expect(text).toContain('Explicitly reported zero')
    expect(text).toContain('80.00%')
    expect(text).toContain('upstream-42')
    expect(text).toContain('x-request-id')
    expect(text).not.toContain('internal-scope')
    const findRow = (label: string) => wrapper.findAll('tr').find(row => row.text().includes(label))!.text()
    expect(findRow('Cache key hash')).toContain('Removed')
    expect(findRow('Input prefix hash')).toContain('Changed')
    expect(findRow('Tool definitions hash')).toContain('Added')
    expect(findRow('System prompt hash')).toContain('Same')
    expect(findRow('Compaction trigger')).toContain('YesNo')
    expect(document.body.classList.contains('modal-open')).toBe(true)
    await wrapper.get('.modal-close').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
    expect(document.body.classList.contains('modal-open')).toBe(false)
  })

  it.each([
    [null, 'No diagnostics'],
    [{ ...diagnostics, cache_usage_reported: false, cache_read_known: false }, 'No valid read count detected'],
    [{ ...diagnostics, cache_read_known: false }, 'Reported but unverified']
  ] as const)('does not interpret unavailable readings as zero (%s)', async (data, label) => {
    get.mockResolvedValueOnce({ data: { current: { ...current, diagnostics: data }, previous: null, comparison_scope: 'api_key' } })
    const wrapper = open()
    await flushPromises()
    expect(wrapper.text()).toContain(label)
    expect(wrapper.text()).toContain('different sessions')
    expect(wrapper.text()).toContain('No matching previous record')
    expect(wrapper.text()).not.toMatch(/Explicitly reported zero|0\.00%/)
    wrapper.unmount()
  })

  it.each([{ scope_hash: '' }, { scope_hash: 'another' }, { version: 2 }])('suppresses comparison for %o', async (override) => {
    get.mockResolvedValueOnce({ data: { ...pair, previous: { ...previous, diagnostics: { ...previous.diagnostics, ...override } } } })
    const wrapper = open()
    await flushPromises()
    expect(wrapper.text()).toContain('cannot be compared reliably')
    expect(wrapper.text()).not.toMatch(/Changed|Added|Removed/)
    wrapper.unmount()
  })

  it('retries failed requests and ignores stale results', async () => {
    let complete!: (value: unknown) => void
    get.mockImplementationOnce(() => new Promise(resolve => { complete = resolve }))
      .mockRejectedValueOnce(new Error('locked'))
      .mockResolvedValueOnce({ data: { ...pair, current: { ...current, id: 51, upstream_request_id: 'new-result' } } })
    const wrapper = open()
    await wrapper.setProps({ usageId: 51 })
    await flushPromises()
    expect(get.mock.calls[0][1].signal.aborted).toBe(true)
    await wrapper.get('[role="alert"] button').trigger('click')
    await flushPromises()
    complete({ data: pair })
    await flushPromises()
    expect(wrapper.text()).toContain('new-result')
    expect(wrapper.text()).not.toContain('upstream-42')
    wrapper.unmount()
  })
})
