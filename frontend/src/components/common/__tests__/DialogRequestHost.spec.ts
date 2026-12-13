import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { requestConfirmation, requestText } from '@/composables/useDialogRequest'
import BaseDialog from '../BaseDialog.vue'
import DialogRequestHost from '../DialogRequestHost.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)

function render() {
  return mount(DialogRequestHost, {
    attachTo: document.body,
    global: { stubs: { teleport: true, Icon: true } }
  })
}

describe('shared dialog requests', () => {
  it('keeps the original action when a second request arrives', async () => {
    const host = render()
    const first = requestConfirmation('Delete record?', { danger: true, confirmText: 'Delete' })
    expect(await requestConfirmation('Replace record?')).toBe(false)
    expect(host.get('.modal-body').text()).toBe('Delete record?')
    expect(host.get('.btn-danger').text()).toBe('Delete')
    await host.get('.btn-danger').trigger('click')
    expect(await first).toBe(true)
    expect(host.find('[role="dialog"]').exists()).toBe(false)
  })

  it('restores focus and scroll state when dismissed', async () => {
    const button = document.createElement('button')
    document.body.append(button)
    button.focus()
    const host = render()
    const pending = requestConfirmation('Replace?')
    await flushPromises()
    expect(host.get('[role="dialog"]').element.contains(document.activeElement)).toBe(true)
    expect(document.body.classList.contains('modal-open')).toBe(true)
    await host.get('.btn-secondary').trigger('click')
    expect(await pending).toBe(false)
    expect(document.activeElement).toBe(button)
    expect(document.body.classList.contains('modal-open')).toBe(false)
    button.remove()
  })

  it('requires a masked password and clears it before the next request', async () => {
    const host = render()
    const pending = requestText('', { label: 'Password', type: 'password', required: true })
    await flushPromises()
    const input = host.get('input[type="password"]')
    expect(document.activeElement).toBe(input.element)
    expect(host.get('[type="submit"]').attributes('disabled')).toBeDefined()
    await input.setValue('example')
    await host.get('form').trigger('submit')
    expect(await pending).toBe('example')
    const rename = requestText('', { label: 'Name', initialValue: 'Original' })
    await flushPromises()
    expect(host.get('input').element.value).toBe('Original')
    await host.get('.modal-close').trigger('click')
    expect(await rename).toBeNull()
  })

  it('handles Escape only in the top dialog and preserves the parent', async () => {
    render()
    const pending = requestConfirmation('Continue?')
    await flushPromises()
    const background = mount(BaseDialog, { props: { show: true, title: 'Background' } })
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(await pending).toBe(false)
    expect(background.emitted('close')).toBeUndefined()
    expect(document.body.classList.contains('modal-open')).toBe(true)
  })

  it('cancels outstanding requests on teardown', async () => {
    const host = render()
    const pending = requestText('Rename', { label: 'Name' })
    await flushPromises()
    host.unmount()
    expect(await pending).toBeNull()
  })
})
