package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func siwcReductionFixture(outputs ...any) []any {
	input := []any{map[string]any{"role": "user", "content": "first"}}
	for i, output := range outputs {
		id := fmt.Sprintf("private_call_%d", i)
		input = append(input,
			map[string]any{"type": "function_call", "name": "read", "arguments": "{}", "call_id": id},
			map[string]any{"type": "function_call_output", "call_id": id, "output": output},
		)
	}
	return append(input,
		map[string]any{"type": "message", "role": "assistant", "phase": "final_answer", "content": []any{map[string]any{"type": "output_text", "text": "done"}}},
		map[string]any{"role": "user", "content": "next"},
	)
}

func TestSIWCHistoryReductionPreservesCompleteSourceAndCurrentTurn(t *testing.T) {
	long := strings.Repeat("tool line\n", 10000)
	different := long[:len(long)-1] + "!"
	input := siwcReductionFixture(long, long, long, different)
	input[3] = map[string]any{"type": "custom_tool_call", "name": "read", "input": "file", "call_id": "private_call_1"}
	input[4].(map[string]any)["type"] = "custom_tool_call_output"
	input = append(input,
		map[string]any{"role": "developer", "content": long},
		map[string]any{"type": "reasoning", "encrypted_content": long},
		map[string]any{"type": "function_call", "name": "read", "call_id": "last"},
		map[string]any{"type": "function_call_output", "call_id": "last", "output": long},
		map[string]any{"role": "assistant", "content": "final reply with no follow-up yet"},
	)
	req := map[string]any{"input": input}
	before, err := json.Marshal(req)
	require.NoError(t, err)
	reduction := reduceSIWCHistory(req, 2*siwcHistoryThreshold, false)
	require.Equal(t, 2, reduction.Deduplicated)
	require.Zero(t, reduction.Excerpted)
	after, err := json.Marshal(req)
	require.NoError(t, err)
	require.Equal(t, len(before)-len(after), reduction.SavedBytes+2*strings.Count(long, "\n"))
	for _, index := range []int{4, 6} {
		output := input[index].(map[string]any)["output"].(string)
		require.Contains(t, output, "identical to input[2].output")
		require.NotContains(t, output, "private")
	}
	require.Zero(t, reduceSIWCHistory(req, 2*siwcHistoryThreshold, true))
	for _, index := range []int{4, 6} {
		input[index].(map[string]any)["output"] = long
	}
	restored, err := json.Marshal(req)
	require.NoError(t, err)
	require.True(t, bytes.Equal(before, restored))
}

func TestSIWCHistoryReductionOptInExcerpts(t *testing.T) {
	repeated := strings.Repeat("repeated\n", 10000)
	unique := "first" + strings.Repeat("长🧪", siwcHistoryThreshold/7) + "last"
	input := siwcReductionFixture(repeated, repeated, unique, "small")
	req := map[string]any{"input": input}
	reduction := reduceSIWCHistory(req, 2*siwcHistoryThreshold, true)
	require.Equal(t, 1, reduction.Deduplicated)
	require.Equal(t, 1, reduction.Excerpted)
	require.Equal(t, repeated, input[2].(map[string]any)["output"])
	marker := input[4].(map[string]any)["output"].(string)
	require.Contains(t, marker, "input[2].output")
	excerpt := input[6].(map[string]any)["output"].(string)
	require.True(t, utf8.ValidString(excerpt))
	require.LessOrEqual(t, len(excerpt), siwcHistoryOutputLimit)
	head, notice, ok := strings.Cut(excerpt, "\n")
	require.True(t, ok)
	notice, tail, ok := strings.Cut(notice, "\n")
	require.True(t, ok)
	require.True(t, strings.HasPrefix(unique, head) && strings.HasSuffix(unique, tail))
	require.Greater(t, min(len(head), len(tail)), 32000)
	require.Contains(t, notice, fmt.Sprintf("%d of %d UTF-8 bytes omitted", len(unique)-len(head)-len(tail), len(unique)))
	require.Equal(t, len(unique)+len(repeated)-len(excerpt)-len(marker), reduction.SavedBytes)
	require.Equal(t, "small", input[8].(map[string]any)["output"])
}

