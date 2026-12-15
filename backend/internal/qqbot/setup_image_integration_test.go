//go:build integration

package qqbot

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// This provider writes a key marker in the caller's transaction so a failed
// multi-module save also verifies that provisioning is rolled back atomically.
type setupImageSiteFake struct {
	db            *sql.DB
	nextID        int64
	revoked       []int64
	groupDisabled bool
}

func (p *setupImageSiteFake) Options(context.Context, int64, Config) (SiteAIOptions, error) {
	return SiteAIOptions{}, nil
}

func (p *setupImageSiteFake) Prepare(ctx context.Context, tx *sql.Tx, owner, group int64, _ float64, _ Config, _ *float64) (SiteAIConnection, error) {
	p.nextID++
	_, err := tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES($1,$2)`, fmt.Sprintf("fake-site-key-%d", p.nextID), "chat")
	if err != nil {
		return SiteAIConnection{}, err
	}
	return SiteAIConnection{BaseURL: "http://127.0.0.1:8080/v1", Key: fmt.Sprintf("chat-secret-%d", p.nextID), KeyID: p.nextID, OwnerID: owner, GroupID: group, Created: true}, nil
}

func (p *setupImageSiteFake) ValidateImageGroup(_ context.Context, owner, group int64) error {
	if p.groupDisabled || owner != 7 || group < 2 || group > 4 {
		return fmt.Errorf("group not available")
	}
	return nil
}

func (p *setupImageSiteFake) Revoke(ctx context.Context, id, _ int64) error {
	p.revoked = append(p.revoked, id)
	_, err := p.db.ExecContext(ctx, `DELETE FROM settings WHERE key=$1`, fmt.Sprintf("fake-site-key-%d", id))
	return err
}

func TestSetupImageManagedConnectionIndependentLifecycle(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	p := &setupImageSiteFake{db: db, nextID: 100}
	s.SetSiteAIProvider(p)
	c, err := s.Config(ctx)
	require.NoError(t, err)
	req := setupRequest(c, "chat", "images")
	req.Config.AIConnection, req.Config.SiteGroupID = "site", 2
	req.Config.ImageAIConnection, req.Config.ImageSiteGroupID = "site", 3
	req.Config.ImageEnabled, req.Config.ImageModel = true, "gpt-image-custom"
	// The caller cannot choose a different billing identity, key or URL.
	req.Config.ImageSiteOwnerID, req.Config.ImageSiteAPIKeyID = 99, 200
	req.Config.ImageBaseURL, req.Config.ImageAPIKey = "https://invalid.example", "untrusted-secret"
	saved, err := s.SaveSetup(ctx, 7, req)
	require.NoError(t, err)
	require.Empty(t, saved.APIKey)
	require.Empty(t, saved.ImageAPIKey)
	require.False(t, saved.ImageAPIKeySet)
	require.Zero(t, saved.ImageSiteAPIKeyID)
	require.EqualValues(t, 7, saved.ImageSiteOwnerID)
	require.EqualValues(t, 3, saved.ImageSiteGroupID)
	require.EqualValues(t, 101, saved.SiteAPIKeyID)
	c, err = s.Config(ctx)
	require.NoError(t, err)
	chatID, chatKey := c.SiteAPIKeyID, c.APIKey
	require.NotEmpty(t, chatKey)
	require.Empty(t, c.ImageBaseURL)
	require.Empty(t, c.ImageAPIKey)
	for _, group := range []int64{3, 4} {
		req = setupRequest(c, "images")
		req.Config.ImageSiteGroupID = group
		_, err = s.SaveSetup(ctx, 7, req)
		require.NoError(t, err)
		c, err = s.Config(ctx)
		require.NoError(t, err)
		require.Equal(t, chatID, p.nextID)
		require.Empty(t, p.revoked)
		require.Equal(t, chatID, c.SiteAPIKeyID)
		require.Equal(t, chatKey, c.APIKey)
		require.Equal(t, group, c.ImageSiteGroupID)
		require.Zero(t, c.ImageSiteAPIKeyID)
		require.Empty(t, c.ImageAPIKey)
	}

	req = setupRequest(c, "images")
	req.Config.ImageAIConnection = "external"
	req.Config.ImageBaseURL = "https://external.invalid/v1"
	_, err = s.SaveSetup(ctx, 7, req)
	require.Error(t, err)
	require.Empty(t, p.revoked)
	current, err := s.Config(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 4, current.ImageSiteGroupID)

	req = setupRequest(current, "images")
	req.Config.ImageAIConnection = "reuse_chat"
	_, err = s.SaveSetup(ctx, 7, req)
	require.NoError(t, err)
	c, err = s.Config(ctx)
	require.NoError(t, err)
	require.Empty(t, c.ImageBaseURL)
	require.Empty(t, c.ImageAPIKey)
	require.Zero(t, c.ImageSiteAPIKeyID)
	require.Zero(t, c.ImageSiteGroupID)
	require.Zero(t, c.ImageSiteOwnerID)
	base, key := imageConnection(c)
	require.Equal(t, c.BaseURL, base)
	require.Equal(t, chatKey, key)
	require.Empty(t, p.revoked)
	require.Equal(t, chatID, c.SiteAPIKeyID)
	history, err := s.ConfigHistory(ctx)
	require.NoError(t, err)
	historyRaw, err := json.Marshal(history)
	require.NoError(t, err)
	require.NotContains(t, string(historyRaw), "secret-")
	require.NotContains(t, string(historyRaw), "image_site_api_key_id")
}

func TestSetupImageAndChatProvisioningRollBackTogether(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	p := &setupImageSiteFake{db: db, nextID: 200}
	s.SetSiteAIProvider(p)
	c, err := s.Config(ctx)
	require.NoError(t, err)
	req := setupRequest(c, "chat", "images")
	req.Config.AIConnection, req.Config.SiteGroupID = "site", 2
	req.Config.ImageAIConnection, req.Config.ImageSiteGroupID = "site", 22
	_, err = s.SaveSetup(ctx, 7, req)
	require.ErrorContains(t, err, "group not available")
	require.Equal(t, []int64{201}, p.revoked)
	current, err := s.Config(ctx)
	require.NoError(t, err)
	require.Equal(t, c.APIKey, current.APIKey)
	require.Equal(t, c.ImageAPIKey, current.ImageAPIKey)
	require.Zero(t, current.SiteAPIKeyID)
	require.Zero(t, current.ImageSiteAPIKeyID)
	var markers int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM settings WHERE key LIKE 'fake-site-key-%'`).Scan(&markers))
	require.Zero(t, markers)
}

