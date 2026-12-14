package service

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var errSIWCResponsesOnly = infraerrors.BadRequest("SIWC_RESPONSES_ONLY", "SIWC is available only on native Responses requests")

type siwcResponsesKey struct{}

// WithSIWCResponses marks only the native Responses ingress, never an API
// compatibility bridge or an unattended job.
func WithSIWCResponses(ctx context.Context) context.Context {
	return context.WithValue(ctx, siwcResponsesKey{}, true)
}

func (a *Account) IsOpenAISIWC() bool {
	return a != nil && a.IsOpenAIOAuth() && a.GetCredential("oauth_client") == "siwc"
}

func (a *Account) SIWCOwnerID() int64 {
	if !a.IsOpenAISIWC() {
		return 0
	}
	id, err := strconv.ParseInt(a.GetCredential("siwc_owner_id"), 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

func (a *Account) SIWCOwnedBy(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	userID, _ := ctx.Value(ctxkey.UserID).(int64)
	return userID > 0 && a.SIWCOwnerID() == userID
}

// SIWC accounts are shared through groups like any other OpenAI OAuth account.
// Authorization ownership (siwc_owner_id) is kept for grant binding and audit,
// but it must not gate inference: otherwise a group member cannot use an
// account an administrator connected for the group.
func (a *Account) SIWCAllowed(ctx context.Context) bool {
	if !a.IsOpenAISIWC() {
		return true
	}
	if ctx == nil || ctx.Value(siwcResponsesKey{}) != true {
		return false
	}
	// Keep unattended jobs out even if they accidentally inherit the marker.
	userID, _ := ctx.Value(ctxkey.UserID).(int64)
	return userID > 0
}

func hasSIWCFields(creds map[string]any) bool {
	if creds["oauth_client"] == "siwc" {
		return true
	}
	for key := range creds {
		if strings.HasPrefix(key, "siwc_") {
			return true
		}
	}
	return false
}

func invalidSIWCGrant() error {
	return infraerrors.BadRequest("INVALID_SIWC_GRANT", "Sign in with ChatGPT again from the administrator account that started this authorization")
}

func prepareSIWCCreate(ctx context.Context, input *CreateAccountInput) error {
	if !hasSIWCFields(input.Credentials) {
		return nil
	}
	if input.Platform != PlatformOpenAI || input.Type != AccountTypeOAuth {
		return invalidSIWCGrant()
	}
	ok, err := ResolveSIWCGrant(ctx, 0, input.Credentials)
	if err != nil {
		return err
	}
	account := &Account{Platform: input.Platform, Type: input.Type, Credentials: input.Credentials}
	if !ok || !account.SIWCOwnedBy(ctx) {
		return invalidSIWCGrant()
	}
	return nil
}

func prepareSIWCUpdate(ctx context.Context, account *Account, input *UpdateAccountInput) error {
	if !account.IsOpenAISIWC() {
		if hasSIWCFields(input.Credentials) {
			return invalidSIWCGrant()
		}
		return nil
	}
	if input.Type != "" && input.Type != AccountTypeOAuth {
		return invalidSIWCGrant()
	}
	if len(input.Credentials) == 0 {
		return nil
	}
	reauth, err := ResolveSIWCGrant(ctx, account.ID, input.Credentials)
	if err != nil {
		return err
	}
	// Reauthorization is the only edit allowed to replace the verified grant.
	// Normal edits can contain older snapshots of rotating token metadata.
	for _, key := range []string{"oauth_client", "siwc_owner_id", "siwc_subject", "siwc_host_id", "client_id"} {
		// Any administrator may re-authorize; record the administrator who
		// completed this authorization instead of pinning the original owner.
		if key == "siwc_owner_id" && reauth {
			continue
		}
		if value, ok := input.Credentials[key]; ok && value != account.GetCredential(key) {
			return invalidSIWCGrant()
		}
		input.Credentials[key] = account.GetCredential(key)
	}
	if !reauth {
		for _, key := range []string{"siwc_scope", "siwc_earliest_refresh_at", "expires_at", "access_token", "refresh_token", "id_token", "scope", "token_type", "expires_in"} {
			if value, ok := account.Credentials[key]; ok {
				input.Credentials[key] = value
			} else {
				delete(input.Credentials, key)
			}
		}
	}
	return nil
}

func (s *OpenAIGatewayService) recordSIWCLimit(ctx context.Context, account *Account, headers http.Header) {
	recordSIWCRateLimit(ctx, s.accountRepo, account, headers)
}

// A plan or an app limit can affect all models. Retry-After takes priority;
// the fallback is a local cooldown, not an estimate of the user's plan reset.
func recordSIWCRateLimit(ctx context.Context, repo AccountRepository, account *Account, headers http.Header) {
	if repo == nil || !account.IsOpenAISIWC() {
		return
	}
	now := time.Now()
	until := now.Add(5 * time.Minute)
	if reset := parseRetryAfterResetTime(headers, now); reset != nil && reset.After(now) {
		until = *reset
	}
	if err := repo.SetRateLimited(ctx, account.ID, until); err != nil {
		slog.Warn("failed to record SIWC cooldown", "account_id", account.ID, "error", err)
	}
}