func TestSIWCHistoryReductionOnlyUniqueOldTextCountsTowardsExcerpts(t *testing.T) {
	large := strings.Repeat("a", siwcHistoryThreshold)
	almost := large[:len(large)-1]
	input := siwcReductionFixture(large, large, large, almost)
	input = append(input,
		map[string]any{"type": "function_call", "name": "read", "call_id": "last"},
		map[string]any{"type": "function_call_output", "call_id": "last", "output": large},
	)
	req := map[string]any{"input": input, "instructions": large}
	reduction := reduceSIWCHistory(req, 6*siwcHistoryThreshold, true)
	require.Equal(t, 2, reduction.Deduplicated)
	require.Zero(t, reduction.Excerpted)
	require.Equal(t, almost, input[8].(map[string]any)["output"])

	// Exactly at the threshold, process the oldest first and stop early.
	last := strings.Repeat("b", siwcHistoryOutputLimit*2)
	first := large[:len(large)-len(last)]
	input = siwcReductionFixture(first, last)
	req = map[string]any{"input": input}
	require.Zero(t, reduceSIWCHistory(req, siwcHistoryThreshold, false))
	reduction = reduceSIWCHistory(req, siwcHistoryThreshold, true)
	require.Equal(t, 1, reduction.Excerpted)
	require.Contains(t, input[2].(map[string]any)["output"], "UTF-8 bytes omitted")
	require.Equal(t, last, input[4].(map[string]any)["output"])

	// One byte less of eligible text, despite a large non-tool payload.
	input = siwcReductionFixture(first[1:], last)
	req = map[string]any{"input": input, "instructions": large}
	require.Zero(t, reduceSIWCHistory(req, 2*siwcHistoryThreshold, true))

	input = siwcReductionFixture(large, large)
	reduction = reduceSIWCHistory(map[string]any{"input": input}, 2*siwcHistoryThreshold, true)
	require.Equal(t, 1, reduction.Deduplicated)
	require.Zero(t, reduction.Excerpted)
	require.Equal(t, large, input[2].(map[string]any)["output"])
}

func TestSIWCHistoryReductionSkipsProtectedHistory(t *testing.T) {
	text := strings.Repeat("long line\n", 10000)
	for _, test := range []struct {
		name   string
		mutate func([]any) []any
	}{
		{"no earlier user", func(in []any) []any { return in[1:] }},
		{"no later user", func(in []any) []any { return in[:4] }},
		{"steering", func(in []any) []any { return append(in[:3], in[4]) }},
		{"commentary", func(in []any) []any { in[3].(map[string]any)["phase"] = "commentary"; return in }},
		{"blank reply", func(in []any) []any { in[3].(map[string]any)["content"] = "  "; return in }},
		{"empty parts", func(in []any) []any { in[3].(map[string]any)["content"] = []any{}; return in }},
		{"incomplete", func(in []any) []any { in[3].(map[string]any)["status"] = "incomplete"; return in }},
		{"unfinished call", func(in []any) []any { in[1].(map[string]any)["status"] = "in_progress"; return in }},
		{"encrypted arguments", func(in []any) []any { in[1].(map[string]any)["encrypted_function_args"] = "opaque"; return in }},
		{"encrypted output", func(in []any) []any { in[2].(map[string]any)["encrypted_content"] = "opaque"; return in }},
		{"extra output metadata", func(in []any) []any { in[2].(map[string]any)["annotations"] = []any{}; return in }},
		{"referenced result", func(in []any) []any {
			in[2].(map[string]any)["id"] = "result"
			return append(in, map[string]any{"type": "item_reference", "id": "result"})
		}},
		{"compaction", func(in []any) []any {
			return append(in, map[string]any{"type": "compaction_summary", "encrypted_content": "opaque"})
		}},
		{"orphan", func(in []any) []any { return append(in[:1], in[2:]...) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := test.mutate(siwcReductionFixture(text))
			require.Empty(t, siwcHistoricalOutputs(input))
			req := map[string]any{"input": input}
			before, err := json.Marshal(req)
			require.NoError(t, err)
			require.Zero(t, reduceSIWCHistory(req, 2*siwcHistoryThreshold, true))
			after, err := json.Marshal(req)
			require.NoError(t, err)
			require.True(t, bytes.Equal(before, after))
		})
	}
}

