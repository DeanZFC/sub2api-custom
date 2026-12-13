import { describe, expect, it } from 'vitest'
import {
  AUTH_ROLE_DEFAULT_REDIRECT,
  resolveAuthenticatedRedirectPath
} from '@/router/authRedirect'

describe('resolveAuthenticatedRedirectPath', () => {
  it('uses the user dashboard for a regular user without an explicit redirect', () => {
    expect(resolveAuthenticatedRedirectPath(undefined, false)).toBe('/dashboard')
  })

  it('uses the admin dashboard for an administrator without an explicit redirect', () => {
    expect(resolveAuthenticatedRedirectPath(undefined, true)).toBe('/admin/dashboard')
  })

  it('preserves an explicit redirect for an administrator', () => {
    expect(resolveAuthenticatedRedirectPath('/dashboard', true)).toBe('/dashboard')
  })

  it('treats blank redirects as missing', () => {
    expect(resolveAuthenticatedRedirectPath('  ', true)).toBe('/admin/dashboard')
  })

  it('treats the OAuth role-default marker as missing', () => {
    expect(resolveAuthenticatedRedirectPath(AUTH_ROLE_DEFAULT_REDIRECT, true)).toBe('/admin/dashboard')
  })
})
