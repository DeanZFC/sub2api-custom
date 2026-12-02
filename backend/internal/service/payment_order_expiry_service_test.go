//go:build unit

package service

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

type usdtPollingMaintenanceStub struct {
	recover func(context.Context) (int, error)
	usdt    func(context.Context) (int, error)
}

func (s *usdtPollingMaintenanceStub) RecoverUSDTFulfillment(ctx context.Context) (int, error) {
	if s.recover != nil {
		return s.recover(ctx)
	}
	return 0, nil
}
func (s *usdtPollingMaintenanceStub) ReconcileUSDTOrders(ctx context.Context) (int, error) {
	return s.usdt(ctx)
}
func (*usdtPollingMaintenanceStub) ReconcileBinancePaymentOrders(context.Context) (int, error) {
	return 0, nil
}
func (*usdtPollingMaintenanceStub) ReconcilePendingPaymentOrders(context.Context) (int, error) {
	return 0, nil
}
func (*usdtPollingMaintenanceStub) ExpireTimedOutOrders(context.Context) (int, error) {
	return 0, nil
}

func TestUSDTBackgroundPollingDoesNotWaitForMaintenance(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var polls, recoveries atomic.Int32
		svc := NewPaymentOrderExpiryService(nil, time.Minute)
		svc.paymentSvc = &usdtPollingMaintenanceStub{
			recover: func(ctx context.Context) (int, error) {
				recoveries.Add(1)
				<-ctx.Done() // Simulate a stuck minute-worker stage.
				return 0, ctx.Err()
			},
			usdt: func(context.Context) (int, error) {
				polls.Add(1)
				return 0, nil
			},
		}
		svc.Start()
		svc.Start() // Lifecycle retries must not create another polling loop.
		defer svc.Stop()
		synctest.Wait()
		require.EqualValues(t, 1, polls.Load())
		require.EqualValues(t, 1, recoveries.Load())
		time.Sleep(15 * time.Second)
		synctest.Wait()
		require.EqualValues(t, 2, polls.Load(), "USDT must run while maintenance is still blocked")
		time.Sleep(30 * time.Second)
		synctest.Wait()
		require.EqualValues(t, 4, polls.Load())
		require.EqualValues(t, 1, recoveries.Load(), "ordinary maintenance keeps its minute cadence")

		svc.Stop()
		svc.Start() // A stopped service cannot restart after shutdown.
		time.Sleep(time.Minute)
		synctest.Wait()
		require.EqualValues(t, 4, polls.Load())
	})
}

func TestUSDTBackgroundPollingBoundsSlowPassAndCancelsOnStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var polls, active atomic.Int32
		svc := NewPaymentOrderExpiryService(nil, time.Minute)
		svc.paymentSvc = &usdtPollingMaintenanceStub{usdt: func(ctx context.Context) (int, error) {
			if n := active.Add(1); n != 1 {
				t.Errorf("overlapping USDT passes: %d", n)
			}
			defer active.Add(-1)
			polls.Add(1)
			<-ctx.Done()
			return 0, ctx.Err()
		}}
		svc.Start()
		defer svc.Stop()
		synctest.Wait()
		time.Sleep(15 * time.Second)
		synctest.Wait()
		require.EqualValues(t, 1, polls.Load(), "a slow pass must not overlap the next tick")
		time.Sleep(15 * time.Second)
		synctest.Wait()
		require.EqualValues(t, 2, polls.Load(), "the 30-second deadline lets the next pass proceed")
		svc.Stop()
		require.Zero(t, active.Load(), "shutdown cancels the in-flight pass")
	})
}

func TestUSDTBackgroundPollingHasIndependentLeaderLock(t *testing.T) {
	cache := &fakeLeaderLockCache{}
	ok, err := cache.TryAcquireLeaderLock(context.Background(), paymentOrderExpiryLeaderLockKey, "maintenance-peer", time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	polls := 0
	svc := NewPaymentOrderExpiryService(nil, time.Minute)
	defer svc.Stop()
	svc.paymentSvc = &usdtPollingMaintenanceStub{usdt: func(context.Context) (int, error) {
		polls++
		return 0, nil
	}}
	svc.SetLeaderLock(cache, nil)
	svc.runUSDTOnce()
	require.Equal(t, 1, polls, "maintenance leadership must not block USDT")
	require.Empty(t, cache.heldBy(usdtReconcileLeaderLockKey))
	ok, err = cache.TryAcquireLeaderLock(context.Background(), usdtReconcileLeaderLockKey, "usdt-peer", time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	svc.runUSDTOnce()
	require.Equal(t, 1, polls, "a second USDT worker must not overlap the leader")
	require.NoError(t, cache.ReleaseLeaderLock(context.Background(), usdtReconcileLeaderLockKey, "usdt-peer"))
	svc.runUSDTOnce()
	require.Equal(t, 2, polls, "a released lock must permit subsequent passes")
}
