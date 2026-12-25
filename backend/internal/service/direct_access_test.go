//go:build unit

package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type directAccessStub struct {
	DirectAccessRepository
	state  DirectAccessState
	ips    []string
	reason string
}

func (r *directAccessStub) State(context.Context, int64) (*DirectAccessState, error) {
	return &r.state, nil
}
func (r *directAccessStub) Submit(_ context.Context, _ int64, ips []string, reason string) error {
	r.ips, r.reason = ips, reason
	return nil
}
func (r *directAccessStub) SaveConfig(_ context.Context, cfg DirectAccessConfig) error {
	r.state.Config = cfg
	return nil
}

func TestDirectAccessInput(t *testing.T) {
	stub := &directAccessStub{}
	service := NewDirectAccessService(stub)
	for _, ip := range []string{"::1", "::ffff:1.1.1.1", "1.2.3.4:80", "1.2.3.4/32", "01.1.1.1", "127.0.0.1", "0.0.0.1", "100.64.0.3", "10.1.0.1", "169.254.1.1", "172.18.0.1", "192.168.1.1", "192.0.2.15", "198.18.1.1", "198.51.100.10", "203.0.113.1", "224.0.0.1", "240.5.6.7", "255.255.255.255", "*", "example.com"} {
		require.False(t, IsDirectAccessIP(ip), ip)
	}
	for _, ips := range [][]string{nil, {"1.1.1.1", " 1.1.1.1 "}, {"192.168.0.1"}, {"1.1.1.1", ""}, make([]string, 21)} {
		require.Error(t, service.Submit(t.Context(), 1, ips, "stream"))
	}
	require.Error(t, service.Submit(t.Context(), 1, []string{"1.1.1.1"}, "  "))
	require.Error(t, service.Submit(t.Context(), 1, []string{"1.1.1.1"}, strings.Repeat("字", 201)))
	require.NoError(t, service.Submit(t.Context(), 1, []string{"8.8.8.8", " 1.1.1.1 "}, " stream "))
	require.Equal(t, []string{"1.1.1.1", "8.8.8.8"}, stub.ips)
	require.Equal(t, "stream", stub.reason)
}

func TestDirectAccessConfigurationAndScope(t *testing.T) {
	stub := &directAccessStub{}
	s := NewDirectAccessService(stub)
	for _, url := range []string{"", "http://direct.example.com", "https://direct.example.com:443", "https://user@direct.example.com", "https://direct.example.com/path", "https://direct.example.com?key=test", "https://direct.example.com#", "https://127.0.0.1", "https://*.example.com", "https://-a.example.com", "https://a..com", "https://internal"} {
		_, err := s.SaveConfig(t.Context(), DirectAccessConfig{Endpoint: url, Enabled: true, MaxIPs: 5})
		require.Equal(t, "INVALID_DIRECT_ACCESS_ENDPOINT", infraerrors.Reason(err), url)
	}
	_, err := s.SaveConfig(t.Context(), DirectAccessConfig{MaxIPs: 21})
	require.Equal(t, "INVALID_DIRECT_ACCESS_LIMIT", infraerrors.Reason(err))
	_, err = s.SaveConfig(t.Context(), DirectAccessConfig{MaxIPs: 2, Instructions: strings.Repeat("a", 2001)})
	require.Equal(t, "INVALID_DIRECT_ACCESS_INSTRUCTIONS", infraerrors.Reason(err))
	cfg, err := s.SaveConfig(t.Context(), DirectAccessConfig{Enabled: true, Endpoint: " HTTPS://Direct.example.com/ ", MaxIPs: 5})
	require.NoError(t, err)
	require.Equal(t, "https://direct.example.com", cfg.Endpoint)
	for _, action := range []string{"reject", "revoke", "withdraw"} {
		require.Error(t, s.Review(t.Context(), 1, 2, action, "  "))
	}
	ctx := adminaccess.WithPrincipal(t.Context(), &adminaccess.Principal{KeyID: "restricted"})
	_, err = s.Config(ctx)
	require.ErrorIs(t, err, errDirectAdmin)
	_, err = s.SaveConfig(ctx, *cfg)
	require.ErrorIs(t, err, errDirectAdmin)
	_, _, err = s.List(ctx, DirectAccessFilter{})
	require.ErrorIs(t, err, errDirectAdmin)
	require.ErrorIs(t, s.Review(ctx, 1, 2, "approve", ""), errDirectAdmin)
}

func TestDirectAccessStateExposure(t *testing.T) {
	reviewer := int64(9)
	req := &DirectAccessRequest{ID: 7, UserID: 10, Status: "pending", IPs: []string{"1.1.1.1"}, ReviewerID: &reviewer, SharedIPCounts: map[string]int{"1.1.1.1": 2}}
	stub := &directAccessStub{state: DirectAccessState{Config: DirectAccessConfig{Enabled: true, Endpoint: "https://direct.example.com"}, Latest: req}}
	s := NewDirectAccessService(stub)
	check := func(visible bool) {
		t.Helper()
		state, err := s.State(t.Context(), 10)
		require.NoError(t, err)
		data, err := json.Marshal(state)
		require.NoError(t, err)
		require.Equal(t, visible, strings.Contains(string(data), "direct.example.com"))
		require.Equal(t, visible, state.Active != nil)
		require.NotContains(t, string(data), "shared_ip_counts")
		if state.Latest != nil {
			require.Nil(t, state.Latest.ReviewerID)
		}
	}
	check(false)
	stub.state.Active = req
	check(false)
	req.Status = "approved"
	check(true)
	stub.state.Latest = &DirectAccessRequest{UserID: 10, Status: "rejected"}
	check(true)
	stub.state.Config.Enabled = false
	check(false)
	stub.state.Config.Enabled = true
	req.UserID = 11
	check(false)
	req.UserID = 10
	req.Status = "revoked"
	check(false)
}
