package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type channelQualityCapture struct {
	service.UsageLogRepository
	filter service.ChannelTagQualityFilter
}

func (r *channelQualityCapture) GetChannelTagQuality(_ context.Context, f service.ChannelTagQualityFilter) (*service.ChannelTagQualityReport, error) {
	r.filter = f
	row := service.ChannelTagQualityRow{AccountCount: 1, Graded: 8, MatchedBatches: 2, FingerprintDeviated: 1, FailedRequests: 3}
	if f.ChannelTagID != nil {
		row.ChannelTagID = *f.ChannelTagID
		row.AccountID, row.AccountName = 18, "internal-account"
	}
	return &service.ChannelTagQualityReport{
		Models: []string{"GPT-Example"}, Items: []service.ChannelTagQualityRow{row},
		Trend: []service.ChannelTagQualityRow{{Day: "2025-02-14"}}, Unattributed: 5,
	}, nil
}

func (r *channelQualityCapture) request(query string, scoped bool) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin/usage/channel-tag-quality?"+query, nil)
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
	c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
	if scoped {
		c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{}))
	}
	h := NewUsageHandler(service.NewUsageService(r, nil, nil, nil), nil, nil, nil)
	h.ChannelTagQuality(c)
	return rec
}

const qualityRange = "start_date=2025-02-01&end_date=2025-02-28&timezone=Asia%2FShanghai"

func TestChannelTagQualityDrillDown(t *testing.T) {
	repo := &channelQualityCapture{}
	rec := repo.request(qualityRange+"&model=GPT-Example", false)
	require.Equal(t, 200, rec.Code)
	require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	require.Equal(t, "GPT-Example", repo.filter.Model)
	require.Equal(t, "Asia/Shanghai", repo.filter.Timezone)
	require.Nil(t, repo.filter.ChannelTagID)
	data := gjson.GetBytes(rec.Body.Bytes(), "data")
	require.Equal(t, "GPT-Example", data.Get("models.0").String())
	require.Equal(t, "2025-02-14", data.Get("trend.0.day").String())
	require.EqualValues(t, 5, data.Get("unattributed").Int())
	require.False(t, data.Get("items.0.account_id").Exists())
	for _, tag := range []string{"0", "23"} {
		rec = repo.request(qualityRange+"&breakdown=accounts&channel_tag_id="+tag, false)
		require.Equal(t, 200, rec.Code)
		require.NotNil(t, repo.filter.ChannelTagID)
		row := gjson.GetBytes(rec.Body.Bytes(), "data.items.0")
		require.Equal(t, tag, row.Get("channel_tag_id").String())
		require.Equal(t, "internal-account", row.Get("account_name").String())
		require.EqualValues(t, 2, row.Get("matched_batches").Int())
		require.EqualValues(t, 1, row.Get("fingerprint_deviated").Int())
		require.EqualValues(t, 3, row.Get("failed_requests").Int())
	}
}

func TestChannelTagQualityInvalidAndScoped(t *testing.T) {
	repo := &channelQualityCapture{}
	rec := repo.request(qualityRange+"&breakdown=accounts&channel_tag_id=0", true)
	require.Equal(t, 403, rec.Code)
	require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	for _, query := range []string{
		"end_date=2025-01-01&timezone=UTC", "start_date=2025-01-01&timezone=UTC",
		"start_date=2025-01-01&end_date=2025-02-01",
		"start_date=2025-01-01&end_date=2025-02-01&timezone=Local",
		"start_date=2025-01-01&end_date=2025-02-01&timezone=Invalid",
		"start_date=2025-03-01&end_date=2025-02-28&timezone=UTC",
		"start_date=2025-02-29&end_date=2025-03-01&timezone=UTC",
		qualityRange + "&channel_tag_id=0", qualityRange + "&breakdown=accounts",
		qualityRange + "&channel_tag_id=2&breakdown=models", qualityRange + "&model=%00",
		qualityRange + "&channel_tag_id=-1&breakdown=accounts",
		qualityRange + "&channel_tag_id=&breakdown=accounts",
		qualityRange + "&channel_tag_id=abc&breakdown=accounts",
	} {
		require.Equal(t, 400, repo.request(query, false).Code, query)
	}
	require.Zero(t, repo.filter)
}
