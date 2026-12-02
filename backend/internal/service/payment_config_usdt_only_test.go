//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestCreateProviderInstanceRejectsRetiredBinanceUID(t *testing.T) {
	svc := &PaymentConfigService{}
	_, err := svc.CreateProviderInstance(context.Background(), CreateProviderInstanceRequest{
		ProviderKey: payment.TypeBinancePay,
		Name:        "Legacy UID",
	})
	require.Error(t, err)
	require.Equal(t, "PAYMENT_METHOD_UNAVAILABLE", infraerrors.FromError(err).Reason)
}

func TestPaymentConfigKeepsLegacyUIDManageableButNotAvailable(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	svc := &PaymentConfigService{entClient: client}
	legacy, err := client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeBinancePay).
		SetName("Legacy UID").
		SetConfig(`{"receiverId":"1234"}`).
		SetSupportedTypes(payment.TypeBinancePay).
		SetEnabled(true).
		Save(ctx)
	require.NoError(t, err)
	_, err = client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeBinanceUSDT).
		SetName("On-chain USDT").
		SetConfig(`{}`).
		SetSupportedTypes(payment.TypeBinanceUSDT).
		SetLimits(`{"binance_usdt":{"singleMin":10,"singleMax":100}}`).
		SetEnabled(true).
		Save(ctx)
	require.NoError(t, err)

	available, err := svc.GetAvailableMethodLimits(ctx)
	require.NoError(t, err)
	require.NotContains(t, available.Methods, payment.TypeBinancePay)
	require.Contains(t, available.Methods, payment.TypeBinanceUSDT)
	require.Equal(t, 10.0, available.GlobalMin)
	require.Equal(t, 100.0, available.GlobalMax)

	limits, err := svc.GetMethodLimits(ctx, []string{payment.TypeBinancePay, payment.TypeBinanceUSDT})
	require.NoError(t, err)
	require.Len(t, limits, 1)
	require.Equal(t, payment.TypeBinanceUSDT, limits[0].PaymentType)

	name := "Archived UID receiver"
	updated, err := svc.UpdateProviderInstance(ctx, legacy.ID, UpdateProviderInstanceRequest{
		Name:    &name,
		Enabled: boolPtrValue(false),
	})
	require.NoError(t, err)
	require.False(t, updated.Enabled)
	require.Equal(t, name, updated.Name)
	require.Equal(t, legacy.Config, updated.Config)

	instances, err := svc.ListProviderInstancesWithConfig(ctx)
	require.NoError(t, err)
	require.Len(t, instances, 2)
}
