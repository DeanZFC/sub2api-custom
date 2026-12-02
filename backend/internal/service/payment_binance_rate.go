package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

// This is the public BUY reference used by the Binance Express page for USDT/CNY.
const binanceExpressQuoteURL = "https://www.binance.com/bapi/c2c/v2/public/c2c/adv/quoted-price"

const (
	usdtCNYRateMin              = 5
	usdtCNYRateMax              = 9
	usdtCNYRateMaxChangePercent = 5
	usdtRateAnomalyBackoff      = 30 * time.Second
)

var errUSDTRateAbnormal = errors.New("USDT/CNY reference rate outside safety limits")

var binanceQuoteHTTP = &http.Client{
	Timeout:       5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type USDTRate struct {
	Rate      string    `json:"rate"`
	Source    string    `json:"source"`
	QuotedAt  time.Time `json:"quoted_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// BinancePayRate is kept for legacy UID checkout clients and stored orders.
type BinancePayRate = USDTRate

type binancePayRateCache struct {
	mu         sync.Mutex
	quote      BinancePayRate
	retryAfter time.Time
	retryError error
}

func (s *PaymentService) GetBinancePayRate(ctx context.Context) (*BinancePayRate, error) {
	return s.GetUSDTRate(ctx)
}

func (s *PaymentService) GetUSDTRate(ctx context.Context) (*USDTRate, error) {
	return s.binanceRate.get(ctx, fetchBinancePayRate)
}

func (c *binancePayRateCache) get(ctx context.Context, fetch func(context.Context) (string, error)) (*BinancePayRate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if now.Before(c.quote.ExpiresAt) {
		quote := c.quote
		return &quote, nil
	}
	unavailable := infraerrors.ServiceUnavailable("USDT_RATE_UNAVAILABLE", "USDT/CNY reference rate is temporarily unavailable")
	if now.Before(c.retryAfter) {
		if c.retryError != nil {
			return nil, c.retryError
		}
		return nil, unavailable
	}
	rate, err := fetch(ctx)
	if err == nil {
		err = validateUSDTRate(rate, c.quote.Rate)
	}
	if err != nil {
		if errors.Is(err, errUSDTRateAbnormal) {
			// Do not adopt the rejected rate as the next baseline, or repeatedly
			// retrying the same abnormal quote would eventually approve it.
			c.retryAfter = time.Now().Add(usdtRateAnomalyBackoff)
			c.retryError = infraerrors.ServiceUnavailable("USDT_RATE_ABNORMAL", "USDT exchange rate is outside safety limits; new USDT orders are temporarily unavailable").WithCause(err)
			return nil, c.retryError
		}
		if ctx.Err() == nil {
			c.retryAfter = time.Now().Add(5 * time.Second)
			c.retryError = unavailable.WithCause(err)
		}
		return nil, unavailable.WithCause(err)
	}
	now = time.Now().UTC()
	quote := BinancePayRate{Rate: rate, Source: "binance_p2p_buy", QuotedAt: now, ExpiresAt: now.Add(time.Minute)}
	c.quote = quote
	c.retryAfter = time.Time{}
	c.retryError = nil
	return &quote, nil
}

// Absolute limits apply on cold start as well. The last accepted in-process
// quote is retained across expired caches and failed refreshes for drift checks.
func validateUSDTRate(rate, previous string) error {
	price, err := decimal.NewFromString(rate)
	if err != nil || price.LessThan(decimal.NewFromInt(usdtCNYRateMin)) || price.GreaterThan(decimal.NewFromInt(usdtCNYRateMax)) {
		return errUSDTRateAbnormal
	}
	if previous != "" {
		baseline, err := decimal.NewFromString(previous)
		if err != nil || !baseline.IsPositive() || price.Sub(baseline).Abs().Mul(decimal.NewFromInt(100)).GreaterThan(baseline.Mul(decimal.NewFromInt(usdtCNYRateMaxChangePercent))) {
			return errUSDTRateAbnormal
		}
	}
	return nil
}

func fetchBinancePayRate(ctx context.Context) (string, error) {
	const request = `{"assets":["USDT"],"fiatCurrency":"CNY","tradeType":"BUY","fromUserRole":"USER"}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, binanceExpressQuoteURL, strings.NewReader(request))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := binanceQuoteHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Binance quote HTTP status %d", resp.StatusCode)
	}
	return readBinancePayRate(resp.Body)
}

var binanceRateDecimal = regexp.MustCompile(`^[0-9]{1,8}(\.[0-9]{1,8})?$`)

func readBinancePayRate(body io.Reader) (string, error) {
	var response struct {
		Code    string `json:"code"`
		Success bool   `json:"success"`
		Data    []struct {
			Asset          string      `json:"asset"`
			Currency       string      `json:"currency"`
			ReferencePrice json.Number `json:"referencePrice"`
		} `json:"data"`
	}
	const maxSize = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(body, maxSize+1))
	if err != nil || len(raw) > maxSize || json.Unmarshal(raw, &response) != nil ||
		response.Code != "000000" || !response.Success || len(response.Data) != 1 {
		return "", errors.New("invalid Binance reference price response")
	}
	row := response.Data[0]
	if row.Asset != "USDT" || row.Currency != "CNY" || !binanceRateDecimal.MatchString(row.ReferencePrice.String()) {
		return "", errors.New("invalid Binance USDT/CNY reference price")
	}
	price, err := decimal.NewFromString(row.ReferencePrice.String())
	if err != nil || !price.IsPositive() {
		return "", errors.New("invalid Binance USDT/CNY reference price")
	}
	if err := validateUSDTRate(price.String(), ""); err != nil {
		return "", err
	}
	// Keep every significant decimal if the feed ever increases its precision.
	if price.Equal(price.Truncate(6)) {
		return price.StringFixed(6), nil
	}
	return price.String(), nil
}
