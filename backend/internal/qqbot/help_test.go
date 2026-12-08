package qqbot

import (
	"context"
	"encoding/json"
	"errors"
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

func enabledHelpTestConfig() helpConfig {
	c := DefaultConfig()
	c.Enabled, c.ImageEnabled, c.TransferEnabled, c.InviteEnabled = true, true, true, true
	c.InviteReward = .1
	c.AllowedGroups = []string{"group"}
	return helpConfig{
		Config:          c,
		checkin:         CheckinConfig{Enabled: true, Growth: GrowthConfig{BindingChances: 1}},
		lottery:         LotteryConfig{Enabled: true},
		recommendations: RecommendationConfig{Enabled: true, Items: []RecommendationItem{{Enabled: true}}},
		rechargeEnabled: true,
		petAdopted:      true,
	}
}

func expectHelpConfig(t *testing.T, mock sqlmock.Sqlmock, h helpConfig) {
	t.Helper()
	for _, setting := range []struct {
		key   string
		value any
	}{{checkinConfigKey, h.checkin}, {lotteryConfigKey, h.lottery}, {recommendationConfigKey, h.recommendations}} {
		raw, err := json.Marshal(setting.value)
		require.NoError(t, err)
		mock.ExpectQuery("SELECT value FROM settings").WithArgs(setting.key).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(raw)))
	}
	if h.Enabled && h.allows("group") {
		mock.ExpectQuery("SELECT EXISTS.*qq_bot_group_pets").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(h.petAdopted))
	}
}

func helpTestDatabase(t *testing.T, s *Service) sqlmock.Sqlmock {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	s.db = db
	t.Cleanup(func() {
		require.NoError(t, mock.ExpectationsWereMet())
		_ = db.Close()
	})
	return mock
}

type helpRechargeProvider struct{ options RechargeOptions }

func (p helpRechargeProvider) RechargeOptions(context.Context) (RechargeOptions, error) {
	return p.options, nil
}
func (helpRechargeProvider) CreateRechargeLink(context.Context, int64, float64, string) (RechargeLink, error) {
	panic("help must never create a payment order")
}

