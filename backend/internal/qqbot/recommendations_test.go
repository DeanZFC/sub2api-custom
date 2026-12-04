package qqbot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/stretchr/testify/require"
)

func recommendationTestConfig() RecommendationConfig {
	return RecommendationConfig{
		Enabled: true,
		Intro:   "官方推荐清单",
		Items: []RecommendationItem{
			{ID: "coding", Scenario: "代码", Model: "model-code", Note: "适合复杂项目", Enabled: true},
			{ID: "writing", Scenario: "写作", Model: "model-write", Note: "长文更稳", Enabled: true},
			{ID: "hidden", Scenario: "代码", Model: "model-hidden", Enabled: false},
		},
	}
}

func TestValidateRecommendationConfig(t *testing.T) {
	valid := recommendationTestConfig()
	require.NoError(t, validateRecommendationConfig(valid))

	disabled := RecommendationConfig{Items: []RecommendationItem{}}
	require.NoError(t, validateRecommendationConfig(disabled))

	noEnabled := recommendationTestConfig()
	noEnabled.Items[0].Enabled = false
	noEnabled.Items[1].Enabled = false
	require.Error(t, validateRecommendationConfig(noEnabled))

	duplicate := recommendationTestConfig()
	duplicate.Items[1].ID = duplicate.Items[0].ID
	require.Error(t, validateRecommendationConfig(duplicate))

	badID := recommendationTestConfig()
	badID.Items[0].ID = "bad id!"
	require.Error(t, validateRecommendationConfig(badID))

	missingScenario := recommendationTestConfig()
	missingScenario.Items[0].Scenario = " "
	require.Error(t, validateRecommendationConfig(missingScenario))

	controlModel := recommendationTestConfig()
	controlModel.Items[0].Model = "model\ncode"
	require.Error(t, validateRecommendationConfig(controlModel))

	longNote := recommendationTestConfig()
	longNote.Items[0].Note = strings.Repeat("长", 201)
	require.Error(t, validateRecommendationConfig(longNote))

	longIntro := recommendationTestConfig()
	longIntro.Intro = strings.Repeat("说", 301)
	require.Error(t, validateRecommendationConfig(longIntro))

	tooMany := RecommendationConfig{Items: make([]RecommendationItem, maxRecommendationItems+1)}
	for i := range tooMany.Items {
		tooMany.Items[i] = RecommendationItem{ID: "id_" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Scenario: "s", Model: "m"}
	}
	require.Error(t, validateRecommendationConfig(tooMany))
}