func TestSetupImageLegacyAndExternalConnectionsPreserveTheirSecrets(t *testing.T) {
	ctx := context.Background()
	for _, independentURL := range []string{"", "https://image.example.invalid/v1"} {
		t.Run(independentURL, func(t *testing.T) {
			db := testDB(t)
			s := savedBot(t, db)
			c, err := s.Config(ctx)
			require.NoError(t, err)
			c.ImageBaseURL, c.ImageAPIKey, c.ImageModel = independentURL, "old-image-secret", "old-image-model"
			_, err = s.SaveConfig(ctx, c)
			require.NoError(t, err)
			c, err = s.Config(ctx)
			require.NoError(t, err)
			req := setupRequest(c, "images")
			req.Config.ImageModel = "new-image-model"
			_, err = s.SaveSetup(ctx, 7, req)
			require.NoError(t, err)
			c, err = s.Config(ctx)
			require.NoError(t, err)
			require.Empty(t, c.ImageAIConnection)
			require.Equal(t, "old-image-secret", c.ImageAPIKey)
			base, key := imageConnection(c)
			if independentURL == "" {
				require.Equal(t, c.BaseURL, base)
			} else {
				require.Equal(t, independentURL, base)
			}
			require.Equal(t, "old-image-secret", key)
			// Selecting the explicit external mode preserves this legacy connection.
			req = setupRequest(c, "images")
			req.Config.ImageAIConnection = "external"
			_, err = s.SaveSetup(ctx, 7, req)
			require.NoError(t, err)
			c, err = s.Config(ctx)
			require.NoError(t, err)
			require.Equal(t, "old-image-secret", c.ImageAPIKey)
			require.Equal(t, independentURL, c.ImageBaseURL)
			require.Zero(t, c.ImageSiteAPIKeyID)
			base, key = imageConnection(c)
			if independentURL == "" {
				require.Equal(t, c.BaseURL, base)
			} else {
				require.Equal(t, independentURL, base)
			}
			require.Equal(t, "old-image-secret", key)
		})
	}
}

