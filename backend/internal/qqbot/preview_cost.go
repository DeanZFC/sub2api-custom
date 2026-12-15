package qqbot

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/lib/pq"
)

type previewMeterKey struct{}

// Per preview only. Client IDs come from our gateway's response header.
// Do not infer costs from a key-wide quota delta, which includes other calls.
type previewMeter struct {
	mu         sync.Mutex
	base       string
	ids        []string
	incomplete bool
}

func recordPreviewCall(ctx context.Context, endpoint string, resp *http.Response) {
	meter, _ := ctx.Value(previewMeterKey{}).(*previewMeter)
	if meter == nil || resp == nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return
	}
	meter.mu.Lock()
	defer meter.mu.Unlock()
	id := strings.TrimSpace(resp.Header.Get("X-Client-Request-ID"))
	if !strings.HasPrefix(endpoint, meter.base+"/") || id == "" || len(id) > 128 || len(meter.ids) >= 16 {
		meter.incomplete = true
		return
	}
	meter.ids = append(meter.ids, "client:"+id)
}

func (s *Service) previewCost(ctx context.Context, c Config, meter *previewMeter) *float64 {
	if meter == nil || s.db == nil {
		return nil
	}
	meter.mu.Lock()
	ids := append([]string(nil), meter.ids...)
	incomplete := meter.incomplete
	meter.mu.Unlock()
	if incomplete || len(ids) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	// Usage logging is asynchronous. Briefly allow a committed row to appear.
	for _, delay := range []time.Duration{0, 80 * time.Millisecond, 220 * time.Millisecond, 500 * time.Millisecond} {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(delay):
			}
		}
		var n int
		var cost float64
		err := s.db.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(actual_cost),0)
			FROM usage_logs WHERE request_id=ANY($1) AND api_key_id=$2 AND user_id=$3`, pq.Array(ids), c.SiteAPIKeyID, c.SiteOwnerID).Scan(&n, &cost)
		if err != nil {
			return nil
		}
		if n == len(ids) {
			return &cost
		}
	}
	return nil
}
