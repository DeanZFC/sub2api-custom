import { afterEach, describe, expect, it, vi } from 'vitest'
import { getQQPaymentCheckout, QQCheckoutError } from '../qqPayment'

afterEach(() => { vi.unstubAllGlobals(); localStorage.clear() })

describe('QQ checkout API', () => {
  it('sends only the scoped token in POST body and omits account credentials, cache and referrer', async () => {
    localStorage.setItem('auth_token', 'unrelated-account-token')
    const checkout = { order_id: 42, status: 'PENDING' }
    const request = vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({ code: 0, data: checkout }) })
    vi.stubGlobal('fetch', request)
    expect(await getQQPaymentCheckout('order-token')).toEqual(checkout)
    expect(request).toHaveBeenCalledWith('/api/v1/payment/public/qq/checkout', {
      method: 'POST', credentials: 'omit', cache: 'no-store', referrerPolicy: 'no-referrer',
      headers: { 'Content-Type': 'application/json' }, body: '{"token":"order-token"}', signal: undefined,
    })
  })

  it('keeps token rejection local without clearing or refreshing the unrelated account session', async () => {
    localStorage.setItem('auth_token', 'unrelated-account-token')
    localStorage.setItem('refresh_token', 'unrelated-refresh-token')
    const request = vi.fn().mockResolvedValue({ ok: false, status: 401, json: async () => ({ code: 'INVALID_QQ_CHECKOUT_TOKEN', message: 'untrusted upstream detail' }) })
    vi.stubGlobal('fetch', request)
    await expect(getQQPaymentCheckout('expired-token')).rejects.toMatchObject(new QQCheckoutError(401, 'INVALID_QQ_CHECKOUT_TOKEN'))
    expect(request).toHaveBeenCalledOnce()
    expect(localStorage.getItem('auth_token')).toBe('unrelated-account-token')
    expect(localStorage.getItem('refresh_token')).toBe('unrelated-refresh-token')
  })
})
