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
import directAccess from './directAccess'

export default {
  directAccess,
  userTags: {
    groupRateUsers: "User rates",
    groupRateTags: "Tag rates",
    groupRateSearch: "Search tags",
    groupRateEmpty: "This group has no tag rates.",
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
    rates: "Tag group rates",
    rateHint: "A personal rate takes priority. When multiple tags apply, the lowest tag rate for the group wins.",
    tagRateEmpty: "This tag has no group rates.",
    addMembers: "Add members",
    memberList: "Tag members",
    searchMembers: "Search by email or username",
    noSearchResults: "No matching users found.",
    alreadyMember: "Added",
    memberAdded: "Tag member added",
    discardTitle: "Discard unsaved changes?",
    discardMessage: "Continuing will discard your unsaved edits.",
    discard: "Discard changes",
    keepEditing: "Keep editing",
    defaultRate: "Default {rate}×",
    inherit: "Unset",
    empty: "Create a tag in User tags to set its rate for this group.",
    saved: "Saved",
    failed: "User tag operation failed",
    retry: "Retry",
    groupRates: "{name} · Tag rates",
    all: "All tags",
    effective: "Effective {rate}× · {source}",
    personal: "Personal rate",
    group: "Group default",
    snapshot: "Base rate source",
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