func helpTestSender(t *testing.T) (*Service, *[]qqTestReply) {
	t.Helper()
	var replies []qqTestReply
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			_, _ = w.Write([]byte(`{"access_token":"test-only","expires_in":7200}`))
		case r.URL.Path == "/v2/groups/group/messages":
			replies = append(replies, readQQTestReply(t, r))
			_, _ = w.Write([]byte(`{"id":"sent"}`))
		case strings.HasPrefix(r.URL.Path, "/v2/users/"):
			// Private replies succeed for friend relationships. Keep them out of
			// replies so existing group-message assertions stay focused.
			_, _ = w.Write([]byte(`{"id":"private"}`))
		default:
			t.Errorf("help unexpectedly called %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	s := New(nil, nil, false, nil)
	s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
	return s, &replies
}

func TestHelpListsAllCommandsInOneMessage(t *testing.T) {
	for count := 0; count <= maxCustomCommands; count++ {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			s, replies := helpTestSender(t)
			h := enabledHelpTestConfig()
			c := h.Config
			mock := helpTestDatabase(t, s)
			expectHelpConfig(t, mock, h)
			mock.ExpectExec("INSERT INTO qq_bot_message_references").WillReturnResult(sqlmock.NewResult(0, 1))
			s.recharge = helpRechargeProvider{RechargeOptions{Enabled: true, Methods: []RechargeMethod{{Type: "alipay"}}}}
			want := []string{}
			for _, item := range commandRegistry() {
				usage := item.command
				if item.usage != "" {
					usage = item.usage
				}
				want = append(want, usage)
			}
			for i := 0; i < count; i++ {
				name := "/" + strings.Repeat("长", 30) + fmt.Sprintf("%02d", i)
				c.CustomCommands = append(c.CustomCommands, CustomCommand{Command: name, Reply: "reply", Enabled: true})
				want = append(want, strings.TrimPrefix(name, "/"))
			}
			c.CustomCommands = append(c.CustomCommands, CustomCommand{Command: "/disabled"}, CustomCommand{Command: "/我的余额", Enabled: true}, CustomCommand{Command: "/我的", Enabled: true}, CustomCommand{Command: "/举报垃圾信息", Enabled: true})
			h.Config = c
			j := Job{EventType: groupMessageCreate, GroupID: "group", MemberID: strings.Repeat("m", 128), MessageID: "help", CreatedAt: time.Now()}
			require.NoError(t, s.message(context.Background(), c, &j, Event{Content: "/帮助"}))
			require.Len(t, *replies, 1, "all commands must fit one message without truncation")
			reply := (*replies)[0]
			require.Equal(t, 1, reply.Sequence)
			require.Equal(t, j.MessageID, reply.MsgID)
			require.Empty(t, reply.EventID)
			require.Contains(t, reply.text(), j.MemberID)
			displayed := map[string]int{}
			for _, line := range strings.Split(reply.text(), "\n") {
				line = strings.TrimSpace(line)
				if !strings.HasPrefix(line, "**") {
					continue
				}
				command, description, ok := strings.Cut(strings.TrimPrefix(line, "**"), "**　")
				require.True(t, ok, "help entries must pair a bold command with a description: %q", line)
				require.NotEmpty(t, description, "help entries must include a description: %q", line)
				displayed[command]++
				require.NotContains(t, line, " · ", "help entries must use one command per line")
				require.False(t, strings.HasPrefix(command, "/"), "help displays commands directly")
			}
			for _, usage := range want {
				require.Equal(t, 1, displayed[usage], usage)
			}
			for _, item := range commandRegistry() {
				usage := item.command
				if item.usage != "" {
					usage = item.usage
				}
				require.Contains(t, reply.text(), "**"+usage+"**　"+item.description)
			}
			for i := 0; i < count; i++ {
				name := "/" + strings.Repeat("长", 30) + fmt.Sprintf("%02d", i)
				require.Contains(t, reply.text(), "**"+replyPlainLabel(strings.TrimPrefix(name, "/"))+"**　自定义回复")
			}
			for _, absent := range []string{"disabled", "福利", "兑换", "翻页", "下一页", "上一页", "更多服务", "第 1/", "举报垃圾信息", "我的优惠券"} {
				require.NotContains(t, reply.text(), absent)
			}
			for _, section := range []string{"查询", "账户", "活动", "工具"} {
				require.Contains(t, reply.text(), "\n▍"+section+"\n")
			}
			require.Equal(t, count > 0, strings.Contains(reply.text(), "▍自定义指令"))
			require.Contains(t, reply.text(), "**抽奖 [次数]**　")
			require.NotContains(t, reply.text(), `\[次数\]`)
			require.Contains(t, reply.text(), helpText(h, j.GroupID), "QQ and the admin preview must use the same complete help text")
			require.Contains(t, reply.text(), "聊天请 @机器人 + 问题。", "the final line must not be truncated")
			require.LessOrEqual(t, utf8.RuneCountInString(reply.text()), 1800)
			require.NotNil(t, reply.Keyboard)
			require.Len(t, reply.Keyboard.Content.Rows, 4)
			var buttons []string
			ids := map[string]bool{}
			for _, row := range reply.Keyboard.Content.Rows {
				require.Len(t, row.Buttons, 2)
				for _, button := range row.Buttons {
					require.False(t, ids[button.ID])
					ids[button.ID] = true
					require.Equal(t, button.RenderData.Label, button.RenderData.VisitedLabel)
					require.Equal(t, 2, button.Action.Type)
					require.Equal(t, 2, button.Action.Permission.Type)
					buttons = append(buttons, button.Action.Data)
				}
			}
			wantButtons := []string{}
			for _, item := range commandRegistry() {
				if len(wantButtons) == helpQuickActions {
					break
				}
				wantButtons = append(wantButtons, item.command)
			}
			require.Equal(t, wantButtons, buttons)
		})
	}
}

func TestHelpRejectsArgumentsAndPageCallbacks(t *testing.T) {
	s, replies := helpTestSender(t)
	c := DefaultConfig()
	c.CustomCommands = []CustomCommand{{Command: "/disabled", Enabled: false}, {Command: "/hello", Enabled: true, Reply: "hello"}, {Command: "/a", Enabled: true}, {Command: "/b", Enabled: true}, {Command: "/c", Enabled: true}}
	for _, arg := range []string{"0", "-1", "abc", "9999999999999999999999999", "1", "2"} {
		j := Job{GroupID: "group", MessageID: "invalid", CreatedAt: time.Now()}
		require.NoError(t, s.sendHelp(context.Background(), c, j, arg))
		require.Nil(t, (*replies)[len(*replies)-1].Keyboard)
		require.Equal(t, "用法：帮助 [指令名或全部]", (*replies)[len(*replies)-1].text())
	}
	for _, action := range []string{"", "checkin\n/抽奖", "bind", "redeem", "image", "transfer", "report_spam", "custom:/举报垃圾信息", "custom:/disabled", "custom:/签到", "page:0", "page:01", "page:1", "page:2", "page:4", "prices", "channels", "growth_claim", "/转账 1 someone@example.com"} {
		_, ok := helpActionCommand(c, action)
		require.False(t, ok, action)
	}
	cmd, ok := helpActionCommand(c, "custom:/hello")
	require.True(t, ok)
	require.Equal(t, "hello", cmd)
	for action, want := range map[string]string{"checkin": "签到", "balance": "我的余额", "growth": "成长任务", "rankings": "今日排行榜"} {
		cmd, ok := helpActionCommand(c, action)
		require.True(t, ok, "only current actions are allowed")
		require.Equal(t, want, cmd)
	}
}

