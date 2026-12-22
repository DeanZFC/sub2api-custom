package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestUsageRequestDurationStopsAtResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router := gin.New()
		router.Use(middleware.Logger(), func(c *gin.Context) {
			time.Sleep(15 * time.Millisecond)
		}, OpsErrorLoggerMiddleware(nil))
		var queued service.UsageRecordTask
		var recorded *int
		router.POST("/stream", func(c *gin.Context) {
			time.Sleep(50 * time.Millisecond) // admission, queue and retry
			c.Writer.Header().Set("Content-Type", "text/event-stream")
			_, err := c.Writer.WriteString("data: first\n\n")
			require.NoError(t, err)
			c.Writer.Flush()
			require.Equal(t, 65, *service.UsageRequestDurationMs(usageHTTPContext(c)))
			time.Sleep(100 * time.Millisecond)
			_, err = c.Writer.Write([]byte("data: [DONE]\n\n"))
			require.NoError(t, err)
			time.Sleep(5 * time.Millisecond)
			c.Writer.Flush()
			time.Sleep(time.Second) // cleanup after the final flush
			c.Writer.Flush()        // empty flush after cleanup must not extend the time
			queued, _ = wrapUsageRecordTaskContext(usageHTTPContext(c), func(ctx context.Context) {
				recorded = service.UsageRequestDurationMs(ctx)
				require.Equal(t, http.StatusOK, *service.UsageHTTPStatus(ctx))
			})
		})
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/stream", nil))
		time.Sleep(3 * time.Second) // waiting for a usage worker
		queued(context.Background())
		require.NotNil(t, recorded)
		require.Equal(t, 170, *recorded)
	})
}

func TestUsageRequestDurationZeroAndUnmeasured(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		router := gin.New()
		router.Use(OpsErrorLoggerMiddleware(nil))
		router.POST("/sync", func(c *gin.Context) {
			require.Nil(t, service.UsageRequestDurationMs(usageHTTPContext(c)))
			c.JSON(http.StatusOK, gin.H{"status": "ok"})
			time.Sleep(time.Second)
			ms := service.UsageRequestDurationMs(usageHTTPContext(c))
			require.NotNil(t, ms)
			require.Zero(t, *ms)

			// A background job inherits Gin keys but writes only to a recorder.
			job := c.Copy()
			recorder, _ := gin.CreateTestContext(httptest.NewRecorder())
			job.Writer = recorder.Writer
			OpsErrorLoggerMiddleware(nil, func(task *gin.Context) {
				task.JSON(http.StatusOK, gin.H{"status": "done"})
				require.Nil(t, service.UsageRequestDurationMs(usageHTTPContext(task)))
			})(job)

			// A failed downstream write invalidates any earlier chunks.
			c.Writer.(*opsCaptureWriter).timing.wrote(0, io.ErrClosedPipe)
			c.Writer.Flush()
			require.Nil(t, service.UsageRequestDurationMs(usageHTTPContext(c)))
		})
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/sync", nil))
	})
}

func TestUsageRequestDurationPerWebSocketTurn(t *testing.T) {
	for _, mode := range []string{service.OpenAIWSIngressModePassthrough, service.OpenAIWSIngressModeCtxPool, service.OpenAIWSIngressModeOff} {
		t.Run(mode, func(t *testing.T) {
			const payload = `{"type":"response.create","model":"gpt-5.4","input":[{"role":"user","content":"hello"}]}`
			got := runOpenAIResponsesWebSocketUsageLogCase(t, openAIResponsesWSUsageLogCase{
				firstPayload: payload, secondPayload: payload, ingressMode: mode,
			})
			require.Len(t, got.logs, 2)
			for _, row := range got.logs {
				require.NotNil(t, row.RequestDurationMs)
				require.GreaterOrEqual(t, *row.RequestDurationMs, 0)
				require.Nil(t, row.HTTPStatus)
			}
		})
	}
}
