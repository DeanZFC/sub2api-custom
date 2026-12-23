package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPIKeyAuthSnapshotGroupForceOpenAIFastRoundtrip(t *testing.T) {
	groupID := int64(50)
	apiKey := &APIKey{
		ID: 82, UserID: 40, GroupID: &groupID, Key: "sk-fast-roundtrip", Status: StatusActive,
		User: &User{ID: 40, Status: StatusActive},
		Group: &Group{
			ID: groupID, Name: "fast-roundtrip", Platform: PlatformOpenAI, Status: StatusActive,
			Hydrated: true, ForceOpenAIFast: true, FreeOpenAIFast: true,
			OpenAIFastRoutingPolicy: OpenAIFastRoutingPreferFree,
		},
		FallbackGroupID: new(int64(53)),
		FallbackGroup: &Group{ID: 53, Platform: PlatformComposite, Status: StatusActive, Hydrated: true,
			FreeOpenAIFast: true, OpenAIFastRoutingPolicy: OpenAIFastRoutingFreeOnly},
	}
	svc := &APIKeyService{}

	payload, err := json.Marshal(&APIKeyAuthCacheEntry{Snapshot: svc.snapshotFromAPIKey(context.Background(), apiKey)})
	require.NoError(t, err)
	var cached APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal(payload, &cached))

	materialized, used, err := svc.applyAuthCacheEntry(apiKey.Key, &cached)
	require.NoError(t, err)
	require.True(t, used)
	require.NotNil(t, materialized.Group)
	require.True(t, materialized.Group.Hydrated)
	require.True(t, materialized.Group.ForceOpenAIFast)
	require.True(t, materialized.Group.FreeOpenAIFast)
	require.Equal(t, OpenAIFastRoutingPreferFree, materialized.Group.OpenAIFastRoutingPolicy)
	require.NotNil(t, materialized.FallbackGroup)
	require.Equal(t, OpenAIFastRoutingFreeOnly, materialized.FallbackGroup.OpenAIFastRoutingPolicy)
	require.Equal(t, apiKeyAuthSnapshotVersion, cached.Snapshot.Version)
	cached.Snapshot.Version = 36 // did not carry Fast routing policy
	_, used, err = svc.applyAuthCacheEntry(apiKey.Key, &cached)
	require.NoError(t, err)
	require.False(t, used)
}

func TestAPIKeyAuthSnapshotGroupUltrafastRoundtrip(t *testing.T) {
	groupID := int64(51)
	apiKey := &APIKey{
		ID: 83, UserID: 40, GroupID: &groupID, Key: "sk-ultrafast-roundtrip", Status: StatusActive,
		User:          &User{ID: 40, Status: StatusActive},
		Group:         &Group{ID: groupID, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true, ForceOpenAIServiceTier: "ultrafast"},
		FallbackGroup: &Group{ID: 52, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true, ForceOpenAIServiceTier: "priority", ForceOpenAIFast: true},
	}
	svc := &APIKeyService{}
	payload, err := json.Marshal(&APIKeyAuthCacheEntry{Snapshot: svc.snapshotFromAPIKey(context.Background(), apiKey)})
	require.NoError(t, err)
	var cached APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal(payload, &cached))
	materialized, used, err := svc.applyAuthCacheEntry(apiKey.Key, &cached)
	require.NoError(t, err)
	require.True(t, used)
	require.Equal(t, "ultrafast", materialized.Group.ForceOpenAIServiceTier)
	require.False(t, materialized.Group.ForceOpenAIFast)
	require.Equal(t, "priority", materialized.FallbackGroup.ForceOpenAIServiceTier)
	require.True(t, materialized.FallbackGroup.ForceOpenAIFast)
}

func TestAPIKeyAuthSnapshotGroupForceOpenAIUltrafastRoundtrip(t *testing.T) {
	groupID := int64(51)
	apiKey := &APIKey{
		ID: 83, UserID: 40, GroupID: &groupID, Key: "sk-ultrafast-roundtrip", Status: StatusActive,
		User: &User{ID: 40, Status: StatusActive},
		Group: &Group{
			ID: groupID, Name: "ultrafast-roundtrip", Platform: PlatformOpenAI, Status: StatusActive,
			Hydrated: true, ForceOpenAIUltrafast: true, FreeOpenAIUltrafast: true,
		},
		FallbackGroup: &Group{ID: 52, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true, ForceOpenAIUltrafast: true, FreeOpenAIUltrafast: true, ForceOpenAIFast: true},
	}
	svc := &APIKeyService{}

	payload, err := json.Marshal(&APIKeyAuthCacheEntry{Snapshot: svc.snapshotFromAPIKey(context.Background(), apiKey)})
	require.NoError(t, err)
	require.Contains(t, string(payload), `"force_openai_ultrafast":true`)
	var cached APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal(payload, &cached))

	materialized, used, err := svc.applyAuthCacheEntry(apiKey.Key, &cached)
	require.NoError(t, err)
	require.True(t, used)
	require.NotNil(t, materialized.Group)
	require.True(t, materialized.Group.ForceOpenAIUltrafast)
	require.True(t, materialized.Group.FreeOpenAIUltrafast)
	require.False(t, materialized.Group.ForceOpenAIFast)
	require.NotNil(t, materialized.FallbackGroup)
	require.True(t, materialized.FallbackGroup.ForceOpenAIUltrafast)
	require.True(t, materialized.FallbackGroup.FreeOpenAIUltrafast)
	require.True(t, materialized.FallbackGroup.ForceOpenAIFast)
}
