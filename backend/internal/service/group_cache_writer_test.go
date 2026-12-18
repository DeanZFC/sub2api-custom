//go:build unit

package service

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func serveGroupCacheUsage(t *testing.T, method, path string, enabled bool, handler gin.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	router := gin.New()
	router.Use(func(c *gin.Context) {
		original := c.Writer
		c.Set("api_key", &APIKey{
			ID: 1, Group: &Group{Platform: PlatformOpenAI, CacheControlEnabled: enabled, CacheHitRateLimit: 80},
		})
		c.Next()
		require.Same(t, original, c.Writer)
	})
	router.Use(func(c *gin.Context) {
		s := &OpenAIGatewayService{}
		var result *OpenAIForwardResult
		if finish := s.beginCacheUsage(c, &Account{Platform: PlatformOpenAI}, nil); finish != nil {
			defer finish(&result)
		}
		c.Next()
	})
	router.Handle(method, path, handler)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestGroupCacheUsageGatewayJSON(t *testing.T) {
	// A 20-token prompt retains exactly 16 hits anywhere in [80%,81%].
	for _, tc := range []struct{ path, body, want string }{
		{"/v1/messages", `{"usage":{"input_tokens":1,"cache_read_input_tokens":19,"output_tokens":4}}`, `{"usage":{"input_tokens":1,"cache_read_input_tokens":19,"output_tokens":4}}`},
		{"/v1/responses", `{"usage":{"input_tokens":20,"input_tokens_details":{"cached_tokens":19}}}`, `{"usage":{"input_tokens":20,"input_tokens_details":{"cached_tokens":16}}}`},
		{"/chat/completions", `{"usage":{"prompt_tokens":20,"prompt_tokens_details":{"cached_tokens":19}}}`, `{"usage":{"prompt_tokens":20,"prompt_tokens_details":{"cached_tokens":16}}}`},
		{"/v1beta/models/gemini", `{"usageMetadata":{"promptTokenCount":20,"cachedContentTokenCount":19}}`, `{"usageMetadata":{"promptTokenCount":20,"cachedContentTokenCount":19}}`},
		{"/images/generations", `{"usage":{"input_tokens":20,"input_tokens_details":{"cached_tokens":19}}}`, `{"usage":{"input_tokens":20,"input_tokens_details":{"cached_tokens":19}}}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := serveGroupCacheUsage(t, http.MethodPost, tc.path, true, func(c *gin.Context) {
				c.Data(http.StatusOK, "application/json; charset=utf-8", []byte(tc.body))
			})
			require.Equal(t, tc.want, rec.Body.String())
		})
	}
}

func TestGroupCacheUsageBypass(t *testing.T) {
	const body = `{"usage":{"input_tokens":20,"input_tokens_details":{"cached_tokens":19}}}`
	for _, tc := range []struct {
		name, method, contentType, encoding string
		status                              int
		enabled                             bool
	}{
		{"disabled", "POST", "application/json", "", 200, false},
		{"websocket", "GET", "application/json", "", 200, true},
		{"error", "POST", "application/json", "", 429, true},
		{"binary", "POST", "application/octet-stream", "", 200, true},
		{"encoded", "POST", "application/json", "gzip", 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveGroupCacheUsage(t, tc.method, "/v1/responses", tc.enabled, func(c *gin.Context) {
				if !tc.enabled || tc.method == http.MethodGet {
					_, wrapped := c.Writer.(*cacheUsageWriter)
					require.False(t, wrapped)
				}
				c.Header("Content-Encoding", tc.encoding)
				c.Header("Content-Length", strconv.Itoa(len(body)))
				c.Data(tc.status, tc.contentType, []byte(body))
			})
			require.Equal(t, tc.status, rec.Code)
			require.Equal(t, body, rec.Body.String())
			require.Equal(t, strconv.Itoa(len(body)), rec.Result().Header.Get("Content-Length"))
		})
	}
}

func TestGroupCacheUsageFragmentedSSE(t *testing.T) {
	const payload = `{"response":{"usage":{"input_tokens":20,"input_tokens_details":{"cached_tokens":19}}}}`
	adjusted := strings.Replace(payload, ":19", ":16", 1)
	prefix := ": heartbeat\r\nevent: response.completed\r\ndata:  "
	suffix := " \r\n\r\ndata: [DONE]\n\n"
	large := `{"text":"` + strings.Repeat("x", 8192) + `",` + payload[1:]
	rec := serveGroupCacheUsage(t, http.MethodPost, "/backend-api/codex/responses", true, func(c *gin.Context) {
		c.Header("Content-Type", "text/event-stream; charset=utf-8")
		c.Header("Content-Length", "100")
		c.Writer.WriteHeaderNow()
		_, err := c.Writer.WriteString(prefix + payload + suffix + "da")
		require.NoError(t, err)
		c.Writer.Flush()
		// Complete frames are visible, but a flush must not leak the split line.
		base := c.Writer.(*cacheUsageWriter).Unwrap().(gin.ResponseWriter)
		require.Equal(t, len(prefix+adjusted+suffix), base.Size())
		require.Equal(t, base.Size()+2, c.Writer.Size())
		buf := bufio.NewWriterSize(c.Writer, 4096)
		for _, fragment := range []string{"ta:", large[:3000], large[3000:6000], large[6000:] + "\r"} {
			_, err = buf.WriteString(fragment)
			require.NoError(t, err)
		}
		require.NoError(t, buf.Flush())
		n, err := c.Writer.WriteString("\n\ndata: " + payload)
		require.NoError(t, err)
		require.Equal(t, len("\n\ndata: "+payload), n)
	})
	require.True(t, rec.Flushed)
	require.Empty(t, rec.Result().Header.Get("Content-Length"))
	require.Equal(t, prefix+adjusted+suffix+"data:"+strings.Replace(large, ":19", ":16", 1)+"\r\n\ndata: "+adjusted, rec.Body.String())
}

func TestCacheUsageWriterOriginalLengthAndBoundedLine(t *testing.T) {
	for _, mediaType := range []string{"application/json", "text/event-stream"} {
		t.Run(mediaType, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Header("Content-Type", mediaType)
			c.Header("Content-Length", "1")
			w := &cacheUsageWriter{
				ResponseWriter: c.Writer, maxLineSize: 20,
				rewrite: func(p []byte) []byte { return bytes.ReplaceAll(p, []byte("19"), []byte("2")) },
			}
			const data = `{"value":19}`
			chunks := []string{data}
			want := `{"value":2}`
			if mediaType == "text/event-stream" {
				prefix := "data: {\"large\":\""
				chunks = []string{prefix, "12345678", `19"}` + "\n" + "data: " + data + "\n"}
				want = prefix + `1234567819"}` + "\ndata: " + want + "\n"
			}
			for _, p := range chunks {
				n, err := w.WriteString(p)
				require.NoError(t, err)
				require.Equal(t, len(p), n)
				require.LessOrEqual(t, len(w.pending), w.maxLineSize)
			}
			w.finish()
			require.Empty(t, rec.Result().Header.Get("Content-Length"))
			require.Equal(t, want, rec.Body.String())
		})
	}
}

type brokenCacheUsageWriter struct {
	gin.ResponseWriter
	err error
}

func (w *brokenCacheUsageWriter) Write([]byte) (int, error) { return 0, w.err }

func TestCacheUsageWriterErrors(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Header("Content-Type", "application/json")
	broken := &brokenCacheUsageWriter{ResponseWriter: c.Writer, err: errors.New("disconnected")}
	w := &cacheUsageWriter{ResponseWriter: broken, rewrite: func(p []byte) []byte { return p }}
	require.Same(t, broken, w.Unwrap())
	_, err := w.WriteString("{}")
	require.ErrorIs(t, err, broken.err)
	broken.err = nil
	_, err = w.WriteString("{}")
	require.ErrorIs(t, err, io.ErrShortWrite)
}
