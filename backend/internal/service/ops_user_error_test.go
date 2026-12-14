package service

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMapUserErrorCategory(t *testing.T) {
	cases := []struct {
		phase, etype, want string
	}{
		{"auth", "authentication_error", "auth"},
		{"request", "rate_limit_error", "rate_limit"},
		{"request", "billing_error", "quota"},
		{"request", "subscription_error", "quota"},
		{"request", "invalid_request_error", "invalid_request"},
		{"routing", "api_error", "service_unavailable"},
		{"account_auth", "upstream_error", "upstream"},
		{"upstream", "upstream_error", "upstream"},
		{"network", "api_error", "upstream"},
		{"internal", "api_error", "internal"},
		{"weird", "weird", "other"},
	}
	for _, c := range cases {
		if got := MapUserErrorCategory(c.phase, c.etype); got != c.want {
			t.Errorf("MapUserErrorCategory(%q,%q)=%q want %q", c.phase, c.etype, got, c.want)
		}
	}
}

func TestCategoryToFilter(t *testing.T) {
	phases, types := CategoryToFilter("rate_limit")
	if len(types) != 1 || types[0] != "rate_limit_error" || len(phases) != 0 {
		t.Fatalf("rate_limit => phases=%v types=%v", phases, types)
	}
	phases, types = CategoryToFilter("auth")
	if len(phases) != 1 || phases[0] != "auth" || len(types) != 0 {
		t.Fatalf("auth => phases=%v types=%v", phases, types)
	}
	phases, types = CategoryToFilter("service_unavailable")
	if len(phases) != 1 || phases[0] != "routing" || len(types) != 0 {
		t.Fatalf("service_unavailable => phases=%v types=%v", phases, types)
	}
	phases, types = CategoryToFilter("upstream")
	if len(phases) != 3 || phases[0] != "account_auth" || phases[1] != "upstream" || phases[2] != "network" || len(types) != 0 {
		t.Fatalf("upstream => phases=%v types=%v", phases, types)
	}
	phases, types = CategoryToFilter("internal")
	if len(phases) != 1 || phases[0] != "internal" || len(types) != 0 {
		t.Fatalf("internal => phases=%v types=%v", phases, types)
	}
	phases, types = CategoryToFilter("quota")
	if len(types) != 2 || types[0] != "billing_error" || types[1] != "subscription_error" || len(phases) != 0 {
		t.Fatalf("quota => phases=%v types=%v", phases, types)
	}
	phases, types = CategoryToFilter("invalid_request")
	if len(types) != 1 || types[0] != "invalid_request_error" || len(phases) != 0 {
		t.Fatalf("invalid_request => phases=%v types=%v", phases, types)
	}
	phases, types = CategoryToFilter("other")
	if len(phases) != 0 || len(types) != 0 {
		t.Fatalf("other => phases=%v types=%v", phases, types)
	}
}

func TestToUserErrorRequest_RedactsSensitiveFields(t *testing.T) {
	src := &OpsErrorLog{
		ID:              123,
		CreatedAt:       time.Unix(0, 0).UTC(),
		Model:           "m",
		RequestedModel:  "rm",
		InboundEndpoint: "/v1/chat/completions",
		StatusCode:      429,
		Platform:        "openai",
		Phase:           "request",
		Type:            "rate_limit_error",
		Message:         "rate limit exceeded",
		APIKeyName:      "my-key",
		APIKeyDeleted:   true,
	}
	out := ToUserErrorRequest(src)
	if out.ID != 123 {
		t.Errorf("want ID=123, got %d", out.ID)
	}
	if out.Model != "rm" {
		t.Errorf("want requested_model preferred, got %q", out.Model)
	}
	if out.Category != "rate_limit" {
		t.Errorf("category=%q", out.Category)
	}
	if out.StatusCode != 429 || out.InboundEndpoint != "/v1/chat/completions" || out.Platform != "openai" {
		t.Errorf("basic fields wrong: %+v", out)
	}
	if out.Message != "rate limit exceeded" {
		t.Errorf("want message=%q, got %q", "rate limit exceeded", out.Message)
	}
	if out.KeyName != "my-key" {
		t.Errorf("want key_name=my-key, got %q", out.KeyName)
	}
	if !out.KeyDeleted {
		t.Error("want key_deleted=true")
	}
}

