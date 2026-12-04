package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"strings"
)

// Use the same isolated UNIX-socket renderer as quality reviews, with a bounded
// static profile. No browser runs in the API process and no site login is used.
func (r *scheduledTestReviewRenderer) RenderChannelStatus(ctx context.Context, html string) ([]byte, error) {
	return r.renderStaticCard(ctx, html)
}

func (r *scheduledTestReviewRenderer) RenderUsageRecords(ctx context.Context, html string) ([]byte, error) {
	return r.renderStaticCard(ctx, html)
}

func (r *scheduledTestReviewRenderer) renderStaticCard(ctx context.Context, html string) ([]byte, error) {
	if strings.TrimSpace(html) == "" || len(html) > scheduledTestReviewMaxHTMLBytes {
		return nil, &scheduledTestRenderError{code: "renderer_invalid_input", diagnostic: "html_size"}
	}
	select {
	case r.sem <- struct{}{}:
		defer func() { <-r.sem }()
	case <-ctx.Done():
		return nil, scheduledTestRenderTransportFailure(ctx.Err())
	}
	payload, err := json.Marshal(struct {
		HTML    string `json:"html"`
		Profile string `json:"profile"`
	}{html, "channel-status"})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://renderer/render", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := r.client.Do(req)
	if err != nil {
		return nil, scheduledTestRenderTransportFailure(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, scheduledTestRenderHTTPFailure(response.StatusCode, response.Body)
	}
	const maxResponseBytes = 3 << 20
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return nil, scheduledTestRenderTransportFailure(err)
	}
	if len(raw) > maxResponseBytes {
		return nil, &scheduledTestRenderError{code: "renderer_invalid_response", diagnostic: "response_size"}
	}
	var output struct {
		Frames []ScheduledTestReviewFrame `json:"frames"`
	}
	if json.Unmarshal(raw, &output) != nil || len(output.Frames) != 1 || output.Frames[0].AtMS != 0 {
		return nil, &scheduledTestRenderError{code: "renderer_invalid_response", diagnostic: "frame_count_or_timestamp"}
	}
	data, err := base64.StdEncoding.DecodeString(output.Frames[0].PNGBase64)
	if err != nil || len(data) > 2<<20 {
		return nil, &scheduledTestRenderError{code: "renderer_invalid_response", diagnostic: "png_encoding_or_size"}
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 1440 || (cfg.Height < 1080 || cfg.Height > 16384) {
		return nil, &scheduledTestRenderError{code: "renderer_invalid_response", diagnostic: "png_dimensions"}
	}
	// Reject truncated or corrupt images before attempting a QQ upload.
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return nil, &scheduledTestRenderError{code: "renderer_invalid_response", diagnostic: "png_decode"}
	}
	return data, nil
}
