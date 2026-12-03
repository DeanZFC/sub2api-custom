package provider

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/shopspring/decimal"
)

const (
	BinanceUSDTReview     = "manual_review"
	BinanceUSDTConfirming = "deposit_confirming"
)

// BinanceUSDT only reads wallet data; it does not transfer, withdraw or trade.
// Address/amount ownership is reserved by the service before checkout is exposed.
type BinanceUSDT struct {
	*BinancePay
	networks []string
}

type USDTNetwork struct {
	Network     string `json:"network"`
	Name        string `json:"name"`
	DepositDust string `json:"deposit_dust"`
}
type USDTDepositTarget struct{ Network, Address, DepositDust string }

var usdtNetworkNames = map[string]string{"BSC": "BNB Smart Chain (BEP20)", "MATIC": "Polygon", "TRX": "TRON (TRC20)", "ETH": "Ethereum (ERC20)"}
var evmDepositAddress = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)
var tronDepositAddress = regexp.MustCompile(`^T[1-9A-HJ-NP-Za-km-z]{33}$`)

func NewBinanceUSDT(_ string, cfg map[string]string) (*BinanceUSDT, error) {
	for _, key := range []string{"apiKey", "secretKey", "receiverId"} {
		if strings.TrimSpace(cfg[key]) == "" {
			return nil, fmt.Errorf("binance USDT config missing %s", key)
		}
	}
	uid := strings.TrimSpace(cfg["receiverId"])
	if n, err := strconv.ParseUint(uid, 10, 64); err != nil || n == 0 || strconv.FormatUint(n, 10) != uid {
		return nil, fmt.Errorf("binance USDT receiverId must be an account UID")
	}
	var networks []string
	seen := map[string]bool{}
	configuredNetworks := strings.TrimSpace(cfg["networks"])
	if configuredNetworks == "" {
		configuredNetworks = "BSC,MATIC,TRX,ETH"
	}
	for _, n := range strings.Split(configuredNetworks, ",") {
		n = strings.TrimSpace(n)
		if usdtNetworkNames[n] == "" {
			return nil, fmt.Errorf("networks must contain BSC, MATIC, TRX or ETH")
		}
		if !seen[n] {
			networks = append(networks, n)
			seen[n] = true
		}
	}
	return &BinanceUSDT{BinancePay: &BinancePay{apiKey: strings.TrimSpace(cfg["apiKey"]), secretKey: strings.TrimSpace(cfg["secretKey"]), receiverID: uid, apiBase: binanceAPIBase, httpClient: &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, networks: networks}, nil
}
func (*BinanceUSDT) Name() string        { return "USDT on-chain (CNY recharge)" }
func (*BinanceUSDT) ProviderKey() string { return payment.TypeBinanceUSDT }
func (*BinanceUSDT) SupportedTypes() []payment.PaymentType {
	return []payment.PaymentType{payment.TypeBinanceUSDT}
}
func USDTCheckoutURL(orderID int64) string {
	return "/payment/usdt?order_id=" + strconv.FormatInt(orderID, 10)
}

func (*BinanceUSDT) CreatePayment(_ context.Context, req payment.CreatePaymentRequest) (*payment.CreatePaymentResponse, error) {
	if req.LocalOrderID <= 0 {
		return nil, fmt.Errorf("persisted USDT order required")
	}
	return &payment.CreatePaymentResponse{Currency: "USDT", PayURL: USDTCheckoutURL(req.LocalOrderID)}, nil
}
func (b *BinanceUSDT) signedGet(ctx context.Context, path string, params url.Values, out any) error {
	var clock struct {
		ServerTime int64 `json:"serverTime"`
	}
	if err := b.request(ctx, "/api/v3/time", nil, false, &clock); err != nil {
		return err
	}
	if clock.ServerTime <= 0 {
		return fmt.Errorf("invalid Binance server clock")
	}
	if params == nil {
		params = url.Values{}
	}
	params.Set("timestamp", strconv.FormatInt(clock.ServerTime, 10))
	params.Set("recvWindow", "10000")
	return b.request(ctx, path, params, true, out)
}

// Only configured networks that Binance currently accepts for USDT are offered.
func (b *BinanceUSDT) Networks(ctx context.Context) ([]USDTNetwork, error) {
	var coins []struct {
		Coin        string `json:"coin"`
		NetworkList []struct {
			Network            string `json:"network"`
			Coin               string `json:"coin"`
			DepositEnable      bool   `json:"depositEnable"`
			ResetAddressStatus bool   `json:"resetAddressStatus"`
			DepositDust        string `json:"depositDust"`
		} `json:"networkList"`
	}
	if err := b.signedGet(ctx, "/sapi/v1/capital/config/getall", nil, &coins); err != nil {
		return nil, err
	}
	result := []USDTNetwork{}
	for _, coin := range coins {
		if coin.Coin != "USDT" {
			continue
		}
		for _, want := range b.networks {
			for _, n := range coin.NetworkList {
				if n.Network == want && n.Coin == "USDT" && n.DepositEnable && !n.ResetAddressStatus {
					dust, err := decimal.NewFromString(n.DepositDust)
					if err != nil || dust.IsNegative() {
						continue
					}
					result = append(result, USDTNetwork{Network: n.Network, Name: usdtNetworkNames[n.Network], DepositDust: dust.String()})
				}
			}
		}
	}
	return result, nil
}
func (b *BinanceUSDT) PrepareDeposit(ctx context.Context, network, amount string) (*USDTDepositTarget, error) {
	if err := b.validateAccount(ctx); err != nil {
		return nil, err
	}
	nets, err := b.Networks(ctx)
	if err != nil {
		return nil, err
	}
	valid := false
	depositDust := ""
	for _, n := range nets {
		if n.Network == network {
			a, e := decimal.NewFromString(amount)
			dust, _ := decimal.NewFromString(n.DepositDust)
			valid = e == nil && a.GreaterThan(dust)
			depositDust = n.DepositDust
		}
	}
	if !valid {
		return nil, fmt.Errorf("USDT network unavailable or amount below deposit minimum")
	}
	var address struct {
		Address string `json:"address"`
		Coin    string `json:"coin"`
		Tag     string `json:"tag"`
	}
	if err = b.signedGet(ctx, "/sapi/v1/capital/deposit/address", url.Values{"coin": {"USDT"}, "network": {network}}, &address); err != nil {
		return nil, err
	}
	if address.Coin != "USDT" || address.Tag != "" || !validUSDTAddress(network, address.Address) {
		return nil, fmt.Errorf("unsupported Binance USDT deposit address")
	}
	return &USDTDepositTarget{Network: network, Address: NormalizeUSDTAddress(network, address.Address), DepositDust: depositDust}, nil
}
func validUSDTAddress(network, address string) bool {
	if network == "TRX" {
		return tronDepositAddress.MatchString(address)
	}
	return usdtNetworkNames[network] != "" && evmDepositAddress.MatchString(address)
}
func NormalizeUSDTAddress(network, address string) string {
	if network == "TRX" {
		return address
	}
	return strings.ToLower(address)
}

type binanceDeposit struct {
	ID               string `json:"id"`
	Amount           string `json:"amount"`
	Coin             string `json:"coin"`
	Network          string `json:"network"`
	Status           *int   `json:"status"`
	Address          string `json:"address"`
	AddressTag       string `json:"addressTag"`
	TxID             string `json:"txId"`
	InsertTime       int64  `json:"insertTime"`
	TransferType     *int   `json:"transferType"`
	TravelRuleStatus *int   `json:"travelRuleStatus"`
}
type usdtHistoryCache struct {
	sync.Mutex
	until time.Time
	rows  []binanceDeposit
	err   error
}

var usdtHistoryCaches = struct {
	sync.Mutex
	entries map[[32]byte]*usdtHistoryCache
}{entries: make(map[[32]byte]*usdtHistoryCache)}

func (b *BinanceUSDT) recentDeposits(ctx context.Context, fresh bool) ([]binanceDeposit, error) {
	key := sha256.Sum256([]byte(b.apiBase + "\x00" + b.apiKey + "\x00" + b.secretKey + "\x00" + b.receiverID))
	usdtHistoryCaches.Lock()
	cache := usdtHistoryCaches.entries[key]
	if cache == nil {
		if len(usdtHistoryCaches.entries) >= 128 {
			usdtHistoryCaches.Unlock()
			return nil, fmt.Errorf("USDT credential cache full")
		}
		cache = &usdtHistoryCache{}
		usdtHistoryCaches.entries[key] = cache
	}
	usdtHistoryCaches.Unlock()
	cache.Lock()
	defer cache.Unlock()
	if !fresh && time.Now().Before(cache.until) {
		return cache.rows, cache.err
	}
	err := b.validateAccount(ctx)
	var rows []binanceDeposit
	if err == nil {
		budget := 16
		now := time.Now().UnixMilli()
		rows, err = b.depositWindow(ctx, now-24*60*60*1000, now, &budget)
	}
	cache.rows, cache.err, cache.until = rows, err, time.Now().Add(10*time.Second)
	return rows, err
}
func (b *BinanceUSDT) depositWindow(ctx context.Context, start, end int64, budget *int) ([]binanceDeposit, error) {
	if *budget <= 0 {
		return nil, fmt.Errorf("USDT history query limit reached; manual reconciliation required")
	}
	*budget--
	var rows []binanceDeposit
	if err := b.signedGet(ctx, "/sapi/v1/capital/deposit/hisrec", url.Values{"coin": {"USDT"}, "startTime": {strconv.FormatInt(start, 10)}, "endTime": {strconv.FormatInt(end, 10)}, "offset": {"0"}, "limit": {"1000"}}, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, fmt.Errorf("invalid USDT history response")
	}
	if len(rows) < 1000 {
		return rows, nil
	}
	if start >= end {
		return nil, fmt.Errorf("ambiguous USDT history")
	}
	mid := start + (end-start)/2
	left, err := b.depositWindow(ctx, start, mid, budget)
	if err != nil {
		return nil, err
	}
	right, err := b.depositWindow(ctx, mid+1, end, budget)
	if err != nil {
		return nil, err
	}
	return append(left, right...), nil
}
func (b *BinanceUSDT) QueryPaymentOrder(ctx context.Context, order payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
	if order.ReceiverID != b.receiverID || !validUSDTAddress(order.Network, order.Address) || order.CreatedAt.IsZero() || !order.ExpiresAt.After(order.CreatedAt) {
		return nil, fmt.Errorf("invalid USDT order snapshot")
	}
	// Long configured checkouts may extend beyond the shared 24-hour cache.
	if time.Since(order.CreatedAt) >= 24*time.Hour {
		if err := b.validateAccount(ctx); err != nil {
			return nil, err
		}
		budget := 16
		rows, err := b.depositWindow(ctx, order.CreatedAt.UnixMilli(), time.Now().UnixMilli(), &budget)
		if err != nil {
			return nil, err
		}
		return matchUSDTDeposit(rows, order)
	}
	rows, err := b.recentDeposits(ctx, order.Fresh)
	if err != nil {
		return nil, err
	}
	return matchUSDTDeposit(rows, order)
}
func matchUSDTDeposit(rows []binanceDeposit, order payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
	expected, err := decimal.NewFromString(order.Amount)
	if err != nil || !expected.IsPositive() || !expected.Equal(expected.Truncate(2)) {
		return nil, fmt.Errorf("invalid USDT amount")
	}
	var found *binanceDeposit
	for i := range rows {
		r := &rows[i]
		if r.Coin != "USDT" || r.Network != order.Network || NormalizeUSDTAddress(r.Network, r.Address) != NormalizeUSDTAddress(order.Network, order.Address) || r.AddressTag != "" || r.InsertTime < order.CreatedAt.UnixMilli() || r.TransferType == nil || (*r.TransferType != 0 && *r.TransferType != 1) {
			continue
		}
		amount, e := decimal.NewFromString(r.Amount)
		if e != nil || !amount.Equal(expected) {
			continue
		}
		if r.ID == "" || r.TxID == "" || r.InsertTime >= order.ExpiresAt.UnixMilli() || found != nil && (found.ID != r.ID || found.TxID != r.TxID) {
			return &payment.QueryOrderResponse{Status: BinanceUSDTReview}, nil
		}
		found = r
	}
	if found == nil {
		return &payment.QueryOrderResponse{Status: payment.ProviderStatusPending}, nil
	}
	if found.Status == nil {
		return &payment.QueryOrderResponse{Status: BinanceUSDTReview}, nil
	}
	switch *found.Status {
	case 0, 6, 8: // Pending, credited but locked, or waiting for user confirmation.
		return &payment.QueryOrderResponse{Status: BinanceUSDTConfirming}, nil
	case 1:
		if found.TravelRuleStatus == nil || *found.TravelRuleStatus != 0 {
			return &payment.QueryOrderResponse{Status: BinanceUSDTConfirming}, nil
		}
	default:
		return &payment.QueryOrderResponse{Status: BinanceUSDTReview}, nil
	}
	// Binance may settle a withdrawal to another Binance deposit address
	// internally. Its txId can be descriptive ("Off-chain transfer ..."), not a
	// unique chain hash. Bind the receipt to the account and immutable deposit ID.
	tradeNo := found.TxID
	if *found.TransferType == 1 {
		identity := sha256.Sum256([]byte(order.ReceiverID + "\x00" + found.ID))
		tradeNo = fmt.Sprintf("binance-internal:%x", identity)
	}
	return &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, TradeNo: tradeNo, Amount: expected.InexactFloat64(), PaidAt: time.UnixMilli(found.InsertTime).UTC().Format(time.RFC3339), Metadata: map[string]string{"receiver_id": order.ReceiverID, "currency": "USDT", "network": order.Network, "address": NormalizeUSDTAddress(order.Network, order.Address), "deposit_id": found.ID, "deposit_time": strconv.FormatInt(found.InsertTime, 10)}}, nil
}
