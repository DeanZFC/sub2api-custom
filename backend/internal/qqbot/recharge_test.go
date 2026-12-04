package qqbot

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestParseRechargeAmount(t *testing.T) {
	for _, tc := range []struct {
		text string
		want float64
		ok   bool
	}{
		{"50", 50, true},
		{"0.01", 0.01, true},
		{"50.5", 50.5, true},
		{"0", 0, false},
		{"-1", 0, false},
		{"abc", 0, false},
		{"NaN", 0, false},
		{"Inf", 0, false},
		{"1e308", 0, false},
		{"90071992547410", 0, false},
		{" 50 ", 0, false},
	} {
		got, ok := parseRechargeAmount(tc.text)
		require.Equal(t, tc.ok, ok, tc.text)
		require.Equal(t, tc.want, got, tc.text)
	}
}

func TestRechargeArgumentsAndMethodMatch(t *testing.T) {
	amount, method := rechargeArguments("50 支付宝")
	require.Equal(t, "50", amount)
	require.Equal(t, "支付宝", method)
	amount, method = rechargeArguments("50")
	require.Equal(t, "50", amount)
	require.Empty(t, method)

	methods := []RechargeMethod{{Type: "alipay", Name: "支付宝"}, {Type: "usdt", Name: "USDT"}}
	got, ok := matchRechargeMethod(methods, "支付宝")
	require.True(t, ok)
	require.Equal(t, "alipay", got.Type)
	got, ok = matchRechargeMethod(methods, "usdt")
	require.True(t, ok)
	require.Equal(t, "USDT", got.Name)
	_, ok = matchRechargeMethod(methods, "")
	require.False(t, ok, "multiple methods require an explicit choice")
	_, ok = matchRechargeMethod(methods, "银行卡")
	require.False(t, ok)
	got, ok = matchRechargeMethod(methods[:1], "")
	require.True(t, ok, "a single configured method is the default")
	require.Equal(t, "alipay", got.Type)
}

func TestRechargeTextsKeepLinkPrivateWording(t *testing.T) {
	options := rechargeOptionsText(RechargeOptions{
		Enabled: true, MinAmount: 1, MaxAmount: 500,
		Methods: []RechargeMethod{{Type: "alipay", Name: "支付宝"}, {Type: "usdt", Name: "USDT"}},
	})
	require.Contains(t, options, "1.00 – 500.00")
	require.Contains(t, options, "支付宝 / USDT")
	require.Contains(t, options, "支付链接会私发")

	link := rechargeLinkText(RechargeLink{
		OrderID: 42, PayAmount: 50, Currency: "CNY",
		URL: "https://pay.example/order/42", ExpiresAt: time.Now().Add(time.Hour),
	}, RechargeMethod{Type: "alipay", Name: "支付宝"})
	require.Contains(t, link, "#42")
	require.Contains(t, link, "CNY 50.00")
	require.Contains(t, link, "https://pay.example/order/42")
	require.Contains(t, link, "请勿转发")
	require.Contains(t, link, "无需登录网站")
}

type stubRecharge struct {
	options RechargeOptions
	link    RechargeLink
	userID  int64
	method  string
}

func (s *stubRecharge) RechargeOptions(context.Context) (RechargeOptions, error) {
	return s.options, nil
}

func (s *stubRecharge) CreateRechargeLink(_ context.Context, userID int64, _ float64, method string) (RechargeLink, error) {
	s.userID = userID
	s.method = method
	return s.link, nil
}

