//go:build unit

package routes

import (
	"io"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyTestMediaPayloads(t *testing.T) {
	const geminiImage = `{"mode":"image","model":"gemini-3.1-flash-image","prompt":"a cat"}`
	const nativePayload = `{"contents":[{"role":"user","parts":[{"text":"a cat"}]}],"generationConfig":{"responseModalities":["TEXT","IMAGE"],"imageConfig":{"aspectRatio":"1:1"}}}`
	const nativeAction = "/gemini-3.1-flash-image:generateContent"
	for _, tc := range []struct {
		name, platform, input, path, modelAction, payload string
	}{
		{"OpenAI compatible Gemini", service.PlatformOpenAI, geminiImage, "/v1/images/generations", "",
			`{"model":"gemini-3.1-flash-image","prompt":"a cat","n":1}`},
		{"Gemini", service.PlatformGemini, geminiImage, "/v1beta/models" + nativeAction, nativeAction, nativePayload},
		{"Antigravity", service.PlatformAntigravity, geminiImage, "/antigravity/v1beta/models" + nativeAction, nativeAction, nativePayload},
		{"Grok image", service.PlatformGrok, `{"mode":"image","model":"grok-imagine-image","prompt":"a cat"}`, "/v1/images/generations", "",
			`{"model":"grok-imagine-image","prompt":"a cat","n":1,"response_format":"b64_json"}`},
		{"Grok search", service.PlatformGrok, `{"mode":"search","prompt":"xAI Grok"}`, "/v1/web_search", "",
			`{"query":"xAI Grok","max_results":3}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := fixtureTestKey()
			key.Group.Platform = tc.platform
			key.Group.AllowImageGeneration = true
			router := gin.New()
			router.POST("/api/v1/key-tests/:key_id", func(c *gin.Context) {
				c.Set(string(middleware.ContextKeyAPIKey), key)
			}, prepareAPIKeyTestRequest(), func(c *gin.Context) {
				require.Equal(t, tc.path, c.Request.URL.Path)
				require.Equal(t, tc.modelAction, c.Param("modelAction"))
				body, err := io.ReadAll(c.Request.Body)
				require.NoError(t, err)
				require.JSONEq(t, tc.payload, string(body))
				c.Status(http.StatusNoContent)
			})
			rec := postKeyTest(router, tc.input)
			require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
		})
	}
}

func TestAPIKeyTestMediaRejectsInvalidRequests(t *testing.T) {
	for _, tc := range []struct {
		name, platform, input string
	}{
		{"empty image prompt", service.PlatformOpenAI, `{"mode":"image","model":"gpt-image-1","prompt":"  "}`},
		{"text model", service.PlatformOpenAI, `{"mode":"image","model":"gpt-5.4-mini","prompt":"a cat"}`},
		{"image count override", service.PlatformOpenAI, `{"mode":"image","model":"gpt-image-1","prompt":"a cat","n":2}`},
		{"missing search query", service.PlatformGrok, `{"mode":"search"}`},
		{"search result override", service.PlatformGrok, `{"mode":"search","prompt":"xAI","max_results":10}`},
		{"non-Grok search", service.PlatformOpenAI, `{"mode":"search","prompt":"xAI"}`},
		{"composite search", service.PlatformComposite, `{"mode":"search","prompt":"xAI"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := fixtureTestKey()
			key.Group.Platform = tc.platform
			key.Group.AllowImageGeneration = true
			router, upstream, billing, usage := newKeyTestRouter(t, key)
			rec := postKeyTest(router, tc.input)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, upstream.calls)
			require.Empty(t, billing.commands)
			require.Empty(t, usage.logs)
		})
	}
}

func TestAPIKeyTestMediaEnforcesGatewayPolicy(t *testing.T) {
	const gptImage = `{"mode":"image","model":"gpt-image-1","prompt":"a cat"}`
	const geminiImage = `{"mode":"image","model":"gemini-3.1-flash-image","prompt":"a cat"}`
	for _, tc := range []struct {
		name, platform, input string
		want                  int
	}{
		{"OpenAI disabled", service.PlatformOpenAI, gptImage, http.StatusForbidden},
		{"Gemini disabled", service.PlatformGemini, geminiImage, http.StatusBadRequest},
		{"Antigravity disabled", service.PlatformAntigravity, geminiImage, http.StatusBadRequest},
		{"OpenAI allowlist", service.PlatformOpenAI, gptImage, http.StatusNotFound},
		{"Gemini allowlist", service.PlatformGemini, geminiImage, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := fixtureTestKey()
			key.Group.Platform = tc.platform
			if tc.want == http.StatusNotFound {
				key.Group.AllowImageGeneration = true
				key.Group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{"text-only"}}
			}
			router, upstream, billing, usage := newKeyTestRouter(t, key)
			rec := postKeyTest(router, tc.input)
			require.Equal(t, tc.want, rec.Code, rec.Body.String())
			if !key.Group.AllowImageGeneration {
				require.Contains(t, rec.Body.String(), service.ImageGenerationPermissionMessage())
			}
			require.Zero(t, upstream.calls)
			require.Empty(t, billing.commands)
			require.Empty(t, usage.logs)
		})
	}
}

func TestAPIKeyTestImageBillsOwnedKeyOnce(t *testing.T) {
	key := fixtureTestKey()
	price := 0.17
	key.Group.AllowImageGeneration = true
	key.Group.ImageCountBilling = true
	key.Group.ImagePrice1K, key.Group.ImagePrice2K, key.Group.ImagePrice4K = &price, &price, &price
	router, upstream, billing, usage := newKeyTestRouter(t, key)
	rec := postKeyTest(router, `{"mode":"image","model":"gpt-image-1","prompt":"a cat"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, 1, upstream.calls)
	require.Equal(t, "/v1/images/generations", upstream.path)
	require.JSONEq(t, `{"model":"gpt-image-1","prompt":"a cat","n":1}`, string(upstream.body))
	require.Contains(t, rec.Body.String(), "b64_json")
	require.Len(t, billing.commands, 1)
	charge := billing.commands[0]
	require.Equal(t, key.ID, charge.APIKeyID)
	require.Equal(t, key.UserID, charge.UserID)
	require.InDelta(t, price*key.Group.RateMultiplier, charge.APIKeyQuotaCost, 1e-9)
	require.Equal(t, charge.APIKeyQuotaCost, charge.BalanceCost)
	require.Len(t, usage.logs, 1)
	require.Equal(t, key.ID, usage.logs[0].APIKeyID)
	require.Equal(t, 1, usage.logs[0].ImageCount)
	require.NotNil(t, usage.logs[0].InboundEndpoint)
	require.Equal(t, "/v1/images/generations", *usage.logs[0].InboundEndpoint)
}
