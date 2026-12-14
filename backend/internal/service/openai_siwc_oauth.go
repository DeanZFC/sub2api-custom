package service

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/google/uuid"
)

var (
	siwcClientID        = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)
	errSIWCRegistration = infraerrors.BadRequest("SIWC_REGISTRATION_INVALID", "Invalid ChatGPT registration. Please sign in again.")
	errSIWCOwner        = infraerrors.New(403, "SIWC_OWNER_REQUIRED", "ChatGPT authorization requires its signed-in owner")
	siwcHostMu          sync.Mutex
)

// One opaque ID per installation, reused even if sign-in is cancelled.
func loadSIWCHostID() (string, error) {
	siwcHostMu.Lock()
	defer siwcHostMu.Unlock()
	dir := strings.TrimSpace(os.Getenv("DATA_DIR"))
	if dir == "" {
		dir = "./data"
		if info, err := os.Stat("/app/data"); err == nil && info.IsDir() {
			dir = "/app/data"
		}
	}
	path := filepath.Join(dir, "siwc-host-id")
	raw, err := os.ReadFile(path)
	if err == nil {
		id, parseErr := uuid.Parse(strings.TrimSpace(string(raw)))
		if parseErr != nil || id.Version() != 4 {
			return "", errors.New("invalid SIWC installation ID")
		}
		return id.URN(), nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	host := uuid.New().URN()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	_, err = file.WriteString(host)
	closeErr := file.Close()
	return host, errors.Join(err, closeErr)
}

type siwcTokenRequest func(context.Context, string, url.Values, string, string) (*openai.SIWCTokenResponse, *openai.SIWCIdentity, error)

func (s *OpenAIOAuthService) GenerateSIWCAuthURL(ctx context.Context, ownerID int64, proxyID *int64, name string, account *Account) (*OpenAIAuthURLResult, error) {
	if ownerID <= 0 {
		return nil, errSIWCOwner
	}
	reg := &openai.SIWCRegistration{OwnerID: ownerID}
	name = strings.TrimSpace(name)
	clientID := openai.SIWCBootstrap
	if account == nil {
		if name == "" || len(name) > 512 {
			return nil, infraerrors.BadRequest("SIWC_APP_NAME", "An application name of up to 512 bytes is required")
		}
		account = &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, ProxyID: proxyID}
	} else {
		if !account.IsOpenAISIWC() || account.ID <= 0 {
			return nil, errSIWCRegistration
		}
		reg.AccountID = account.ID
		reg.Subject = account.GetCredential("siwc_subject")
		clientID = account.GetCredential("client_id")
		if reg.Subject == "" || !issuedSIWCClient(clientID) {
			return nil, errSIWCRegistration
		}
	}
	proxyURL, err := resolveOpenAIAccountProxyURL(ctx, s.proxyRepo, account)
	if err != nil {
		return nil, err
	}
	reg.HostID, err = loadSIWCHostID()
	if err != nil {
		return nil, infraerrors.InternalServer("SIWC_HOST_ID", "Could not load or save the SIWC installation ID in the data directory")
	}
	reg.Nonce, err = openai.GenerateState()
	if err != nil {
		return nil, err
	}
	state, err := openai.GenerateState()
	if err != nil {
		return nil, err
	}
	verifier, err := openai.GenerateCodeVerifier()
	if err != nil {
		return nil, err
	}
	id, err := openai.GenerateSessionID()
	if err != nil {
		return nil, err
	}
	session := &openai.OAuthSession{SIWC: reg, ClientID: clientID, State: state, CodeVerifier: verifier,
		RedirectURI: openai.SIWCRedirectURI, CreatedAt: time.Now(), ProxyURL: proxyURL}
	s.sessionStore.Set(id, session)
	return &OpenAIAuthURLResult{SessionID: id, AuthURL: session.SIWCAuthorizationURL(name)}, nil
}

func issuedSIWCClient(id string) bool {
	return siwcClientID.MatchString(id) && id != openai.SIWCBootstrap && id != openai.ClientID && id != retiredOpenAIClientID
}

