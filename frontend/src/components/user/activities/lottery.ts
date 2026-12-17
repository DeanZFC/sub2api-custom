import type { ActivityPrize } from '@/api/activities'
import { rewardUSD } from './format'

export function sectorLabel(prize: ActivityPrize, index: number, size: number) {
  if (size > 12) return String(index + 1)
  const cashOnly = prize.amount > 0 && !prize.chances && !prize.coupon_quantity
  const label = cashOnly ? rewardUSD(prize.amount).replace(/\.00$/, '') : prize.name
  // For long names the corresponding numbered row gives full detail.
  const units = Array.from(label).reduce((n, char) => n + (char.charCodeAt(0) < 128 ? 0.62 : 1), 0)
  const maxUnits = size <= 6 ? 4.5 : size <= 9 ? 3.2 : 2.3
  return units > maxUnits ? '#' + (index + 1) : label
}

export const lotteryMessages = {
  zh: {
    wheel: '幸运大转盘',
    available: '可抽 {count} 次',
    intro: '每抽消耗 1 次机会，单次最多连抽 10 次。',
    last: '连抽时，转盘显示最后一抽的结果。',
    next: '下次抽奖进度',
    earn: '完成「{name}」可获 {count} 次抽奖机会。',
    tasks: '查看任务',
    guarantee: '保底进度',
    guaranteedNext: '下一抽自动进入保底奖池。',
    guaranteed: '每 {every} 抽自动进入一次保底奖池，还差 {left} 抽。',
    start: '立即抽奖',
    batch: '{count} 连抽',
    spinning: '抽奖中',
    pool: '奖池与概率',
    odds: '转盘扇区大小仅供展示，中奖概率以表中数值为准。',
    history: '近期抽奖记录',
    empty: '暂无抽奖记录',
    emptyHint: '抽奖后可以在这里查看结果。',
    noPrize: '未中奖',
  },
  en: {
    wheel: 'Lucky wheel',
    available: '0 draws left | 1 draw left | {count} draws left',
    intro: 'Each spin uses one draw. You can draw up to 10 times at once.',
    last: 'For multiple draws, the wheel shows the last result.',
    next: 'Earn more draws',
    earn: 'Complete “{name}” to earn {count} more.',
    tasks: 'View tasks',
    guarantee: 'Guarantee progress',
    guaranteedNext: 'Your next draw uses the guaranteed pool.',
    guaranteed: 'Every {every} draws, you automatically enter the guaranteed pool. {left} to go.',
    start: 'Draw now',
    batch: 'Draw × {count}',
    spinning: 'Drawing',
    pool: 'Prizes and odds',
    odds: 'The wheel shows each prize in an equal space. Actual odds are listed below.',
    history: 'Recent draws',
    empty: 'No recent draws',
    emptyHint: 'Your results will appear here after you play.',
    noPrize: 'No prize',
  },
}
