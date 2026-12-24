package routes

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// RegisterAPIKeyTestRoutes exposes bounded, billed probes for an owned key.
// The login session authorizes key ownership; all gateway key policies, routing,
// concurrency, usage recording and billing still run against that actual key.
func RegisterAPIKeyTestRoutes(
	r *gin.Engine, h *handler.Handlers,
	jwtAuth middleware.JWTAuthMiddleware, panelKeyAuth gin.HandlerFunc,
	settings *service.SettingService, ops *service.OpsService,
	resolver *service.CompositeRouteResolver,
	limiter *middleware.PanelRateLimiter,
) {
	tests := r.Group("/api/v1/key-tests/:key_id")
	tests.Use(gin.HandlerFunc(jwtAuth), middleware.BackendModeUserGuard(settings))
	tests.Use(limiter.Global(), limiter.Heavy())
	tests.Use(middleware.RequestBodyLimit(16*1024), middleware.ClientRequestID())
	tests.Use(handler.UpstreamErrorMessageMiddleware(settings), handler.OpsErrorLoggerMiddleware(ops))
	tests.Use(panelKeyAuth)
	tests.Use(middleware.RequestModelFields(16*1024, 16*1024))
	tests.Use(middleware.RejectConflictingRequestFields(), prepareAPIKeyTestRequest())
	tests.Use(handler.InboundEndpointMiddleware(), middleware.UpstreamErrorRetry(settings))
	composite := compositeTargetPlatformMiddleware(resolver)
	gemini := compositeGeminiTargetPlatformMiddleware(resolver)
	tests.Use(middleware.GroupModelAllowlist(), func(c *gin.Context) {
		if c.Param("modelAction") != "" {
			gemini(c)
			return
		}
		composite(c)
	})
	tests.Use(middleware.RequireGroupAssignment(settings, middleware.AnthropicErrorWriter))
	tests.GET("/models", h.Gateway.Models)
	tests.POST("", func(c *gin.Context) {
		switch handler.GetInboundEndpoint(c) {
		case handler.EndpointChatCompletions:
			dispatchOpenAICompatibleGateway(c, h.OpenAIGateway.ChatCompletions, h.Gateway.ChatCompletions)
		case handler.EndpointResponses:
			// A composite pool may also contain providers that implement
			// Responses but cannot perform native OpenAI compaction.
			if candidates, ok := compositePoolCandidatePlatforms(c); ok {
				openAI := openAIOnlyCandidatePlatforms(candidates)
				if len(openAI) == 0 {
					unsupportedKeyTest(c)
					return
				}
				c.Request = c.Request.WithContext(service.WithCompositeCandidatePlatforms(c.Request.Context(), openAI))
			} else if getGroupPlatform(c) != service.PlatformOpenAI {
				unsupportedKeyTest(c)
				return
			}
			h.OpenAIGateway.Responses(c)
		case handler.EndpointImagesGenerations:
			switch getGroupPlatform(c) {
			case service.PlatformOpenAI:
				h.OpenAIGateway.Images(c)
			case service.PlatformGrok:
				h.OpenAIGateway.GrokImages(c)
			default:
				unsupportedKeyTest(c)
			}
		case "/v1/web_search":
			h.Gateway.WebSearch(c)
		case handler.EndpointGeminiModels:
			h.Gateway.GeminiV1BetaModels(c)
		default:
			unsupportedKeyTest(c)
		}
	})
}

func unsupportedKeyTest(c *gin.Context) {
	middleware.AbortWithError(c, http.StatusBadRequest, "INVALID_TEST_REQUEST", "Test mode is not supported by this model or group")
}

type keyTestInput struct {
	Model  string `json:"model"`
	Mode   string `json:"mode"`
	Prompt string `json:"prompt"`
}

// Only image and search probes accept an editable prompt. The server chooses
// the protocol, endpoint, tools, token budget and output count for each probe.
func prepareKeyTestPayload(c *gin.Context) (string, []byte, error) {
	body, err := pkghttputil.ReadRequestBodyWithPrealloc(c.Request)
	if err != nil {
		return "", nil, errors.New("failed to read test request")
	}
	var input keyTestInput
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		return "", nil, errors.New("expected a single test request with model, mode and optional prompt")
	}
	model := strings.TrimSpace(input.Model)
	prompt := strings.TrimSpace(input.Prompt)
	platform := getGroupPlatform(c)
	if input.Mode == service.AccountTestModeGrokSearch {
		if platform != service.PlatformGrok || model != "" || prompt == "" {
			return "", nil, errors.New("web search requires a Grok group and a search query only")
		}
		payload, _ := json.Marshal(gin.H{"query": prompt, "max_results": 3})
		return "/v1/web_search", payload, nil
	}
	if model == "" || len(model) > 200 {
		return "", nil, errors.New("a model name of 1 to 200 bytes is required")
	}

	switch input.Mode {
	case service.AccountTestModeGrokImage:
		if prompt == "" {
			return "", nil, errors.New("an image prompt is required")
		}
		payload, nativeGemini, err := service.APIKeyImageTestPayload(platform, model, prompt)
		if err != nil {
			return "", nil, err
		}
		if nativeGemini {
			action := "/" + model + ":generateContent"
			c.AddParam("modelAction", action)
			path := handler.EndpointGeminiModels + action
			if platform == service.PlatformAntigravity {
				path = "/antigravity" + path
			}
			return path, payload, nil
		}
		return handler.EndpointImagesGenerations, payload, nil
	case "", "regular", service.AccountTestModeDefault, service.AccountTestModeCompact:
		if input.Prompt != "" {
			return "", nil, errors.New("text probes use a fixed prompt")
		}
		path := handler.EndpointChatCompletions
		if input.Mode == service.AccountTestModeCompact {
			path = handler.EndpointResponses
		}
		if input.Mode != "" {
			c.Request.Header.Set("Accept", "text/event-stream")
		}
		return path, service.APIKeyTextTestPayload(model, input.Mode), nil
	default:
		return "", nil, errors.New("invalid test mode")
	}
}

func prepareAPIKeyTestRequest() gin.HandlerFunc {
	forceAntigravity := middleware.ForcePlatform(service.PlatformAntigravity)
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		path := "/v1/models"
		if c.Request.Method == http.MethodPost {
			endpoint, payload, err := prepareKeyTestPayload(c)
			if err != nil {
				middleware.AbortWithError(c, http.StatusBadRequest, "INVALID_TEST_REQUEST", err.Error())
				return
			}
			requestmodel.ResetRequestBody(c.Request, payload)
			c.Request.Header.Set("Content-Type", "application/json")
			path = endpoint
		}
		// Canonical paths preserve composite endpoint routing and usage labels.
		originalURL := c.Request.URL
		canonicalURL := *originalURL
		canonicalURL.Path = path
		canonicalURL.RawPath = ""
		canonicalURL.RawQuery = ""
		c.Request.URL = &canonicalURL
		defer func() { c.Request.URL = originalURL }()
		if strings.HasPrefix(path, "/antigravity/") {
			forceAntigravity(c)
			return
		}
		c.Next()
	}
}
