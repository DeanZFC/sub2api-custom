package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPIKeyAuthSnapshotCacheControl(t *testing.T) {
	key := &APIKey{
		ID: 9, UserID: 1, User: &User{ID: 1, Status: StatusActive},
		GroupID: new(int64(2)), FallbackGroupID: new(int64(3)),
		Group: &Group{ID: 2, Platform: PlatformOpenAI, Status: StatusActive, CacheControlEnabled: true, CacheHitRateLimit: 80.25,
			CacheHitRateFloor: 45.75, CacheHitRateJitter: new(0.0), CacheCompensateZero: true},
		FallbackGroup: &Group{ID: 3, Platform: PlatformOpenAI, Status: StatusActive, CacheControlEnabled: true, CacheHitRateLimit: 60.1,
			CacheHitRateFloor: 25.25, CacheHitRateJitter: new(0.75)},
	}
	svc := &APIKeyService{}
	encoded, err := json.Marshal(&APIKeyAuthCacheEntry{Snapshot: svc.snapshotFromAPIKey(context.Background(), key)})
	require.NoError(t, err)
	var entry APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal(encoded, &entry))
	restored, used, err := svc.applyAuthCacheEntry(key.Key, &entry)
	require.NoError(t, err)
	require.True(t, used)
	require.NotNil(t, restored.Group)
	require.True(t, restored.Group.CacheControlEnabled)
	require.Equal(t, 80.25, restored.Group.CacheHitRateLimit)
	require.Equal(t, 45.75, restored.Group.CacheHitRateFloor)
	require.Zero(t, restored.Group.CacheHitRateJitterOrDefault())
	require.True(t, restored.Group.CacheCompensateZero)
	require.NotNil(t, restored.FallbackGroup)
	require.True(t, restored.FallbackGroup.CacheControlEnabled)
	require.Equal(t, 60.1, restored.FallbackGroup.CacheHitRateLimit)
	require.Equal(t, 25.25, restored.FallbackGroup.CacheHitRateFloor)
	require.Equal(t, 0.75, restored.FallbackGroup.CacheHitRateJitterOrDefault())
	require.False(t, restored.FallbackGroup.CacheCompensateZero)

	entry.Snapshot.Version = 37 // predates group cache floor, jitter and zero-hit policy
	_, used, err = svc.applyAuthCacheEntry(key.Key, &entry)
	require.NoError(t, err)
	require.False(t, used)
}
