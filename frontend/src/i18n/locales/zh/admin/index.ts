import astraGateway from './astraGateway'
import harvestFlow from './harvestFlow'
import overview from './overview'
import channels from './channels'
import accounts from './accounts'
import resources from './resources'
import ops from './ops'
import settings from './settings'
import audit from './audit'
import promptAudit from './promptAudit'
import plugins from './plugins'

export default {
  userTags: {
    groupRateUsers: "用户专属倍率",
    groupRateTags: "标签专属倍率",
    groupRateSearch: "搜索标签",
    groupRateEmpty: "本分组暂无标签专属倍率",
    activeSubscriptions: "有效订阅分组",
    image: "独立图片倍率",
    video: "独立视频倍率",
    deleteTitle: "删除标签「{name}」？",
    deleteImpact: "此操作将移除 {members} 名用户的标签关联，并删除该标签的 {rates} 条分组倍率规则。",
    deleted: "已删除标签",
    title: "用户标签",
    tag: "标签",
    new: "创建新标签",
    members: "{count} 人",
    name: "标签名称",
    color: "颜色",
    viewMembers: "查看成员（{count}）",
    addSelected: "为选中的 {count} 人添加标签",
    removeSelected: "为选中的 {count} 人移除标签",
    rates: "标签分组倍率",
    rateHint: "个人专属倍率优先。用户命中多个标签时，取该分组最低的标签倍率。",
    tagRateEmpty: "该标签暂无专属倍率。",
    tagUnavailable: "该标签不存在或已被删除。",
    assignMembersHint: "勾选要添加到「{name}」的用户。",
    addMembers: "添加成员",
    discardTitle: "放弃未保存的修改？",
    discardMessage: "本次切换会丢弃尚未保存的内容。",
    discard: "放弃修改",
    keepEditing: "继续编辑",
    defaultRate: "默认 {rate}×",
    inherit: "未设置",
    empty: "在用户管理中创建标签后，即可为此分组设置标签倍率。",
    saved: "已保存",
    failed: "用户标签操作失败",
    retry: "重试",
    groupRates: "{name} · 标签倍率",
    all: "所有标签",
    effective: "生效 {rate}× · {source}",
    personal: "个人专属",
    group: "分组默认",
    snapshot: "基础倍率来源",
    selectedTitle: "用户标签（已选 {count} 人）",
  },
  ...astraGateway,
  ...harvestFlow,
  ...overview,
  ...channels,
  ...accounts,
  ...resources,
  ...ops,
  ...settings,
  ...audit,
  ...promptAudit,
  ...plugins,
}
