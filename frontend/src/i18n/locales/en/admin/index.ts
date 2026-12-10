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
    activeSubscriptions: "Active subscription groups",
    image: "Independent image rate",
    video: "Independent video rate",
    deleteTitle: "Delete tag “{name}”?",
    deleteImpact: "This removes the tag from {members} users and deletes its {rates} group rate rules.",
    deleted: "Tag deleted",
    title: "User tags",
    tag: "Tag",
    new: "Create new tag",
    members: "{count} members",
    name: "Tag name",
    color: "Color",
    viewMembers: "View members ({count})",
    addSelected: "Add to {count} selected users",
    removeSelected: "Remove from {count} selected users",
    rates: "Tag group rates",
    rateHint: "Personal rates take priority, followed by the lowest matching tag rate. Clear a field and save to remove that rule.",
    defaultRate: "Default {rate}×",
    inherit: "Unset",
    empty: "Create a tag in Users to set its rate for this group.",
    saved: "Saved",
    failed: "User tag operation failed",
    retry: "Retry",
    groupRates: "{name} · Tag rates",
    all: "All tags",
    effective: "Effective {rate}× · {source}",
    personal: "Personal rate",
    group: "Group default",
    snapshot: "Base rate source",
    selectedTitle: "User tags ({count} users selected)",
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
