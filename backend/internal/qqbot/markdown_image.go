package qqbot

import (
	"bytes"
	"context"
	"crypto/md5"  // #nosec G501 -- QQ requires both checksums for uploading an image.
	"crypto/sha1" // #nosec G505 -- QQ material upload protocol.
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// A Markdown picture uses QQ's material API. The file_info from a group
// rich-media upload can only be used to send a separate type-7 message.
type markdownImage struct {
	ID  string `json:"image_id"`
	URL string `json:"url"`
}

func (s *Service) uploadMarkdownImage(ctx context.Context, c Config, img []byte) (markdownImage, error) {
	var material markdownImage
	checksum := fmt.Sprintf("%x", md5.Sum(img)) // #nosec G401 -- required by QQ.
	mime := generatedImageType(img)
	raw, err := s.qqRequest(ctx, c, "/v2/media-images/prepare", map[string]any{
		"file_name": generatedImageFileName(img), "file_size": len(img), "content_type": mime,
		"md5": checksum, "sha1": fmt.Sprintf("%x", sha1.Sum(img)), // #nosec G401 -- required by QQ.
	})
	if err != nil {
		return material, err
	}
	var upload struct {
		ID  string `json:"upload_id"`
		URL string `json:"presigned_url"`
	}
	if err := json.Unmarshal(raw, &upload); err != nil || upload.ID == "" {
		return material, errors.New("QQ 未返回素材上传任务")
	}
	// Only the signed PUT URL receives the image bytes. Bot credentials stay
	// on QQ API requests. Never include the signed URL in logs or errors.
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, upload.URL, bytes.NewReader(img))
	if err != nil || req.URL.Scheme != "https" || req.URL.Hostname() == "" || req.URL.User != nil {
		return material, errors.New("QQ 未返回有效的素材上传地址")
	}
	req.Header.Set("Content-Type", mime)
	resp, err := s.http.Do(req)
	if err != nil {
		return material, errors.New("QQ 素材直传失败")
	}
	defer func() { _ = resp.Body.Close() }()
	etag := strings.Trim(resp.Header.Get("ETag"), `"`)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !strings.EqualFold(etag, checksum) {
		return material, errors.New("QQ 素材直传未成功或图片校验失败")
	}
	raw, err = s.qqRequest(ctx, c, "/v2/media-images/complete", map[string]string{"upload_id": upload.ID, "md5": checksum})
	if err != nil {
		return material, err
	}
	if err := json.Unmarshal(raw, &material); err != nil || material.ID == "" {
		return material, errors.New("QQ 未返回素材编号")
	}
	token, ok := strings.CutPrefix(material.URL, "qqbot-media://image/v1/")
	if !ok || token == "" || len(material.URL) > 1024 || strings.ContainsAny(token, "()<>\\") || strings.IndexFunc(token, unicode.IsSpace) >= 0 {
		return material, errors.New("QQ 未返回有效的 Markdown 图片引用")
	}
	return material, nil
}

// QQ copies a referenced image into the delivered message. Release the
// temporary material afterwards since the per-bot pool only holds 100 images.
func (s *Service) releaseMarkdownImage(ctx context.Context, c Config, id string) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := s.qqRequestMethod(cleanup, c, http.MethodDelete, "/v2/media-images/"+url.PathEscape(id)+"/delete", nil)
	if err != nil {
		slog.WarnContext(cleanup, "QQ Markdown 素材清理失败", "error", err)
	}
}
