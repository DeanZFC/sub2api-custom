package service

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

func TestAccountUsageService_SIWCLocalWindows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		account := siwcTransportTestAccount()
		account.Extra["codex_5h_used_percent"] = 65
		account.Extra["codex_7d_reset_at"] = time.Now().Add(time.Hour).Format(time.RFC3339)
		logs := &windowCostRepo{}
		svc := &AccountUsageService{
			accountRepo:  &stubOpenAIAccountRepo{accounts: []Account{*account}},
			usageLogRepo: logs,
			cache:        NewUsageCache(),
		}
		now := time.Now()
		passive, err := svc.GetPassiveUsage(t.Context(), account.ID)
		require.NoError(t, err)
		require.Equal(t, []time.Time{now.Add(-5 * time.Hour), now.Add(-7 * 24 * time.Hour)}, logs.starts)
		require.Equal(t, "passive", passive.Source)
		for _, w := range []*UsageProgress{passive.FiveHour, passive.SevenDay} {
			require.NotNil(t, w)
			require.True(t, w.UtilizationUnknown)
			require.Nil(t, w.ResetsAt)
			require.Equal(t, int64(1), w.WindowStats.Requests)
			require.Equal(t, int64(100), w.WindowStats.Tokens)
		}

		time.Sleep(time.Minute)
		logs.failStart = time.Now().Add(-5 * time.Hour)
		forced, err := svc.GetUsage(t.Context(), account.ID, true)
		require.NoError(t, err)
		require.Equal(t, "passive", forced.Source)
		require.Nil(t, forced.FiveHour)
		require.NotNil(t, forced.SevenDay.WindowStats)
		require.Equal(t, time.Now().Add(-7*24*time.Hour), logs.starts[3])
		_, probed := svc.cache.openAIProbeCache.Load(account.ID)
		require.False(t, probed)
	})
}

type siwcBatchStatsRepo struct {
	usageBatchLogRepoStub
	batches [][]int64
	starts  []time.Time
	err     error
}

func (r *siwcBatchStatsRepo) GetAccountWindowStatsBatch(_ context.Context, ids []int64, start time.Time) (map[int64]*usagestats.AccountStats, error) {
	r.batches = append(r.batches, ids)
	r.starts = append(r.starts, start)
	return map[int64]*usagestats.AccountStats{1: {}, 2: {Requests: int64(len(r.starts)), Tokens: 500}}, r.err
}

func TestAccountUsageService_SIWCBatchWindows(t *testing.T) {
	a := *siwcTransportTestAccount()
	a.ID = 1
	b := a
	b.ID = 2
	logs := &siwcBatchStatsRepo{}
	svc := &AccountUsageService{
		accountRepo:  &stubOpenAIAccountRepo{accounts: []Account{a, b, {ID: 3, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}}},
		usageLogRepo: logs,
	}
	ctx := adminaccess.WithPrincipal(t.Context(), &adminaccess.Principal{})
	_, _, err := svc.GetUsageBatch(ctx, []int64{1, 2}, true)
	require.Error(t, err)
	_, err = svc.GetPassiveUsage(ctx, 1)
	require.Error(t, err)
	require.Empty(t, logs.batches)

	usage, failures, err := svc.GetUsageBatch(t.Context(), []int64{1, 2, 1, 3, 4}, true)
	require.NoError(t, err)
	require.Equal(t, [][]int64{{1, 2}, {1, 2}}, logs.batches)
	require.Equal(t, 7*24*time.Hour-5*time.Hour, logs.starts[0].Sub(logs.starts[1]))
	require.Len(t, usage, 2)
	require.Contains(t, failures, int64(3))
	require.Contains(t, failures, int64(4))
	require.Equal(t, &WindowStats{}, usage[1].FiveHour.WindowStats)
	require.Equal(t, "passive", usage[2].Source)
	require.Equal(t, int64(1), usage[2].FiveHour.WindowStats.Requests)
	require.Equal(t, int64(2), usage[2].SevenDay.WindowStats.Requests)
	require.True(t, usage[2].SevenDay.UtilizationUnknown)

	logs.err = errors.New("test query failure")
	usage, failures, err = svc.GetUsageBatch(t.Context(), []int64{1, 2}, false)
	require.NoError(t, err)
	require.Empty(t, usage)
	require.Len(t, failures, 2)
}
