//go:build integration

package qqbot

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLotteryBonusChancesAccumulateAndSpendOnce(t *testing.T) {
	ctx := context.Background()
	s, db, c, uid, _ := lotteryFixture(t, 0)
	_, err := db.Exec(`INSERT INTO qq_bot_lottery_chance_grants(source_key,user_id,chances) VALUES('legacy:test',$1,2)`, uid)
	require.NoError(t, err)
	state, err := s.LotteryState(ctx, uid)
	require.NoError(t, err)
	require.Equal(t, int64(2), state.Earned)
	require.Equal(t, int64(2), state.BonusChances)
	_, err = db.Exec(`INSERT INTO payment_orders(user_id,amount) VALUES($1,100)`, uid)
	require.NoError(t, err)
	state, err = s.LotteryState(ctx, uid)
	require.NoError(t, err)
	require.Equal(t, int64(2), state.Remaining)
	var wg sync.WaitGroup
	var won, failed atomic.Int32
	for i := range 8 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			result, err := s.drawLottery(ctx, c, Job{ID: fmt.Sprint(i), MemberID: "member", GroupID: "group"})
			if err != nil {
				failed.Add(1)
			}
			if strings.Contains(result, "到账：USD 1.00") {
				won.Add(1)
			}
		}(i)
	}
	wg.Wait()
	require.Zero(t, failed.Load())
	require.Equal(t, int32(2), won.Load())
	state, err = s.LotteryState(ctx, uid)
	require.NoError(t, err)
	require.Zero(t, state.Remaining)
	require.Equal(t, int64(2), state.Used)
}
