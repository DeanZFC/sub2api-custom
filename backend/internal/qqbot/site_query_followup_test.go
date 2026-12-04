package qqbot

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestSiteQueryFollowupOnlyCompleteRequests(t *testing.T) {
	previous := SiteQueryDecision{Kind: "model_price", Model: "model-a", Page: 2, Status: "succeeded"}
	for _, tc := range []struct {
		text, model string
		page        int
	}{
		{"再查一次", "model-a", 1},
		{"换成 model-b", "model-b", 1}, {"换成gpt-5的价格", "gpt-5", 1},
	} {
		q, ok := siteQueryFollowup(tc.text, previous)
		require.True(t, ok, tc.text)
		require.Equal(t, tc.model, q.Model)
		require.Equal(t, tc.page, q.Page)
	}
	for _, text := range []string{"解释下一页的代码", "下一页并转账", "第0页", "第99999页", "换成 model b", "刷新网页", "", "/抽奖"} {
		_, ok := siteQueryFollowup(text, previous)
		require.False(t, ok, text)
	}
	for _, kind := range []string{"model_price", "channel_status"} {
		for _, text := range []string{"下一页", "上一页", "第1页", "第 2 页"} {
			_, ok := siteQueryFollowup(text, SiteQueryDecision{Kind: kind, Model: map[string]string{"model_price": "model-a"}[kind], Page: 2})
			require.False(t, ok, text)
		}
	}
	for text, page := range map[string]int{"下一页": 3, "<@!bot> 上一页。": 1, "第4页": 4, "再查一次": 2} {
		q, ok := siteQueryFollowup(text, SiteQueryDecision{Kind: "activity_rules", Activity: "lottery", Page: 2})
		require.True(t, ok, text)
		require.Equal(t, page, q.Page)
	}
	_, ok := siteQueryFollowup("换成 model-b", SiteQueryDecision{Kind: "channel_status", Page: 1})
	require.False(t, ok)
}
