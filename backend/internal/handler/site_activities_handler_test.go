package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/qqbot"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSiteActivitiesRequireLoginAndValidDraw(t *testing.T) {
	h := NewQQBotHandler(nil)
	for _, fn := range []gin.HandlerFunc{h.SiteActivities, h.SiteRankings, h.SiteLottery, h.SiteClaim, h.SiteCheckin} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		fn(c)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	}
	for _, body := range []string{`{}`, `{"count":1,"user_id":1}`, `{"count":1,"request_id":"bad"}`, `{"count":11,"request_id":"2b19bd2a-b65c-46a6-9862-7b587fe3233a"}`, `{"count":0,"request_id":"2b19bd2a-b65c-46a6-9862-7b587fe3233a"}`} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/activities/lottery", strings.NewReader(body))
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 9})
		h.SiteLottery(c)
		require.Equal(t, http.StatusBadRequest, w.Code)
	}
}

func TestSiteCheckinOnlyUsesAuthenticatedAccount(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock_shared").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT value FROM settings").WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(`{"app_id":"example"}`))
	mock.ExpectExec("pg_advisory_xact_lock").WithArgs("example").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT COALESCE").WithArgs("example", int64(9)).WillReturnRows(sqlmock.NewRows([]string{"member_id"}))
	mock.ExpectRollback()
	h := NewQQBotHandler(qqbot.New(db, qqTestEncryptor{}, true, nil))
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 9})
	c.Request = httptest.NewRequest("POST", "/activities/checkin?user_id=42", strings.NewReader(`{"member_id":"elsewhere","user_id":42}`))
	h.SiteCheckin(c)
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	require.NoError(t, mock.ExpectationsWereMet())
}