func TestInteractionReplyUsesEventIDAndClickingMember(t *testing.T) {
	s, replies := helpTestSender(t)
	j := Job{EventType: interactionCreate, GroupID: "group", MemberID: "clicker", MessageID: "outer-event-id", CreatedAt: time.Now()}
	require.NoError(t, s.message(context.Background(), DefaultConfig(), &j, Event{Content: "/帮助"}))
	require.Len(t, *replies, 1)
	for i, reply := range *replies {
		require.Equal(t, "outer-event-id", reply.EventID)
		require.Empty(t, reply.MsgID)
		require.Equal(t, i+1, reply.Sequence)
		require.Contains(t, reply.text(), `<qqbot-at-user id="clicker" />`)
		require.NotNil(t, reply.Keyboard)
		// Prefill buttons never contain an auto-send option or example arguments.
		raw, err := json.Marshal(reply.Keyboard)
		require.NoError(t, err)
		require.NotContains(t, string(raw), `"enter":true`)
		require.NotContains(t, string(raw), "邮箱或绑定码")
	}
}

func TestHelpStopsAfterSendFailure(t *testing.T) {
	var sequences []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"test-only","expires_in":7200}`))
		case "/v2/groups/group/messages":
			reply := readQQTestReply(t, r)
			sequences = append(sequences, reply.Sequence)
			if reply.Sequence == 1 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = w.Write([]byte(`{"id":"sent"}`))
		default:
			t.Errorf("help unexpectedly called %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	s := New(nil, nil, false, nil)
	s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
	c := DefaultConfig()
	for i := 0; i < 4; i++ {
		c.CustomCommands = append(c.CustomCommands, CustomCommand{Command: fmt.Sprintf("/custom%d", i), Enabled: true})
	}
	j := Job{GroupID: "group", MessageID: "help", CreatedAt: time.Now()}
	require.Error(t, s.sendHelp(context.Background(), c, j, ""))
	require.Equal(t, []int{1}, sequences, "a failed menu send must be returned to the caller")
}

func TestHelpDetailsUseCurrentCommandsWithoutExecutingActions(t *testing.T) {
	s, replies := helpTestSender(t)
	h := enabledHelpTestConfig()
	c := h.Config
	mock := helpTestDatabase(t, s)
	c.CustomCommands = []CustomCommand{{Command: "/指南", Reply: "guide", Enabled: true}}
	for _, test := range []struct{ input, want string }{
		{"帮助 抽奖", "抽奖 5"}, {"帮助 /余额", "我的余额"},
		{"帮助 价格", "价格 模型名"}, {"帮助 渠道状态", "渠道状态 OpenAI"}, {"帮助 生图", "生图 --gif"},
		{"帮助 转账", "邮件确认"}, {"帮助 指南", "自定义回复"},
		{"帮助 成长任务", "成长任务 [页码]"},
	} {
		expectHelpConfig(t, mock, h)
		mock.ExpectExec("INSERT INTO qq_bot_message_references").WillReturnResult(sqlmock.NewResult(0, 1))
		j := Job{EventType: groupAtMessageCreate, GroupID: "group", MemberID: "member", MessageID: test.input, CreatedAt: time.Now()}
		require.NoError(t, s.message(context.Background(), c, &j, Event{Content: test.input}))
		reply := (*replies)[len(*replies)-1]
		require.Contains(t, reply.text(), test.want)
		if test.input == "帮助 价格" || test.input == "帮助 渠道状态" {
			require.NotContains(t, reply.text(), "页")
		}
		require.NotNil(t, reply.Keyboard)
		for _, row := range reply.Keyboard.Content.Rows {
			for _, button := range row.Buttons {
				require.Equal(t, 2, button.Action.Type)
				require.NotContains(t, button.Action.Data, "抽奖 5")
				require.NotContains(t, button.Action.Data, "收款人邮箱")
			}
		}
	}
}

func TestHelpHidesDisabledActions(t *testing.T) {
	c := helpConfig{Config: DefaultConfig()}
	c.GroupPolicies = []GroupPolicy{{GroupID: "group", DisableActivities: true}}
	text, keyboard := helpResponse(c, "group", "")
	for _, hidden := range []string{"签到", "抽奖", "成长任务", "邀请", "生图", "转账", "**推荐", "**充值", "▍工具"} {
		require.NotContains(t, text, hidden)
	}
	require.NotContains(t, text, "已停用")
	for _, retained := range []string{"我的余额", "我的奖励", "我的订单", "今日排行榜", "绑定", "教程", "报错"} {
		require.Contains(t, text, retained)
	}
	require.NotContains(t, text, "帮助 全部")
	for _, row := range keyboard.Content.Rows {
		for _, button := range row.Buttons {
			require.NotEqual(t, "签到", button.Action.Data)
			require.NotEqual(t, "抽奖", button.Action.Data)
			require.NotEqual(t, "转账", button.Action.Data)
		}
	}
	all, _ := helpResponse(c, "group", "全部")
	require.Equal(t, text, all, "全部 must not reveal disabled commands")
}

func TestHelpFeatureSwitchesFilterMenusAndDetails(t *testing.T) {
	for _, tc := range []struct {
		name     string
		disable  func(*helpConfig)
		commands []string
	}{
		{"checkin", func(c *helpConfig) { c.checkin.Enabled = false }, []string{"签到"}},
		{"invite", func(c *helpConfig) { c.InviteEnabled = false }, []string{"邀请奖励", "邀请活动", "我的邀请"}},
		{"invite without rewards", func(c *helpConfig) { c.InviteReward = 0 }, []string{"邀请奖励", "我的邀请"}},
		{"invite zero limit", func(c *helpConfig) { c.InviteDailyLimit = 0 }, []string{"邀请奖励", "我的邀请"}},
		{"lottery", func(c *helpConfig) { c.lottery.Enabled = false }, []string{"抽奖", "抽奖次数", "我的抽奖", "抽奖活动"}},
		{"growth", func(c *helpConfig) { c.checkin.Growth = GrowthConfig{} }, []string{"成长任务"}},
		{"image", func(c *helpConfig) { c.ImageEnabled = false }, []string{"生图"}},
		{"image zero quota", func(c *helpConfig) { c.DailyImageLimit = 0 }, []string{"生图"}},
		{"transfer", func(c *helpConfig) { c.TransferEnabled = false }, []string{"转账"}},
		{"recommendations", func(c *helpConfig) { c.recommendations.Enabled = false }, []string{"推荐"}},
		{"no enabled recommendations", func(c *helpConfig) { c.recommendations.Items[0].Enabled = false }, []string{"推荐"}},
		{"recharge", func(c *helpConfig) { c.rechargeEnabled = false }, []string{"充值"}},
		{"group activities", func(c *helpConfig) { c.GroupPolicies = []GroupPolicy{{GroupID: "group", DisableActivities: true}} }, []string{"签到", "邀请奖励", "我的邀请", "抽奖", "抽奖次数", "抽奖活动", "成长任务"}},
		{"group images", func(c *helpConfig) { c.GroupPolicies = []GroupPolicy{{GroupID: "group", DisableImages: true}} }, []string{"生图"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := enabledHelpTestConfig()
			tc.disable(&c)
			for _, arg := range []string{"", "全部"} {
				text, keyboard := helpResponse(c, "group", arg)
				for _, command := range tc.commands {
					require.NotContains(t, text, "**"+command+"**")
					require.NotContains(t, text, "**"+command+" ")
					for _, row := range keyboard.Content.Rows {
						for _, button := range row.Buttons {
							require.NotEqual(t, command, button.Action.Data)
						}
					}
				}
				require.Contains(t, text, "**我的余额**")
				require.Contains(t, text, "**今日排行榜**")
			}
			for _, command := range tc.commands {
				text, keyboard := helpResponse(c, "group", "/"+command)
				require.Contains(t, text, "该功能未开启")
				require.NotContains(t, text, "▍用法")
				require.Len(t, keyboard.Content.Rows, 1)
				require.Len(t, keyboard.Content.Rows[0].Buttons, 1)
				require.Equal(t, "帮助", keyboard.Content.Rows[0].Buttons[0].Action.Data)
			}
		})
	}
}

func TestHelpPreservesIndependentGrowthAndCouponInvites(t *testing.T) {
	for _, growth := range []GrowthConfig{
		{BindingChances: 1},
		{Tasks: []GrowthTask{{Enabled: true, Reward: &GrowthReward{Type: "balance", Amount: .1}}}},
		{PeriodicTasks: []GrowthTask{{Enabled: true, Chances: 1}}},
	} {
		c := helpConfig{Config: DefaultConfig(), checkin: CheckinConfig{Growth: growth}}
		c.InviteEnabled, c.InviteCouponTemplateID, c.InviteCouponQuantity = true, 1, 1
		text := helpText(c, "group")
		require.Contains(t, text, "**成长任务 [页码]**")
		require.Contains(t, text, "**邀请奖励**")
		require.NotContains(t, text, "**签到**")
	}
	for _, task := range []GrowthTask{{Enabled: false, Chances: 1}, {Enabled: true}, {Enabled: true, Chances: 1, retiredLotteryRecharge: true}} {
		c := helpConfig{Config: DefaultConfig(), checkin: CheckinConfig{Growth: GrowthConfig{Tasks: []GrowthTask{task}, PeriodicTasks: []GrowthTask{task}}}}
		require.NotContains(t, helpText(c, "group"), "成长任务")
	}
}

func TestHelpRelatedButtonsExcludeDisabledCommands(t *testing.T) {
	c := helpConfig{Config: DefaultConfig()}
	_, keyboard := helpResponse(c, "group", "报错")
	for _, row := range keyboard.Content.Rows {
		for _, button := range row.Buttons {
			require.NotEqual(t, "帮助 推荐", button.Action.Data)
		}
	}
}

func TestHelpReloadsSavedSwitchesAndOverridesLegacyCheckin(t *testing.T) {
	s, replies := helpTestSender(t)
	mock := helpTestDatabase(t, s)
	c := DefaultConfig()
	c.CheckinReward = .5
	for _, enabled := range []bool{false, true, false} {
		h := helpConfig{Config: c, checkin: CheckinConfig{Enabled: enabled}, lottery: LotteryConfig{Enabled: enabled}, recommendations: RecommendationConfig{Enabled: enabled, Items: []RecommendationItem{{Enabled: true}}}}
		expectHelpConfig(t, mock, h)
		mock.ExpectExec("INSERT INTO qq_bot_message_references").WillReturnResult(sqlmock.NewResult(0, 1))
		require.NoError(t, s.sendHelp(context.Background(), c, Job{GroupID: "group", MessageID: "help", CreatedAt: time.Now()}, ""))
		text := (*replies)[len(*replies)-1].text()
		for _, command := range []string{"**签到**", "**抽奖 [次数]**", "**推荐 [场景] [页码]**"} {
			require.Equal(t, enabled, strings.Contains(text, command), command)
		}
	}
}

func TestHelpMissingSettingsUseLegacyCheckinOnly(t *testing.T) {
	s := New(nil, nil, false, nil)
	mock := helpTestDatabase(t, s)
	for _, key := range []string{checkinConfigKey, lotteryConfigKey, recommendationConfigKey} {
		mock.ExpectQuery("SELECT value FROM settings").WithArgs(key).WillReturnRows(sqlmock.NewRows([]string{"value"}))
	}
	c := DefaultConfig()
	c.CheckinReward = .1
	h, err := s.loadHelpConfig(context.Background(), c, "group")
	require.NoError(t, err)
	text := helpText(h, "group")
	require.Contains(t, text, "**签到**")
	require.NotContains(t, text, "抽奖")
	require.NotContains(t, text, "**推荐")
}

func TestHelpDoesNotAdvertiseFeaturesWhenSettingsCannotBeRead(t *testing.T) {
	s, replies := helpTestSender(t)
	mock := helpTestDatabase(t, s)
	mock.ExpectQuery("SELECT value FROM settings").WithArgs(checkinConfigKey).WillReturnError(errors.New("database unavailable"))
	err := s.sendHelp(context.Background(), DefaultConfig(), Job{GroupID: "group"}, "")
	require.ErrorContains(t, err, "读取帮助签到配置失败")
	require.Empty(t, *replies)
}

func TestHelpRechargeRequiresEnabledPaymentMethod(t *testing.T) {
	s := New(nil, nil, false, nil)
	for _, options := range []RechargeOptions{{}, {Enabled: true}, {Enabled: false, Methods: []RechargeMethod{{Type: "alipay"}}}, {Enabled: true, Methods: []RechargeMethod{{Type: "alipay"}}}} {
		s.recharge = helpRechargeProvider{options}
		h, err := s.loadHelpConfig(context.Background(), DefaultConfig(), "group")
		require.NoError(t, err)
		require.Equal(t, options.Enabled && len(options.Methods) > 0, strings.Contains(helpText(h, "group"), "**充值 金额"))
	}
}

func TestUnknownCommandSuggestionsRespectSavedSwitches(t *testing.T) {
	s, replies := helpTestSender(t)
	mock := helpTestDatabase(t, s)
	for _, enabled := range []bool{false, true} {
		expectHelpConfig(t, mock, helpConfig{checkin: CheckinConfig{Enabled: enabled}})
		mock.ExpectExec("INSERT INTO qq_bot_message_references").WillReturnResult(sqlmock.NewResult(0, 1))
		require.NoError(t, s.sendUnknownCommand(context.Background(), DefaultConfig(), Job{GroupID: "group", MessageID: "typo", CreatedAt: time.Now()}, "签倒"))
		reply := (*replies)[len(*replies)-1]
		if enabled {
			require.NotNil(t, reply.Keyboard)
			require.Equal(t, "帮助 签到", reply.Keyboard.Content.Rows[0].Buttons[0].Action.Data)
		} else {
			require.Nil(t, reply.Keyboard)
		}
	}
}

func TestUnknownCommandSuggestionsOnlyOpenHelpAndDropArguments(t *testing.T) {
	s, replies := helpTestSender(t)
	c := DefaultConfig()
	c.Enabled, c.TransferEnabled = true, true
	c.AllowedGroups = []string{"group"}
	j := Job{EventType: groupAtMessageCreate, GroupID: "group", MemberID: "member", MessageID: "typo", CreatedAt: time.Now()}
	require.NoError(t, s.message(context.Background(), c, &j, Event{Content: "/转帐 500 private@example.test"}))
	reply := (*replies)[0]
	require.NotNil(t, reply.Keyboard)
	require.Equal(t, "帮助 转账", reply.Keyboard.Content.Rows[0].Buttons[0].Action.Data)
	raw, err := json.Marshal(reply)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "private@example.test")
	require.NotContains(t, string(raw), "500")
	for _, name := range []string{"我的", "福利", "帮助我写代码", strings.Repeat("字", 1000)} {
		_, keyboard := helpResponse(helpConfig{Config: c}, "group", name)
		require.Nil(t, keyboard)
	}
}

func TestCompleteHelpPreservesLongEscapedCustomCommands(t *testing.T) {
	s, replies := helpTestSender(t)
	h := enabledHelpTestConfig()
	c := h.Config
	mock := helpTestDatabase(t, s)
	expectHelpConfig(t, mock, h)
	s.recharge = helpRechargeProvider{RechargeOptions{Enabled: true, Methods: []RechargeMethod{{Type: "alipay"}}}}
	for i := 0; i < maxCustomCommands; i++ {
		c.CustomCommands = append(c.CustomCommands, CustomCommand{Command: "/" + strings.Repeat("_", 30) + fmt.Sprintf("%02d", i), Reply: "reply", Enabled: true})
	}
	h.Config = c
	for range splitReply(helpText(h, "group"), 5) {
		mock.ExpectExec("INSERT INTO qq_bot_message_references").WillReturnResult(sqlmock.NewResult(0, 1))
	}
	j := Job{EventType: groupAtMessageCreate, GroupID: "group", MemberID: "member", MessageID: "all-help", CreatedAt: time.Now()}
	require.NoError(t, s.sendHelp(context.Background(), c, j, "全部"))
	require.Greater(t, len(*replies), 1)
	var delivered strings.Builder
	for i, reply := range *replies {
		require.Equal(t, i+1, reply.Sequence)
		require.LessOrEqual(t, utf8.RuneCountInString(reply.text()), 1800)
		delivered.WriteString(reply.text())
		if i < len(*replies)-1 {
			require.Nil(t, reply.Keyboard)
		}
	}
	require.Equal(t, helpText(h, "group"), delivered.String())
	require.NotNil(t, (*replies)[len(*replies)-1].Keyboard)
}
