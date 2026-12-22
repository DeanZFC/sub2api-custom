package handler

import (
	"context"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const usageResponseTimingKey = "usage_response_timing"

// One timer per request, outside the pooled capture state. A stream may write
// from a keepalive goroutine, and the final write can precede upstream cleanup.
type usageResponseTiming struct {
	mu               sync.Mutex
	start, lastWrite time.Time
	pending, failed  bool
}

func newUsageResponseTiming(c *gin.Context) *usageResponseTiming {
	start := c.GetTime(middleware.RequestStartTimeKey)
	if start.IsZero() {
		start = time.Now()
	}
	return &usageResponseTiming{start: start}
}

func (t *usageResponseTiming) wrote(n int, err error) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if err != nil {
		t.failed = true
	} else if n > 0 {
		t.lastWrite = time.Now()
		t.pending = true
	}
}

func (t *usageResponseTiming) flushed() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pending {
		t.lastWrite = time.Now()
		t.pending = false
	}
}

func usageHTTPStatusContext(c *gin.Context) context.Context {
	ctx := c.Request.Context()
	if !c.IsWebsocket() && c.Writer.Written() && c.Writer.Status() >= 100 && c.Writer.Status() <= 599 {
		return service.WithUsageHTTPStatus(ctx, c.Writer.Status())
	}
	return ctx
}

func usageHTTPContext(c *gin.Context) context.Context {
	return withUsageResponseTiming(usageHTTPStatusContext(c), c)
}

// Snapshot the measurement before submitting usage. No writer, timer or Gin
// context is needed by a queued task.
func withUsageResponseTiming(ctx context.Context, c *gin.Context) context.Context {
	value, _ := c.Get(usageResponseTimingKey)
	timing, _ := value.(*usageResponseTiming)
	if timing == nil || c.Request == nil || c.Request.Context().Err() != nil {
		return ctx
	}
	timing.mu.Lock()
	defer timing.mu.Unlock()
	if timing.failed || timing.lastWrite.Before(timing.start) {
		return ctx
	}
	return service.WithUsageRequestDurationMs(ctx, int(timing.lastWrite.Sub(timing.start).Milliseconds()))
}
