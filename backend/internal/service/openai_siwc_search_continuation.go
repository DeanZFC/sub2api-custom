package service

import (
	"maps"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

const siwcSearchCallLimit = 64

type siwcSearchCalls map[string]bool

// Bind validation to one parking of one socket. A read-only lookup must
// leave the lease available if any subsequent request validation fails.
type siwcSearchSource struct {
	lease  *siwcSocketLease
	parked time.Time
}

func (r *siwcSocketRegistry) searchCalls(scope siwcSocketScope, previous string, source *siwcSearchSource) siwcSearchCalls {
	*source = siwcSearchSource{}
	if !scope.valid() || previous == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	lease := r.findLocked(scope, "", previous)
	if lease == nil || len(lease.searchCalls) == 0 {
		return nil
	}
	*source = siwcSearchSource{lease, lease.parked}
	return maps.Clone(lease.searchCalls)
}

// The caller has already checked the terminal response ID. Never use an
// incomplete turn or an ambiguous call ID as proof of a tool invocation.
// Clone only the small IDs, so a parked socket cannot retain the frame.
func siwcTerminalSearchCalls(frame []byte) siwcSearchCalls {
	event := parseRawJSONView(frame)
	kind := event.Get("type").Str
	if (kind != "response.completed" && kind != "response.done") || !siwcUniqueFrame(frame) {
		return nil
	}
	output := event.Get("response.output")
	if !output.IsArray() {
		return nil
	}
	var calls siwcSearchCalls
	seen := make(map[string]bool)
	output.ForEach(func(_, item gjson.Result) bool {
		id := item.Get("call_id").Str
		if id == "" {
			return true
		}
		if len(id) > 256 || strings.TrimSpace(id) != id || len(seen) >= siwcSearchCallLimit || seen[id] {
			calls = nil
			return false
		}
		seen[id] = true
		if item.Get("type").Str != "function_call" || item.Get("name").Str != "tool_search" ||
			item.Get("namespace").Exists() {
			return true
		}
		if status := item.Get("status"); status.Exists() && status.Str != "completed" {
			return true
		}
		if calls == nil {
			calls = make(siwcSearchCalls)
		}
		calls[strings.Clone(id)] = true
		return true
	})
	return calls
}

// Staging on an active lease does not publish anything. Only parkSIWC,
// after successful delivery, makes this response available for checkout.
func (l *siwcSocketLease) stageSearchCalls(calls siwcSearchCalls) {
	l.registry.mu.Lock()
	defer l.registry.mu.Unlock()
	if l.active && !l.retiredLocked() {
		l.searchCalls = calls
	}
}