func TestToUserErrorRequestDetail_WhitelistAndRedacts(t *testing.T) {
	uid := int64(42)
	upstreamStatus := 503
	src := &OpsErrorLogDetail{
		OpsErrorLog: OpsErrorLog{
			ID:               999,
			CreatedAt:        time.Unix(1000, 0).UTC(),
			Model:            "gpt-4",
			RequestedModel:   "gpt-4-turbo",
			InboundEndpoint:  "/v1/chat/completions",
			StatusCode:       502,
			Platform:         "openai",
			Phase:            "upstream",
			Type:             "api_error",
			Message:          "upstream error",
			UserID:           &uid,
			UserEmail:        "secret@example.com",
			ClientIP:         func() *string { s := "1.2.3.4"; return &s }(),
			UpstreamEndpoint: "https://api.openai.com/v1/chat/completions",
			UserAgent:        "codex_cli_rs/0.125.0",
			GroupName:        "grp-a",
			Stream:           true,
		},
		ErrorBody:          `{"error":{"message":"upstream failed","type":"server_error"}}`,
		UpstreamStatusCode: &upstreamStatus,
	}

	out := ToUserErrorRequestDetail(src)
	if out == nil {
		t.Fatal("expected non-nil detail")
	}

	// 基础字段正确映射
	if out.ID != 999 {
		t.Errorf("want ID=999, got %d", out.ID)
	}
	if out.Message != "upstream error" {
		t.Errorf("want message=%q, got %q", "upstream error", out.Message)
	}
	if out.ErrorBody != src.ErrorBody {
		t.Errorf("ErrorBody mismatch")
	}
	if out.UpstreamStatusCode == nil || *out.UpstreamStatusCode != 503 {
		t.Errorf("UpstreamStatusCode mismatch")
	}

	// client_ip / user_agent / group_name / stream 经产品决策开放（与用量明细口径对齐）
	if out.ClientIP != "1.2.3.4" {
		t.Errorf("want client_ip=1.2.3.4, got %q", out.ClientIP)
	}
	if out.UserAgent != "codex_cli_rs/0.125.0" {
		t.Errorf("want user_agent=codex_cli_rs/0.125.0, got %q", out.UserAgent)
	}
	if out.GroupName != "grp-a" {
		t.Errorf("want group_name=grp-a, got %q", out.GroupName)
	}
	if !out.Stream {
		t.Errorf("want stream=true")
	}

	// 序列化后不含敏感字段
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	raw := string(b)
	for _, forbidden := range []string{"user_email", "upstream_endpoint"} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("sensitive field %q leaked in JSON output: %s", forbidden, raw)
		}
	}
}

func TestToUserErrorRequestDetail_Nil(t *testing.T) {
	if out := ToUserErrorRequestDetail(nil); out != nil {
		t.Errorf("expected nil for nil input, got %+v", out)
	}
}

func TestToUserErrorRequest_HidesSIWCInStoredDiagnostics(t *testing.T) {
	const message = "SIWC input[26] has agent or encrypted history. Start a new thread with a text summary"
	for _, body := range []string{
		`{"error":{"code":"siwc_invalid_tools","message":"unsupported"}}`,
		`{"error":{"details":{"\u0053iW\u0063":"internal"}}}`,
	} {
		src := &OpsErrorLogDetail{
			OpsErrorLog: OpsErrorLog{Phase: "request", Type: "invalid_request_error", StatusCode: http.StatusBadRequest, Message: message},
			ErrorBody:   body,
		}
		list := toUserErrorRequestForContext(t.Context(), &src.OpsErrorLog)
		detail := toUserErrorRequestDetailForContext(t.Context(), src)
		require.NotContains(t, strings.ToLower(list.Message), "siwc")
		require.Contains(t, list.Message, "input[26]")
		require.Equal(t, list.Message, detail.Message)
		require.Equal(t, http.StatusBadRequest, detail.StatusCode)
		require.Empty(t, detail.ErrorBody)
		require.Equal(t, message, src.Message)
		require.Equal(t, body, src.ErrorBody)
	}
}

func TestToUserErrorRequest_HidesSIWCWithConfiguredOverride(t *testing.T) {
	ctx := WithUpstreamErrorMessage(t.Context(), "SiWc request failed")
	src := &OpsErrorLogDetail{
		OpsErrorLog: OpsErrorLog{Phase: "upstream", StatusCode: http.StatusBadGateway, Message: "provider failed"},
		ErrorBody:   `{"error":{"code":"SIWC_RESPONSES_ONLY"}}`,
	}
	list := toUserErrorRequestForContext(ctx, &src.OpsErrorLog)
	detail := toUserErrorRequestDetailForContext(ctx, src)
	require.NotContains(t, strings.ToLower(list.Message), "siwc")
	require.Contains(t, list.Message, "request failed")
	require.Equal(t, list.Message, detail.Message)
	require.Empty(t, detail.ErrorBody)

	// Local billing errors restore the user's actual status and message.
	src.Phase, src.Type, src.Message = "request", "billing_error", "insufficient balance"
	src.StatusCode = http.StatusPaymentRequired
	detail = toUserErrorRequestDetailForContext(ctx, src)
	require.Equal(t, src.Message, detail.Message)
	require.Equal(t, src.StatusCode, detail.StatusCode)
	require.Empty(t, detail.ErrorBody)
	require.Contains(t, src.ErrorBody, "SIWC_RESPONSES_ONLY")
}

