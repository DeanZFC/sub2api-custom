import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import QQGroupPetSettings from '../QQGroupPetSettings.vue'
import zh from '@/i18n/locales/zh'
import type { QQBotConfig, QQGroupPet } from '@/api/qqbot'

const api = vi.hoisted(() => ({ groupPet: vi.fn(), previewPet: vi.fn(), adoptPet: vi.fn(), forgetPetCue: vi.fn(), usePetPreset: vi.fn(), confirmPetPortrait: vi.fn() }))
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
    expect(api.previewPet).toHaveBeenCalledWith('app', false, 'a', expect.objectContaining({name: '团子', appearance: '短发'}), '', { replacePortrait: false })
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
    expect(api.previewPet).toHaveBeenLastCalledWith('app', false, 'a', expect.objectContaining({appearance: ''}), '', { replacePortrait: false })
    await w.get('button.btn-primary').trigger('click'); await flushPromises()
    await w.get('button.btn-secondary').trigger('click'); await flushPromises()
    expect(api.usePetPreset).toHaveBeenCalledWith('app', false, 'a', 'preview-a')
    expect(w.get('img').attributes('src')).toBe('data:image/jpeg;base64,preset')
    w.unmount()
  })
  it.each(['reference', 'description'])('previews a replacement from %s and applies the selected draft', async mode => {
    const active = { ...draft, adopted: true }
    api.groupPet.mockResolvedValue(active)
    api.previewPet.mockResolvedValue({ ...active, portrait_preview: { id: 'new-draft', image: 'candidate', appearance: mode === 'reference' ? '' : '黑发，蓝色外套' } })
    api.confirmPetPortrait.mockResolvedValue({ ...active, preview_id: 'new-version', image: 'candidate' })
    const w = setup()
    const button = (label: string) => w.findAll('button').find(b => b.text() === label)!
    await w.get('select').setValue('a')
    await flushPromises()
    await button('修改基础形象').trigger('click')
    const generate = button('生成形象预览（消耗生图额度）')
    expect(generate.element.disabled).toBe(true)
    let file: File | undefined
    if (mode === 'reference') {
      file = new File(['reference'], 'character.png', {type: 'image/png'})
      const upload = w.get('input[type=file]')
      Object.defineProperty(upload.element, 'files', { value: [file] })
      await upload.trigger('change')
    } else {
      await w.get('textarea').setValue('黑发，蓝色外套')
    }
    await button('生成形象预览（消耗生图额度）').trigger('click')
    await flushPromises()
    expect(api.previewPet).toHaveBeenLastCalledWith('app', false, 'a', expect.objectContaining({
      appearance: mode === 'reference' ? '' : '黑发，蓝色外套',
    }), active.preview_id, { replacePortrait: true, reference: file })
    expect(w.findAll('img').map(img => img.attributes('src'))).toEqual(['data:image/jpeg;base64,base', 'data:image/jpeg;base64,candidate'])
    await w.get('textarea').setValue('不同描述')
    expect(button('确认替换基础形象').element.disabled).toBe(true)
    await w.get('textarea').setValue(mode === 'reference' ? '' : '黑发，蓝色外套')
    await button('确认替换基础形象').trigger('click')
    await flushPromises()
    expect(api.confirmPetPortrait).toHaveBeenLastCalledWith('app', false, 'a', active.preview_id, 'new-draft')
    expect(w.get('img').attributes('src')).toBe('data:image/jpeg;base64,candidate')
    expect(w.find('textarea').exists()).toBe(false)
    w.unmount()
  })
  it('reopens a saved image-only preview after switching groups', async () => {
    api.groupPet.mockResolvedValueOnce({ ...draft, adopted: true, portrait_preview: { id: 'saved', image: 'candidate', appearance: '' } })
      .mockResolvedValueOnce({ ...draft, adopted: true })
    const w = setup()
    await w.get('select').setValue('a')
    await flushPromises()
    await w.get('button.btn-primary').trigger('click')
    expect(w.findAll('img')).toHaveLength(2)
    expect(w.get('button.btn-primary').element.disabled).toBe(false)
    await w.get('select').setValue('b')
    await flushPromises()
    await w.get('button.btn-primary').trigger('click')
    expect(w.findAll('img')).toHaveLength(1)
    expect(w.find('button.btn-primary').exists()).toBe(false)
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
