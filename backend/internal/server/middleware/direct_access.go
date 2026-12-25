package middleware

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const (
	// Only the direct vhost sets this internal Host and both headers. Reject
	// partial markers, including when a normal client supplies a direct header.
	directInternalHost = "sub2api-direct.invalid"
	directIPHeader     = "X-Sub2api-Direct-IP"
	directHostHeader   = "X-Sub2api-Direct-Host"
	directRequestKey   = "sub2api.directAccess"
)

type directAccessChecker interface {
	Allowed(ctx context.Context, userID int64, ip, host string) (bool, error)
}

type directRequest struct {
	checker  directAccessChecker
	ip, host string
}

// Restrict the direct vhost to specific, API-key authenticated routes. Match
// Gin's resolved route to avoid exposing the SPA, aliases or future endpoints.
func directAccessRoute(c *gin.Context) bool {
	switch c.Request.Method {
	case http.MethodGet:
		switch c.FullPath() {
		case "/v1/models", "/v1/models/:model", "/v1/responses", "/v1beta/models", "/v1beta/models/:model":
			return true
		}
	case http.MethodPost:
		switch c.FullPath() {
		case "/v1/responses", "/v1/chat/completions", "/v1/messages", "/v1/messages/count_tokens",
			"/v1/images/generations", "/v1/images/edits", "/v1/embeddings":
			return true
		case "/v1/responses/*subpath":
			return c.Param("subpath") == "/compact"
		case "/v1beta/models/*modelAction":
			model, action, ok := strings.Cut(c.Param("modelAction"), ":")
			return ok && len(model) > 1 && !strings.Contains(model[1:], "/") &&
				(action == "generateContent" || action == "streamGenerateContent" || action == "countTokens" || action == "embedContent")
		}
	}
	return false
}

// DirectAccessIngress runs before the SPA, CORS and forwarding-header resolver.
// The TCP peer must be the dedicated trusted reverse proxy. Do not trust a
// forwarded client IP inferred from a request header configured by an end user.
func DirectAccessIngress(checker directAccessChecker, proxyIP string) gin.HandlerFunc {
	proxy, _ := netip.ParseAddr(strings.TrimSpace(proxyIP))
	return func(c *gin.Context) {
		h := c.Request.Header
		isDirect := strings.EqualFold(c.Request.Host, directInternalHost)
		ips, hosts := h.Values(directIPHeader), h.Values(directHostHeader)
		if !isDirect && len(ips) == 0 && len(hosts) == 0 {
			c.Next()
			return
		}
		h.Del(directIPHeader)
		h.Del(directHostHeader)
		peer, err := netip.ParseAddr(c.RemoteIP())
		if !isDirect || checker == nil || err != nil || !proxy.IsValid() || proxy.IsUnspecified() || proxy.Unmap() != peer.Unmap() ||
			len(ips) != 1 || len(hosts) != 1 || !service.IsDirectAccessIP(ips[0]) ||
			h.Get("X-Real-IP") != ips[0] {
			ip.SetLegacyForwardedIPTrust(c, false)
			AbortWithError(c, 403, "DIRECT_ACCESS_DENIED", "Direct access denied")
			return
		}
		ip.SetVerifiedClientIP(c, ips[0])
		if !directAccessRoute(c) {
			c.AbortWithStatus(404)
			return
		}
		req := directRequest{checker: checker, ip: ips[0], host: strings.ToLower(hosts[0])}
		// The first lookup rejects unknown addresses before API key lookup.
		// It never authorizes a user, including when two accounts share an IP.
		if denied := req.check(c, 0); denied != nil {
			AbortWithError(c, denied.Status, denied.Code, denied.Message)
			return
		}
		c.Set(directRequestKey, req)
		c.Request.Host = req.host
		h.Del("CF-Connecting-IP")
		h.Del("Forwarded")
		h.Set("X-Forwarded-Host", req.host)
		h.Set("X-Forwarded-For", req.ip)
		h.Set("X-Real-IP", req.ip)
		c.Next()
	}
}

func (req directRequest) check(c *gin.Context, userID int64) *APIKeyAccessError {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	allowed, err := req.checker.Allowed(ctx, userID, req.ip, req.host)
	if err != nil {
		return &APIKeyAccessError{503, "DIRECT_ACCESS_UNAVAILABLE", "Direct access is temporarily unavailable"}
	}
	if !allowed {
		MarkIngressRejected(c, IngressRejectIPRestricted)
		return &APIKeyAccessError{403, "DIRECT_ACCESS_DENIED", "Direct access denied"}
	}
	return nil
}

// Repeat the owner check for each admission, including subsequent WebSocket
// turns. Do not cache it in the longer-lived API key snapshot.
func checkDirectAccessOwner(c *gin.Context, key *service.APIKey) *APIKeyAccessError {
	value, ok := c.Get(directRequestKey)
	if !ok {
		return nil
	}
	req, ok := value.(directRequest)
	if !ok || key == nil || key.User == nil || key.User.ID <= 0 || key.UserID != key.User.ID {
		return &APIKeyAccessError{403, "DIRECT_ACCESS_DENIED", "Direct access denied"}
	}
	return req.check(c, key.User.ID)
}
