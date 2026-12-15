package routes

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type qqBotImageContextKey struct{}
type qqBotImageCaller struct{ owner, groupID int64 }

// This engine has no listener. Only these two image operations can be invoked
// by the bot, and the public routes still require their normal credentials.
func newQQBotImageGateway(keys *service.APIKeyService, subscriptions *service.SubscriptionService, cfg *config.Config,
	beforeAuth, afterAuth gin.HandlersChain, images gin.HandlerFunc) qqbot.SiteImageGateway {
	r := gin.New()
	r.Use(middleware.Recovery(), middleware.RequestLogger())
	r.Use(beforeAuth...)
	r.Use(func(c *gin.Context) {
		caller, ok := c.Request.Context().Value(qqBotImageContextKey{}).(qqBotImageCaller)
		if !ok || keys == nil {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		middleware.AuthenticateQQBotImage(c, keys, subscriptions, cfg, caller.owner, caller.groupID)
	})
	r.Use(afterAuth...)
	r.POST(handler.EndpointImagesGenerations, images)
	r.POST(handler.EndpointImagesEdits, images)

	return func(ctx context.Context, owner, groupID int64, path, contentType string, body io.Reader) (*http.Response, error) {
		if path != handler.EndpointImagesGenerations && path != handler.EndpointImagesEdits {
			return nil, errors.New("unsupported QQ image operation")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ctx = context.WithValue(ctx, qqBotImageContextKey{}, qqBotImageCaller{owner, groupID})
		// A probe or a job can already carry its parent request ID. Have
		// ClientRequestID allocate a fresh billing identity for each image call.
		ctx = context.WithValue(ctx, ctxkey.ClientRequestID, "")
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, path, body)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("User-Agent", "Sub2API-QQBot/1")
		w := &qqBotImageWriter{header: make(http.Header), status: http.StatusOK}
		r.ServeHTTP(w, req)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: w.status, Header: w.header, Body: io.NopCloser(&w.body)}, nil
	}
}

// The bot consumes non-streaming JSON. Retain one overflow byte so its usual
// response size check rejects oversized results without buffering the rest.
type qqBotImageWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *qqBotImageWriter) Header() http.Header      { return w.header }
func (w *qqBotImageWriter) WriteHeader(status int)   { w.status = status }
func (w *qqBotImageWriter) Flush()                   {}
func (w *qqBotImageWriter) CloseNotify() <-chan bool { return nil }
func (w *qqBotImageWriter) Write(p []byte) (int, error) {
	remaining := qqbot.ImageResponseLimit + 1 - w.body.Len()
	w.body.Write(p[:min(len(p), remaining)])
	return len(p), nil
}