func TestSetupImageManagedLegacyWritesCannotRedirectCredential(t *testing.T) {
	ctx := context.Background()
	s := savedBot(t, testDB(t))
	p := &setupImageSiteFake{db: s.db, nextID: 300}
	s.SetSiteAIProvider(p)
	c, err := s.Config(ctx)
	require.NoError(t, err)
	req := setupRequest(c, "images")
	req.Config.ImageAIConnection, req.Config.ImageSiteGroupID = "site", 2
	_, err = s.SaveSetup(ctx, 7, req)
	require.NoError(t, err)
	c, err = s.Config(ctx)
	require.NoError(t, err)
	// Clearing just the source must not turn managed metadata into a legacy
	// connection that can redirect the stored site credential.
	req = setupRequest(c, "images")
	req.Config.ImageAIConnection = ""
	req.Config.ImageBaseURL = "https://attacker.invalid/v1"
	_, err = s.SaveSetup(ctx, 7, req)
	require.Error(t, err)
	for _, mode := range []string{"section", "basic", "full"} {
		t.Run(mode, func(t *testing.T) {
			draft := c.Public()
			draft.ImageBaseURL = "https://attacker.invalid/v1"
			switch mode {
			case "section":
				_, err = s.SaveConfigSection(ctx, "images", sectionVersion(c, "images"), draft)
			case "basic":
				_, err = s.SaveBasicConfig(ctx, draft)
			case "full":
				_, err = s.SaveConfig(ctx, draft)
			}
			require.Error(t, err)
		})
	}
	legacy := c.Public()
	legacy.ImageAIConnection, legacy.ImageSiteAPIKeyID, legacy.ImageSiteGroupID, legacy.ImageSiteOwnerID = "", 0, 0, 0
	legacy.ImageModel = "legacy-custom-image"
	_, err = s.SaveConfigSection(ctx, "images", sectionVersion(c, "images"), legacy)
	require.NoError(t, err)
	current, err := s.Config(ctx)
	require.NoError(t, err)
	require.Equal(t, c.ImageSiteAPIKeyID, current.ImageSiteAPIKeyID)
	require.Equal(t, c.ImageAPIKey, current.ImageAPIKey)
	require.Equal(t, "legacy-custom-image", current.ImageModel)
	require.Empty(t, p.revoked)
}

func TestSetupImageLegacyKeyOnlyRetiredAfterSuccessfulSave(t *testing.T) {
	ctx := context.Background()
	original := testInputPNG(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/images/generations", r.URL.Path)
		require.Equal(t, "Bearer legacy-secret", r.Header.Get("Authorization"))
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]string{"b64_json": base64.StdEncoding.EncodeToString(original)}}})
	}))
	defer server.Close()
	for _, shared := range []bool{false, true} {
		t.Run(fmt.Sprintf("shared-with-chat-%t", shared), func(t *testing.T) {
			db := testDB(t)
			s := savedBot(t, db)
			p := &setupImageSiteFake{db: db, nextID: 400}
			s.SetSiteAIProvider(p)
			c, err := s.Config(ctx)
			require.NoError(t, err)
			c.ImageAIConnection, c.ImageSiteGroupID, c.ImageSiteOwnerID = "site", 2, 7
			c.ImageSiteAPIKeyID, c.ImageBaseURL, c.ImageAPIKey = 401, server.URL+"/v1", "legacy-secret"
			c.ImageEnabled, c.ImageModel = true, "selected-site-image-model"
			if shared {
				c.AIConnection, c.SiteGroupID, c.SiteOwnerID = "site", 2, 7
				c.SiteAPIKeyID, c.BaseURL, c.APIKey = c.ImageSiteAPIKeyID, c.ImageBaseURL, c.ImageAPIKey
			}
			// Seed the configuration produced by pre-migration installations.
			_, err = s.SaveConfig(context.WithValue(ctx, setupContextKey{}, true), c)
			require.NoError(t, err)
			c, err = s.Config(ctx)
			require.NoError(t, err)
			req := setupRequest(c, "images")
			req.Config.ImageAIConnection, req.Config.ImageSiteAPIKeyID, req.Config.ImageSiteGroupID, req.Config.ImageSiteOwnerID = "", 0, 0, 0
			_, err = s.SaveSetup(ctx, 7, req)
			require.NoError(t, err)
			c, err = s.Config(ctx)
			require.NoError(t, err)
			require.EqualValues(t, 401, c.ImageSiteAPIKeyID)
			result, err := s.generateImage(ctx, c, "a blue bird")
			require.NoError(t, err)
			require.NotEmpty(t, result)

			req = setupRequest(c, "images")
			req.Config.ImageSize = "invalid-size"
			_, err = s.SaveSetup(ctx, 7, req)
			require.Error(t, err)
			require.Empty(t, p.revoked)
			req = setupRequest(c, "images")
			_, err = s.SaveSetup(ctx, 7, req)
			require.NoError(t, err)
			current, err := s.Config(ctx)
			require.NoError(t, err)
			require.Empty(t, current.ImageAPIKey)
			require.Empty(t, current.ImageBaseURL)
			require.Zero(t, current.ImageSiteAPIKeyID)
			require.Equal(t, c.APIKey, current.APIKey)
			require.Equal(t, c.ImageSiteGroupID, current.ImageSiteGroupID)
			require.EqualValues(t, 400, p.nextID)
			if shared {
				require.Empty(t, p.revoked)
			} else {
				require.Equal(t, []int64{401}, p.revoked)
			}
		})
	}
}

