package service

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type groupProbeUsageBudget struct {
	QualityOperationsRepository
	admissions int64
	deny       bool
	retryWrite bool
	writes     []ScheduledTestUsage
}

func (b *groupProbeUsageBudget) ReserveQualityProbe(_ context.Context, account, _ int64, _ bool, _ string) (*QualityProbeReservation, error) {
	if b.deny {
		return nil, &QualityDeferredError{Reason: "budget", Until: time.Now().Add(time.Hour)}
	}
	b.admissions++
	return &QualityProbeReservation{ID: b.admissions, AccountID: account}, nil
}
func (b *groupProbeUsageBudget) SettleQualityProbe(context.Context, *QualityProbeReservation, QualityProbeOutcome) error {
	return nil
}
func (b *groupProbeUsageBudget) RecordScheduledTestUsage(ctx context.Context, u ScheduledTestUsage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.writes = append(b.writes, u)
	if b.retryWrite {
		b.retryWrite = false
		return errors.New("lost commit acknowledgement")
	}
	return nil
}

func sendGroupProbeAttempt(t *testing.T, ctx context.Context, status int) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://upstream.example", nil)
	require.NoError(t, err)
	release, err := PrepareGroupProbeTransport(req, func() {})
	require.NoError(t, err)
	release()
	ObserveGroupProbeTransport(ctx, &http.Response{StatusCode: status}, nil)
}

func TestGroupProbeUsageWaitsForStreamValidation(t *testing.T) {
	for _, detail := range []string{"", "incomplete_stream", "empty_response"} {
		t.Run("terminal_"+detail, func(t *testing.T) {
			b := &groupProbeUsageBudget{}
			meter := NewGroupProbeMeter(b, NewBillingService(&config.Config{}, nil), nil, 43, "public-model")
			ctx, ok := meter.Begin(context.Background(), &Account{ID: 7, Platform: PlatformOpenAI, RateMultiplier: new(0.25)}, 100)
			require.True(t, ok)
			sendGroupProbeAttempt(t, ctx, 200)
			meter.ObserveOpenAI(ctx, &OpenAIForwardResult{
				Model: "public-model", UpstreamModel: "gpt-6.2-sol", FirstTokenMs: new(1200),
				Usage: OpenAIUsage{InputTokens: 100, OutputTokens: 10, CacheReadInputTokens: 40, CacheReadKnown: true},
			}, nil)
			require.Empty(t, b.writes, "HTTP 200 alone does not establish a valid completed probe")
			result := GroupProbeResult{Success: detail == "", Detail: detail}
			meter.RecordUsage(result, 200)
			meter.RecordUsage(result, 200)
			require.Len(t, b.writes, 1)
			u := b.writes[0]
			require.Equal(t, "group_probe", u.Source)
			require.Equal(t, int64(7), u.AccountID)
			require.Equal(t, []int64{43}, u.GroupIDs)
			require.Equal(t, "public-model", u.Model)
			require.Equal(t, "gpt-6.2-sol", u.Attempt.UpstreamModel)
			require.True(t, u.Stream)
			require.Equal(t, 200, u.Attempt.HTTPStatus)
			require.Equal(t, detail, u.Attempt.FailureKind)
			require.Equal(t, new(1200.0), u.Attempt.FirstTokenMS)
			require.Positive(t, *u.Attempt.DurationMS)
			require.Equal(t, 60, u.Tokens.InputTokens)
			require.Equal(t, new(int64(100)), u.Attempt.InputTokens)
			require.Equal(t, new(int64(40)), u.Attempt.CacheReadTokens)
			require.Positive(t, u.Cost.TotalCost)
			require.Zero(t, u.Cost.ActualCost)
			require.Equal(t, u.Cost.TotalCost, *u.AccountStatsCost)
			require.Equal(t, 0.25, u.AccountRateMultiplier)
			require.InDelta(t, *u.AccountStatsCost*0.25, *meter.Result.EstimatedCost, 1e-12)
		})
	}
}

func TestGroupProbeUsageKeepsMissingTelemetryUnknown(t *testing.T) {
	for _, tokens := range []OpenAIUsage{{}, {InputTokens: 5, OutputTokens: 2}, {CacheReadKnown: true}} {
		b := &groupProbeUsageBudget{}
		meter := NewGroupProbeMeter(b, nil, nil, 43, "public-model")
		ctx, ok := meter.Begin(context.Background(), &Account{ID: 7, Platform: PlatformOpenAI}, 100)
		require.True(t, ok)
		meter.ObserveOpenAI(ctx, &OpenAIForwardResult{UpstreamModel: "actual-model", Usage: tokens}, nil)
		meter.RecordUsage(GroupProbeResult{Success: true, FirstTokenMS: new(250)}, 200)
		require.Len(t, b.writes, 1)
		u := b.writes[0]
		require.Equal(t, "", u.Attempt.FailureKind)
		require.Equal(t, "actual-model", u.Attempt.UpstreamModel)
		require.InDelta(t, 250, *u.Attempt.FirstTokenMS, 1)
		if tokens.CacheReadKnown {
			require.Equal(t, new(int64(0)), u.Attempt.CacheReadTokens)
		} else {
			require.Nil(t, u.Attempt.CacheReadTokens)
		}
		if tokens.InputTokens == 0 && !tokens.CacheReadKnown {
			require.Nil(t, u.Attempt.InputTokens)
		}
	}
}

