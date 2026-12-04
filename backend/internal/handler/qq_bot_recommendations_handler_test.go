package handler

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func recommendationTestRouter(role string) (*gin.Engine, *QQBotHandler) {
	h := NewQQBotHandler(nil)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUserRole), role); c.Next() })
	r.GET("/recommendations", h.GetRecommendationConfig)
	r.PUT("/recommendations", h.SaveRecommendationConfig)
	return r, h
}

func TestQQRecommendationConfigRequiresAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, role := range []string{"", "user"} {
		r, _ := recommendationTestRouter(role)
		for _, tc := range []struct{ method, path, body string }{
			{"GET", "/recommendations", ""},
			{"PUT", "/recommendations", `{"enabled":false,"intro":"","items":[]}`},
		} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
			require.Equal(t, 403, w.Code, tc.method)
		}
	}
}

func TestQQRecommendationConfigRejectsInvalidBeforeStorage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	h := NewQQBotHandler(qqbot.New(db, qqTestEncryptor{}, true, nil))
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUserRole), "admin"); c.Next() })
	r.PUT("/recommendations", h.SaveRecommendationConfig)
	for _, body := range []string{
		`{"enabled":true,"intro":"","items":[]}`,
		`{"enabled":false,"intro":"","items":[{"id":"bad id","scenario":"代码","model":"m","note":"","enabled":true}]}`,
		`not-json`,
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("PUT", "/recommendations", strings.NewReader(body)))
		require.Equal(t, 400, w.Code, body)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestQQRecommendationConfigReadsAndSavesWithVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	bot := qqbot.New(db, qqTestEncryptor{}, true, nil)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUserRole), "admin"); c.Next() })
	h := NewQQBotHandler(bot)
	r.GET("/recommendations", h.GetRecommendationConfig)
	r.PUT("/recommendations", h.SaveRecommendationConfig)

	mock.ExpectQuery("SELECT value FROM settings").WithArgs("qq_bot_recommendation_config").
		WillReturnRows(sqlmock.NewRows([]string{"value"}))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/recommendations", nil))
	require.Equal(t, 200, w.Code, w.Body.String())
	var read struct {
		Data qqbot.RecommendationConfig `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &read))
	require.False(t, read.Data.Enabled)
	require.Empty(t, read.Data.Items)
	require.Equal(t, `"`+qqbot.ConfigVersion(read.Data)+`"`, w.Header().Get("ETag"))

	empty := qqbot.RecommendationConfig{Items: []qqbot.RecommendationItem{}}
	savedJSON := `{"enabled":true,"intro":"推荐","items":[{"id":"coding","scenario":"代码","model":"model-code","note":"适合复杂项目","enabled":true}]}`
	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery("SELECT value FROM settings").WithArgs("qq_bot_recommendation_config").
		WillReturnRows(sqlmock.NewRows([]string{"value"}))
	mock.ExpectExec("INSERT INTO settings").WithArgs("qq_bot_recommendation_config", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	mock.ExpectQuery("SELECT value FROM settings").WithArgs("qq_bot_recommendation_config").
		WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(savedJSON))

	req := httptest.NewRequest("PUT", "/recommendations", strings.NewReader(savedJSON))
	req.Header.Set("If-Match", `"`+qqbot.ConfigVersion(empty)+`"`)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code, w.Body.String())
	var saved struct {
		Data qqbot.RecommendationConfig `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &saved))
	require.True(t, saved.Data.Enabled)
	require.Len(t, saved.Data.Items, 1)
	require.Equal(t, "model-code", saved.Data.Items[0].Model)
	require.Equal(t, `"`+qqbot.ConfigVersion(saved.Data)+`"`, w.Header().Get("ETag"))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestQQRecommendationConfigRejectsStaleVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	h := NewQQBotHandler(qqbot.New(db, qqTestEncryptor{}, true, nil))
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUserRole), "admin"); c.Next() })
	r.PUT("/recommendations", h.SaveRecommendationConfig)

	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery("SELECT value FROM settings").WithArgs("qq_bot_recommendation_config").
		WillReturnRows(sqlmock.NewRows([]string{"value"}))
	mock.ExpectRollback()

	req := httptest.NewRequest("PUT", "/recommendations", strings.NewReader(`{"enabled":false,"intro":"","items":[]}`))
	req.Header.Set("If-Match", `"stale"`)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, 409, w.Code, w.Body.String())
	require.NoError(t, mock.ExpectationsWereMet())
}
