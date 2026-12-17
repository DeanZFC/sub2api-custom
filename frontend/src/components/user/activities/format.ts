// Activity rewards can be as small as 0.00000001 USD.
const usd = new Intl.NumberFormat('en-US', {
  style: 'currency',
  currency: 'USD',
  maximumFractionDigits: 8,
})

export const rewardUSD = (amount: number) => usd.format(amount)

export function rewardStatus(status: string, t: (key: string) => string): string {
  if (status === 'fulfilled') return t('activities.fulfilled')
  if (status === 'pending') return t('activities.pending')
  return status
}
