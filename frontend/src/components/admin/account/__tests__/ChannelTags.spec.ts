import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { apiClient } from '@/api/client'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Select from '@/components/common/Select.vue'
import ChannelTagPicker from '../ChannelTagPicker.vue'
import ChannelTagManager from '../ChannelTagManager.vue'
import ChannelTagAssignDialog from '../ChannelTagAssignDialog.vue'
import ChannelTagBackfillDialog from '../ChannelTagBackfillDialog.vue'
import ChannelTagHistoryDialog from '../ChannelTagHistoryDialog.vue'
import AccountTableFilters from '../AccountTableFilters.vue'

vi.mock('@/api/client', () => ({ apiClient: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn() }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string, params?: unknown) => params ? key + JSON.stringify(params) : key })
}))

const active = { id: 2, name: 'Site A', color: '#16a34a', archived: false, account_count: 2 }
const archived = { id: 3, name: 'Site B', color: '#124512', archived: true, account_count: 0 }
const tags = [active, archived]
const accountIds = [4, 5, 8]
const global = { stubs: { Teleport: true } }
const assignmentPath = '/admin/channel-tags/assign'
const backfillPath = '/admin/usage/channel-tag-backfills'

enableAutoUnmount(afterEach)
beforeEach(() => vi.resetAllMocks())

