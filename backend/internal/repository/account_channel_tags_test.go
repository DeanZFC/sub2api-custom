package repository

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAccountChannelTagSchedulerSnapshotIsolation(t *testing.T) {
	id := int64(25)
	acc := service.Account{ID: 123, ChannelTagID: &id}
	raw, err := json.Marshal(acc)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "ChannelTagID")
	require.NotContains(t, string(raw), "channel_tag_id")
	full, meta, err := marshalSchedulerCacheAccount(acc)
	require.NoError(t, err)
	for _, payload := range [][]byte{full, meta} {
		decoded, err := decodeCachedAccountPayload(string(payload))
		require.NoError(t, err)
		require.Equal(t, acc.ChannelTagID, decoded.ChannelTagID)
		require.Equal(t, acc.ID, decoded.ID)
	}
	legacy, err := decodeCachedAccountPayload(string(raw))
	require.NoError(t, err)
	require.Nil(t, legacy.ChannelTagID)
}
