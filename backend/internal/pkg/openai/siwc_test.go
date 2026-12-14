package openai

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

type siwcTestTransport func(*http.Request) (*http.Response, error)

func (f siwcTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestSIWCVerifiedGrantWithMockIssuer(t *testing.T) {
	pk, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	key := map[string]string{"kid": "mock", "kty": "RSA", "alg": "RS256", "use": "sig",
		"n": base64.RawURLEncoding.EncodeToString(pk.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pk.E)).Bytes())}
	id := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": SIWCIssuer, "aud": "oaiapp_test", "sub": "user", "nonce": "nonce",
		"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
	})
	id.Header["kid"] = "mock"
	signed, err := id.SignedString(pk)
	require.NoError(t, err)
	client := &http.Client{Transport: siwcTestTransport(func(req *http.Request) (*http.Response, error) {
		var data any
		switch req.URL.String() {
		case SIWCIssuer + "/.well-known/jwks.json":
			require.Equal(t, "GET", req.Method)
			data = map[string]any{"keys": []any{key}}
		case SIWCIssuer + "/api/accounts/oauth/token":
			require.Equal(t, "POST", req.Method)
			require.NoError(t, req.ParseForm())
			require.Equal(t, SIWCResource, req.Form.Get("resource"))
			require.Empty(t, req.Header.Get("Authorization"))
			data = map[string]any{"id_token": signed, "expires_in": 3600, "scope": SIWCScope, "token_type": "Bearer"}
		default:
			t.Fatalf("unexpected endpoint")
		}
		out, err := json.Marshal(data)
		require.NoError(t, err)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(out)))}, nil
	})}
	form := url.Values{"client_id": {"oaiapp_test"}}
	token, claims, err := siwcRequest(context.Background(), client, form, "nonce", "")
	require.NoError(t, err)
	require.Equal(t, "user", claims.Subject)
	require.Equal(t, SIWCScope, token.Scope)
	_, _, err = siwcRequest(context.Background(), client, form, "incorrect", "")
	require.ErrorIs(t, err, errSIWCIdentity)
	_, _, err = siwcRequest(context.Background(), client, form, "nonce", "different-user")
	require.ErrorIs(t, err, errSIWCIdentity)
	form.Set("client_id", "wrong-audience")
	_, _, err = siwcRequest(context.Background(), client, form, "nonce", "")
	require.ErrorIs(t, err, errSIWCIdentity)
}
