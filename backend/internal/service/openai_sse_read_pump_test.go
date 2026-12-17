package service

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestOpenAISSEReadPumpDeadlinePrefersOneQueuedLine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const terminal = `data: {"type":"response.completed","response":{"usage":{"input_tokens":5}}}`
		pump := newOpenAISSEReadPump(io.NopCloser(strings.NewReader(terminal+"\n\n")), 4096, nil)
		defer pump.Close()
		synctest.Wait()
		pump.firstOutputDeadline = time.Now()
		require.True(t, pump.Next(context.Background(), time.Second, nil, nil))
		require.Equal(t, terminal, pump.Text())
		// Leaving the deadline armed must not allow an unbounded backlog.
		synctest.Wait()
		require.False(t, pump.Next(context.Background(), time.Second, nil, nil))
		require.ErrorIs(t, pump.Err(), errOpenAISSEFirstOutput)
	})
}

func TestOpenAISSEReadPumpBoundsLinesAndEvents(t *testing.T) {
	cfg := &config.Config{Gateway: config.GatewayConfig{SSEEventMaxLines: 2, SSEEventMaxBytes: 64}}
	for _, tc := range []struct {
		name, payload string
		wantErr       error
	}{
		{"line", strings.Repeat("a", 33), bufio.ErrTooLong},
		{"event", ": a\n: b\n: c\n\n", errSSETransportLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pump := newOpenAISSEReadPump(io.NopCloser(strings.NewReader(tc.payload)), 32, cfg)
			defer pump.Close()
			for pump.Next(context.Background(), time.Second, nil, nil) {
			}
			require.ErrorIs(t, pump.Err(), tc.wantErr)
		})
	}
}

func TestOpenAISSEReadPumpSilentHeartbeatAndJoin(t *testing.T) {
	reader, writer := io.Pipe()
	defer func() { _ = writer.Close() }()
	pump := newOpenAISSEReadPump(reader, 1024, nil)
	defer pump.Close()
	beats := time.NewTicker(5 * time.Millisecond)
	defer beats.Stop()
	count := 0
	start := time.Now()
	require.False(t, pump.Next(context.Background(), 50*time.Millisecond, beats.C, func() { count++ }))
	require.ErrorIs(t, pump.Err(), errOpenAISSEIdle)
	require.Positive(t, count)
	require.Less(t, time.Since(start), time.Second)
	pump.Close()
	pump.Close()
	select {
	case <-pump.done:
	default:
		t.Fatal("reader not joined")
	}
}

func TestOpenAISSEReadPumpFragmentedDocumentIsActivity(t *testing.T) {
	reader, writer := io.Pipe()
	pump := newOpenAISSEReadPump(reader, 4096, nil)
	defer pump.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = writer.Close() }()
		for _, piece := range []string{`data: {"type":`, `"response.output_text.delta",`, `"delta":`, `"fragmented"}`, "\n\n"} {
			if _, err := io.WriteString(writer, piece); err != nil {
				return
			}
			time.Sleep(30 * time.Millisecond)
		}
	}()
	defer func() { pump.Close(); <-done }()
	require.True(t, pump.Next(context.Background(), 100*time.Millisecond, nil, nil))
	require.Contains(t, pump.Text(), "fragmented")
}

func TestOpenAISSEReadPumpCancelAndBoundedQueue(t *testing.T) {
	for _, input := range []string{"", strings.Repeat("data: {}\n\n", 10000)} {
		t.Run("cancel", func(t *testing.T) {
			reader, writer := io.Pipe()
			pump := newOpenAISSEReadPump(reader, 1024, nil)
			done := make(chan struct{})
			go func() {
				defer close(done)
				defer func() { _ = writer.Close() }()
				if input != "" {
					_, _ = io.WriteString(writer, input)
				} else {
					<-pump.stop
				}
			}()
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			for pump.Next(ctx, 0, nil, nil) {
			}
			require.True(t, errors.Is(pump.Err(), context.Canceled))
			pump.Close()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("blocked scanner or producer leaked")
			}
		})
	}
}

func TestOpenAISSEReadPumpFirstOutputDeadlineNotExtendedByComments(t *testing.T) {
	reader, writer := io.Pipe()
	pump := newOpenAISSEReadPump(reader, 1024, nil)
	pump.firstOutputDeadline = time.Now().Add(90 * time.Millisecond)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = writer.Close() }()
		for {
			if _, err := io.WriteString(writer, ": upstream heartbeat\n\n"); err != nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	defer func() { pump.Close(); <-done }()
	start := time.Now()
	for pump.Next(context.Background(), time.Second, nil, nil) {
	}
	require.ErrorIs(t, pump.Err(), errOpenAISSEFirstOutput)
	require.Less(t, time.Since(start), time.Second)
}

func TestOpenAISSEReadPumpIncompleteDataDoesNotInventTerminal(t *testing.T) {
	const wire = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n"
	pump := newOpenAISSEReadPump(io.NopCloser(strings.NewReader(wire)), 1024, nil)
	defer pump.Close()
	var lines []string
	for pump.Next(context.Background(), time.Second, nil, nil) {
		lines = append(lines, pump.Text())
	}
	require.NoError(t, pump.Err())
	require.Equal(t, strings.TrimSuffix(wire, "\n"), strings.Join(lines, "\n"), "EOF must not create an upstream terminal event")
}
