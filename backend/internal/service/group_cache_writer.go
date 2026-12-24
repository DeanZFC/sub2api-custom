package service

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

type cacheUsageWriter struct {
	gin.ResponseWriter
	rewrite     func([]byte) []byte
	maxLineSize int

	mu        sync.Mutex
	started   bool
	sse       bool
	eventType string
	pending   []byte
	skipLine  bool
}

func (w *cacheUsageWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Hold only the unfinished SSE line. Size must still account for it, since
// gateway failover distinguishes a heartbeat from a partially sent response.
func (w *cacheUsageWriter) Size() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ResponseWriter.Size() + len(w.pending)
}

func (w *cacheUsageWriter) prepare() {
	if w.started {
		return
	}
	w.started = true
	header := w.Header()
	mediaType, _, _ := strings.Cut(header.Get("Content-Type"), ";")
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	w.sse = mediaType == "text/event-stream"
	encoding := header.Get("Content-Encoding")
	if status := w.Status(); status < 200 || status >= 300 ||
		(encoding != "" && !strings.EqualFold(encoding, "identity")) ||
		(!w.sse && mediaType != "application/json" && !strings.HasSuffix(mediaType, "+json")) {
		w.rewrite = nil
		return
	}
	// Headers can be committed explicitly, before the final usage is known.
	header.Del("Content-Length")
}

func (w *cacheUsageWriter) WriteHeaderNow() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.prepare()
	w.ResponseWriter.WriteHeaderNow()
}

func (w *cacheUsageWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.prepare()
	w.ResponseWriter.Flush()
}

func (w *cacheUsageWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }

func (w *cacheUsageWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.prepare()
	if w.rewrite == nil {
		return w.ResponseWriter.Write(p)
	}
	var err error
	if w.sse {
		w.ResponseWriter.WriteHeaderNow()
		err = w.writeSSE(p)
	} else {
		// Non-streaming gateway responses are written as a complete document.
		err = w.send(w.rewrite(p))
	}
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

func (w *cacheUsageWriter) send(p []byte) error {
	if len(p) == 0 {
		return nil
	}
	n, err := w.ResponseWriter.Write(p)
	if err == nil && n != len(p) {
		return io.ErrShortWrite
	}
	return err
}

func (w *cacheUsageWriter) writeSSE(p []byte) error {
	// Keep adjacent unmodified lines in a single downstream write. A split
	// CRLF is preserved byte-for-byte even if the LF arrives in a later write.
	rest := p
	for len(rest) > 0 {
		end := bytes.IndexAny(rest, "\r\n")
		length := end
		if end < 0 {
			length = len(rest)
		}
		// Oversized lines pass through until the next delimiter.
		if w.skipLine || length > w.maxLineSize-len(w.pending) {
			if err := w.send(w.pending); err != nil {
				return err
			}
			w.pending = nil
			w.skipLine = end < 0
			if w.skipLine {
				break
			}
			rest = rest[end+1:]
			continue
		}
		if end < 0 {
			w.pending = append(w.pending, rest...)
			return w.send(p[:len(p)-len(rest)])
		}
		line := rest[:end+1]
		if len(w.pending) > 0 {
			line = append(w.pending, line...)
		}
		out := w.rewriteLine(line)
		if len(w.pending) > 0 || !bytes.Equal(out, line) {
			w.pending = nil
			if err := w.send(p[:len(p)-len(rest)]); err != nil {
				return err
			}
			if err := w.send(out); err != nil {
				return err
			}
			p = rest[end+1:]
		}
		rest = rest[end+1:]
	}
	return w.send(p)
}

func (w *cacheUsageWriter) rewriteLine(line []byte) []byte {
	if bytes.HasPrefix(line, []byte("event:")) {
		w.eventType = string(bytes.TrimSpace(line[len("event:"):]))
		return line
	}
	if !bytes.HasPrefix(line, []byte("data:")) {
		return line
	}
	body := bytes.TrimLeft(line[len("data:"):], " \t")
	payload := bytes.TrimRight(body, " \t\r\n")
	if len(payload) == 0 || payload[0] != '{' {
		return line
	}
	out := w.rewrite(payload)
	w.eventType = ""
	if bytes.Equal(out, payload) {
		return line
	}
	return bytes.Join([][]byte{line[:len(line)-len(body)], out, body[len(payload):]}, nil)
}

func (w *cacheUsageWriter) finish() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.pending) > 0 {
		_ = w.send(w.rewriteLine(w.pending))
		w.pending = nil
	}
	// A stale writer reference must not access a recycled Gin context.
	w.rewrite = nil
}
