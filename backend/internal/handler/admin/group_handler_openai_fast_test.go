package admin

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGroupRequestsDecodeForceOpenAIFast(t *testing.T) {
	var createReq CreateGroupRequest
	require.NoError(t, json.Unmarshal([]byte(`{"name":"fast","force_openai_fast":true,"free_openai_fast":true,"openai_fast_routing_policy":"prefer_free"}`), &createReq))
	require.True(t, createReq.ForceOpenAIFast)
	require.True(t, createReq.FreeOpenAIFast)
	require.Equal(t, new("prefer_free"), createReq.OpenAIFastRoutingPolicy)

	var updateReq UpdateGroupRequest
	require.NoError(t, json.Unmarshal([]byte(`{"force_openai_fast":false,"free_openai_fast":false,"openai_fast_routing_policy":"free_only"}`), &updateReq))
	require.NotNil(t, updateReq.ForceOpenAIFast)
	require.False(t, *updateReq.ForceOpenAIFast)
	require.NotNil(t, updateReq.FreeOpenAIFast)
	require.False(t, *updateReq.FreeOpenAIFast)
	require.Equal(t, new("free_only"), updateReq.OpenAIFastRoutingPolicy)

	var omitted UpdateGroupRequest
	require.NoError(t, json.Unmarshal([]byte(`{}`), &omitted))
	require.Nil(t, omitted.ForceOpenAIFast)
	require.Nil(t, omitted.FreeOpenAIFast)
	require.Nil(t, omitted.OpenAIFastRoutingPolicy)
}

func TestGroupRequestsDecodeForcedServiceTier(t *testing.T) {
	var createReq CreateGroupRequest
	require.NoError(t, json.Unmarshal([]byte(`{"force_openai_service_tier":"ultrafast"}`), &createReq))
	require.NotNil(t, createReq.ForceOpenAIServiceTier)
	require.Equal(t, "ultrafast", *createReq.ForceOpenAIServiceTier)

	var updateReq UpdateGroupRequest
	require.NoError(t, json.Unmarshal([]byte(`{"force_openai_service_tier":""}`), &updateReq))
	require.NotNil(t, updateReq.ForceOpenAIServiceTier)
	require.Empty(t, *updateReq.ForceOpenAIServiceTier)

	var omittedCreate CreateGroupRequest
	var omittedUpdate UpdateGroupRequest
	require.NoError(t, json.Unmarshal([]byte(`{}`), &omittedCreate))
	require.NoError(t, json.Unmarshal([]byte(`{}`), &omittedUpdate))
	require.Nil(t, omittedCreate.ForceOpenAIServiceTier)
	require.Nil(t, omittedUpdate.ForceOpenAIServiceTier)
}

func TestGroupRequestsDecodeForceOpenAIUltrafast(t *testing.T) {
	var createReq CreateGroupRequest
	require.NoError(t, json.Unmarshal([]byte(`{"name":"ultrafast","force_openai_ultrafast":true,"free_openai_ultrafast":true}`), &createReq))
	require.True(t, createReq.ForceOpenAIUltrafast)
	require.True(t, createReq.FreeOpenAIUltrafast)
	require.False(t, createReq.ForceOpenAIFast)

	var updateReq UpdateGroupRequest
	require.NoError(t, json.Unmarshal([]byte(`{"force_openai_fast":false,"force_openai_ultrafast":true,"free_openai_ultrafast":false}`), &updateReq))
	require.NotNil(t, updateReq.ForceOpenAIUltrafast)
	require.True(t, *updateReq.ForceOpenAIUltrafast)
	require.NotNil(t, updateReq.FreeOpenAIUltrafast)
	require.False(t, *updateReq.FreeOpenAIUltrafast)
	require.NotNil(t, updateReq.ForceOpenAIFast)
	require.False(t, *updateReq.ForceOpenAIFast)

	var omitted UpdateGroupRequest
	require.NoError(t, json.Unmarshal([]byte(`{}`), &omitted))
	require.Nil(t, omitted.ForceOpenAIUltrafast)
	require.Nil(t, omitted.FreeOpenAIUltrafast)
}
