package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestQQBotChannelStatusRendererStaticUnixProtocol(t *testing.T) {
	var buffer bytes.Buffer
	require.NoError(t, png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, 1440, 2100))))
	encoded := base64.StdEncoding.EncodeToString(buffer.Bytes())
	socket := filepath.Join(os.TempDir(), fmt.Sprintf("qq-card-%d.sock", os.Getpid()))
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	defer os.Remove(socket)
	var mode atomic.Value
	mode.Store("ok")
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			HTML    string `json:"html"`
			Profile string `json:"profile"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&input))
		require.Equal(t, "channel-status", input.Profile)
		require.Equal(t, "<div>card</div>", input.HTML)
		frames := []ScheduledTestReviewFrame{{AtMS: 0, PNGBase64: encoded}}
		switch mode.Load().(string) {
		case "old":
			frames = append(frames, frames[0])
		case "corrupt":
			frames[0].PNGBase64 = base64.StdEncoding.EncodeToString(buffer.Bytes()[:40])
		case "busy":
			w.WriteHeader(429)
			_, _ = w.Write([]byte(`{"code":"renderer_busy"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"frames": frames})
	})}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()
	t.Setenv("SCHEDULED_TEST_RENDERER_SOCKET", socket)
	renderer := newScheduledTestReviewRenderer()
	pngData, err := renderer.RenderChannelStatus(context.Background(), "<div>card</div>")
	require.NoError(t, err)
	require.Equal(t, buffer.Bytes(), pngData)
	for _, next := range []string{"old", "corrupt", "busy"} {
		mode.Store(next)
		_, err = renderer.RenderChannelStatus(context.Background(), "<div>card</div>")
		require.Error(t, err)
	}
}
