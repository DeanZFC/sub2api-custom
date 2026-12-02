package service

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

const expiryCheckTimeout = 30 * time.Second

const (
	// paymentOrderExpiryLeaderLockKey gates the periodic reconcile + expiry sweep so
	// that only one instance issues the upstream payment-provider calls per cycle.
	paymentOrderExpiryLeaderLockKey = "payment:order:expiry:leader"
	// Allow all four timed stages to finish before another instance takes over.
	paymentOrderExpiryLeaderLockTTL = 3 * time.Minute
	usdtReconcileInterval           = 15 * time.Second
	usdtReconcileLeaderLockKey      = "payment:order:usdt:leader"
	usdtReconcileLeaderLockTTL      = time.Minute
)

type paymentOrderMaintenance interface {
	RecoverUSDTFulfillment(context.Context) (int, error)
	ReconcileBinancePaymentOrders(context.Context) (int, error)
	ReconcileUSDTOrders(context.Context) (int, error)
	ReconcilePendingPaymentOrders(context.Context) (int, error)
	ExpireTimedOutOrders(context.Context) (int, error)
}

// PaymentOrderExpiryService owns independent loops for USDT receipt checks and
// the slower expiry/recovery work. Both stop with the application's lifecycle.
type PaymentOrderExpiryService struct {
	paymentSvc paymentOrderMaintenance
	interval   time.Duration
	ctx        context.Context
	cancel     context.CancelFunc
	mu         sync.Mutex
	started    bool
	stopped    bool
	wg         sync.WaitGroup

	lockCache  LeaderLockCache
	db         *sql.DB
	instanceID string
}

func NewPaymentOrderExpiryService(paymentSvc *PaymentService, interval time.Duration) *PaymentOrderExpiryService {
	ctx, cancel := context.WithCancel(context.Background())
	s := &PaymentOrderExpiryService{
		interval:   interval,
		ctx:        ctx,
		cancel:     cancel,
		instanceID: uuid.NewString(),
	}
	if paymentSvc != nil {
		s.paymentSvc = paymentSvc
	}
	return s
}

// SetLeaderLock injects the leader-lock cache and DB used to elect a single
// instance for the periodic reconcile/expiry sweep. When both are nil the job
// runs ungated (single-instance / test behavior).
func (s *PaymentOrderExpiryService) SetLeaderLock(lockCache LeaderLockCache, db *sql.DB) {
	if s == nil {
		return
	}
	s.lockCache = lockCache
	s.db = db
}

func (s *PaymentOrderExpiryService) Start() {
	if s == nil || s.paymentSvc == nil || s.interval <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started || s.stopped {
		return
	}
	s.started = true
	s.wg.Add(2)
	go s.runLoop(s.interval, s.runOnce)
	go s.runLoop(usdtReconcileInterval, s.runUSDTOnce)
}

func (s *PaymentOrderExpiryService) runLoop(interval time.Duration, run func()) {
	defer s.wg.Done()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if s.ctx.Err() != nil {
			return
		}
		run()
		select {
		case <-ticker.C:
		case <-s.ctx.Done():
			return
		}
	}
}

func (s *PaymentOrderExpiryService) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.stopped = true
	s.cancel()
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *PaymentOrderExpiryService) runUSDTOnce() {
	lockCtx, lockCancel := context.WithTimeout(s.ctx, 2*time.Second)
	release, ok := tryAcquireSingletonLeaderLock(lockCtx, s.lockCache, s.db, usdtReconcileLeaderLockKey, s.instanceID, usdtReconcileLeaderLockTTL)
	lockCancel()
	if !ok {
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(s.ctx, expiryCheckTimeout)
	defer cancel()
	if _, err := s.paymentSvc.ReconcileUSDTOrders(ctx); err != nil && s.ctx.Err() == nil {
		slog.Warn("[PaymentUSDTReconcile] reconciliation failed", "error", err)
	}
}

func (s *PaymentOrderExpiryService) runOnce() {
	// Multi-instance guard: only the leader reconciles/expires orders per cycle,
	// avoiding N× upstream payment-provider API calls and update races.
	lockCtx, lockCancel := context.WithTimeout(s.ctx, 2*time.Second)
	release, ok := tryAcquireSingletonLeaderLock(lockCtx, s.lockCache, s.db, paymentOrderExpiryLeaderLockKey, s.instanceID, paymentOrderExpiryLeaderLockTTL)
	lockCancel()
	if !ok {
		return
	}
	defer release()

	recoveryCtx, recoveryCancel := context.WithTimeout(s.ctx, expiryCheckTimeout)
	if n, err := s.paymentSvc.RecoverUSDTFulfillment(recoveryCtx); err != nil {
		slog.Warn("[PaymentOrderExpiry] USDT fulfillment recovery failed", "error", err)
	} else if n > 0 {
		slog.Info("[PaymentOrderExpiry] recovered USDT balance orders", "count", n)
	}
	recoveryCancel()

	binanceCtx, binanceCancel := context.WithTimeout(s.ctx, expiryCheckTimeout)
	if _, err := s.paymentSvc.ReconcileBinancePaymentOrders(binanceCtx); err != nil {
		slog.Warn("[PaymentOrderExpiry] Binance Pay reconciliation failed", "error", err)
	}
	binanceCancel()
	reconcileCtx, cancel := context.WithTimeout(s.ctx, expiryCheckTimeout)
	recovered, err := s.paymentSvc.ReconcilePendingPaymentOrders(reconcileCtx)
	cancel()
	if err != nil {
		slog.Warn("[PaymentOrderExpiry] failed to reconcile pending payment orders", "error", err)
	} else if recovered > 0 {
		slog.Info("[PaymentOrderExpiry] reconciled paid orders", "count", recovered)
	}

	expireCtx, cancel := context.WithTimeout(s.ctx, expiryCheckTimeout)
	defer cancel()
	expired, err := s.paymentSvc.ExpireTimedOutOrders(expireCtx)
	if err != nil {
		slog.Error("[PaymentOrderExpiry] failed to expire orders", "error", err)
		return
	}
	if expired > 0 {
		slog.Info("[PaymentOrderExpiry] expired timed-out orders", "count", expired)
	}
}
