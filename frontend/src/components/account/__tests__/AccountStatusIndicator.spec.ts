import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import AccountStatusIndicator from '../AccountStatusIndicator.vue'
import type { Account } from '@/types'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key
    })
  }
})

vi.mock('@/utils/format', async () => {
  const actual = await vi.importActual<typeof import('@/utils/format')>('@/utils/format')
  return {
    ...actual,
    formatCountdown: () => '1h'
  }
})

function makeAccount(overrides: Partial<Account>): Account {
  return {
    id: 1,
    name: 'account',
    platform: 'antigravity',
    type: 'oauth',
    proxy_id: null,
    concurrency: 1,
    priority: 1,
    status: 'active',
    error_message: null,
    last_used_at: null,
    expires_at: null,
    auto_pause_on_expired: true,
    created_at: '2026-03-15T00:00:00Z',
    updated_at: '2026-03-15T00:00:00Z',
    schedulable: true,
    rate_limited_at: null,
    rate_limit_reset_at: null,
    overload_until: null,
    temp_unschedulable_until: null,
    temp_unschedulable_reason: null,
    session_window_start: null,
    session_window_end: null,
    session_window_status: null,
    ...overrides,
  }
}

describe('AccountStatusIndicator', () => {
  it('shows partial model restrictions alongside the active account badge', () => {
    const wrapper = mount(AccountStatusIndicator, { props: { account: makeAccount({
      extra: { active_test_model_states: {
        'model-a': { status: 'blocked', reason: '能力检测未通过' },
        'model-b': { status: 'normal' },
        'model-c': { status: 'pending' },
      } },
    }) } })
    expect(wrapper.get('.badge-success').text()).toBe('admin.accounts.status.active')
    expect(wrapper.find('[data-testid="quality-paused-status"]').exists()).toBe(false)
    const quality = wrapper.get('[data-testid="quality-model-status"]')
    expect(quality.text()).toContain('admin.accounts.qualityDetails.modelsPartial')
    expect(quality.findAll('[data-quality-model]').map(row => [row.text(), row.attributes('data-model-status')])).toEqual([
      ['model-aadmin.accounts.qualityDetails.modelStatus.blocked', 'blocked'],
      ['model-badmin.accounts.qualityDetails.modelStatus.normal', 'normal'],
      ['model-cadmin.accounts.qualityDetails.modelStatus.pending', 'pending'],
    ])
  })

  it('does not hide a manual stop or a cooldown behind a partial model hold', () => {
    const account = makeAccount({ schedulable: false, extra: { active_test_model_holds: { 'model-a': 'failed' } } })
    const wrapper = mount(AccountStatusIndicator, { props: { account } })
    expect(wrapper.get('.badge-gray').text()).toBe('admin.accounts.status.paused')
    expect(wrapper.get('[data-testid="quality-model-status"]').text()).toContain('model-a')
    wrapper.unmount()
    const limited = mount(AccountStatusIndicator, { props: { account: { ...account, schedulable: true, rate_limit_reset_at: '2099-01-01T00:00:00Z' } } })
    expect(limited.text()).toContain('admin.accounts.status.rateLimited')
    expect(limited.find('[data-testid="quality-model-status"]').exists()).toBe(true)
  })

  it('keeps normal model results visible after recovery and ignores disabled legacy hold entries', () => {
    const wrapper = mount(AccountStatusIndicator, { props: { account: makeAccount({ extra: {
      active_test_model_states: { 'model-a': { status: 'normal' }, 'model-b': { status: 'normal' } },
      active_test_model_holds: { 'model-a': false, 'model-b': { blocked: false } },
    } }) } })
    const quality = wrapper.get('[data-testid="quality-model-status"]')
    expect(quality.text()).toContain('admin.accounts.qualityDetails.modelsNormal')
    expect(quality.findAll('[data-model-status="normal"]')).toHaveLength(2)
  })

  it('shows quality protection and its reason ahead of transient cooldowns', () => {
    const wrapper = mount(AccountStatusIndicator, {
      props: { account: makeAccount({
        status: 'quality_paused',
        extra: { quality_protection_reason: '最近一小时成功率低于阈值' },
        rate_limit_reset_at: '2099-01-01T00:00:00Z'
      }) }
    })
    const status = wrapper.get('[data-testid="quality-paused-status"]')
    expect(status.get('.badge').text()).toBe('admin.accounts.status.qualityPaused')
    expect(status.text()).toContain('最近一小时成功率低于阈值')
    expect(status.attributes('aria-haspopup')).toBe('dialog')
    expect(status.text()).not.toContain('qualityPausedManualStop')
  })

  it('distinguishes a manual scheduling stop while quality protection remains active', () => {
    const wrapper = mount(AccountStatusIndicator, {
      props: { account: makeAccount({ status: 'quality_paused', schedulable: false }) }
    })
    expect(wrapper.text()).toContain('admin.accounts.status.qualityPaused')
    expect(wrapper.text()).toContain('admin.accounts.status.qualityPausedManualStop')
  })


  it('Claude 5 系列模型限流时显示 Opus 和 Sonnet 的短别名', () => {
    const wrapper = mount(AccountStatusIndicator, {
      props: {
        account: makeAccount({
          extra: {
            model_rate_limits: {
              'claude-opus-5': {
                rate_limited_at: '2026-07-28T00:00:00Z',
                rate_limit_reset_at: '2099-07-28T00:00:00Z'
              },
              'claude-sonnet-5': {
                rate_limited_at: '2026-07-28T00:00:00Z',
                rate_limit_reset_at: '2099-07-28T00:00:00Z'
              },
              'claude-sonnet-5-5': {
                rate_limited_at: '2026-09-28T00:00:00Z',
                rate_limit_reset_at: '2099-09-28T00:00:00Z'
              }
            }
          }
        })
      },
      global: {
        stubs: {
          Icon: true
        }
      }
    })

    expect(wrapper.text()).toContain('COpus5')
    expect(wrapper.text()).toContain('CSon5')
    expect(wrapper.text()).toContain('CSon55')
    expect(wrapper.text()).not.toContain('claude-sonnet-5')
  })

  it.each([
    ['claude-fable-5-2', 'CFable52'],
    ['claude-mythos-5-2', 'CMythos52'],
    ['claude-opus-5-6', 'COpus56'],
    ['claude-sonnet-5-6', 'CSon56']
  ])('shows a short rate-limit badge for %s', (model, alias) => {
    const wrapper = mount(AccountStatusIndicator, {
      props: {
        account: makeAccount({
          platform: 'anthropic',
          extra: {
            model_rate_limits: {
              [model]: {
                rate_limited_at: '2026-11-10T00:00:00Z',
                rate_limit_reset_at: '2099-11-10T00:00:00Z'
              }
            }
          }
        })
      },
      global: { stubs: { Icon: true } }
    })
    expect(wrapper.text()).toContain(alias)
    expect(wrapper.text()).not.toContain(model)
  })

  it('Grok 账号额度限流时显示自动恢复时间而非临时不可调度', () => {
    const wrapper = mount(AccountStatusIndicator, {
      props: {
        account: makeAccount({
          id: 5,
          name: 'grok-free-1',
          platform: 'grok',
          rate_limited_at: '2026-07-11T12:00:00Z',
          rate_limit_reset_at: '2099-07-11T13:00:00Z',
          temp_unschedulable_until: '2099-07-11T12:30:00Z',
          temp_unschedulable_reason: 'legacy grok rate limited'
        })
      },
      global: {
        stubs: {
          Icon: true
        }
      }
    })

    expect(wrapper.find('.badge-warning').text()).toBe('admin.accounts.status.rateLimited')
    expect(wrapper.text()).toContain('admin.accounts.status.rateLimitedAutoResume')
    expect(wrapper.text()).not.toContain('admin.accounts.status.tempUnschedulable')
  })

  it('模型限流 + overages 启用 + 无 AICredits key → 显示 ⚡ (credits_active)', () => {
    const wrapper = mount(AccountStatusIndicator, {
      props: {
        account: makeAccount({
          id: 1,
          name: 'ag-1',
          extra: {
            allow_overages: true,
            model_rate_limits: {
              'claude-sonnet-4-5': {
                rate_limited_at: '2026-03-15T00:00:00Z',
                rate_limit_reset_at: '2099-03-15T00:00:00Z'
              }
            }
          }
        })
      },
      global: {
        stubs: {
          Icon: true
        }
      }
    })

    expect(wrapper.text()).toContain('⚡')
    expect(wrapper.text()).toContain('CSon45')
  })

  it('模型限流 + overages 未启用 → 普通限流样式（无 ⚡）', () => {
    const wrapper = mount(AccountStatusIndicator, {
      props: {
        account: makeAccount({
          id: 2,
          name: 'ag-2',
          extra: {
            model_rate_limits: {
              'claude-sonnet-4-5': {
                rate_limited_at: '2026-03-15T00:00:00Z',
                rate_limit_reset_at: '2099-03-15T00:00:00Z'
              }
            }
          }
        })
      },
      global: {
        stubs: {
          Icon: true
        }
      }
    })

    expect(wrapper.text()).toContain('CSon45')
    expect(wrapper.text()).not.toContain('⚡')
  })

  it('AICredits key 生效 → 显示积分已用尽 (credits_exhausted)', () => {
    const wrapper = mount(AccountStatusIndicator, {
      props: {
        account: makeAccount({
          id: 3,
          name: 'ag-3',
          extra: {
            allow_overages: true,
            model_rate_limits: {
              'AICredits': {
                rate_limited_at: '2026-03-15T00:00:00Z',
                rate_limit_reset_at: '2099-03-15T00:00:00Z'
              }
            }
          }
        })
      },
      global: {
        stubs: {
          Icon: true
        }
      }
    })

    expect(wrapper.text()).toContain('admin.accounts.status.creditsExhausted')
  })

  it('模型限流 + overages 启用 + AICredits key 生效 → 普通限流样式（积分耗尽，无 ⚡）', () => {
    const wrapper = mount(AccountStatusIndicator, {
      props: {
        account: makeAccount({
          id: 4,
          name: 'ag-4',
          extra: {
            allow_overages: true,
            model_rate_limits: {
              'claude-sonnet-4-5': {
                rate_limited_at: '2026-03-15T00:00:00Z',
                rate_limit_reset_at: '2099-03-15T00:00:00Z'
              },
              'AICredits': {
                rate_limited_at: '2026-03-15T00:00:00Z',
                rate_limit_reset_at: '2099-03-15T00:00:00Z'
              }
            }
          }
        })
      },
      global: {
        stubs: {
          Icon: true
        }
      }
    })

    // 模型限流 + 积分耗尽 → 不应显示 ⚡
    expect(wrapper.text()).toContain('CSon45')
    expect(wrapper.text()).not.toContain('⚡')
    // AICredits 积分耗尽状态应显示
    expect(wrapper.text()).toContain('admin.accounts.status.creditsExhausted')
  })
})
