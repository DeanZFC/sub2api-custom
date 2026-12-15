package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestQQBotLabAndBudgetInput(t *testing.T) {
	h := &QQBotHandler{}
	for _, test := range []struct {
		name, method, path, body string
	}{
		{"unknown provider", "POST", "/lab", `{"app_id":"app","sandbox":true,"group_id":"g","draft":{"base_url":"https://example.invalid"}}`},
		{"secret excluded", "POST", "/lab", `{"app_id":"app","sandbox":true,"group_id":"g","draft":{"routing":{"fallback_api_key":"private-fixture"}}}`},
		{"real member excluded", "POST", "/lab", `{"app_id":"app","sandbox":true,"group_id":"g","cases":[{"member_id":"someone"}]}`},
		{"missing environment", "POST", "/lab", `{"app_id":"app","group_id":"g","confirm_live":true}`},
		{"null environment", "POST", "/cases", `{"app_id":"app","group_id":"g","sandbox":null}`},
		{"multiple requests", "POST", "/cases", `{"app_id":"app","sandbox":false,"group_id":"g"} {}`},
		{"oversize", "POST", "/cases", `{"app_id":"app","sandbox":false,"group_id":"g","case":{"question":"` + strings.Repeat("a", 8193) + `"}}`},
		{"missing query environment", "GET", "/quality?app_id=a&group_id=b", ""},
		{"invalid environment", "DELETE", "/cases/id?app_id=a&group_id=b&sandbox=invalid", ""},
		{"null budget", "PUT", "/setup", `{"config":{"ai_connection":"site"},"sections":["chat"],"site_quota":null,"expected_site_quota":10}`},
		{"absent budget", "PUT", "/setup", `{"config":{"ai_connection":"site"},"sections":["chat"]}`},
		{"absent rebuild budget even while disabled", "PUT", "/setup", `{"config":{"ai_connection":"site","chat_disabled":true},"regenerate_site_key":true,"sections":["chat"]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, role := range []string{"user", "admin"} {
				r := gin.New()
				r.Use(func(c *gin.Context) {
					c.Set(string(middleware.ContextKeyUserRole), role)
					c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})
				})
				r.POST("/lab", h.AssistantLab)
				r.POST("/cases", h.SaveReviewCase)
				r.GET("/quality", h.AnswerQuality)
				r.DELETE("/cases/:id", h.DeleteReviewCase)
				r.PUT("/setup", h.SaveSetup)
				req := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				want := http.StatusForbidden
				if role == "admin" {
					want = http.StatusBadRequest
				}
				require.Equal(t, want, w.Code)
				require.NotContains(t, w.Body.String(), "private-fixture")
				if test.path != "/setup" {
					require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
				}
			}
		})
	}
}