func (s *OpenAIOAuthService) exchangeSIWC(ctx context.Context, input *OpenAIExchangeCodeInput, session *openai.OAuthSession) (*OpenAITokenInfo, error) {
	reg := session.SIWC
	if reg.OwnerID <= 0 || reg.OwnerID != input.OwnerID {
		return nil, errSIWCOwner
	}
	clientID := input.ClientID
	if session.ClientID != openai.SIWCBootstrap {
		if clientID != "" && clientID != session.ClientID {
			return nil, errSIWCRegistration
		}
		clientID = session.ClientID
	}
	if !issuedSIWCClient(clientID) || (input.RedirectURI != "" && input.RedirectURI != session.RedirectURI) ||
		strings.TrimSpace(input.Code) == "" || !s.sessionStore.Consume(input.SessionID, session) {
		return nil, errSIWCRegistration
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {input.Code}, "client_id": {clientID},
		"redirect_uri": {session.RedirectURI}, "code_verifier": {session.CodeVerifier}}
	result, identity, err := s.siwcTokenRequest(ctx, session.ProxyURL, form, reg.Nonce, reg.Subject)
	if err != nil {
		return nil, err
	}
	if identity == nil || identity.Subject == "" || (reg.Subject != "" && identity.Subject != reg.Subject) {
		return nil, errSIWCRegistration
	}
	registered := *reg
	registered.Subject = identity.Subject
	info, err := siwcTokenInfo(result, identity, clientID, &registered, "")
	if err != nil {
		return nil, err
	}
	// The browser only sees a short-lived reference, never a rotating token.
	ref, err := openai.GenerateState()
	if err != nil {
		return nil, err
	}
	expires := time.Now().Add(5 * time.Minute)
	siwcGrants.Store(ref, &pendingSIWCGrant{registered.OwnerID, registered.AccountID, expires, s.BuildAccountCredentials(info)})
	time.AfterFunc(time.Until(expires), func() { siwcGrants.Delete(ref) })
	return &OpenAITokenInfo{OAuthClient: "siwc", SIWCGrant: ref, Email: info.Email}, nil
}

type pendingSIWCGrant struct {
	ownerID, accountID int64
	expires            time.Time
	credentials        map[string]any
}

var siwcGrants sync.Map

// ResolveSIWCGrant binds one verified registration to the initiating owner and
// the original account (zero for a new account). It never accepts raw grants.
func ResolveSIWCGrant(ctx context.Context, accountID int64, credentials map[string]any) (bool, error) {
	raw, ok := credentials["siwc_grant"]
	if !ok {
		return false, nil
	}
	ref, _ := raw.(string)
	v, ok := siwcGrants.Load(ref)
	if !ok || credentials["oauth_client"] != "siwc" {
		return false, errSIWCRegistration
	}
	grant := v.(*pendingSIWCGrant)
	owner, _ := ctx.Value(ctxkey.UserID).(int64)
	if owner <= 0 || owner != grant.ownerID || grant.accountID != accountID {
		return false, errSIWCOwner
	}
	if time.Now().After(grant.expires) || !siwcGrants.CompareAndDelete(ref, grant) {
		return false, errSIWCRegistration
	}
	delete(credentials, "siwc_grant")
	maps.Copy(credentials, grant.credentials)
	return true, nil
}

func siwcRefreshDeferred(account *Account) bool {
	if !account.IsOpenAISIWC() {
		return false
	}
	earliest := account.GetCredentialAsTime("siwc_earliest_refresh_at")
	return earliest != nil && time.Now().Before(*earliest)
}

type manualSIWCRefresher struct {
	*OpenAITokenRefresher
	expectedRefreshToken string
}

func (r manualSIWCRefresher) CanRefresh(account *Account) bool {
	return account.IsOpenAISIWC() && r.OpenAITokenRefresher.CanRefresh(account)
}

func (r manualSIWCRefresher) NeedsRefresh(account *Account, _ time.Duration) bool {
	return !siwcRefreshDeferred(account) && account.GetOpenAIRefreshToken() == r.expectedRefreshToken
}

