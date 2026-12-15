package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestQQBotAdminAcceptsMultibyteKnowledge(t *testing.T) {
	cfg := qqbot.DefaultConfig()
	stored, err := json.Marshal(cfg)
	require.NoError(t, err)
	versions := cfg.Public().SectionVersions
	cfg.SiteKnowledge.Enabled = true
	for i := 0; i < 15; i++ {
		cfg.SiteKnowledge.Entries = append(cfg.SiteKnowledge.Entries, qqbot.SiteKnowledgeEntry{
			ID: "entry_" + strconv.Itoa(i), Title: "题", Enabled: true, Content: strings.Repeat("答", 7999),
		})
	}
	for _, path := range []string{"/config/knowledge", "/setup", "/config"} {
		t.Run(path, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			mock.ExpectBegin()
			mock.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery("SELECT value FROM settings").WithArgs("qq_bot_config").WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(stored)))
			history := func() {
				mock.ExpectQuery("SELECT value FROM settings").WithArgs("qq_bot_config_history").WillReturnRows(sqlmock.NewRows([]string{"value"}))
				mock.ExpectExec("INSERT INTO settings").WithArgs("qq_bot_config_history", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			var input any = cfg
			if path == "/config/knowledge" {
				input = gin.H{"version": versions["knowledge"], "config": gin.H{"site_knowledge": cfg.SiteKnowledge}}
				history()
			}
			mock.ExpectExec("INSERT INTO settings").WithArgs("qq_bot_config", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			if path == "/setup" {
				input = qqbot.SetupRequest{Config: cfg, Versions: versions, Sections: []string{"knowledge", "autonomous"}}
				history()
			}
			mock.ExpectCommit()
			h := NewQQBotHandler(qqbot.New(db, qqTestEncryptor{}, true, nil))
			r := gin.New()
			r.Use(func(c *gin.Context) {
				c.Set(string(middleware.ContextKeyUserRole), "admin")
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
			})
			r.PUT("/config/:section", h.SaveConfigSection)
			r.PUT("/setup", h.SaveSetup)
			r.PUT("/config", h.SaveConfig)
			body, err := json.Marshal(input)
			require.NoError(t, err)
			require.Greater(t, len(body), 256<<10)
			req := httptest.NewRequest(http.MethodPut, path, bytes.NewReader(body))
			req.Header.Set("If-Match", qqbot.ConfigVersion(qqbot.DefaultConfig()))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, http.StatusOK, w.Code, "response starts with %.200s", w.Body.String())
			var result struct {
				Data qqbot.Config `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
			if path == "/config" {
				// The legacy endpoint intentionally preserves the stored knowledge.
				require.Empty(t, result.Data.SiteKnowledge.Entries)
			} else {
				require.Len(t, result.Data.SiteKnowledge.Entries, 15)
				require.Equal(t, cfg.SiteKnowledge.Entries[14].Content, result.Data.SiteKnowledge.Entries[14].Content)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestQQBotAdminAcceptsFourLongPreviewExchanges(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	// The disabled bot stops immediately after request validation, before a model call.
	mock.ExpectQuery("SELECT value FROM settings").WillReturnRows(sqlmock.NewRows([]string{"value"}))
	h := NewQQBotHandler(qqbot.New(db, qqTestEncryptor{}, true, nil))
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUserRole), "admin") })
	r.POST("/trial", h.PreviewChat)
	trial := qqbot.ChatPreviewRequest{GroupID: "group", Question: strings.Repeat("新", 6000)}
	for range 4 {
		trial.History = append(trial.History, qqbot.ChatPreviewExchange{
			Question: strings.Repeat("问", 1000), Answer: strings.Repeat("答", 1500),
		})
	}
	body, err := json.Marshal(trial)
	require.NoError(t, err)
	require.Greater(t, len(body), 32<<10)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/trial", bytes.NewReader(body)))
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Contains(t, w.Body.String(), qqbot.ErrDisabled.Error())
	require.NoError(t, mock.ExpectationsWereMet())
}
