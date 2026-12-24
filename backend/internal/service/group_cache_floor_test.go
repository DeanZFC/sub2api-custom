//go:build unit

package service

import (
	"math"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGroupCacheControlFloorAndCeiling(t *testing.T) {
	key := cacheControlTestKey(90)
	key.Group.CacheHitRateFloor = 60
	key.Group.CacheHitRateJitter = new(0.0)
	for _, tc := range []struct {
		name                 string
		input, reads, writes int
		known, zero          bool
		want                 int
	}{
		{"below", 10000, 1000, 0, true, false, 6000},
		{"above", 10000, 9900, 0, true, false, 9000},
		{"unchanged", 10000, 7000, 200, true, false, 7000},
		{"zero disabled", 10000, 0, 0, true, false, 0},
		{"confirmed zero", 10000, 0, 0, true, true, 6000},
		{"no telemetry", 10000, 0, 0, false, true, 0},
		{"ambiguous telemetry", 10000, 100, 0, false, true, 100},
		{"writes protected", 10000, 100, 4800, true, true, 5200},
		{"invalid writes", 10000, 100, 9990, true, true, 100},
		{"invalid reads", 10000, 10001, 0, true, true, 10001},
		{"round floor up", 7, 1, 0, true, true, 5},
		{"round limit down", 7, 7, 0, true, true, 6},
		{"empty", 0, 0, 0, true, true, 0},
		{"huge", math.MaxInt, 1, 0, true, true, math.MaxInt - scaleTokenCount(math.MaxInt, 4, 10)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key.Group.CacheCompensateZero = tc.zero
			u := OpenAIUsage{InputTokens: tc.input, CacheReadInputTokens: tc.reads, CacheCreationInputTokens: tc.writes, OutputTokens: 77, CacheReadKnown: tc.known}
			want := u
			want.CacheReadInputTokens = tc.want
			for range 2 {
				u.controlCacheReads(key, "same")
				require.Equal(t, want, u)
			}
		})
	}
}

func TestGroupCacheControlFloorJitterAndRounding(t *testing.T) {
	key := cacheControlTestKey(100)
	key.Group.CacheHitRateFloor = 60.25
	key.Group.CacheHitRateJitter = new(2.5)
	seen := map[int]bool{}
	for i := range 512 {
		id := strconv.Itoa(i)
		n := controlledCacheReads(key, id, 10000, 100)
		require.GreaterOrEqual(t, n, 6025)
		require.LessOrEqual(t, n, 6275)
		require.Equal(t, n, controlledCacheReads(key, id, 10000, 100))
		require.Equal(t, n, controlledCacheReads(key, id, 10000, n))
		require.Equal(t, 6026, controlledCacheReads(key, id, 10000, 6026))
		require.Equal(t, 9999, controlledCacheReads(key, id, 10000, 9999))
		seen[n] = true
	}
	require.Greater(t, len(seen), 100)
	key.Group.CacheHitRateLimit = 60.30
	for i := range 128 {
		n := controlledCacheReads(key, strconv.Itoa(i), 10000, 10)
		require.GreaterOrEqual(t, n, 6025)
		require.LessOrEqual(t, n, 6030)
	}
	key.Group.CacheHitRateLimit = 60.25
	key.Group.CacheHitRateJitter = new(0.0)
	require.Equal(t, 5, controlledCacheReads(key, "tiny", 7, 1))
	require.Equal(t, 5, controlledCacheReads(key, "tiny", 7, 7))
}

func TestGroupCacheControlFloorUsesOnlyOrdinaryInputAcrossTurns(t *testing.T) {
	key := cacheControlTestKey(100)
	key.Group.CacheHitRateFloor = 70
	key.Group.CacheHitRateJitter = new(0.0)
	original := []OpenAIUsage{
		{InputTokens: 20, CacheReadInputTokens: 5, CacheReadKnown: true, CacheCreationInputTokens: 15},
		{InputTokens: 30, CacheReadInputTokens: 10, CacheReadKnown: true},
		{InputTokens: 50, CacheReadKnown: true},
	}
	r := OpenAIForwardResult{Model: "gpt-5.1", Usage: OpenAIUsage{InputTokens: 100, CacheReadInputTokens: 15, CacheReadKnown: true, CacheCreationInputTokens: 15}, TurnUsages: original}
	r.controlCacheReads(key, "turns")
	require.Equal(t, 70, r.Usage.CacheReadInputTokens)
	require.Equal(t, 5, r.TurnUsages[0].CacheReadInputTokens)
	require.Equal(t, 25, r.TurnUsages[1].CacheReadInputTokens)
	require.Equal(t, 40, r.TurnUsages[2].CacheReadInputTokens)
	require.Equal(t, 10, original[1].CacheReadInputTokens)
	require.Zero(t, original[2].CacheReadInputTokens)
}