// RefreshSIWCAccount serializes a manual rotation with gateway and background
// refresh, including durable compare-and-set persistence of the new token.
func (s *OpenAIOAuthService) RefreshSIWCAccount(ctx context.Context, account *Account) (*Account, error) {
	if !account.IsOpenAISIWC() {
		return nil, errSIWCRegistration
	}
	if siwcRefreshDeferred(account) {
		return nil, infraerrors.BadRequest("SIWC_REFRESH_EARLY", "ChatGPT does not yet allow refreshing this registration")
	}
	if s.siwcRefreshAPI == nil {
		return nil, infraerrors.InternalServer("SIWC_REFRESH_UNAVAILABLE", "ChatGPT credential refresh is unavailable")
	}
	rt := account.GetOpenAIRefreshToken()
	if rt == "" {
		return nil, errSIWCRegistration
	}
	executor := manualSIWCRefresher{
		OpenAITokenRefresher: NewOpenAITokenRefresher(s, s.siwcRefreshAPI.accountRepo),
		expectedRefreshToken: rt,
	}
	result, err := s.siwcRefreshAPI.RefreshIfNeeded(ctx, account, executor, 0)
	if err != nil {
		return nil, err
	}
	if result.LockHeld {
		return nil, infraerrors.Conflict("SIWC_REFRESH_IN_PROGRESS", "ChatGPT credential refresh is already in progress")
	}
	if result.Account == nil {
		return nil, errSIWCRegistration
	}
	return result.Account, nil
}

func (s *OpenAIOAuthService) refreshSIWC(ctx context.Context, a *Account, proxyURL string) (*OpenAITokenInfo, error) {
	if siwcRefreshDeferred(a) {
		return nil, infraerrors.BadRequest("SIWC_REFRESH_EARLY", "ChatGPT does not yet allow refreshing this registration")
	}
	reg := &openai.SIWCRegistration{OwnerID: a.SIWCOwnerID(), AccountID: a.ID, Subject: a.GetCredential("siwc_subject"), HostID: a.GetCredential("siwc_host_id")}
	clientID := a.GetCredential("client_id")
	rt := a.GetCredential("refresh_token")
	if reg.OwnerID <= 0 || reg.Subject == "" || reg.HostID == "" || !issuedSIWCClient(clientID) || rt == "" {
		return nil, errSIWCRegistration
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {rt}, "client_id": {clientID}}
	result, identity, err := s.siwcTokenRequest(ctx, proxyURL, form, "", reg.Subject)
	if err != nil {
		return nil, err
	}
	return siwcTokenInfo(result, identity, clientID, reg, a.GetCredential("siwc_scope"))
}

func siwcTokenInfo(result *openai.SIWCTokenResponse, identity *openai.SIWCIdentity, clientID string, reg *openai.SIWCRegistration, priorScope string) (*OpenAITokenInfo, error) {
	if result == nil || !strings.EqualFold(result.TokenType, "Bearer") || result.ExpiresIn <= 0 ||
		strings.TrimSpace(result.AccessToken) == "" || strings.TrimSpace(result.RefreshToken) == "" {
		return nil, errSIWCRegistration
	}
	scope := result.Scope
	if scope == "" {
		scope = priorScope
	}
	scopes := strings.Fields(scope)
	if !slices.Contains(scopes, "chatgpt.tokens.use.direct") || !slices.Contains(scopes, "resource.invoke") {
		return nil, infraerrors.BadRequest("SIWC_PERMISSION_REQUIRED", "Enable ChatGPT plan usage and authorize again")
	}
	info := &OpenAITokenInfo{OAuthClient: "siwc", ClientID: clientID, AccessToken: result.AccessToken,
		RefreshToken: result.RefreshToken, IDToken: result.IDToken, ExpiresIn: result.ExpiresIn, ExpiresAt: time.Now().Unix() + result.ExpiresIn,
		siwcCredentials: map[string]any{"oauth_client": "siwc", "siwc_owner_id": strconv.FormatInt(reg.OwnerID, 10),
			"siwc_subject": reg.Subject, "siwc_host_id": reg.HostID, "siwc_scope": scope, "siwc_earliest_refresh_at": ""}}
	if identity != nil {
		if identity.Subject != reg.Subject {
			return nil, errSIWCRegistration
		}
		info.Email = identity.Email
	}
	if raw := result.EarliestRefreshAt; len(raw) > 0 && string(raw) != "null" {
		var val string
		if json.Unmarshal(raw, &val) != nil {
			val = string(raw)
		}
		if unix, err := strconv.ParseInt(val, 10, 64); err == nil {
			val = time.Unix(unix, 0).UTC().Format(time.RFC3339)
		}
		if _, err := time.Parse(time.RFC3339, val); err != nil {
			return nil, errSIWCRegistration
		}
		info.siwcCredentials["siwc_earliest_refresh_at"] = val
	}
	return info, nil
}
