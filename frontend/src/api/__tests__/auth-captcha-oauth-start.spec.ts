import { beforeEach, describe, expect, it, vi } from 'vitest'

const post = vi.hoisted(() => vi.fn())

vi.mock('@/api/client', () => ({
  apiClient: { post }
}))

import {
  buildOAuthLoginStartURL,
  startOAuthLogin,
  type OAuthLoginStart
} from '@/api/auth'

describe('OAuth captcha start API', () => {
  beforeEach(() => {
    post.mockReset()
  })

  it('posts Tencent captcha proof and preserves OAuth query parameters', async () => {
    const request: OAuthLoginStart = {
      provider: 'github',
      params: { redirect: '/dashboard', aff_code: 'AFF123' }
    }
    const proof = {
      tencent_captcha_ticket: 'ticket',
      tencent_captcha_randstr: '@rand'
    }
    post.mockResolvedValue({ data: { authorize_url: 'https://github.com/login/oauth/authorize' } })

    await expect(startOAuthLogin(request, proof)).resolves.toEqual({
      authorize_url: 'https://github.com/login/oauth/authorize'
    })
    expect(post).toHaveBeenCalledWith('/auth/oauth/github/start', proof, {
      params: request.params
    })
  })

  it('builds the legacy GET start URL when Tencent captcha is disabled', () => {
    expect(buildOAuthLoginStartURL({
      provider: 'wechat',
      params: { mode: 'open', redirect: '/billing?plan=pro' }
    })).toBe('/api/v1/auth/oauth/wechat/start?mode=open&redirect=%2Fbilling%3Fplan%3Dpro')
  })

  it('marks an OAuth flow without an explicit redirect for role-aware completion', () => {
    expect(buildOAuthLoginStartURL({
      provider: 'github',
      params: {}
    })).toBe('/api/v1/auth/oauth/github/start?redirect=%2F__auth_role_default__')
  })

  it('adds the role-default marker to captcha-protected starts without a redirect', async () => {
    post.mockResolvedValue({ data: { authorize_url: 'https://github.example/authorize' } })

    await startOAuthLogin(
      { provider: 'github', params: {} },
      { turnstile_token: 'proof' }
    )

    expect(post).toHaveBeenCalledWith('/auth/oauth/github/start', { turnstile_token: 'proof' }, {
      params: { redirect: '/__auth_role_default__' }
    })
  })
})