func TestToUserErrorRequestDetail_HidesUpstreamBillingBody(t *testing.T) {
	uid := int64(42)
	upstreamStatus := 400
	src := &OpsErrorLogDetail{
		OpsErrorLog: OpsErrorLog{
			Phase:      "upstream",
			Type:       "upstream_error",
			StatusCode: http.StatusBadGateway,
			Message:    "insufficient_quota",
			UserID:     &uid,
		},
		ErrorBody:          `{"error":{"code":"insufficient_quota","message":"add credits to continue"}}`,
		UpstreamStatusCode: &upstreamStatus,
	}

	out := ToUserErrorRequestDetail(src)
	if out == nil {
		t.Fatal("expected non-nil detail")
	}
	if out.ErrorBody != "" {
		t.Fatalf("upstream billing body leaked to user: %q", out.ErrorBody)
	}
	if out.Message != UpstreamBillingExhaustedClientMessage {
		t.Fatalf("unexpected user message: %q", out.Message)
	}
	if out.StatusCode != http.StatusBadGateway {
		t.Fatalf("unexpected user status: %d", out.StatusCode)
	}
	if out.UpstreamStatusCode != nil {
		t.Fatalf("upstream billing status leaked to user: %d", *out.UpstreamStatusCode)
	}
}

func TestToUserErrorRequest_HidesUpstreamBillingMessageWithoutJSON(t *testing.T) {
	const quotaMessage = "You exceeded your current quota, please check your plan and billing details."
	for _, tt := range []struct {
		name    string
		phase   string
		status  int
		message string
		hide    bool
	}{
		{"upstream explicit code", "upstream", http.StatusBadGateway, "insufficient_quota", true},
		{"upstream quota prose", "upstream", http.StatusBadGateway, quotaMessage, true},
		{"local explicit code", "request", http.StatusPaymentRequired, "insufficient_quota", false},
		{"local quota prose", "request", http.StatusPaymentRequired, quotaMessage, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := &OpsErrorLog{Phase: tt.phase, StatusCode: tt.status, Message: tt.message}
			out := ToUserErrorRequest(src)
			require.NotNil(t, out)
			if tt.hide {
				require.Equal(t, UpstreamBillingExhaustedClientMessage, out.Message)
				require.Equal(t, http.StatusBadGateway, out.StatusCode)
			} else {
				require.Equal(t, tt.message, out.Message)
				require.Equal(t, tt.status, out.StatusCode)
			}
			require.Equal(t, tt.message, src.Message, "admin record must retain the original evidence")
		})
	}
}

func TestToUserErrorRequestDetail_MessageEvidenceAlsoHidesRawFields(t *testing.T) {
	for _, message := range []string{
		"insufficient_quota",
		"You exceeded your current quota, please check your plan and billing details.",
	} {
		t.Run(message, func(t *testing.T) {
			upstreamStatus := http.StatusBadRequest
			src := &OpsErrorLogDetail{
				OpsErrorLog:        OpsErrorLog{Phase: "upstream", StatusCode: http.StatusBadGateway, Message: message},
				ErrorBody:          `{"error":{"message":"unexpected provider response"}}`,
				UpstreamStatusCode: &upstreamStatus,
			}
			out := ToUserErrorRequestDetail(src)
			require.NotNil(t, out)
			require.Equal(t, UpstreamBillingExhaustedClientMessage, out.Message)
			require.Equal(t, http.StatusBadGateway, out.StatusCode)
			require.Empty(t, out.ErrorBody)
			require.Nil(t, out.UpstreamStatusCode)
			require.NotEmpty(t, src.ErrorBody, "admin record must retain the provider body")
			require.Equal(t, message, src.Message)
			require.Equal(t, http.StatusBadRequest, *src.UpstreamStatusCode)
		})
	}
}

func TestToUserErrorRequestDetail_RedactsMessageWhenOnlyDetailHasBillingEvidence(t *testing.T) {
	upstreamStatus := http.StatusBadRequest
	src := &OpsErrorLogDetail{
		OpsErrorLog: OpsErrorLog{
			Phase:      "upstream",
			Type:       "upstream_error",
			StatusCode: http.StatusBadGateway,
			Message:    "add credits to continue for provider account",
		},
		ErrorBody:          `{"error":{"code":"insufficient_balance","message":"add credits to continue"}}`,
		UpstreamStatusCode: &upstreamStatus,
	}

	out := ToUserErrorRequestDetail(src)
	require.NotNil(t, out)
	require.Equal(t, UpstreamBillingExhaustedClientMessage, out.Message)
	require.Equal(t, http.StatusBadGateway, out.StatusCode)
	require.Empty(t, out.ErrorBody)
	require.Nil(t, out.UpstreamStatusCode)
}

func TestToUserErrorRequestDetail_PreservesLocalBillingError(t *testing.T) {
	upstreamStatus := http.StatusPaymentRequired
	src := &OpsErrorLogDetail{
		OpsErrorLog: OpsErrorLog{
			Phase:      "request",
			Type:       "billing_error",
			StatusCode: http.StatusPaymentRequired,
			Message:    "insufficient user balance",
		},
		ErrorBody:          `{"error":{"code":"insufficient_balance","message":"recharge your balance"}}`,
		UpstreamStatusCode: &upstreamStatus,
	}

	out := ToUserErrorRequestDetail(src)
	require.NotNil(t, out)
	require.Equal(t, "insufficient user balance", out.Message)
	require.Equal(t, http.StatusPaymentRequired, out.StatusCode)
	require.NotEmpty(t, out.ErrorBody)
	require.NotNil(t, out.UpstreamStatusCode)
}
