package qqbot

import (
	"bytes"
	"context"
	"crypto/md5"  // #nosec G501 -- QQ requires both checksums for uploading an image.
	"crypto/sha1" // #nosec G505 -- QQ material upload protocol.
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
	"unicode"
)

// A Markdown picture uses QQ's material API. The file_info from a group
// rich-media upload can only be used to send a separate type-7 message.
type markdownImage struct {
	ID       string `json:"image_id"`
	URL      string `json:"url"`
	FileName string `json:"file_name"`
}

func (s *Service) markdownImageFor(ctx context.Context, c Config, img []byte) (markdownImage, error) {
	fileName := fmt.Sprintf("pet-%x%s", sha256.Sum256(img), path.Ext(generatedImageFileName(img)))
	key := fmt.Sprintf("%s/%t/%s", c.AppID, c.Sandbox, fileName)
	result := s.materialUploads.DoChan(key, func() (any, error) {
		// QQ lists active materials for the authenticated bot, including uploads
		// from before a restart. Reuse their references without consuming another slot.
		path := "/v2/media-images"
		seen := make(map[string]bool)
		for {
			raw, err := s.qqRequestMethod(ctx, c, http.MethodGet, path, nil)
			if err != nil {
				return nil, err
			}
			var page struct {
				Images []markdownImage `json:"images"`
				Next   string          `json:"next_cursor"`
			}
			if err := json.Unmarshal(raw, &page); err != nil {
				return nil, err
			}
			for _, material := range page.Images {
				if material.FileName == fileName && material.valid() {
					return material, nil
				}
			}
			if page.Next == "" {
				return s.uploadMarkdownImage(ctx, c, img, fileName)
			}
			if seen[page.Next] {
				return nil, errors.New("QQ 素材列表分页游标重复")
			}
			seen[page.Next] = true
			path = "/v2/media-images?cursor=" + url.QueryEscape(page.Next)
		}
	})
	select {
	case <-ctx.Done():
		return markdownImage{}, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return markdownImage{}, r.Err
		}
		return r.Val.(markdownImage), nil
	}
}

func (s *Service) uploadMarkdownImage(ctx context.Context, c Config, img []byte, fileName string) (markdownImage, error) {
	var material markdownImage
	checksum := fmt.Sprintf("%x", md5.Sum(img)) // #nosec G401 -- required by QQ.
	mime := generatedImageType(img)
	raw, err := s.qqRequest(ctx, c, "/v2/media-images/prepare", map[string]any{
		"file_name": fileName, "file_size": len(img), "content_type": mime,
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
	if !material.valid() {
		return material, errors.New("QQ 未返回有效的 Markdown 图片引用")
	}
	return material, nil
}

func (material markdownImage) valid() bool {
	token, ok := strings.CutPrefix(material.URL, "qqbot-media://image/v1/")
	return material.ID != "" && ok && token != "" && len(material.URL) <= 1024 && !strings.ContainsAny(token, "()<>\\") && strings.IndexFunc(token, unicode.IsSpace) < 0
}