func TestSetupImageGroupWithoutChatOrExternalSecret(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	s := savedBot(t, db)
	p := &setupImageSiteFake{db: db}
	s.SetSiteAIProvider(p)
	c, err := s.Config(ctx)
	require.NoError(t, err)
	req := setupRequest(c, "chat", "images")
	req.Config.ChatDisabled, req.Config.ClearAPIKey, req.Config.BaseURL = true, true, ""
	req.Config.ImageAIConnection, req.Config.ImageBaseURL, req.Config.ImageAPIKey = "external", "https://image.example.invalid", "old-image-secret"
	_, err = s.SaveSetup(ctx, 7, req)
	require.NoError(t, err)
	c, err = s.Config(ctx)
	require.NoError(t, err)
	require.Equal(t, "old-image-secret", c.ImageAPIKey)
	req = setupRequest(c, "images")
	req.Config.ImageAIConnection, req.Config.ImageSiteGroupID = "site", 2
	req.Config.ImageEnabled, req.Config.ImageModel = true, "gpt-image-2"
	_, err = s.SaveSetup(ctx, 7, req)
	require.NoError(t, err)
	c, err = s.Config(ctx)
	require.NoError(t, err)
	require.Empty(t, c.ImageAPIKey)
	require.Empty(t, c.ImageBaseURL)
	require.Empty(t, c.APIKey)
	require.Zero(t, p.nextID)
	var calls []string
	s.SetSiteImageGateway(func(_ context.Context, owner, group int64, path, _ string, _ io.Reader) (*http.Response, error) {
		require.EqualValues(t, 7, owner)
		require.EqualValues(t, 2, group)
		calls = append(calls, path)
		resp := httptest.NewRecorder()
		_, err := fmt.Fprintf(resp, `{"data":[{"b64_json":"%s"}]}`, base64.StdEncoding.EncodeToString(testInputPNG(t)))
		return resp.Result(), err
	})
	for _, kind := range []string{"image", "image_edit"} {
		result, err := s.SetupProbe(ctx, kind)
		require.NoError(t, err)
		require.Equal(t, "ready", result.Status, result.Message)
	}
	imageStatus := func() string {
		// The admin checking readiness can differ from the billed owner.
		checks, err := s.SetupChecks(ctx, 8)
		require.NoError(t, err)
		for _, check := range checks.Checks {
			if check.Code == "images" {
				return check.Status
			}
		}
		return ""
	}
	require.Equal(t, "ready", imageStatus())
	_, err = s.PreviewPet(ctx, c.AppID, c.Sandbox, "group", PetPreviewRequest{Profile: PetProfile{Name: "小马哥", Food: "苹果", Personality: "好奇", Appearance: "一只小猫"}})
	require.NoError(t, err)
	p.groupDisabled = true
	require.Equal(t, "blocked", imageStatus())
	require.Equal(t, []string{"/v1/images/generations", "/v1/images/edits", "/v1/images/generations"}, calls)
}