describe('administrator account channel tags', () => {
  it('offers active tags, preserves 0 for untagged and leaves all unfiltered', async () => {
    const wrapper = mount(AccountTableFilters, { props: { filters: { status: 'active' }, searchQuery: '', channelTags: tags }, global })
    const select = wrapper.findAllComponents(Select).find(item => item.props('ariaLabel') === 'admin.accounts.channelTag.all')!
    expect(select.props('options').map(item => item.value)).toEqual(['', 0, 2])
    select.vm.$emit('update:modelValue', 0)
    select.vm.$emit('update:modelValue', '')
    expect(wrapper.emitted('update:filters')).toEqual([
      [{ status: 'active', channel_tag_id: 0 }],
      [{ status: 'active', channel_tag_id: undefined }]
    ])
  })

  it('rejects duplicate archived names and selects a newly created tag inline', async () => {
    const created = { ...active, id: 8, name: 'Site C' }
    vi.mocked(apiClient.post).mockResolvedValue({ data: created })
    const wrapper = mount(ChannelTagPicker, { props: { tags, modelValue: 0 }, global })
    expect(wrapper.getComponent(Select).props('searchable')).toBe(true)
    await wrapper.get('button').trigger('click')
    await wrapper.get('form input:not([type=color])').setValue(' site b ')
    await wrapper.get('form').trigger('submit')
    expect(apiClient.post).not.toHaveBeenCalled()
    await wrapper.get('form input:not([type=color])').setValue(' Site C ')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(apiClient.post).toHaveBeenCalledWith('/admin/channel-tags', { name: 'Site C', color: expect.stringMatching(/^#[a-f0-9]{6}$/i) })
    expect(wrapper.emitted('created')).toEqual([[created]])
    expect(wrapper.emitted('update:modelValue')).toEqual([[8]])
  })

  it('disables archiving a bound tag and can restore archived tags', async () => {
    const restored = { ...archived, archived: false }
    vi.mocked(apiClient.put).mockResolvedValue({ data: restored })
    const wrapper = mount(ChannelTagManager, { props: { tags }, global })
    const rows = wrapper.findAll('li')
    expect(rows[0].findAll('button')[1].attributes('disabled')).toBeDefined()
    await rows[1].findAll('button')[1].trigger('click')
    await flushPromises()
    expect(apiClient.put).toHaveBeenCalledWith('/admin/channel-tags/3', { name: 'Site B', color: archived.color, archived: false })
    expect(wrapper.emitted('saved')).toEqual([[restored]])
  })

  it.each(tags)('confirms the name and binding count before deleting $name once', async tag => {
    vi.mocked(apiClient.delete).mockResolvedValue({ data: {} })
    const wrapper = mount(ChannelTagManager, { props: { tags: [tag] }, global })
    await wrapper.get('li button.btn-danger').trigger('click')
    const dialog = wrapper.getComponent(ConfirmDialog)
    expect(dialog.props('danger')).toBe(true)
    expect(dialog.props('message')).toContain(JSON.stringify({ name: tag.name, count: tag.account_count }))
    expect(apiClient.delete).not.toHaveBeenCalled()
    dialog.vm.$emit('confirm')
    dialog.vm.$emit('confirm')
    await flushPromises()
    expect(apiClient.delete).toHaveBeenCalledTimes(1)
    expect(apiClient.delete).toHaveBeenCalledWith('/admin/channel-tags/' + tag.id, { params: { expected_count: tag.account_count } })
    expect(wrapper.emitted('deleted')).toEqual([[tag.id]])
  })

  it('keeps a channel tag on cancellation or a failed delete', async () => {
    const wrapper = mount(ChannelTagManager, { props: { tags }, global })
    const remove = wrapper.get('li button.btn-danger')
    await remove.trigger('click')
    await wrapper.getComponent(ConfirmDialog).get('button.btn-secondary').trigger('click')
    expect(wrapper.findComponent(ConfirmDialog).exists()).toBe(false)
    expect(apiClient.delete).not.toHaveBeenCalled()
    vi.mocked(apiClient.delete).mockRejectedValueOnce({ message: 'Binding count changed' })
    await remove.trigger('click')
    await wrapper.getComponent(ConfirmDialog).get('button.btn-danger').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toBe('Binding count changed')
    expect(wrapper.emitted('deleted')).toBeUndefined()
    expect(remove.attributes('disabled')).toBeUndefined()
  })

  it('previews an assignment, discards stale previews and explicitly clears a tag with zero', async () => {
    vi.mocked(apiClient.post).mockResolvedValue({ data: { matched: 3, changed: 2, overwritten: 1 } })
    const wrapper = mount(ChannelTagAssignDialog, { props: { tags, accountIds }, global })
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeDefined()
    await wrapper.get('input[value=set]').setValue()
    wrapper.getComponent(ChannelTagPicker).vm.$emit('update:modelValue', 2)
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('button.btn-primary').trigger('click')
    await flushPromises()
    expect(apiClient.post).toHaveBeenCalledWith(assignmentPath, {
      account_ids: accountIds, channel_tag_id: 2, only_untagged: true, preview: true
    })
    expect(wrapper.find('[role=status]').exists()).toBe(true)
    await wrapper.get('input[value=clear]').setValue()
    expect(wrapper.find('[role=status]').exists()).toBe(false)
    const clear = { account_ids: accountIds, channel_tag_id: 0, only_untagged: false }
    await wrapper.get('button.btn-primary').trigger('click')
    await flushPromises()
    expect(apiClient.post).toHaveBeenLastCalledWith(assignmentPath, { ...clear, preview: true })
    await wrapper.get('button.btn-primary').trigger('click')
    await flushPromises()
    expect(apiClient.post).toHaveBeenLastCalledWith(assignmentPath, { ...clear, preview: false })
    expect(wrapper.emitted('assigned')).toEqual([[2]])
  })

  it('defaults to the local day, allows today alone and rejects tomorrow', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(2026, 11, 17, 0, 1))
    try {
      vi.mocked(apiClient.post).mockResolvedValue({ data: { requests: 2, actual_cost: 3, account_cost: 1 } })
      const wrapper = mount(ChannelTagBackfillDialog, { props: { tags, accountIds }, global })
      const [start, end] = wrapper.findAll<HTMLInputElement>('input[type=date]')
      expect(end.element.value).toBe('2026-12-17')
      expect(end.attributes('max')).toBe('2026-12-17')
      wrapper.getComponent(ChannelTagPicker).vm.$emit('update:modelValue', 2)
      await start.setValue('2026-12-17')
      const submit = wrapper.get('button.btn-primary')
      await end.setValue('2026-12-18')
      expect(start.attributes('max')).toBe('2026-12-17')
      expect(submit.attributes('disabled')).toBeDefined()
      await end.setValue('2026-12-17')
      await submit.trigger('click')
      await flushPromises()
      const scope = {
        account_ids: accountIds, channel_tag_id: 2, start_date: '2026-12-17',
        end_date: '2026-12-17', timezone: Intl.DateTimeFormat().resolvedOptions().timeZone
      }
      expect(apiClient.post).toHaveBeenCalledWith(backfillPath, { ...scope, preview: true })
      await wrapper.get('input[type=checkbox]').setValue(true)
      await submit.trigger('click')
      await flushPromises()
      expect(apiClient.post).toHaveBeenLastCalledWith(backfillPath, { ...scope, preview: false, expected_count: 2 })
    } finally {
      vi.useRealTimers()
    }
  })

  it('requires a valid date range, preview and confirmation for a backfill and checks its expected size', async () => {
    vi.mocked(apiClient.post).mockResolvedValue({ data: { requests: 42, actual_cost: 3, account_cost: 1 } })
    const wrapper = mount(ChannelTagBackfillDialog, { props: { tags, accountIds }, global })
    wrapper.getComponent(ChannelTagPicker).vm.$emit('update:modelValue', 2)
    const [start, end] = wrapper.findAll('input[type=date]')
    await start.setValue('2022-01-10')
    await end.setValue('2099-01-10')
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeDefined()
    await end.setValue('2022-01-12')
    await wrapper.get('button.btn-primary').trigger('click')
    await flushPromises()
    const scope = { account_ids: accountIds, channel_tag_id: 2, start_date: '2022-01-10', end_date: '2022-01-12', timezone: expect.any(String) }
    expect(apiClient.post).toHaveBeenCalledWith(backfillPath, { ...scope, preview: true })
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeDefined()
    await wrapper.get('input[type=checkbox]').setValue(true)
    await start.setValue('2022-01-11')
    expect(wrapper.find('input[type=checkbox]').exists()).toBe(false)
    await wrapper.get('button.btn-primary').trigger('click')
    await flushPromises()
    await wrapper.get('input[type=checkbox]').setValue(true)
    await wrapper.get('button.btn-primary').trigger('click')
    await flushPromises()
    expect(apiClient.post).toHaveBeenLastCalledWith(backfillPath, {
      ...scope, start_date: '2022-01-11', preview: false, expected_count: 42
    })
    expect(wrapper.emitted('applied')).toEqual([[42]])
  })

  const batch = (id: number) => ({
    id, channel_tag_id: 3, account_ids: [5], requests: 9, start_date: '2022-01-01',
    end_date: '2022-01-01', created_at: '2022-04-01T00:00:00Z', timezone: 'UTC'
  })

  it('requires confirmation to revoke an active batch and removes it from history', async () => {
    vi.mocked(apiClient.get).mockResolvedValueOnce({ data: [batch(7)] })
    const wrapper = mount(ChannelTagHistoryDialog, { props: { tags }, global })
    await flushPromises()
    expect(apiClient.get).toHaveBeenCalledWith(backfillPath)
    expect(wrapper.text()).toContain('Site B')
    await wrapper.get('li button').trigger('click')
    expect(apiClient.post).not.toHaveBeenCalled()
    await wrapper.get('button.btn-danger').trigger('click')
    await flushPromises()
    expect(apiClient.post).toHaveBeenCalledWith(backfillPath + '/7/revoke')
    expect(wrapper.find('li').exists()).toBe(false)
  })

  it('distinguishes deleted labels in backfill history from newly created namesakes', async () => {
    vi.mocked(apiClient.get).mockResolvedValueOnce({ data: [batch(7)] })
    const old = { ...archived, deleted: true }
    const replacement = { ...active, name: old.name }
    const wrapper = mount(ChannelTagHistoryDialog, { props: { tags: [replacement, old] }, global })
    await flushPromises()
    expect(wrapper.get('li').text()).toContain('admin.usage.channelTags.deleted' + JSON.stringify({ name: old.name, id: old.id }))
  })

  it('keeps the cursor across a revoke and a retry, then allows undoing an older batch', async () => {
    vi.mocked(apiClient.get)
      .mockResolvedValueOnce({ data: Array.from({ length: 50 }, (_, i) => batch(130 - i)) })
      .mockRejectedValueOnce(new Error('unavailable'))
      .mockResolvedValueOnce({ data: [batch(79), batch(68)] })
    const wrapper = mount(ChannelTagHistoryDialog, { props: { tags }, global })
    const more = () => wrapper.findAll('button').find(item => item.text() === 'admin.accounts.channelTag.loadMore')
    const revokeLast = async () => {
      await wrapper.get('li:last-child button').trigger('click')
      await wrapper.get('button.btn-danger').trigger('click')
      await flushPromises()
    }
    await flushPromises()
    expect(wrapper.findAll('li')).toHaveLength(50)
    await revokeLast()
    expect(apiClient.post).toHaveBeenLastCalledWith(backfillPath + '/81/revoke')
    await more()!.trigger('click')
    await flushPromises()
    expect(apiClient.get).toHaveBeenLastCalledWith(backfillPath, { params: { before_id: 81 } })
    expect(wrapper.findAll('li')).toHaveLength(49)
    expect(wrapper.find('[role=alert]').exists()).toBe(true)
    await more()!.trigger('click')
    await flushPromises()
    expect(apiClient.get).toHaveBeenLastCalledWith(backfillPath, { params: { before_id: 81 } })
    expect(wrapper.find('[role=alert]').exists()).toBe(false)
    expect(wrapper.findAll('li')).toHaveLength(51)
    expect(wrapper.get('li:first-child').text()).toContain('#130')
    expect(wrapper.get('li:last-child').text()).toContain('#68')
    expect(more()).toBeUndefined()
    await revokeLast()
    expect(apiClient.post).toHaveBeenLastCalledWith(backfillPath + '/68/revoke')
    expect(wrapper.findAll('li')).toHaveLength(50)
    expect(wrapper.get('li:last-child').text()).toContain('#79')
    expect(more()).toBeUndefined()
  })
})