func TestSIWCHistoryReductionDistinguishesSteeringFromTurnBoundaries(t *testing.T) {
	text := strings.Repeat("log entry\n", 10000)
	input := siwcReductionFixture(text, text)
	input = input[:len(input)-1]
	input = append(input,
		map[string]any{"type": "function_call", "name": "read", "call_id": "steered"},
		map[string]any{"type": "function_call_output", "call_id": "steered", "output": text},
		map[string]any{"role": "user", "content": "also read the next file"},
		map[string]any{"type": "function_call", "name": "read", "call_id": "new"},
		map[string]any{"type": "function_call_output", "call_id": "new", "output": text},
	)
	require.Empty(t, siwcHistoricalOutputs(input), "a tool step after the apparent final answer keeps the turn open")
	reduction := reduceSIWCHistory(map[string]any{"input": input}, siwcHistoryThreshold, true)
	require.Zero(t, reduction)
	require.Equal(t, text, input[2].(map[string]any)["output"])
	require.Equal(t, text, input[4].(map[string]any)["output"])
	require.Equal(t, text, input[10].(map[string]any)["output"])
}

func TestSIWCHistoryReductionRequiresExplicitFinalEvidence(t *testing.T) {
	text := strings.Repeat("log entry\n", 10000)
	input := siwcReductionFixture(text)
	for _, final := range []map[string]any{
		{"role": "assistant", "content": "done"},
		{"role": "assistant", "status": "in_progress", "phase": "final_answer", "content": "done"},
		{"role": "assistant", "status": "incomplete", "phase": "final_answer", "content": "done"},
		{"role": "assistant", "status": "completed", "phase": "commentary", "content": "done"},
	} {
		input[3] = final
		require.Empty(t, siwcHistoricalOutputs(input))
	}
	input[3] = map[string]any{"role": "assistant", "status": "completed", "content": "done"}
	require.Equal(t, []int{2}, siwcHistoricalOutputs(input))
}

func TestSIWCHistoryReductionGatesAndStructuredOutputs(t *testing.T) {
	text := strings.Repeat("x", 2*siwcHistoryOutputLimit)
	input := siwcReductionFixture(text, text)
	require.Zero(t, reduceSIWCHistory(map[string]any{"input": input}, siwcHistoryThreshold-1, true))
	require.Zero(t, reduceSIWCHistory(map[string]any{"input": input, "previous_response_id": "resp_1"}, siwcHistoryThreshold, true))
	require.Zero(t, reduceSIWCHistory(map[string]any{"input": input, "generate": false}, siwcHistoryThreshold, true))
	require.Zero(t, reduceSIWCHistory(map[string]any{"input": append(input, make([]any, siwcHistoryItemLimit)...)}, siwcHistoryThreshold, true))
	for _, output := range []any{
		[]any{map[string]any{"type": "input_file", "file_data": text}},
		[]any{map[string]any{"type": "input_text", "text": text}},
		"  {\"key\":\"" + text + "\"}", "[\"" + text + "\"]", "\"" + text + "\"",
		"\ufeff {\"key\":\"" + text + "\"}", "<result>" + text + "</result>",
		"DATA:image/png;base64," + text, "gAAAAA" + text + "==", text + "\x00",
	} {
		req := map[string]any{"input": siwcReductionFixture(output, output)}
		require.Zero(t, reduceSIWCHistory(req, 2*siwcHistoryThreshold, true))
	}
}

func TestSIWCHistoryAgentDetectionBudget(t *testing.T) {
	items := make([]any, siwcHistoryItemLimit+1)
	require.True(t, siwcHistoryContainsAgent(map[string]any{"input": items}))
	req := map[string]any{"input": items[:siwcHistoryItemLimit]}
	require.False(t, siwcHistoryContainsAgent(req))
	items[siwcHistoryItemLimit-1] = map[string]any{"type": "agent_message"}
	require.True(t, siwcHistoryContainsAgent(req))
}

func BenchmarkSIWCHistoryReduction(b *testing.B) {
	const size = 7073 * (1 << 20) / 100
	text := strings.Repeat("x", size)
	b.SetBytes(size)
	b.ReportAllocs()
	for b.Loop() {
		reduceSIWCHistory(map[string]any{"input": siwcReductionFixture(text)}, size, true)
	}
}