func TestSaveRecommendationConfigRejectsInvalidInputBeforeStorage(t *testing.T) {
	s := &Service{}
	err := s.SaveRecommendationConfig(context.Background(), RecommendationConfig{Enabled: true, Items: []RecommendationItem{}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "至少需要一条启用的推荐")
}

func TestRecommendationTextListsOnlyEnabledItems(t *testing.T) {
	text := recommendationText(recommendationTestConfig(), "")
	require.Contains(t, text, "官方推荐清单")
	require.Contains(t, text, "model-code")
	require.Contains(t, text, "model-write")
	require.NotContains(t, text, "model-hidden")
	require.Contains(t, text, "价格")
	require.Contains(t, text, "渠道状态")
}

func TestRecommendationTextFiltersByScenario(t *testing.T) {
	text := recommendationText(recommendationTestConfig(), "代码")
	require.Contains(t, text, "model-code")
	require.NotContains(t, text, "model-write")
	require.NotContains(t, text, "model-hidden")

	noMatch := recommendationText(recommendationTestConfig(), "视频")
	require.Contains(t, noMatch, "没有找到匹配的推荐")
	require.NotContains(t, noMatch, "model-code")
}

func TestRecommendationTextDisabledOrEmpty(t *testing.T) {
	cfg := recommendationTestConfig()
	cfg.Enabled = false
	disabled := recommendationText(cfg, "")
	require.Contains(t, disabled, "尚未开启")

	cfg.Enabled = true
	cfg.Items = nil
	empty := recommendationText(cfg, "")
	require.Contains(t, empty, "暂未配置可推荐的模型")
}

func TestRecommendationTextNeverLeaksDisabledNotes(t *testing.T) {
	cfg := recommendationTestConfig()
	cfg.Items[2].Note = "secret internal note"
	text := recommendationText(cfg, "")
	require.NotContains(t, text, "secret internal note")
}

func TestRecommendationArgumentsPreserveTopicsAndValidatePages(t *testing.T) {
	for _, tc := range []struct {
		input, query string
		page         int
	}{
		{"", "", 1}, {"代码", "代码", 1}, {"2", "", 2}, {"代码 2", "代码", 2},
		{"代码 便宜 3", "代码 便宜", 3}, {"gpt-4o", "gpt-4o", 1}, {"  代码   2  ", "代码", 2},
	} {
		query, page, ok := recommendationArguments(tc.input)
		require.True(t, ok, tc.input)
		require.Equal(t, tc.query, query, tc.input)
		require.Equal(t, tc.page, page, tc.input)
	}
	for _, arg := range []string{"0", "-1", "01", "+1", "1.5", "代码 0", "代码 -1", "代码 1.5", strings.Repeat("9", 100), strings.Repeat("长", 101)} {
		_, _, ok := recommendationArguments(arg)
		require.False(t, ok, arg)
		s, replies := helpTestSender(t)
		err := s.sendRecommendations(context.Background(), DefaultConfig(), Job{GroupID: "group", MessageID: "invalid", CreatedAt: time.Now()}, arg)
		require.NoError(t, err, "invalid page input must be rejected without a config query")
		require.Len(t, *replies, 1)
		require.Contains(t, (*replies)[0].text(), recommendationUsage)
	}
}

func TestRecommendationDeliveryPreservesWholeItemsAcrossPages(t *testing.T) {
	cfg := RecommendationConfig{Enabled: true, Intro: strings.Repeat("`", 300), Items: []RecommendationItem{}}
	for i := 0; i < maxRecommendationItems; i++ {
		scenario := strings.Repeat("`", 36) + "代码"
		if i >= 24 {
			scenario = strings.Repeat("`", 36) + "写作"
		}
		cfg.Items = append(cfg.Items, RecommendationItem{ID: fmt.Sprintf("item_%d", i), Scenario: scenario,
			Model: fmt.Sprintf("model-%02d", i) + strings.Repeat("`", 192), Note: strings.Repeat("`", 198) + fmt.Sprintf("%02d", i), Enabled: i != 29})
	}
	require.NoError(t, validateRecommendationConfig(cfg))
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	for _, tc := range []struct{ query, member string }{{"", strings.Repeat("m", 128)}, {"代码", strings.Repeat("m", 128)}, {"代码", strings.Repeat(`"`, 128)}} {
		t.Run(tc.query+tc.member[:1], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			var replies []qqTestReply
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					_, _ = w.Write([]byte(`{"access_token":"test-only","expires_in":7200}`))
					return
				}
				require.Equal(t, "/v2/groups/group/messages", r.URL.Path)
				replies = append(replies, readQQTestReply(t, r))
				_, _ = w.Write([]byte(`{}`))
			}))
			t.Cleanup(server.Close)
			s := New(db, nil, false, nil)
			s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
			arg := tc.query
			var delivered []string
			pages := 0
			for {
				pages++
				require.LessOrEqual(t, pages, maxRecommendationItems, "navigation must terminate")
				mock.ExpectQuery("SELECT value FROM settings").WithArgs(recommendationConfigKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(raw)))
				j := Job{EventType: groupMessageCreate, GroupID: "group", MemberID: tc.member, MessageID: fmt.Sprintf("query-%d", pages), CreatedAt: time.Now()}
				if pages%2 == 0 {
					j.EventType = groupAtMessageCreate
				}
				replies = nil
				require.NoError(t, s.sendRecommendations(context.Background(), DefaultConfig(), j, arg))
				require.NotEmpty(t, replies)
				require.LessOrEqual(t, len(replies), 5)
				for i, reply := range replies {
					require.Equal(t, i+1, reply.Sequence)
					require.LessOrEqual(t, utf8.RuneCountInString(reply.text()), 1800)
					require.NotContains(t, reply.text(), "…")
					delivered = append(delivered, reply.text())
				}
				next := ""
				last := replies[len(replies)-1]
				if last.Keyboard != nil {
					for _, row := range last.Keyboard.Content.Rows {
						for _, button := range row.Buttons {
							if button.RenderData.Label == "下一页" {
								next = button.Action.Data
							}
						}
					}
				}
				if next == "" {
					break
				}
				want := "推荐 "
				if tc.query != "" {
					want += tc.query + " "
				}
				require.Equal(t, want+fmt.Sprint(pages+1), next)
				require.Contains(t, last.text(), replyPlainLabel(next))
				arg = strings.TrimPrefix(next, "推荐 ")
			}
			require.Greater(t, pages, 1, "fixture must exceed five QQ messages")
			all := strings.Join(delivered, "\n")
			for _, item := range cfg.Items {
				expected := item.Enabled && (tc.query == "" || recommendationMatches(item, tc.query))
				if !expected {
					require.NotContains(t, all, replyPlainLabel(item.Model))
					continue
				}
				block := renderItem(replyPlainLabel(item.Scenario), replyPlainLabel(item.Model)) + "\n　　" + replyPlainLabel(item.Note)
				matches := 0
				for _, text := range delivered {
					if strings.Contains(text, block) {
						matches++
					}
				}
				require.Equal(t, 1, matches, "each full item must appear in exactly one message: %s", item.ID)
			}
			require.Contains(t, all, replyPlainLabel(cfg.Intro))
			require.Contains(t, all, "价格与可用性")
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestRecommendationPageOutOfRangeDoesNotSendItems(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	raw, err := json.Marshal(recommendationTestConfig())
	require.NoError(t, err)
	mock.ExpectQuery("SELECT value FROM settings").WithArgs(recommendationConfigKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(raw)))
	mock.ExpectExec("INSERT INTO qq_bot_message_references").WillReturnResult(sqlmock.NewResult(0, 1))
	s, replies := helpTestSender(t)
	s.db = db
	require.NoError(t, s.sendRecommendations(context.Background(), DefaultConfig(), Job{GroupID: "group", MessageID: "query", CreatedAt: time.Now()}, "代码 99"))
	require.Len(t, *replies, 1)
	require.Contains(t, (*replies)[0].text(), "共 1 页")
	require.Contains(t, (*replies)[0].text(), "推荐 代码 页码")
	require.NotContains(t, (*replies)[0].text(), "model-code")
	require.NoError(t, mock.ExpectationsWereMet())
}
