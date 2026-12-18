package service

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
)

// openAITextWireBody is local to a synchronous forwarding attempt. Snapshot
// the replay function after the final request rewrites and before transport
// compression. Never attach it to a result, request context or background task.
type openAITextWireBody struct {
	getBody func() (io.ReadCloser, error)
	size    int64
	smartWS bool
}

func (b *openAITextWireBody) observe(req *http.Request) {
	if b != nil {
		b.getBody, b.size = req.GetBody, req.ContentLength
	}
}

// All supported request builders use bytes.Reader, whose WriteTo lends its
// entire remaining buffer to the writer in one call. Skip non-replayable or
// chunked sources instead of copying large prompts or hashing a partial body.
func (b *openAITextWireBody) diagnostics(s *OpenAIGatewayService, c *gin.Context) *CacheDiagnostics {
	if b.getBody == nil || b.size <= 0 {
		return nil
	}
	reader, err := b.getBody()
	if err != nil || reader == nil {
		return nil
	}
	defer func() { _ = reader.Close() }()
	source, ok := reader.(io.WriterTo)
	if !ok {
		return nil
	}
	var d *CacheDiagnostics
	n, err := source.WriteTo(cacheDiagnosticWriter(func(body []byte) {
		if int64(len(body)) != b.size {
			return
		}
		if b.smartWS {
			// smartws.prepareMessage compacts each JSON value without HTML
			// escaping. Its other edits affect only transport fields.
			d = s.cacheDiagnosticsForWSJSON(c, json.RawMessage(body), false)
		} else {
			d = s.cacheDiagnosticsForRequest(c, body)
		}
	}))
	if err != nil || n != b.size {
		return nil
	}
	return d
}

// The pooled WebSocket writer uses json.Encoder for both map and RawMessage
// requests. Match its whitespace and escaping rules after the turn succeeds.
// The encoder lends its buffer directly to the signer, without a second copy.
func (s *OpenAIGatewayService) cacheDiagnosticsForWSJSON(c *gin.Context, payload any, escapeHTML bool) *CacheDiagnostics {
	keyID := getAPIKeyIDFromContext(c)
	if keyID <= 0 || s == nil || s.cfg == nil || s.cfg.JWT.Secret == "" {
		return nil
	}
	var d *CacheDiagnostics
	encoder := json.NewEncoder(cacheDiagnosticWriter(func(body []byte) {
		d = s.cacheDiagnosticsForKey(keyID, body)
	}))
	encoder.SetEscapeHTML(escapeHTML)
	if err := encoder.Encode(payload); err != nil {
		return nil
	}
	return d
}

type cacheDiagnosticWriter func([]byte)

func (write cacheDiagnosticWriter) Write(p []byte) (int, error) {
	write(p)
	return len(p), nil
}
