//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestQQBotImageUsageWithoutKey(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	user := mustCreateUser(t, client, &service.User{Balance: 10})
	group := mustCreateGroup(t, client, &service.Group{Name: uuid.NewString(), Platform: service.PlatformOpenAI})
	account := mustCreateAccount(t, client, &service.Account{Name: uuid.NewString(), Platform: service.PlatformOpenAI})
	repo := newUsageLogRepositoryWithSQL(client, integrationDB)
	endpoint := service.QQBotImageEndpoint
	log := service.UsageLog{
		UserID: user.ID, GroupID: &group.ID, AccountID: account.ID,
		RequestID: uuid.NewString(), InboundEndpoint: &endpoint,
		Model: "gpt-image-2", ImageCount: 1, TotalCost: 1, ActualCost: 0.5,
	}
	retry := log
	require.NoError(t, repo.CreateBestEffort(ctx, &log))
	inserted, err := repo.Create(ctx, &retry)
	require.NoError(t, err)
	require.False(t, inserted)
	require.Positive(t, retry.ID)
	other := log
	other.ID = 0
	other.UserID = mustCreateUser(t, client, &service.User{}).ID
	inserted, err = repo.Create(ctx, &other)
	require.NoError(t, err)
	require.True(t, inserted)
	require.NotEqual(t, retry.ID, other.ID)

	saved, err := repo.GetByID(ctx, retry.ID)
	require.NoError(t, err)
	require.Zero(t, saved.APIKeyID)
	require.Equal(t, user.ID, saved.UserID)
	require.Equal(t, &group.ID, saved.GroupID)
	require.Equal(t, &endpoint, saved.InboundEndpoint)
	require.Equal(t, 1, saved.ImageCount)
	stats, err := repo.GetUserStatsAggregated(ctx, user.ID, saved.CreatedAt.Add(-time.Minute), saved.CreatedAt.Add(time.Minute))
	require.NoError(t, err)
	require.EqualValues(t, 1, stats.TotalRequests)
	require.Equal(t, log.ActualCost, stats.TotalActualCost)
	rows, _, _, err := NewCustomerUsageRepository(integrationDB).Sync(ctx, UsageLogFilters{UserID: user.ID}, service.UsageSyncPosition{}, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Zero(t, rows[0].APIKeyID)
	require.Empty(t, rows[0].KeyName)
	require.Equal(t, endpoint, rows[0].Endpoint)

	// A retry across the individual and batch settlement paths charges once.
	billing := NewUsageBillingRepository(client, integrationDB)
	cmd := &service.UsageBillingCommand{
		RequestID: log.RequestID, UserID: user.ID, AccountID: account.ID, BalanceCost: log.ActualCost,
	}
	result, err := billing.Apply(ctx, cmd)
	require.NoError(t, err)
	require.True(t, result.Applied)
	outcomes, err := billing.ApplyBatch(ctx, []*service.UsageBillingCommand{cmd})
	require.NoError(t, err)
	require.Len(t, outcomes, 1)
	require.NoError(t, outcomes[0].Err)
	require.False(t, outcomes[0].Result.Applied)
	var balance float64
	var keyCount int
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT balance, (SELECT COUNT(*) FROM api_keys WHERE user_id=$1)
		FROM users WHERE id=$1`, user.ID).Scan(&balance, &keyCount))
	require.Equal(t, user.Balance-log.ActualCost, balance)
	require.Zero(t, keyCount)

	// The keyless exception only covers the bot endpoint with a real owner.
	for _, invalid := range []struct{ owner, endpoint any }{
		{user.ID, "/v1/images/generations"}, {user.ID, nil}, {nil, endpoint},
	} {
		_, err := integrationDB.ExecContext(ctx, `UPDATE usage_logs SET user_id=$1, inbound_endpoint=$2 WHERE id=$3`,
			invalid.owner, invalid.endpoint, retry.ID)
		require.ErrorContains(t, err, "usage_logs_actor_check")
	}
}

func TestQQBotImageSubscriptionWithoutKey(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	user := mustCreateUser(t, client, &service.User{Balance: 10})
	group := mustCreateGroup(t, client, &service.Group{
		Name: uuid.NewString(), Platform: service.PlatformOpenAI, SubscriptionType: service.SubscriptionTypeSubscription,
	})
	sub := mustCreateSubscription(t, client, &service.UserSubscription{UserID: user.ID, GroupID: group.ID})
	billing := NewUsageBillingRepository(client, integrationDB)
	cmd := &service.UsageBillingCommand{
		RequestID: uuid.NewString(), UserID: user.ID, SubscriptionID: &sub.ID, SubscriptionCost: 0.75,
	}
	outcomes, err := billing.ApplyBatch(ctx, []*service.UsageBillingCommand{cmd})
	require.NoError(t, err)
	require.Len(t, outcomes, 1)
	require.NoError(t, outcomes[0].Err)
	require.True(t, outcomes[0].Result.Applied)
	retry, err := billing.Apply(ctx, cmd)
	require.NoError(t, err)
	require.False(t, retry.Applied)
	var used, balance float64
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT s.daily_usage_usd, u.balance
		FROM user_subscriptions s JOIN users u ON u.id=s.user_id WHERE s.id=$1`, sub.ID).Scan(&used, &balance))
	require.Equal(t, cmd.SubscriptionCost, used)
	require.Equal(t, user.Balance, balance)
}
