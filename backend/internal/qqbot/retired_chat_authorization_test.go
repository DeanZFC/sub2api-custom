package qqbot

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRetiredChatAuthorizationConfigIsIgnored(t *testing.T) {
	for _, legacy := range []string{
		`[{"app_id":"app","group_id":"group","member_id":"former-admin","nickname":"历史授权"}]`,
		`[{"app_id":"another-app","group_id":"removed-group","member_id":""}]`,
		`{"obsolete":"shape"}`,
		`null`,
	} {
		t.Run(legacy, func(t *testing.T) {
			c := DefaultConfig()
			require.NoError(t, json.Unmarshal([]byte(`{"app_id":"app","allowed_groups":["group"],"group_admins":`+legacy+`}`), &c))
			require.NoError(t, validateConfig(c), "retired authorization must not prevent current configuration changes")
			require.False(t, c.moderationExempt("group", "former-admin"))
			require.Equal(t, spamSourceOK, spamReportProtectionReason(c, "group", "former-admin"))
			require.Empty(t, memberDirectoryConfigured(c, MemberDirectoryFilter{GroupID: "group"}))
			require.NotContains(t, configVersions(c), "group-admins")
			raw, err := json.Marshal(c.Public())
			require.NoError(t, err)
			require.NotContains(t, string(raw), "group_admins")
			_, err = mergeConfigSection(c, c, "group-admins")
			require.ErrorContains(t, err, "未知配置模块")

			c.Moderation.Exemptions = []ModerationExemption{{GroupID: "group", MemberID: "former-admin"}}
			require.True(t, c.moderationExempt("group", "former-admin"), "explicit moderation exemptions remain supported")
			require.Equal(t, spamSourceWhitelist, spamReportProtectionReason(c, "group", "former-admin"))
		})
	}
}
