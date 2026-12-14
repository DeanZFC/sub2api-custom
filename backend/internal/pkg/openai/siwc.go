package openai

import (
	"context"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httpclient"
	"github.com/golang-jwt/jwt/v5"
)

// SIWC uses a public, dynamically registered client. It does not use Codex's
// client ID, account metadata, refresh scopes, or HTTP identity.
const (
	SIWCIssuer      = "https://auth.openai.com"
	SIWCRedirectURI = "http://127.0.0.1:1455/auth/callback"
	SIWCBootstrap   = "dynamic_agent_client"
	SIWCScope       = "openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"
	SIWCResource    = "https://api.openai.com/v1"
)

type SIWCRegistration struct {
	OwnerID, AccountID     int64
	HostID, Nonce, Subject string
}

func (s *OAuthSession) SIWCAuthorizationURL(name string) string {
	params := url.Values{
		"response_type": {"code"}, "client_id": {s.ClientID}, "redirect_uri": {s.RedirectURI},
		"scope": {SIWCScope}, "resource": {SIWCResource}, "state": {s.State},
		"nonce": {s.SIWC.Nonce}, "ext_agent_host_id": {s.SIWC.HostID},
		"code_challenge_method": {"S256"}, "code_challenge": {GenerateCodeChallenge(s.CodeVerifier)},
	}
	if s.ClientID == SIWCBootstrap {
		params.Set("agent_name_hint", name)
	}
	return SIWCIssuer + "/api/accounts/authorize?" + params.Encode()
}

type SIWCTokenResponse struct {
	TokenResponse
	EarliestRefreshAt json.RawMessage `json:"earliest_refresh_at"`
}

type SIWCIdentity struct {
	jwt.RegisteredClaims
	Nonce           string `json:"nonce"`
	Email           string `json:"email"`
	AuthorizedParty string `json:"azp"`
}

type siwcJWK struct {
	Kid, Kty, Alg, Use, N, E string
	KeyOps                   []string `json:"key_ops"`
}

type siwcJWKSet struct{ Keys []siwcJWK }

var errSIWCIdentity = infraerrors.BadRequest("SIWC_INVALID_IDENTITY", "ChatGPT identity verification failed. Please sign in again.")

func (set siwcJWKSet) publicKey(t *jwt.Token) (any, error) {
	kid, _ := t.Header["kid"].(string)
	if kid == "" || t.Header["crit"] != nil {
		return nil, errSIWCIdentity
	}
	var key *rsa.PublicKey
	for _, k := range set.Keys {
		if k.Kid != kid || k.Kty != "RSA" || (k.Alg != "" && k.Alg != "RS256") || (k.Use != "" && k.Use != "sig") ||
			(k.KeyOps != nil && !slices.Contains(k.KeyOps, "verify")) {
			continue
		}
		n, nErr := base64.RawURLEncoding.DecodeString(k.N)
		e, eErr := base64.RawURLEncoding.DecodeString(k.E)
		if key != nil || nErr != nil || eErr != nil || len(n) < 256 || len(e) > 4 {
			return nil, errSIWCIdentity
		}
		key = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	if key == nil {
		return nil, errSIWCIdentity
	}
	return key, nil
}

func (set siwcJWKSet) verify(raw, clientID, nonce, subject string) (*SIWCIdentity, error) {
	claims := &SIWCIdentity{}
	_, err := jwt.ParseWithClaims(raw, claims, set.publicKey,
		jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(SIWCIssuer),
		jwt.WithAudience(clientID), jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithLeeway(5*time.Second))
	if err != nil || claims.IssuedAt == nil || strings.TrimSpace(claims.Subject) == "" ||
		(subject != "" && claims.Subject != subject) ||
		(nonce != "" && subtle.ConstantTimeCompare([]byte(nonce), []byte(claims.Nonce)) != 1) ||
		((len(claims.Audience) > 1 || claims.AuthorizedParty != "") && claims.AuthorizedParty != clientID) {
		return nil, errSIWCIdentity
	}
	return claims, nil
}

// SIWCTokenRequest verifies the fixed issuer's signing keys before rotation,
// so that a failed JWKS fetch cannot strand a successfully rotated grant.
func SIWCTokenRequest(ctx context.Context, proxyURL string, form url.Values, nonce, subject string) (*SIWCTokenResponse, *SIWCIdentity, error) {
	pooled, err := httpclient.GetClient(httpclient.Options{ProxyURL: proxyURL, Timeout: 20 * time.Second})
	if err != nil {
		return nil, nil, infraerrors.BadRequest("SIWC_PROXY_ERROR", "Unable to configure OpenAI authorization route")
	}
	client := *pooled
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return siwcRequest(ctx, &client, form, nonce, subject)
}

func siwcRequest(ctx context.Context, client *http.Client, form url.Values, nonce, subject string) (*SIWCTokenResponse, *SIWCIdentity, error) {
	var set siwcJWKSet
	jwks, err := http.NewRequestWithContext(ctx, http.MethodGet, SIWCIssuer+"/.well-known/jwks.json", nil)
	if err != nil {
		return nil, nil, err
	}
	if err = siwcJSON(client, jwks, &set); err != nil {
		return nil, nil, err
	}
	if len(set.Keys) == 0 {
		return nil, nil, errSIWCIdentity
	}
	form.Set("resource", SIWCResource)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, SIWCIssuer+"/api/accounts/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var token SIWCTokenResponse
	if err = siwcJSON(client, req, &token); err != nil {
		return nil, nil, err
	}
	if nonce == "" && subject != "" && token.IDToken == "" {
		return &token, nil, nil // A refresh may omit the ID token.
	}
	identity, err := set.verify(token.IDToken, form.Get("client_id"), nonce, subject)
	if err != nil {
		return nil, nil, err
	}
	return &token, identity, nil
}

func siwcJSON(client *http.Client, req *http.Request, dest any) error {
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return context.Canceled
		}
		return infraerrors.New(http.StatusBadGateway, "SIWC_UNAVAILABLE", "Could not reach ChatGPT authorization service")
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return infraerrors.New(http.StatusBadGateway, "SIWC_READ_FAILED", "Could not read ChatGPT authorization response")
	}
	if resp.StatusCode != http.StatusOK {
		var failure struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(payload, &failure) == nil && failure.Error == "invalid_grant" {
			return infraerrors.BadRequest("SIWC_INVALID_GRANT", "ChatGPT authorization expired (invalid_grant). Please sign in again.")
		}
		// Never propagate response bodies, authorization codes, or token values.
		return infraerrors.Newf(http.StatusBadGateway, "SIWC_AUTH_FAILED", "ChatGPT authorization failed (HTTP %d)", resp.StatusCode)
	}
	if json.Unmarshal(payload, dest) != nil {
		return infraerrors.New(http.StatusBadGateway, "SIWC_INVALID_RESPONSE", "Invalid ChatGPT authorization response")
	}
	return nil
}
