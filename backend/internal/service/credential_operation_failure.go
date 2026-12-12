package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// CredentialOperationError carries a safe code from the actual token response.
// No response body or exception text is retained in the error chain.
type CredentialOperationError struct {
	Code  string
	cause error
}

func (e *CredentialOperationError) Error() string { return e.cause.Error() }
func (e *CredentialOperationError) Unwrap() error { return e.cause }

func NewCredentialOperationRefreshError(status int, body []byte) error {
	rawCode, code := credentialOperationEnvelopeSignal(body)
	if code == "unknown" {
		switch {
		case status == 429:
			code = "rate_limited"
		case status >= 500:
			code = "service_error"
		}
	}
	// Retain the invalid_grant marker used by the existing refresh race recovery
	// and retry policy. Classification does not change that policy's semantics.
	marker := code
	if safe := credentialOperationRefreshMarker(rawCode); safe != "" {
		marker = safe
	}
	return &CredentialOperationError{Code: code, cause: infraerrors.New(502, "OPENAI_OAUTH_TOKEN_REFRESH_FAILED", fmt.Sprintf("token refresh failed: status %d, code %s", status, marker))}
}

func credentialOperationRefreshMarker(code string) string {
	if credentialOperationCode(code) != "unknown" {
		return code
	}
	switch code {
	case "invalid_client", "unauthorized_client", "invalid_scope":
		return code
	}
	return ""
}

// Keep provider aliases at the input boundary; only canonical codes are stored.
func credentialOperationCode(code string) string {
	switch code {
	case "phone_verification_required", "phone_number_required":
		return "phone_verification_required"
	case "account_deactivated", "account_banned", "account_disabled":
		return "account_deactivated"
	case "account_deleted":
		return "account_deleted"
	case "account_retired":
		return "account_retired"
	case "auth_failed", "invalid_token", "token_invalid", "requires_relogin", "invalid_grant", "revoked",
		"token_invalidated", "token_revoked", "refresh_token_reused", "refresh_token_invalidated",
		"invalid_refresh_token", "token_expired", "app_session_terminated", "session_unavailable":
		return "requires_relogin"
	case "password_rejected", "invalid_password", "incorrect_password":
		return "password_rejected"
	case "totp_rejected", "mfa_required", "otp_required", "email_verification_required", "interaction_required":
		return "mfa_required"
	case "security_check", "security_check_required", "challenge_required", "session_blocked_by_cyber_policy", "cyber_policy":
		return "security_check"
	case "access_denied", "authorization_denied", "permission_denied":
		return "authorization_denied"
	case "rate_limit_exceeded", "rate_limit_error", "rate_limited", "too_many_requests":
		return "rate_limited"
	case "timeout", "request_timeout", "worker_timeout", "idle_timeout":
		return "timeout"
	case "transport_error", "connection_error", "proxy_unavailable":
		return "transport_error"
	case "server_error", "service_unavailable", "service_error":
		return "service_error"
	}
	return "unknown"
}

// Exact full-message compatibility only. Substrings in prose, negations,
// quoted user input, URLs and arbitrary provider messages are never evidence.
func credentialOperationText(text string) string {
	switch text {
	case "You must provide a phone number to continue.", "Phone verification required.":
		return "phone_verification_required"
	case "Your account has been deactivated.":
		return "account_deactivated"
	case "Your account has been deleted.":
		return "account_deleted"
	case "Your account has been deleted or deactivated.", "This account has been deleted or deactivated.":
		return "account_retired"
	case "invalid token", "unauthorized", "account has no access token", "credential was rejected", "upstream returned 401":
		return "requires_relogin"
	}
	return credentialOperationCode(text)
}

// Only the top-level error envelope is authoritative. Do not search arbitrary
// nested input/message/debug fields. A nonempty unknown code blocks text fallback.
func credentialOperationEnvelopeSignal(body []byte) (string, string) {
	fields, ok := credentialOperationObject(body)
	if !ok {
		return "", "unknown"
	}
	var oauthCode string
	if json.Unmarshal(fields["error"], &oauthCode) == nil {
		return oauthCode, credentialOperationCode(oauthCode)
	}
	fields, ok = credentialOperationObject(fields["error"])
	if !ok {
		return "", "unknown"
	}
	value := func(key string) string {
		var text string
		_ = json.Unmarshal(fields[key], &text)
		return text
	}
	if _, exists := fields["code"]; exists {
		code := value("code")
		return code, credentialOperationCode(code)
	}
	if kind := value("type"); credentialOperationRefreshMarker(kind) != "" {
		return kind, credentialOperationCode(kind)
	}
	return "", credentialOperationText(value("message"))
}

func credentialOperationObject(body []byte) (map[string]json.RawMessage, bool) {
	if len(body) > 32768 {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, false
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok {
			return nil, false
		}
		if _, duplicate := fields[key]; duplicate {
			return nil, false
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return nil, false
		}
		fields[key] = value
	}
	if _, err := decoder.Token(); err != nil {
		return nil, false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, false
	}
	return fields, true
}
