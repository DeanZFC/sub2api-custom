import { useI18n } from 'vue-i18n'

type DisplayHint = string | undefined | null

export function firstQQDisplayName(id: string, ...hints: DisplayHint[]): string {
  for (const hint of hints) {
    const candidate = typeof hint === 'string' ? hint.trim() : ''
    if (candidate && candidate !== id) return candidate
  }
  return ''
}

export function useQQIdentityLabels() {
  const { t } = useI18n()

  const groupName = (id: string, ...hints: DisplayHint[]) => firstQQDisplayName(id, ...hints) || t('qqbot.missingGroupName')
  const memberName = (id: string, ...hints: DisplayHint[]) => firstQQDisplayName(id, ...hints) || t('qqbot.missingNickname')
  const groupCaption = (id: string, ...hints: DisplayHint[]) => id ? `${groupName(id, ...hints)} · ${id}` : '—'

  return { groupName, memberName, groupCaption }
}
