import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import QQGroupPetSettings from '../QQGroupPetSettings.vue'
import zh from '@/i18n/locales/zh'
import type { QQBotConfig, QQGroupPet } from '@/api/qqbot'

const api = vi.hoisted(() => ({ groupPet: vi.fn(), previewPet: vi.fn(), adoptPet: vi.fn(), forgetPetCue: vi.fn(), usePetPreset: vi.fn() }))
vi.mock('@/api/qqbot', () => ({ qqbotAPI: api }))
const config = { app_id: 'app', sandbox: false, allowed_groups: ['a', 'b'] } as QQBotConfig
const draft: QQGroupPet = {
  profile: { name: '团子', alias: '', appearance: '短发', personality: '', food: '', fit: { x: 0, y: 0, scale: 100 } },
  image: 'base', adopted: false, preview_id: 'preview-a',
}
function setup() {
  return mount(QQGroupPetSettings, { props: { config, names: {} }, global: { plugins: [createI18n({legacy: false, locale: 'zh', messages: {zh}})] } })
}
describe('group pet adoption', () => {
  it('shows the selected portrait and confirms the preview for the selected group', async () => {
    api.groupPet.mockResolvedValue(null)
    api.previewPet.mockResolvedValue(draft)
    api.adoptPet.mockResolvedValue({...draft, adopted: true, cues: ['开工啦']})
    const w = setup()
    await w.get('select').setValue('a'); await flushPromises()
    await w.get('fieldset input').setValue('团子')
    expect(w.find('fieldset select').exists()).toBe(false)
    await w.get('textarea').setValue('短发')
    await w.get('button.btn-secondary').trigger('click'); await flushPromises()
    expect(api.previewPet).toHaveBeenCalledWith('app', false, 'a', expect.objectContaining({name: '团子', appearance: '短发'}), '')
    expect(api.previewPet.mock.calls[0]?.[3]).not.toHaveProperty('body')
    expect(w.findAll('img')).toHaveLength(1)
    await w.get('fieldset input').setValue('糯米')
    await w.get('button.btn-primary').trigger('click'); await flushPromises()
    expect(api.adoptPet).toHaveBeenCalledWith('app', false, 'a', 'preview-a', expect.objectContaining({name: '糯米'}), {x: 0, y: 0, scale: 100})
    expect(w.text()).toContain('团子')
    expect(w.text()).toContain('忘记「开工啦」')
    w.unmount()
  })
  it('previews the built-in portrait without a description and applies it to an adopted group', async () => {
    api.groupPet.mockResolvedValue(null)
    api.previewPet.mockResolvedValue({...draft, profile: {...draft.profile, appearance: ''}})
    api.adoptPet.mockResolvedValue({...draft, adopted: true})
    api.usePetPreset.mockResolvedValue({...draft, adopted: true, image: 'preset'})
    const w = setup()
    await w.get('select').setValue('a'); await flushPromises()
    await w.get('fieldset input').setValue('团子')
    await w.get('button.btn-secondary').trigger('click'); await flushPromises()
    expect(api.previewPet).toHaveBeenLastCalledWith('app', false, 'a', expect.objectContaining({appearance: ''}), '')
    await w.get('button.btn-primary').trigger('click'); await flushPromises()
    await w.get('button.btn-secondary').trigger('click'); await flushPromises()
    expect(api.usePetPreset).toHaveBeenCalledWith('app', false, 'a', 'preview-a')
    expect(w.get('img').attributes('src')).toBe('data:image/jpeg;base64,preset')
    w.unmount()
  })
  it('discards a late response from a previously selected group', async () => {
    let finish!: (v: QQGroupPet) => void
    api.groupPet.mockReturnValueOnce(new Promise<QQGroupPet>(resolve => { finish = resolve })).mockResolvedValueOnce(null)
    const w = setup()
    await w.get('select').setValue('a'); await w.get('select').setValue('b'); await flushPromises()
    finish(draft); await flushPromises()
    expect(w.find('img').exists()).toBe(false)
    expect(w.find('button.btn-primary').exists()).toBe(false)
    w.unmount()
  })
})
