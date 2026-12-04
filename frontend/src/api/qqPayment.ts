import { buildApiUrl } from './url'
import type { QQPaymentCheckout } from '@/types/payment'

export class QQCheckoutError extends Error {
  constructor(public status: number, public code: string) {
    super('QQ checkout request failed')
  }
}

/** No account credentials or auth-refresh redirects: the token grants one order only. */
export async function getQQPaymentCheckout(token: string, signal?: AbortSignal): Promise<QQPaymentCheckout> {
  const response = await fetch(buildApiUrl('/payment/public/qq/checkout'), {
    method: 'POST',
    credentials: 'omit',
    cache: 'no-store',
    referrerPolicy: 'no-referrer',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ token }),
    signal,
  })
  const body = await response.json()
  if (!response.ok || body?.code !== 0 || !body.data) {
    throw new QQCheckoutError(response.status, String(body?.code ?? ''))
  }
  return body.data as QQPaymentCheckout
}
