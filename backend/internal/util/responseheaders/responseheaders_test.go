package responseheaders

import (
	"net/http"
	"slices"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

func TestWriteFilteredHeadersReplacesRetryValuesAndKeepsGatewayVary(t *testing.T) {
	dst := http.Header{"Vary": {"Origin"}, "X-Gateway": {"keep"}}
	first := http.Header{
		"Date":                           {"Wed, 16 Dec 2026 04:00:00 GMT"},
		"X-Request-Id":                   {"req-1"},
		"X-Ratelimit-Remaining-Requests": {"0"},
		"Vary":                           {"Accept-Encoding"},
	}
	second := http.Header{
		"Date":                           {"Wed, 16 Dec 2026 04:01:00 GMT"},
		"X-Request-Id":                   {"req-2"},
		"X-Ratelimit-Remaining-Requests": {"100"},
		"Vary":                           {"origin, Accept-Encoding", "ACCEPT-ENCODING"},
		"Www-Authenticate":               {"first", "second"},
		"X-Upstream-Unknown":             {"discard"},
	}
	WriteFilteredHeaders(dst, first, nil)
	WriteFilteredHeaders(dst, second, nil)
	WriteFilteredHeaders(dst, second, nil)
	for _, key := range []string{"Date", "X-Request-Id", "X-Ratelimit-Remaining-Requests", "Www-Authenticate"} {
		if got := dst.Values(key); !slices.Equal(got, second.Values(key)) {
			t.Errorf("%s: got %v, expected %v", key, got, second.Values(key))
		}
	}
	if got := dst.Values("Vary"); !slices.Equal(got, []string{"Origin", "Accept-Encoding"}) {
		t.Errorf("unexpected Vary values: %v", got)
	}
	if dst.Get("X-Gateway") != "keep" || dst.Get("X-Upstream-Unknown") != "" {
		t.Fatalf("gateway headers or allowlist changed: %v", dst)
	}
}

func TestFilterHeadersDisabledUsesDefaultAllowlist(t *testing.T) {
	src := http.Header{}
	src.Add("Content-Type", "application/json")
	src.Add("X-Request-Id", "req-123")
	src.Add("X-Test", "ok")
	src.Add("Connection", "keep-alive")
	src.Add("Content-Length", "123")

	cfg := config.ResponseHeaderConfig{
		Enabled:     false,
		ForceRemove: []string{"x-request-id"},
	}

	filtered := FilterHeaders(src, CompileHeaderFilter(cfg))
	if filtered.Get("Content-Type") != "application/json" {
		t.Fatalf("expected Content-Type passthrough, got %q", filtered.Get("Content-Type"))
	}
	if filtered.Get("X-Request-Id") != "req-123" {
		t.Fatalf("expected X-Request-Id allowed, got %q", filtered.Get("X-Request-Id"))
	}
	if filtered.Get("X-Test") != "" {
		t.Fatalf("expected X-Test removed, got %q", filtered.Get("X-Test"))
	}
	if filtered.Get("Connection") != "" {
		t.Fatalf("expected Connection to be removed, got %q", filtered.Get("Connection"))
	}
	if filtered.Get("Content-Length") != "" {
		t.Fatalf("expected Content-Length to be removed, got %q", filtered.Get("Content-Length"))
	}
}

func TestFilterHeadersAllowsReasoningIncludedByDefault(t *testing.T) {
	src := http.Header{}
	src.Set("X-Reasoning-Included", "1")

	filtered := FilterHeaders(src, CompileHeaderFilter(config.ResponseHeaderConfig{}))
	if got := filtered.Get("X-Reasoning-Included"); got != "1" {
		t.Fatalf("expected X-Reasoning-Included passthrough, got %q", got)
	}
}

func TestFilterHeadersForceRemoveOverridesReasoningIncluded(t *testing.T) {
	src := http.Header{}
	src.Set("X-Reasoning-Included", "1")

	filtered := FilterHeaders(src, CompileHeaderFilter(config.ResponseHeaderConfig{
		Enabled:     true,
		ForceRemove: []string{"x-reasoning-included"},
	}))
	if got := filtered.Get("X-Reasoning-Included"); got != "" {
		t.Fatalf("expected X-Reasoning-Included removal, got %q", got)
	}
}

func TestFilterHeadersEnabledUsesAllowlist(t *testing.T) {
	src := http.Header{}
	src.Add("Content-Type", "application/json")
	src.Add("X-Extra", "ok")
	src.Add("X-Remove", "nope")
	src.Add("X-Blocked", "nope")

	cfg := config.ResponseHeaderConfig{
		Enabled:           true,
		AdditionalAllowed: []string{"x-extra"},
		ForceRemove:       []string{"x-remove"},
	}

	filtered := FilterHeaders(src, CompileHeaderFilter(cfg))
	if filtered.Get("Content-Type") != "application/json" {
		t.Fatalf("expected Content-Type allowed, got %q", filtered.Get("Content-Type"))
	}
	if filtered.Get("X-Extra") != "ok" {
		t.Fatalf("expected X-Extra allowed, got %q", filtered.Get("X-Extra"))
	}
	if filtered.Get("X-Remove") != "" {
		t.Fatalf("expected X-Remove removed, got %q", filtered.Get("X-Remove"))
	}
	if filtered.Get("X-Blocked") != "" {
		t.Fatalf("expected X-Blocked removed, got %q", filtered.Get("X-Blocked"))
	}
}
