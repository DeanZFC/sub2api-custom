package service

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSIWCDiagnosticsNoPayload(t *testing.T) {
	body := []byte(`{
		"instructions":"private rules",
		"tools":[{"type":"function","name":"private_fn"}],
		"input":[
			{"role":"user","content":[{"type":"input_text","text":"你好"},{"type":"input_image","image_url":"private image"}]},
			{"type":"function_call_output","call_id":"private id","output":"private output"},
			{"type":"reasoning","encrypted_content":"private cipher"},
			{"type":"private type","content":"private text"},
			{"type":"additional_tools","tools":[{"type":"custom","name":"private name"}]},
			{"type":"item_reference","id":"private reference"}
		]
	}`)
	var request map[string]any
	require.NoError(t, decodeOpenAIJSONUseNumber(body, &request))
	s := inspectSIWCRequest(body, request)
	require.True(t, s.Complete)
	require.Equal(t, len(body), s.TotalBytes)
	require.Equal(t, 6, s.InputCount)
	require.Len(t, s.Items, 6)
	require.Equal(t, "message", s.Items[0].Type)
	require.Equal(t, "unknown", s.Items[3].Type)
	require.Equal(t, "item_reference", s.Items[5].Type)
	require.Equal(t, siwcInputStats{Index: 2, Type: "reasoning", Encrypted: true, Bytes: len("reasoningprivate cipher")}, s.Items[2])
	require.Equal(t, len("private cipher"), s.EncryptedBytes)
	require.Equal(t, 1, s.EncryptedCount)
	require.Equal(t, len("private rules"), s.InstructionBytes)
	require.Equal(t, len("private image"), s.AttachmentBytes)
	require.Equal(t, len("private output"), s.ToolOutputBytes)
	require.Equal(t, len("你好private text"), s.TextBytes)
	require.Equal(t, len("functionprivate_fncustomprivate name"), s.ToolBytes)
	safe, err := json.Marshal(s)
	require.NoError(t, err)
	require.NotContains(t, string(safe), "private")
	require.NotContains(t, string(safe), "你好")
}

func TestSIWCDiagnosticsBudgets(t *testing.T) {
	input := make([]any, siwcInputLimit+1)
	input[siwcDetailLimit] = map[string]any{"type": "reasoning", "encrypted_content": "cipher"}
	s := inspectSIWCRequest(nil, map[string]any{"input": input[:siwcInputLimit]})
	require.True(t, s.Complete)
	require.Len(t, s.Items, siwcDetailLimit)
	require.Equal(t, 1, s.EncryptedCount)
	s = inspectSIWCRequest(nil, map[string]any{"input": input})
	require.False(t, s.Complete)
	require.Equal(t, len(input), s.InputCount)
	require.Len(t, s.Items, siwcDetailLimit)

	var deep any = "hidden"
	for i := 0; i <= siwcDepthLimit; i++ {
		deep = []any{deep}
	}
	for _, oversized := range []any{deep, make([]any, siwcNodeLimit+1)} {
		s = inspectSIWCRequest(nil, map[string]any{"input": []any{oversized}})
		require.False(t, s.Complete)
		require.Zero(t, s.InputBytes)
	}
}

// Model the already-decoded file_data string using an immutable view into
// a single fixture buffer. No production decode is needed to test inspection.
func siwcLargeDiagnosticFixture() ([]byte, map[string]any) {
	const prefix = `{"input":[{"type":"input_file","file_data":"`
	const suffix = `"}]}`
	body := bytes.Repeat([]byte{'x'}, 7073*(1<<20)/100)
	copy(body, prefix)
	copy(body[len(body)-len(suffix):], suffix)
	value := openAIWSPayloadStringView(body[len(prefix) : len(body)-len(suffix)])
	return body, map[string]any{"input": []any{map[string]any{"type": "input_file", "file_data": value}}}
}

func TestSIWCDiagnosticsLargeFile(t *testing.T) {
	body, request := siwcLargeDiagnosticFixture()
	s := inspectSIWCRequest(body, request)
	require.True(t, s.Complete)
	require.Equal(t, len(body), s.TotalBytes)
	require.Equal(t, len(body)-len(`{"input":[{"type":"input_file","file_data":""}]}`), s.AttachmentBytes)
	require.Equal(t, s.AttachmentBytes+len("input_file"), s.InputBytes)
	require.Equal(t, s.InputBytes, s.Items[0].Bytes)
}

func BenchmarkSIWCDiagnosticsLargeFile(b *testing.B) {
	body, request := siwcLargeDiagnosticFixture()
	b.ReportAllocs()
	for b.Loop() {
		inspectSIWCRequest(body, request)
	}
}
