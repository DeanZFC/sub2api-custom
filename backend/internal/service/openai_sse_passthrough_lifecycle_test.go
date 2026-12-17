package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func passthroughTimingAccount() *Account {
	return &Account{
		ID: 123, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 1, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"access_token": "test-token"},
		Extra:       map[string]any{"openai_passthrough": true, "openai_oauth_responses_websockets_v2_mode": OpenAIWSIngressModeOff},
	}
}

func TestOpenAIStreamingPassthroughFirstOutputIncludesHeaderWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, rec := newPassthroughKeepaliveTestContext(t)
		c.Request.Header.Set("User-Agent", "codex_cli_rs/0.1.0")
		upstream := &blockingOpenAIResponseHeaderUpstream{canceled: make(chan struct{})}
		svc := &OpenAIGatewayService{
			cfg:          &config.Config{Gateway: config.GatewayConfig{OpenAIFirstOutputTimeoutSeconds: 1}},
			httpUpstream: upstream,
		}
		body := []byte(`{"model":"gpt-5.2","stream":true,"instructions":"test","input":"hi"}`)
		start := time.Now()
		result, err := svc.Forward(c.Request.Context(), c, passthroughTimingAccount(), body)
		require.ErrorIs(t, err, errOpenAISSEFirstOutput)
		require.Equal(t, time.Second, time.Since(start))
		require.Nil(t, result)
		require.Empty(t, rec.Body.String())
		var failover *UpstreamFailoverError
		require.NotErrorAs(t, err, &failover)
		select {
		case <-upstream.canceled:
		default:
			t.Fatal("header deadline did not cancel the outstanding request")
		}
	})
}

func TestOpenAIStreamingPassthroughForwardIdleAfterOutput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, rec := newPassthroughKeepaliveTestContext(t)
		c.Request.Header.Set("User-Agent", "codex_cli_rs/0.1.0")
		reader, writer := io.Pipe()
		defer writer.Close()
		const partial = `data: {"type":"response.output_text.delta","delta":"partial","usage":{"input_tokens":4,"output_tokens":2}}` + "\n\n"
		go func() { _, _ = io.WriteString(writer, partial) }()
		upstream := &httpUpstreamRecorder{resp: &http.Response{
			StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: reader,
		}}
		svc := &OpenAIGatewayService{
			cfg:          &config.Config{Gateway: config.GatewayConfig{StreamDataIntervalTimeout: 2, OpenAIFirstOutputTimeoutSeconds: 1}},
			httpUpstream: upstream,
		}
		body := []byte(`{"model":"gpt-5.2","stream":true,"instructions":"test","input":"hi"}`)
		start := time.Now()
		result, err := svc.Forward(c.Request.Context(), c, passthroughTimingAccount(), body)
		require.ErrorIs(t, err, errOpenAISSEIdle)
		require.Equal(t, 2*time.Second, time.Since(start), "semantic output disarms only the first-output deadline")
		var failover *UpstreamFailoverError
		require.NotErrorAs(t, err, &failover)
		require.Len(t, upstream.requests, 1)
		require.NotNil(t, result)
		require.False(t, result.SucceededForScheduling())
		require.False(t, result.ClientDisconnect)
		require.Empty(t, result.UpstreamTerminalEvent)
		require.Equal(t, 4, result.Usage.InputTokens)
		require.Equal(t, 2, result.Usage.OutputTokens)
		require.True(t, IsResponseCommitted(c))
		wire := rec.Body.String()
		require.Contains(t, wire, partial)
		require.Equal(t, 1, strings.Count(wire, `"type":"response.failed"`))
		requireDecodableOpenAIFailedTerminal(t, wire)
		require.NotContains(t, wire, "[DONE]")
		require.NotContains(t, wire, "response.completed")
		_, err = writer.Write([]byte("after timeout"))
		require.ErrorIs(t, err, io.ErrClosedPipe)
	})
}

