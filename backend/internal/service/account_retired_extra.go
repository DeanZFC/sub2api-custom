package service

import (
	"maps"
	"strings"
)

// A primary grant from a retired OAuth client cannot be sent to native Codex.
// Old per-account routing switches do not disqualify a native grant.
const retiredOpenAIClientID = "app_fnr0pYvVwwFDocDumLG3H2Bp"

func (a *Account) hasRetiredOAuthClient() bool {
	return a != nil && a.IsOpenAIOAuthLike() && strings.TrimSpace(a.GetCredential("client_id")) == retiredOpenAIClientID
}

// IsRetiredAccountExtraKey identifies obsolete credentials and configuration.
// Keep this boundary for old backups, stale caches and full-account writes;
// these keys no longer enable any gateway behavior.
func IsRetiredAccountExtraKey(key string) bool {
	return key == "upstream_billing_rate_limit" || strings.HasPrefix(key, "codex_ticket_") ||
		strings.HasPrefix(key, "openai_excel_") || strings.HasPrefix(key, "excel_bps_")
}

// StripRetiredAccountExtra returns a copy without obsolete account material.
// It must not mutate shared scheduler snapshots or the caller's input.
func StripRetiredAccountExtra(extra map[string]any) map[string]any {
	clean := maps.Clone(extra)
	for key := range clean {
		if IsRetiredAccountExtraKey(key) {
			delete(clean, key)
		}
	}
	if mode, _ := clean["codex_fingerprint_mode"].(string); strings.TrimSpace(mode) == "single_machine_multi_window" {
		clean["codex_fingerprint_mode"] = "off"
	}
	return clean
}
