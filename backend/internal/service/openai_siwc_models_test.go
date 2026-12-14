package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSIWCModelDiscovery(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want []string
	}{
		{"public API", `{"object":"list","data":[{"id":" z "},{"id":"a"},{"id":"z"},{"id":" "},{"name":"label"}]}`, []string{"a", "z"}},
		{"manifest", `{"models":[{"id":"internal","slug":"listed","visibility":"list"},{"slug":"hidden","visibility":"hide"},{"slug":"unknown"}]}`, []string{"listed"}},
		{"both", `{"data":[{"id":"a"},{"id":"b"},{"id":"c","visibility":"hide"}],"models":[{"slug":"b","visibility":"hide"},{"slug":"z","visibility":"list"}]}`, []string{"a", "z"}},
		{"no visible entries", `{"models":[{"slug":"hidden","visibility":"hide"}]}`, nil},
		{"malformed", `{"data":[`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &httpUpstreamRecorder{resp: modelReplacementResponse(http.StatusOK, tc.body)}
			svc := &AccountTestService{cfg: upstreamModelSyncTestConfig(), httpUpstream: upstream}
			got, err := svc.FetchUpstreamSupportedModels(context.Background(), siwcTransportTestAccount())
			if tc.want == nil {
				var syncErr *UpstreamModelSyncError
				require.ErrorAs(t, err, &syncErr)
				require.Equal(t, UpstreamModelSyncErrorUpstream, syncErr.Kind)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.want, got)
			require.Equal(t, "https://api.openai.com/v1/models", upstream.lastReq.URL.String())
			require.Empty(t, upstream.lastReq.Header.Get("ChatGPT-Account-ID"))
		})
	}
}

func TestSIWCModelCatalogSync(t *testing.T) {
	const body = `{"data":[{"id":"first","reasoning":false,"input_modalities":["text"],"context_window":64000}],
		"models":[{"id":"internal","slug":"second","visibility":"list","reasoning":false,"input_modalities":["text"],"context_window":96000},
		{"slug":"hidden","visibility":"hide","reasoning":false,"input_modalities":["text"],"context_window":128000}]}`
	upstream := &httpUpstreamRecorder{resp: modelReplacementResponse(http.StatusOK, body)}
	repo := &upstreamModelMetadataRepoStub{}
	svc := &AccountTestService{accountRepo: repo, cfg: upstreamModelSyncTestConfig(), httpUpstream: upstream}
	account := siwcTransportTestAccount()
	account.Credentials["model_mapping"] = map[string]any{"old": "hidden"}
	catalog, err := svc.SyncUpstreamModelCatalog(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, []string{"first", "second"}, catalog.Models)
	require.Empty(t, catalog.Warnings)
	require.Len(t, catalog.Metadata, 2)
	require.EqualValues(t, 64000, catalog.Metadata["first"].ContextWindow)
	require.EqualValues(t, 96000, catalog.Metadata["second"].ContextWindow)
	saved := repo.updates[UpstreamModelMetadataExtraKey].(UpstreamModelMetadataSnapshot)
	require.Equal(t, catalog.Metadata, saved.Models)
	require.Len(t, upstream.requests, 1)
}

func TestSIWCModelCatalogEnrichmentSkipsExplicitlyHiddenModels(t *testing.T) {
	upstream := &httpUpstreamRecorder{responses: []*http.Response{
		modelReplacementResponse(http.StatusOK, `{"data":[{"id":"listed"},{"id":"hidden","visibility":"hide"}]}`),
		modelReplacementResponse(http.StatusOK, `{"openai":{"models":{
			"listed":{"id":"listed","name":"Listed"},
			"configured":{"id":"configured","name":"Configured"},
			"hidden":{"id":"hidden","name":"Hidden"}
		}}}`),
	}}
	svc := &AccountTestService{cfg: upstreamModelSyncTestConfig(), httpUpstream: upstream}
	account := siwcTransportTestAccount()
	account.Credentials["model_mapping"] = map[string]any{"old": "hidden", "alias": "configured"}
	catalog, err := svc.SyncUpstreamModelCatalog(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, []string{"listed"}, catalog.Models)
	require.Contains(t, catalog.Metadata, "listed")
	require.Contains(t, catalog.Metadata, "configured")
	require.NotContains(t, catalog.Metadata, "hidden")
}

func TestSIWCModelReplaceMapping(t *testing.T) {
	upstream := &httpUpstreamRecorder{responses: []*http.Response{
		modelReplacementResponse(http.StatusOK, `{"data":[{"id":"new-model"},{"id":"hidden","visibility":"hide"}]}`),
		modelReplacementResponse(http.StatusBadGateway, `{}`),
	}}
	repo := &upstreamModelReplacementRepo{rows: 1}
	svc := &AccountTestService{accountRepo: repo, cfg: upstreamModelSyncTestConfig(), httpUpstream: upstream}
	account := siwcTransportTestAccount()
	catalog, err := svc.ReplaceModelMappingWithUpstream(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, []string{"new-model"}, catalog.Models)
	require.Len(t, catalog.Warnings, 1)
	require.Equal(t, UpstreamModelMetadataIncompleteCode, catalog.Warnings[0].Code)
	require.Equal(t, map[string]any{"model_mapping": map[string]any{"new-model": "new-model"}}, repo.updates.Credentials)
	require.True(t, account.IsOpenAISIWC())
}