func TestGroupProbeUsageSeparatesPhysicalRetriesAndAccountFailover(t *testing.T) {
	b := &groupProbeUsageBudget{}
	meter := NewGroupProbeMeter(b, nil, nil, 43, "public-model")
	ctx, ok := meter.Begin(context.Background(), &Account{ID: 7, Platform: PlatformOpenAI}, 100)
	require.True(t, ok)
	sendGroupProbeAttempt(t, ctx, 503)
	sendGroupProbeAttempt(t, ctx, 429)
	meter.ObserveOpenAI(ctx, nil, &UpstreamFailoverError{StatusCode: 429})
	ctx, ok = meter.Begin(context.Background(), &Account{ID: 8, Platform: PlatformOpenAI}, 100)
	require.True(t, ok)
	sendGroupProbeAttempt(t, ctx, 200)
	meter.ObserveOpenAI(ctx, &OpenAIForwardResult{Usage: OpenAIUsage{InputTokens: 4, OutputTokens: 1}}, nil)
	meter.RecordUsage(GroupProbeResult{Success: true}, 200)
	require.Len(t, b.writes, 3)
	for i, u := range b.writes {
		require.Equal(t, int64(i+1), u.ReservationID)
		require.Equal(t, []int64{43}, u.GroupIDs)
	}
	require.Equal(t, int64(7), b.writes[0].AccountID)
	require.Equal(t, int64(7), b.writes[1].AccountID)
	require.Equal(t, int64(8), b.writes[2].AccountID)
	require.Equal(t, 503, b.writes[0].Attempt.HTTPStatus)
	require.Equal(t, 429, b.writes[1].Attempt.HTTPStatus)
	require.NotEmpty(t, b.writes[0].Attempt.FailureKind)
	require.NotEmpty(t, b.writes[1].Attempt.FailureKind)
	require.Empty(t, b.writes[2].Attempt.FailureKind)
	require.True(t, meter.Result.Switched)
}

func TestGroupProbeUsagePersistsTimeoutWithStableIdentity(t *testing.T) {
	b := &groupProbeUsageBudget{retryWrite: true}
	meter := NewGroupProbeMeter(b, nil, nil, 43, "public-model")
	owner, cancel := context.WithCancel(context.Background())
	ctx, ok := meter.Begin(owner, &Account{ID: 7, Platform: PlatformOpenAI}, 100)
	require.True(t, ok)
	sendGroupProbeAttempt(t, ctx, 200)
	cancel()
	meter.ObserveOpenAI(ctx, nil, context.DeadlineExceeded)
	meter.RecordUsage(GroupProbeResult{Detail: "timeout"}, 200)
	require.Len(t, b.writes, 2)
	require.Equal(t, b.writes[0].ReservationID, b.writes[1].ReservationID)
	require.Equal(t, "timeout", b.writes[1].Attempt.FailureKind)
}

func TestGroupProbeUsageDoesNotInventUnsentRequests(t *testing.T) {
	for _, denied := range []bool{false, true} {
		b := &groupProbeUsageBudget{deny: denied}
		meter := NewGroupProbeMeter(b, nil, nil, 43, "public-model")
		ctx, _ := meter.Begin(context.Background(), &Account{ID: 7, Platform: PlatformOpenAI}, 100)
		meter.ObserveOpenAI(ctx, nil, errors.New("failed before transport"))
		meter.RecordUsage(meter.Result, 503)
		require.Empty(t, b.writes)
	}
}

func TestGroupProbeUsageRetryTimingUsesCurrentAttempt(t *testing.T) {
	b := &groupProbeUsageBudget{}
	meter := NewGroupProbeMeter(b, nil, nil, 43, "public-model")
	ctx, ok := meter.Begin(context.Background(), &Account{ID: 7, Platform: PlatformOpenAI}, 100)
	require.True(t, ok)
	sendGroupProbeAttempt(t, ctx, 400)
	sendGroupProbeAttempt(t, ctx, 200)
	meter.usage.Attempt.StartedAt = time.Now().Add(-500 * time.Millisecond)
	meter.ObserveOpenAI(ctx, &OpenAIForwardResult{FirstTokenMs: new(1300), Duration: 1500 * time.Millisecond}, nil)
	meter.RecordUsage(GroupProbeResult{Success: true}, 200)
	require.Len(t, b.writes, 2)
	require.InDelta(t, 300, *b.writes[1].Attempt.FirstTokenMS, 20)
	require.LessOrEqual(t, *b.writes[1].Attempt.FirstTokenMS, *b.writes[1].Attempt.DurationMS)
}
