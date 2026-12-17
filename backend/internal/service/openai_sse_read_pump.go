package service

import (
	"bufio"
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

var errOpenAISSEIdle = errors.New("upstream SSE data interval timeout")
var errOpenAISSEFirstOutput = errors.New("upstream SSE first output timeout")

// openAISSEReadPump owns the scanner and its buffer. Only its consumer writes
// downstream. Closing an HTTP response body must interrupt Read; shutdown joins
// the reader before returning its buffer to the pool.
type openAISSEReadPump struct {
	body      io.ReadCloser
	events    chan openAISSEReadEvent
	stop      chan struct{}
	done      chan struct{}
	closeOnce sync.Once
	lastRead  atomic.Int64
	text      string
	err       error
	// Only the consumer reads or resets the timer and semantic deadline.
	firstOutputDeadline time.Time
	expiredEventRead    bool
	timer               *time.Timer
}

type openAISSEReadEvent struct {
	line string
	err  error
	eof  bool
}

type openAISSEActivityReader struct{ pump *openAISSEReadPump }

func (r openAISSEActivityReader) Read(b []byte) (int, error) {
	n, err := r.pump.body.Read(b)
	if n > 0 {
		// Count bytes, not complete JSON documents. A large fragmented event is
		// upstream activity even before the document scanner can emit it.
		r.pump.lastRead.Store(time.Now().UnixNano())
	}
	return n, err
}

func newOpenAISSEReadPump(body io.ReadCloser, maxLineSize int, cfg *config.Config) *openAISSEReadPump {
	p := &openAISSEReadPump{
		// Keep only one line queued, even when a single image exceeds the
		// queue's byte budget. Each line and entire event are bounded below.
		body: body, events: make(chan openAISSEReadEvent, 1),
		stop: make(chan struct{}), done: make(chan struct{}),
	}
	p.lastRead.Store(time.Now().UnixNano())
	go func() {
		defer close(p.done)
		send := func(e openAISSEReadEvent) bool {
			select {
			case p.events <- e:
				return true
			case <-p.stop:
				return false
			}
		}
		defer func() {
			if recover() != nil {
				send(openAISSEReadEvent{err: errOpenAISSEPanic, eof: true})
			}
		}()
		buf := getSSEScannerBuf64K()
		defer putSSEScannerBuf64K(buf)
		scanner := bufio.NewScanner(openAISSEActivityReader{pump: p})
		scanner.Buffer(buf[:0:min(len(buf), maxLineSize)], maxLineSize)
		scanner.Split(newBoundedSSESplit(cfg, maxLineSize, nil))
		documents := newOpenAISSEJSONDocumentScanner(scanner)
		for documents.Scan() {
			if !send(openAISSEReadEvent{line: documents.Text()}) {
				return
			}
		}
		send(openAISSEReadEvent{err: documents.Err(), eof: true})
	}()
	return p
}

func (p *openAISSEReadPump) Close() {
	p.closeOnce.Do(func() {
		close(p.stop)
		_ = p.body.Close()
		<-p.done
	})
}

func (p *openAISSEReadPump) resetTimer(remaining time.Duration) {
	if p.timer == nil {
		p.timer = time.NewTimer(remaining)
	} else {
		// Go 1.23+ guarantees no stale sends after Reset.
		p.timer.Reset(remaining)
	}
}

// Next invokes heartbeat on the consumer goroutine. Downstream heartbeat bytes
// never refresh lastRead. A timeout is terminal, NOT proof of an unsent request.
func (p *openAISSEReadPump) Next(ctx context.Context, idle time.Duration, heartbeatCh <-chan time.Time, heartbeat func()) bool {
	if err := ctx.Err(); err != nil {
		p.err = err
		return false
	}
	if !p.firstOutputDeadline.IsZero() && !time.Now().Before(p.firstOutputDeadline) {
		// Allow one already queued line (e.g. final usage) to win the race.
		// A continuous stream of comments cannot keep the deadline alive.
		if !p.expiredEventRead {
			select {
			case e := <-p.events:
				p.expiredEventRead = true
				p.text, p.err = e.line, e.err
				return !e.eof
			default:
			}
		}
		p.err = errOpenAISSEFirstOutput
		return false
	}
	// Do not arm a timer for every line in an upstream burst.
	select {
	case e := <-p.events:
		p.text, p.err = e.line, e.err
		return !e.eof
	case <-heartbeatCh:
		// A continuous burst of pre-output metadata can keep the queue
		// nonempty, but it has not been sent downstream yet.
		if heartbeat != nil {
			heartbeat()
		}
	default:
	}
	var timeoutCh <-chan time.Time
	nextDeadline := func() time.Time {
		deadline := p.firstOutputDeadline
		if idle > 0 {
			idleDeadline := time.Unix(0, p.lastRead.Load()).Add(idle)
			if deadline.IsZero() || idleDeadline.Before(deadline) {
				deadline = idleDeadline
			}
		}
		return deadline
	}
	if deadline := nextDeadline(); !deadline.IsZero() {
		p.resetTimer(time.Until(deadline))
		timeoutCh = p.timer.C
		defer p.timer.Stop()
	}
	for {
		select {
		case e := <-p.events:
			p.text, p.err = e.line, e.err
			return !e.eof
		case <-ctx.Done():
			p.err = ctx.Err()
			return false
		case <-timeoutCh:
			// Give an already-read terminal/usage event precedence over timeout.
			select {
			case e := <-p.events:
				p.text, p.err = e.line, e.err
				return !e.eof
			default:
			}
			if !p.firstOutputDeadline.IsZero() && !time.Now().Before(p.firstOutputDeadline) {
				p.err = errOpenAISSEFirstOutput
				return false
			}
			remaining := time.Until(nextDeadline())
			if remaining > 0 {
				p.resetTimer(remaining)
				continue
			}
			p.err = errOpenAISSEIdle
			return false
		case <-heartbeatCh:
			if heartbeat != nil {
				heartbeat()
			}
		}
	}
}

func (p *openAISSEReadPump) Text() string { return p.text }
func (p *openAISSEReadPump) Err() error   { return p.err }
