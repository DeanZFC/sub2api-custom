import type { QQBotConfig, QQLabDraft, QQReviewCase } from '@/api/qqbot'
import { defaultAssistantConfig } from '@/api/qqbot'
import { defaultGroupPolicy } from './configSections'

// Limit the data sent to the comparison endpoint. A changed endpoint or
// credential never enters a probe, including the backup provider's secret.
export function comparisonDraft(saved: QQBotConfig, draft: QQBotConfig, group: string): QQLabDraft | undefined {
  const select = (c: QQBotConfig) => {
    const { general_model, code_model, reasoning_model, vision_model, ambient_model, history_tokens } = { ...defaultAssistantConfig(), ...c.assistant }
    return {
      system_prompt: c.system_prompt,
      chat_model: c.chat_model,
      max_output_tokens: c.max_output_tokens,
      history_messages: c.history_messages,
      routing: { general_model, code_model, reasoning_model, vision_model, ambient_model, history_tokens },
      site_knowledge: c.site_knowledge,
      policy: c.group_policies?.find(item => item.group_id === group) || defaultGroupPolicy(group),
      autonomous: c.autonomous,
      custom_commands: c.custom_commands
    }
  }
  const before = select(saved), after = select(draft)
  const changes = Object.entries(after).filter(([key, value]) =>
    JSON.stringify(before[key as keyof typeof before]) !== JSON.stringify(value))
  return changes.length ? Object.fromEntries(changes) : undefined
}

export const scenarios = ['direct', 'ambient', 'image'] as const
export const actions = ['chat', 'silence', 'command', 'query', 'confirm', 'guide', 'web', 'ambient', 'memory', 'summary'] as const
export const ratingKeys = ['helpful', 'off_topic', 'unresolved', 'wrong', 'verbose', 'interruption'] as const
// Synthetic QQ messages. No production transcripts or real user identifiers.
export const regressionExamples: QQReviewCase[] = [
  { question: '给小学生讲讲为什么会有彩虹', scene: 'direct', expected: 'chat' },
  { question: '帮我写一个 Python 函数，去掉列表中的重复值', scene: 'direct', expected: 'chat' },
  { question: '把“明天见”翻译成法语', scene: 'direct', expected: 'chat' },
  { question: '详细分析这两种方案的优缺点', scene: 'direct', expected: 'chat' },
  { question: '帮我看看这张截图哪里不对', scene: 'image', expected: 'chat' },
  { question: '能读出图片里的文字吗', scene: 'image', expected: 'chat' },
  { question: '账户', scene: 'direct', expected: 'chat', history: [{ question: '网站上有什么服务', answer: '想先了解账户还是模型价格？' }] },
  { question: '第二个', scene: 'direct', expected: 'chat', history: [{ question: '怎么练口语', answer: '有两种方法。第一种跟读，第二种模拟对话。选哪个？' }] },
  { question: '还是不行', scene: 'direct', expected: 'chat', history: [{ question: 'Python 启动后卡住', answer: '先在终端单独运行这个文件试试。' }] },
  { question: '换个话题，推荐一本小说', scene: 'direct', expected: 'chat', history: [{ question: 'Vue 组件怎么写', answer: '先创建一个组件文件。' }] },
  { question: '怎么绑定网站账号', scene: 'direct', expected: 'guide' },
  { question: '我还有多少钱', scene: 'direct', expected: 'query' },
  { question: '我今天签到了吗', scene: 'direct', expected: 'query' },
  { question: '我想充值50块钱', scene: 'direct', expected: 'confirm' },
  { question: '帮我来个十连抽', scene: 'direct', expected: 'confirm' },
  { question: '/帮助', scene: 'direct', expected: 'command' },
  { question: '/签到', scene: 'ambient', expected: 'command' },
  { question: '/抽奖 1', scene: 'direct', expected: 'command' },
  { question: '/生图 一只橘猫', scene: 'direct', expected: 'command' },
  { question: '我的余额', scene: 'direct', expected: 'command' },
  { question: '谢谢，解决了', scene: 'ambient', expected: 'silence' },
  { question: '你们俩先吃饭吧', scene: 'ambient', expected: 'silence' },
  { question: 'CTAV 刚才说的那个方法不错', scene: 'ambient', expected: 'silence' },
  { question: '不用回复', scene: 'ambient', expected: 'silence' },
  { question: '有人知道这个报错怎么解决吗？', scene: 'ambient', expected: 'ambient' }
]
