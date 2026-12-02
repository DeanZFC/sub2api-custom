//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestReadBinancePayRate(t *testing.T) {
	price := func(asset, currency, value string) string {
		return fmt.Sprintf(`{"code":"000000","success":true,"data":[{"asset":%q,"currency":%q,"referencePrice":%s}]}`, asset, currency, value)
	}
	for _, value := range []string{`6.61`, `"6.61000000"`} {
		rate, err := readBinancePayRate(strings.NewReader(price("USDT", "CNY", value)))
		require.NoError(t, err)
		require.Equal(t, "6.610000", rate)
	}
	rate, err := readBinancePayRate(strings.NewReader(price("USDT", "CNY", "6.61000123")))
	require.NoError(t, err)
	require.Equal(t, "6.61000123", rate)
	for _, raw := range []string{
		price("BTC", "CNY", "6.61"), price("USDT", "USD", "6.61"), price("USDT", "CNY", "0"),
		price("USDT", "CNY", "0.01"), price("USDT", "CNY", "100"),
		price("USDT", "CNY", "6e999999"), `{"code":"000000","success":true,"data":[]}`,
		strings.ReplaceAll(price("USDT", "CNY", "6.61"), "true", "false"),
		strings.Repeat(" ", 64<<10) + price("USDT", "CNY", "6.61"),
	} {
		_, err := readBinancePayRate(strings.NewReader(raw))
		require.Error(t, err)
	}
}

func TestUSDTRateSafetyBounds(t *testing.T) {
	for _, tc := range []struct {
		rate, previous string
		allowed        bool
	}{
		{"5", "", true}, {"9", "", true}, {"4.99999999", "", false}, {"9.00000001", "", false},
		{"0.01", "", false}, {"99999999", "", false}, {"NaN", "", false},
		{"6.65", "7", true}, {"7.35", "7", true}, {"6.64999999", "7", false}, {"7.35000001", "7", false},
	} {
		t.Run(tc.rate+"_after_"+tc.previous, func(t *testing.T) {
			err := validateUSDTRate(tc.rate, tc.previous)
			if tc.allowed {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, errUSDTRateAbnormal)
			}
		})
	}
}

func TestUSDTRateAnomalyCannotBecomeBaseline(t *testing.T) {
	ctx := context.Background()
	cache := binancePayRateCache{quote: USDTRate{Rate: "7.000000", ExpiresAt: time.Now().Add(-time.Second)}}
	calls := 0
	rate := "8.000000"
	fetch := func(context.Context) (string, error) { calls++; return rate, nil }
	for range 2 {
		quote, err := cache.get(ctx, fetch)
		require.Nil(t, quote, "an expired good quote must not be used to keep selling")
		require.Equal(t, "USDT_RATE_ABNORMAL", infraerrors.Reason(err))
		require.Equal(t, "7.000000", cache.quote.Rate)
	}
	require.Equal(t, 1, calls, "anomalies share a retry backoff")
	require.WithinDuration(t, time.Now().Add(usdtRateAnomalyBackoff), cache.retryAfter, time.Second)
	cache.retryAfter = time.Now().Add(-time.Second)
	quote, err := cache.get(ctx, fetch)
	require.Nil(t, quote)
	require.Equal(t, "USDT_RATE_ABNORMAL", infraerrors.Reason(err), "the rejected value must not become the baseline on retry")
	rate = "7.100000"
	cache.retryAfter = time.Now().Add(-time.Second)
	quote, err = cache.get(ctx, fetch)
	require.NoError(t, err)
	require.Equal(t, rate, quote.Rate)
	require.Nil(t, cache.retryError)
}

func TestUSDTRateRejectsAnomalyOnColdStart(t *testing.T) {
	for _, rate := range []string{"0.01", "100"} {
		var cache binancePayRateCache
		quote, err := cache.get(context.Background(), func(context.Context) (string, error) { return rate, nil })
		require.Nil(t, quote)
		require.Equal(t, "USDT_RATE_ABNORMAL", infraerrors.Reason(err))
		require.Empty(t, cache.quote.Rate)
	}
}

func TestBinancePayRateCache(t *testing.T) {
	var cache binancePayRateCache
	var calls atomic.Int32
	fetch := func(context.Context) (string, error) {
		calls.Add(1)
		return "6.610000", nil
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make(chan *BinancePayRate, 12)
	for range cap(results) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			quote, _ := cache.get(context.Background(), fetch)
			results <- quote
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	for quote := range results {
		require.Equal(t, &cache.quote, quote)
	}
	require.EqualValues(t, 1, calls.Load())
	require.Equal(t, "6.610000", cache.quote.Rate)
	require.Equal(t, time.Minute, cache.quote.ExpiresAt.Sub(cache.quote.QuotedAt))

	// A failed refresh never serves the expired rate. Concurrent retries share backoff.
	cache.quote.ExpiresAt = time.Now().Add(-time.Second)
	failing := func(context.Context) (string, error) {
		calls.Add(1)
		return "", errors.New("network unavailable")
	}
	for range 2 {
		quote, err := cache.get(context.Background(), failing)
		require.Nil(t, quote)
		require.Equal(t, "USDT_RATE_UNAVAILABLE", infraerrors.Reason(err))
	}
	require.EqualValues(t, 2, calls.Load())
	cache.retryAfter = time.Now().Add(-time.Second)
	quote, err := cache.get(context.Background(), fetch)
	require.NoError(t, err)
	require.True(t, quote.ExpiresAt.After(time.Now()))
	require.EqualValues(t, 3, calls.Load())
}
