package qqbot

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSiteImageGroupValidationAndProbeIdentity(t *testing.T) {
	c := DefaultConfig()
	c.Enabled, c.ChatDisabled, c.ImageEnabled = true, true, true
	c.AppID, c.AppSecret, c.AllowedGroups = "app", "secret", []string{"group"}
	c.ImageAIConnection, c.ImageModel = "site", "gpt-image-2"
	c.ImageSiteOwnerID, c.ImageSiteGroupID = 7, 2
	require.NoError(t, validateConfig(c))
	fingerprint := probeFingerprint(c)
	changed := c
	changed.ImageSiteGroupID++
	require.NotEqual(t, fingerprint, probeFingerprint(changed))
	changed = c
	changed.ImageSiteOwnerID++
	require.NotEqual(t, fingerprint, probeFingerprint(changed))
	for _, change := range []func(*Config){
		func(d *Config) { d.ImageSiteOwnerID = 0 },
		func(d *Config) { d.ImageSiteGroupID = 0 },
		func(d *Config) { d.ImageSiteAPIKeyID = -1 },
		func(d *Config) { d.ImageSiteAPIKeyID = 1 },
		func(d *Config) { d.ImageBaseURL = "https://example.invalid/v1" },
		func(d *Config) { d.ImageAPIKey = "stale-secret" },
	} {
		draft := c
		change(&draft)
		require.Error(t, validateConfig(draft))
		require.False(t, imageConnectionReady(draft))
	}
}

func TestSiteImageGenerationAndEditingUseOnlySavedGroup(t *testing.T) {
	s := New(nil, nil, false, nil)
	c := DefaultConfig()
	c.ImageAIConnection, c.ImageModel = "site", "gpt-image-2"
	c.ImageSiteOwnerID, c.ImageSiteGroupID = 7, 2
	c.BaseURL, c.APIKey = "https://chat.example.invalid", "chat-secret"
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	deadline, _ := ctx.Deadline()
	_, err := s.generateImage(ctx, c, "a bird")
	require.ErrorContains(t, err, "尚未就绪")
	original := testInputPNG(t)
	input, err := inputImageDataURL(original)
	require.NoError(t, err)
	var paths []string
	s.SetSiteImageGateway(func(ctx context.Context, owner, group int64, path, contentType string, body io.Reader) (*http.Response, error) {
		gotDeadline, ok := ctx.Deadline()
		require.True(t, ok)
		require.Equal(t, deadline, gotDeadline)
		require.EqualValues(t, 7, owner)
		require.EqualValues(t, 2, group)
		paths = append(paths, path)
		switch path {
		case "/v1/images/generations":
			require.Equal(t, "application/json", contentType)
			var payload map[string]any
			require.NoError(t, json.NewDecoder(body).Decode(&payload))
			require.Equal(t, map[string]any{"model": c.ImageModel, "size": c.ImageSize, "prompt": "a bird", "n": float64(1)}, payload)
		case "/v1/images/edits":
			req := httptest.NewRequest(http.MethodPost, path, body)
			req.Header.Set("Content-Type", contentType)
			require.NoError(t, req.ParseMultipartForm(1<<20))
			defer req.MultipartForm.RemoveAll()
			require.Equal(t, c.ImageModel, req.FormValue("model"))
			require.Equal(t, "blue bird", req.FormValue("prompt"))
			file, _, err := req.FormFile("image")
			require.NoError(t, err)
			defer file.Close()
			uploaded, err := io.ReadAll(file)
			require.NoError(t, err)
			require.Equal(t, original, uploaded)
		default:
			t.Fatalf("unexpected path %q", path)
		}
		resp := httptest.NewRecorder()
		_, err := fmt.Fprintf(resp, `{"data":[{"b64_json":"%s"}]}`, base64.StdEncoding.EncodeToString(original))
		return resp.Result(), err
	})
	generated, err := s.generateImage(ctx, c, "a bird")
	require.NoError(t, err)
	require.NotEmpty(t, generated)
	edited, err := s.editImage(ctx, c, "blue bird", input)
	require.NoError(t, err)
	require.NotEmpty(t, edited)
	require.Equal(t, []string{"/v1/images/generations", "/v1/images/edits"}, paths)

	s.SetSiteImageGateway(func(context.Context, int64, int64, string, string, io.Reader) (*http.Response, error) {
		resp := httptest.NewRecorder()
		http.Error(resp, "sensitive upstream details", http.StatusForbidden)
		return resp.Result(), nil
	})
	_, err = s.generateImage(ctx, c, "a bird")
	require.ErrorContains(t, err, "HTTP 403")
	require.NotContains(t, err.Error(), "sensitive")
}
