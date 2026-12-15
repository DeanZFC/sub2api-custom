import type { ConfigSection } from './configSections'

export const tabs = [
  { key: 'connection', icon: 'link', label: 'qqbot.connection' },
  { key: 'chat', icon: 'chat', label: 'qqbot.simple.chatCapability' },
  { key: 'images', icon: 'sparkles', label: 'qqbot.images' },
  { key: 'autonomous', icon: 'brain', label: 'qqbot.autonomous.workspaceTitle' },
  { key: 'commands', icon: 'terminal', label: 'qqbot.customCommands' },
  { key: 'service', icon: 'lightbulb', label: 'qqbot.serviceHelp.tab' },
  { key: 'notifications', icon: 'bell', label: 'qqbot.priceNotifications.title' },
  { key: 'limits', icon: 'chartBar', label: 'qqbot.limits' },
  { key: 'groups', icon: 'users', label: 'qqbot.workspace.groups' },
  { key: 'pets', icon: 'badge', label: 'qqbot.pet.tab' },
  { key: 'moderation', icon: 'shield', label: 'qqbot.moderation.title' }
] as const
export type SettingsTab = (typeof tabs)[number]['key']
export const groupTabs: SettingsTab[] = ['groups', 'pets', 'moderation']
export const categories: { label: string; tabs: SettingsTab[] }[] = [
  { label: 'qqbot.workspace.connectCategory', tabs: ['connection', 'chat', 'images'] },
  { label: 'qqbot.workspace.behaviorCategory', tabs: ['autonomous', 'commands', 'service'] },
  { label: 'qqbot.workspace.operationsCategory', tabs: ['notifications', 'limits'] }
]

export const panelViews = {
  chat: ['provider', 'assistant', 'persona', 'routing'],
  autonomous: ['participation', 'knowledge', 'preview', 'lab', 'quality'],
  notifications: ['delivery', 'health', 'announcement', 'records']
} as const
export type SettingsView = (typeof panelViews)[keyof typeof panelViews][number]
export function viewsFor(tab: SettingsTab): readonly SettingsView[] {
  return tab === 'chat' || tab === 'autonomous' || tab === 'notifications' ? panelViews[tab] : []
}
export function tabLabel(tab: SettingsTab) {
  return tabs.find(item => item.key === tab)!.label
}
export function tabSections(tab: SettingsTab): ConfigSection[] {
  if (tab === 'connection') return ['connection', 'groups']
  if (tab === 'autonomous') return ['autonomous', 'knowledge']
  if (tab === 'service' || tab === 'pets') return []
  return [tab]
}

export function settingsLocation(groups: boolean, tab: unknown, view: unknown) {
  const requested = tab === 'group-admins' ? 'groups'
    : tab === 'knowledge' || tab === 'preview' || tab === 'lab' || tab === 'quality' ? 'autonomous'
      : tabs.find(item => item.key === tab)?.key
  const selected = requested && groupTabs.includes(requested) === groups
    ? requested : groups ? 'groups' : 'connection'
  const views = viewsFor(selected)
  return { tab: selected, view: views.find(item => item === (tab === 'knowledge' || tab === 'preview' || tab === 'lab' || tab === 'quality' ? tab : view)) ?? views[0] }
}
