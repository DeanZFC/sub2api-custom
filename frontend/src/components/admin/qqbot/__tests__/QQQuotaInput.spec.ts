import { mount } from '@vue/test-utils'
import { ref } from 'vue'
import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'
import zh from '@/i18n/locales/zh'
import QQQuotaInput from '../QQQuotaInput.vue'

function setup(initial: number | null) {
  const value = ref(initial)
  const wrapper = mount({
    components: { QQQuotaInput },
    setup: () => ({ value }),
    template: '<QQQuotaInput v-model="value" label="次数" inherit :max="1000" :default-value="100" />'
  }, { global: { plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh } })] } })
  return { wrapper, value }
}

describe('explicit quota modes', () => {
  it('preserves inheritance and restores an edited positive limit after disabling', async () => {
    const { wrapper, value } = setup(null)
    expect(wrapper.get('select').element.value).toBe('inherit')
    await wrapper.get('select').setValue('custom')
    await wrapper.get('input').setValue('25')
    await wrapper.get('select').setValue('off')
    expect(value.value).toBe(0)
    await wrapper.get('select').setValue('custom')
    expect(value.value).toBe(25)
    await wrapper.get('select').setValue('inherit')
    expect(value.value).toBeNull()
    wrapper.unmount()
  })
  it('keeps an empty or invalid edit visible for validation without disabling the quota', async () => {
    const { wrapper, value } = setup(50)
    for (const invalid of ['', '0', '-1', '1001', '1.5']) {
      await wrapper.get('input').setValue(invalid)
      expect(value.value).toBe(50)
      expect(wrapper.get('select').element.value).toBe('custom')
      expect((wrapper.get('input').element as HTMLInputElement).validity.valid).toBe(false)
    }
    await wrapper.get('input').setValue('60')
    expect(value.value).toBe(60)
    wrapper.unmount()
  })
})
