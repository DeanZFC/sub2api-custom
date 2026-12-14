import type { Account } from '@/types'

export function isSIWCAccount(account: Account | null | undefined): boolean {
  return account?.platform === 'openai' && account.type === 'oauth' && account.credentials?.oauth_client === 'siwc'
}
