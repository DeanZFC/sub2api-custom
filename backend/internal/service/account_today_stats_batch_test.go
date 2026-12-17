//go:build unit

package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

type todayBatchReadRepo struct {
	UsageLogRepository
	single, batch atomic.Int32
	wait          chan struct{}
	err           error
	omit          int64
}

func (r *todayBatchReadRepo) GetAccountWindowStats(context.Context, int64, time.Time) (*usagestats.AccountStats, error) {
	r.single.Add(1)
	return nil, errors.New("unexpected fallback")
}

func (r *todayBatchReadRepo) GetAccountWindowStatsBatch(ctx context.Context, ids []int64, _ time.Time) (map[int64]*usagestats.AccountStats, error) {
	r.batch.Add(1)
	if r.wait != nil {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-r.wait:
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	rows := make(map[int64]*usagestats.AccountStats)
	for _, id := range ids {
		if id != r.omit {
			rows[id] = &usagestats.AccountStats{}
		}
	}
	return rows, nil
}

func TestTodayBatchFailureDoesNotFanOutOrProduceZero(t *testing.T) {
	repo := &todayBatchReadRepo{err: errors.New("database unavailable")}
	svc := &AccountUsageService{usageLogRepo: repo}
	ids := make([]int64, 50)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	stats, err := svc.GetTodayStatsBatch(context.Background(), ids)
	require.ErrorIs(t, err, repo.err)
	require.Nil(t, stats)
	require.EqualValues(t, 1, repo.batch.Load())
	require.Zero(t, repo.single.Load())

	repo.err, repo.omit = nil, 2
	stats, err = svc.GetTodayStatsBatch(context.Background(), ids)
	require.ErrorContains(t, err, "incomplete")
	require.Nil(t, stats)

	repo.omit = 0
	stats, err = svc.GetTodayStatsBatch(context.Background(), ids)
	require.NoError(t, err)
	require.Len(t, stats, 50)
	require.Equal(t, &WindowStats{}, stats[2])
	require.Zero(t, repo.single.Load())
}

func TestTodayBatchCancellationAndScopeIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		repo := &todayBatchReadRepo{wait: make(chan struct{})}
		accounts := &stubQuotaAccountRepo{accounts: map[int64]*Account{
			1: {ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, GroupIDs: []int64{1}},
			2: {ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth, GroupIDs: []int64{1}},
		}}
		svc := &AccountUsageService{usageLogRepo: repo, accountRepo: accounts}
		read := func(ctx context.Context, ids ...int64) <-chan error {
			done := make(chan error, 1)
			go func() {
				_, err := svc.GetTodayStatsBatch(ctx, ids)
				done <- err
			}()
			synctest.Wait()
			return done
		}
		ctx, cancel := context.WithCancel(context.Background())
		first := read(ctx, 2, 1, 1)
		second := read(context.Background(), 1, 2)
		require.EqualValues(t, 1, repo.batch.Load())
		cancel()
		require.ErrorIs(t, <-first, context.Canceled)
		scoped := read(scopedStatisticsServiceContext("accounts.stats.read"), 1, 2)
		withOtherPolicy := scopedStatisticsServiceContext("accounts.stats.read")
		adminaccess.FromContext(withOtherPolicy).Policy.Rules[0].AllGroups = true
		other := read(withOtherPolicy, 1, 2)
		denied := read(scopedStatisticsServiceContext("accounts.usage.read"), 1, 2)
		require.Error(t, <-denied)
		require.EqualValues(t, 3, repo.batch.Load())
		close(repo.wait)
		for _, ch := range []<-chan error{second, scoped, other} {
			require.NoError(t, <-ch)
		}
	})
}

func TestTodayBatchTimeoutAndDayBoundary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		repo := &todayBatchReadRepo{wait: make(chan struct{})}
		svc := &AccountUsageService{usageLogRepo: repo}
		start := time.Now()
		_, err := svc.GetTodayStatsBatch(context.Background(), []int64{1})
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Equal(t, 6*time.Second, time.Since(start))

		close(repo.wait)
		_, err = svc.readTodayStatsBatch(context.Background(), []int64{1}, timezone.Today().AddDate(0, 0, -1))
		require.ErrorContains(t, err, "day changed")
	})
}
