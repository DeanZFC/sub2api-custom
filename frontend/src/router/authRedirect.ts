/**
 * Internal redirect marker used when an OAuth flow has no explicit target.
 * OAuth providers and the backend carry this value through their state, then
 * the authenticated callback resolves it from the account role.
 */
export const AUTH_ROLE_DEFAULT_REDIRECT = '/__auth_role_default__'

/**
 * Resolve the landing page after an authenticated flow completes.
 *
 * An explicit redirect belongs to the flow that initiated authentication and
 * therefore takes precedence over the role-based default.
 */
export function resolveAuthenticatedRedirectPath(
  redirect: string | null | undefined,
  isAdmin: boolean
): string {
  const explicitRedirect = typeof redirect === 'string' ? redirect.trim() : ''
  if (explicitRedirect && explicitRedirect !== AUTH_ROLE_DEFAULT_REDIRECT) {
    return explicitRedirect
  }

  return isAdmin ? '/admin/dashboard' : '/dashboard'
}