func TestRechargeCommandSendsLinkPrivatelyOnly(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectQuery("SELECT b.user_id FROM qq_bot_bindings").WithArgs("app", "member").
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(7))
	mock.ExpectExec("INSERT INTO qq_bot_message_references").WithArgs("app", "group", "sent", "", sqlmock.AnyArg(), false, false, "", "").WillReturnResult(sqlmock.NewResult(0, 1))

	var groupText string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			_, _ = w.Write([]byte(`{"access_token":"test-only","expires_in":7200}`))
		case r.URL.Path == "/v2/users/member/messages":
			reply := readQQTestReply(t, r)
			require.Contains(t, reply.Markdown.Content, "https://pay.example/order/42")
			_, _ = w.Write([]byte(`{"id":"private"}`))
		case r.URL.Path == "/v2/groups/group/messages":
			groupText = readQQTestReply(t, r).Markdown.Content
			_, _ = w.Write([]byte(`{"id":"sent"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	s := New(db, nil, false, nil)
	s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
	stub := &stubRecharge{
		options: RechargeOptions{Enabled: true, MinAmount: 1, MaxAmount: 500, Methods: []RechargeMethod{{Type: "alipay", Name: "支付宝"}}},
		link:    RechargeLink{OrderID: 42, PayAmount: 50, Currency: "CNY", URL: "https://pay.example/order/42", ExpiresAt: time.Now().Add(time.Hour)},
	}
	s.SetRechargeProvider(stub)
	c := DefaultConfig()
	c.AppID, c.Enabled = "app", true
	j := Job{EventType: groupMessageCreate, GroupID: "group", MemberID: "member", MessageID: "msg", CreatedAt: time.Now()}
	require.NoError(t, s.message(context.Background(), c, &j, Event{Content: "充值 50 支付宝"}))
	require.Equal(t, int64(7), stub.userID)
	require.Equal(t, "alipay", stub.method)
	require.Contains(t, groupText, "已私发")
	require.NotContains(t, groupText, "https://pay.example/order/42", "payment links never reach the group")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRechargeCommandUnboundStaysInGroup(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectQuery("SELECT b.user_id FROM qq_bot_bindings").WithArgs("app", "member").
		WillReturnError(sql.ErrNoRows)
	mock.ExpectExec("INSERT INTO qq_bot_message_references").WithArgs("app", "group", "sent", "", sqlmock.AnyArg(), false, false, "", "").WillReturnResult(sqlmock.NewResult(0, 1))

	var groupText string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"test-only","expires_in":7200}`))
		case "/v2/groups/group/messages":
			groupText = readQQTestReply(t, r).Markdown.Content
			_, _ = w.Write([]byte(`{"id":"sent"}`))
		default:
			t.Errorf("unbound recharge must not call %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	s := New(db, nil, false, nil)
	s.qqURL, s.tokenURL = server.URL, server.URL+"/token"
	s.SetRechargeProvider(&stubRecharge{options: RechargeOptions{Enabled: true, MinAmount: 1, MaxAmount: 500, Methods: []RechargeMethod{{Type: "alipay", Name: "支付宝"}}}})
	c := DefaultConfig()
	c.AppID, c.Enabled = "app", true
	j := Job{EventType: groupMessageCreate, GroupID: "group", MemberID: "member", MessageID: "msg", CreatedAt: time.Now()}
	require.NoError(t, s.message(context.Background(), c, &j, Event{Content: "充值 50 支付宝"}))
	require.Contains(t, groupText, bindFirst)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRechargeCommandAllowsUnlimitedMaximum(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectQuery("SELECT b.user_id FROM qq_bot_bindings").WithArgs("app", "member").
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(7))
	s := New(db, nil, false, nil)
	s.SetRechargeProvider(&stubRecharge{
		options: RechargeOptions{Enabled: true, MinAmount: 1, MaxAmount: 0, Methods: []RechargeMethod{{Type: "stripe", Name: "Stripe", Currency: "USD"}}},
		link:    RechargeLink{OrderID: 42, PayAmount: 50, Currency: "USD", URL: "https://site.example/payment/qq#token=test"},
	})
	c := DefaultConfig()
	c.AppID = "app"
	text, private, err := s.rechargeCommand(context.Background(), c, Job{MemberID: "member"}, "50 Stripe")
	require.NoError(t, err)
	require.True(t, private)
	require.Contains(t, text, "USD 50.00")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRechargeOptionsDescribeUnlimitedAndMethodCurrencies(t *testing.T) {
	text := rechargeOptionsText(RechargeOptions{MinAmount: 1, Methods: []RechargeMethod{
		{Type: "stripe", Name: "Stripe", Currency: "USD"},
		{Type: "USDT-BSC-7", Name: "USDT-BSC-7", Currency: "CNY"},
	}})
	require.Contains(t, text, "无上限")
	require.Contains(t, text, "Stripe（USD）")
	require.Contains(t, text, "USDT-BSC-7（CNY）")
	require.NotContains(t, text, "¥")
}
