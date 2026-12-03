package repository

import (
	"encoding/json"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// Minute and rollup facts use positive IDs for ordinary groups, zero for
// ungrouped traffic, and negative IDs for an immutable set of quality groups.
const channelMonitorV2UsageGroup = "COALESCE(-ul.quality_group_set_id, ul.group_id, 0)"
const channelMonitorV2ErrorGroup = "COALESCE(-current_error.quality_group_set_id, current_error.group_id, 0)"

func channelMonitorV2GroupMatch(group, set, param string) string {
	return "(" + group + " = ANY(" + param + ") OR " + set + " IN (SELECT id FROM channel_quality_group_sets WHERE group_ids && " + param + "))"
}

func channelMonitorV2GroupsInDimension(by service.ChannelMonitorV2GroupBy) bool {
	return by == service.ChannelMonitorV2GroupByPlatformGroup || by == service.ChannelMonitorV2GroupByPlatformGroupModel
}

func channelMonitorV2DisplayBySource(cfg service.ChannelMonitorV2Config) map[int64]int64 {
	bySource := make(map[int64]int64)
	for display, sources := range cfg.GroupSources {
		for _, source := range sources {
			bySource[source] = display
		}
	}
	return bySource
}

func channelMonitorV2DisplayGroups(ids []int64, cfg service.ChannelMonitorV2Config) []int64 {
	if len(cfg.GroupSources) == 0 || len(ids) == 0 {
		return ids
	}
	mapped := channelMonitorV2DisplayBySource(cfg)
	display := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, hidden := mapped[id]; !hidden {
			display = append(display, id)
		}
	}
	return display
}

// Authorization and picker filters select display groups. Only then may a
// monitor query read the contributing groups' historical facts.
func channelMonitorV2SourceGroupIDs(filter service.ChannelMonitorV2Filter, cfg service.ChannelMonitorV2Config) ([]int64, bool) {
	display, empty := channelMonitorV2ScopedGroupIDs(filter, cfg)
	if empty || len(cfg.GroupSources) == 0 || len(display) == 0 {
		return display, empty
	}
	ids := append([]int64(nil), display...)
	for _, id := range display {
		ids = append(ids, cfg.GroupSources[id]...)
	}
	return ids, false
}

// Expand a set only for per-group views. With an allowlist, number only the
// visible groups so dimensions can count the first one toward platform totals.
func channelMonitorV2ProjectGroups(key string, expand bool, filter service.ChannelMonitorV2Filter, cfg service.ChannelMonitorV2Config, args *[]any) (group, join string) {
	if !expand {
		return key, ""
	}
	ids, empty := channelMonitorV2ScopedGroupIDs(filter, cfg)
	where := ""
	if empty {
		where = " WHERE FALSE"
	} else if len(ids) > 0 {
		*args = append(*args, pq.Array(ids))
		where = fmt.Sprintf(" WHERE member = ANY($%d)", len(*args))
	}
	members := "unnest(COALESCE(qs.group_ids, ARRAY[" + key + "])) AS member"
	if len(cfg.GroupSources) > 0 {
		// A shared probe can belong to several sources for the same display
		// group. Collapse those matches before numbering the visible groups.
		bySource, _ := json.Marshal(channelMonitorV2DisplayBySource(cfg))
		*args = append(*args, string(bySource))
		members = fmt.Sprintf("(SELECT DISTINCT COALESCE(($%d::jsonb ->> member::text)::bigint, member) AS member FROM %s) projected", len(*args), members)
	}
	return "visible.group_id", " LEFT JOIN channel_quality_group_sets qs ON qs.id = -(" + key + ") CROSS JOIN LATERAL (SELECT member AS group_id, row_number() OVER (ORDER BY member) AS ordinal FROM " + members + where + ") visible "
}
