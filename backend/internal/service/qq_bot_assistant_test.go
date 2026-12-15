package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	"github.com/stretchr/testify/require"
)

func TestQQBotChatKeyStatus(t *testing.T) {
	group, other := int64(17), int64(18)
	c := qqbot.Config{SiteOwnerID: 12, SiteGroupID: group, APIKey: "local-test-only"}
	ready := APIKey{UserID: c.SiteOwnerID, GroupID: &group, Status: StatusActive, Key: APIKeyStoredValue(c.APIKey)}
	require.Equal(t, "missing", qqChatKeyStatus(c, nil, ErrAPIKeyNotFound))
	require.Equal(t, "missing", qqChatKeyStatus(c, nil, nil))
	require.Equal(t, "unknown", qqChatKeyStatus(c, nil, errors.New("unavailable")))
	require.Equal(t, "ready", qqChatKeyStatus(c, &ready, nil))
	provider := setupProvider(&ready)
	require.Equal(t, "missing", provider.ChatKeyStatus(context.Background(), c))
	c.SiteAPIKeyID = 8
	require.Equal(t, "ready", provider.ChatKeyStatus(context.Background(), c))
	past := time.Now().Add(-time.Minute)
	for _, tc := range []struct {
		want   string
		change func(*APIKey)
	}{
		{"disabled", func(k *APIKey) { k.Status = "disabled" }},
		{"expired", func(k *APIKey) { k.ExpiresAt = &past }},
		{"exhausted", func(k *APIKey) { k.Quota, k.QuotaUsed = 10, 10 }},
		{"mismatch", func(k *APIKey) { k.UserID++ }},
		{"mismatch", func(k *APIKey) { k.GroupID = &other }},
		{"mismatch", func(k *APIKey) { k.GroupID = nil }},
		{"mismatch", func(k *APIKey) { k.Key = APIKeyStoredValue("rotated") }},
	} {
		k := ready
		tc.change(&k)
		require.Equal(t, tc.want, qqChatKeyStatus(c, &k, nil))
	}
}
