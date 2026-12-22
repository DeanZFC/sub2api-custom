package service

import "context"

type usageHTTPStatusKey struct{}
type usageRequestDurationKey struct{}

// WithUsageRequestDurationMs carries a completed measurement across the
// asynchronous usage queue. Zero is a measured sub-millisecond response.
func WithUsageRequestDurationMs(ctx context.Context, ms int) context.Context {
	return context.WithValue(ctx, usageRequestDurationKey{}, ms)
}

func UsageRequestDurationMs(ctx context.Context) *int {
	if ctx != nil {
		if ms, ok := ctx.Value(usageRequestDurationKey{}).(int); ok && ms >= 0 {
			return &ms
		}
	}
	return nil
}

func WithUsageHTTPStatus(ctx context.Context, status int) context.Context {
	return context.WithValue(ctx, usageHTTPStatusKey{}, status)
}

func UsageHTTPStatus(ctx context.Context) *int {
	if ctx != nil {
		if status, ok := ctx.Value(usageHTTPStatusKey{}).(int); ok && status >= 100 && status <= 599 {
			return &status
		}
	}
	return nil
}