func TestOpenAIStreamingPassthroughFirstOutputDeadlineWithHeartbeats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, rec := newPassthroughKeepaliveTestContext(t)
		reader, writer := io.Pipe()
		defer writer.Close()
		done := make(chan struct{})
		defer func() { <-done }()
		go func() {
			defer close(done)
			if _, err := io.WriteString(writer, `data: {"type":"response.created","response":{"id":"resp_pending"}}`+"\n\n"); err != nil {
				return
			}
			for {
				time.Sleep(300 * time.Millisecond)
				if _, err := io.WriteString(writer, ": upstream heartbeat\n\n"); err != nil {
					return
				}
			}
		}()
		resp := &http.Response{Body: reader, Header: http.Header{
			"X-Request-Id": {"attempt-id"}, "X-Codex-Turn-State": {"attempt-state"},
		}}
		svc := &OpenAIGatewayService{cfg: &config.Config{}}
		start := time.Now()
		result, err := svc.handleStreamingResponsePassthroughWithTiming(c.Request.Context(), resp, c,
			&Account{ID: 1, Platform: PlatformOpenAI}, start, "", "",
			openAIPassthroughTiming{idle: time.Second, firstOutput: 2 * time.Second, heartbeat: 500 * time.Millisecond})
		require.ErrorIs(t, err, errOpenAISSEFirstOutput)
		require.Equal(t, 2*time.Second, time.Since(start))
		var failover *UpstreamFailoverError
		require.NotErrorAs(t, err, &failover)
		require.Nil(t, result.firstTokenMs)
		require.True(t, IsResponseCommitted(c))
		require.Equal(t, "text/event-stream", rec.Result().Header.Get("Content-Type"))
		require.Empty(t, rec.Result().Header.Get("X-Codex-Turn-State"))
		require.Empty(t, rec.Result().Header.Get("X-Request-Id"))
		wire := rec.Body.String()
		require.Contains(t, wire, ": keepalive\n\n")
		require.NotContains(t, wire, "upstream heartbeat")
		require.NotContains(t, wire, "response.created")
		require.Equal(t, 1, strings.Count(wire, `"type":"response.failed"`))
		requireDecodableOpenAIFailedTerminal(t, wire)
	})
}

func TestOpenAIStreamingPassthroughDisconnectedDrain(t *testing.T) {
	for _, tc := range []struct {
		name, terminal string
		wantOutput     int
	}{
		{"late terminal", `data: {"type":"response.completed","response":{"usage":{"input_tokens":7,"output_tokens":3}}}` + "\n\n", 3},
		{"unexpected EOF", "", 0},
		{"empty completion", `data: {"type":"response.completed","response":{"output":[]}}` + "\n\n", 0},
		{"endless upstream comments", ": ping\n\n", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, rec := newPassthroughKeepaliveTestContext(t)
				reader, writer := io.Pipe()
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				done := make(chan struct{})
				defer func() { <-done }()
				go func() {
					defer close(done)
					defer writer.Close()
					for {
						time.Sleep(300 * time.Millisecond)
						if _, err := io.WriteString(writer, tc.terminal); err != nil || tc.terminal != ": ping\n\n" {
							return
						}
					}
				}()
				svc := &OpenAIGatewayService{cfg: &config.Config{}}
				start := time.Now()
				result, err := svc.handleStreamingResponsePassthroughWithTiming(ctx, &http.Response{Body: reader}, c,
					&Account{ID: 1, Platform: PlatformOpenAI}, start, "", "", openAIPassthroughTiming{idle: time.Second, heartbeat: 100 * time.Millisecond})
				require.True(t, result.clientDisconnect)
				require.Empty(t, rec.Body.String())
				require.Equal(t, tc.wantOutput, result.usage.OutputTokens)
				if tc.wantOutput > 0 {
					require.NoError(t, err)
				} else {
					require.Error(t, err)
					var failover *UpstreamFailoverError
					require.NotErrorAs(t, err, &failover)
				}
				if tc.terminal == ": ping\n\n" {
					require.ErrorIs(t, err, context.Canceled)
					require.Equal(t, time.Second, time.Since(start))
				}
			})
		})
	}
}

func TestOpenAIStreamingPassthroughTimingOverrides(t *testing.T) {
	svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{
		StreamDataIntervalTimeout: 3, StreamKeepaliveInterval: 1,
		ImageStreamDataIntervalTimeout: 20, ImageStreamKeepaliveInterval: 4,
		OpenAIFirstOutputTimeoutSeconds: 5, OpenAIHighEffortFirstOutputTimeoutSeconds: 9,
	}}}
	account := &Account{Platform: PlatformOpenAI}
	high := "high"
	require.Equal(t, openAIPassthroughTiming{idle: 3 * time.Second, heartbeat: time.Second, firstOutput: 5 * time.Second},
		svc.openAIPassthroughStreamTiming(account, nil, false))
	require.Equal(t, openAIPassthroughTiming{idle: 20 * time.Second, heartbeat: 4 * time.Second, firstOutput: 9 * time.Second},
		svc.openAIPassthroughStreamTiming(account, &high, true))
}
