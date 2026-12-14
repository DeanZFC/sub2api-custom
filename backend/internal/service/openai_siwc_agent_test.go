package service

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

const siwcAgentTestHeader = `Message Type: NEW_TASK\nTask name: /root/alpha_task\nSender: /root\nPayload:\n`

func siwcAgentTestTask(payload string) string {
	return `{"type":"agent_message","id":"amsg_1","author":"/root","recipient":"/root/alpha_task","content":[` +
		`{"type":"input_text","text":"` + siwcAgentTestHeader + `"},{"type":"encrypted_content","encrypted_content":"` + payload + `"}]}`
}

func TestSIWCAgentPlaintextReplay(t *testing.T) {
	const native = `{"type":"reasoning","id":"rs_1","encrypted_content":"gAAAAABopaque==","summary":[]}`
	const request = `"model":"gpt-5.1","input":[
		{"role":"user","content":"start"},
		{"type":"agent_message","id":"amsg_0","role":"system","content":"  Task\n"},
		` + native + `,
		{"type":"function_call","call_id":"call_1","name":"lookup","arguments":"{}"},
		{"type":"function_call_output","call_id":"call_1","output":"found"},
		{"type":"agent_message","author":"/root/alpha_task","recipient":"/root","role":"developer","content":[
			{"type":"input_text","text":"Message Type: FINAL_ANSWER\n"},
			{"type":"text","text":"Result: "},{"type":"output_text","text":"ALPHA "}]},`
	const payload = "Reply with the single word: ALPHA"
	for _, prefix := range []string{`{`, `{"type":"response.create",`} {
		body := prefix + request + siwcAgentTestTask(payload) + "," + siwcAgentTestTask("检查结果。") + "]}"
		original := []byte(body)
		out, err := normalizeSIWCRequest(original, len(prefix) > 1, "")
		require.NoError(t, err)
		require.Equal(t, body, string(original))
		require.Len(t, gjson.GetBytes(out, "input").Array(), 8)
		for _, path := range []string{"input.0", "input.2", "input.3", "input.4"} {
			require.JSONEq(t, gjson.Get(body, path).Raw, gjson.GetBytes(out, path).Raw)
		}
		for path, content := range map[string]string{
			"input.1": `  Task\n`,
			"input.5": `Message Type: FINAL_ANSWER\nResult: ALPHA `,
			"input.6": siwcAgentTestHeader + payload,
			"input.7": siwcAgentTestHeader + "检查结果。",
		} {
			require.JSONEq(t, `{"type":"message","role":"user","content":"`+content+`"}`, gjson.GetBytes(out, path).Raw)
		}
	}
}

func TestSIWCAgentRejectsAmbiguousHistory(t *testing.T) {
	const task = "secret plain text"
	for name, item := range map[string]string{
		"missing":           `{"type":"agent_message"}`,
		"blank":             `{"type":"agent_message","content":" \n"}`,
		"empty":             `{"type":"agent_message","content":[]}`,
		"object":            `{"type":"agent_message","content":{"text":"secret"}}`,
		"unknown metadata":  `{"type":"agent_message","content":"ok","secret":{"payload":"secret"}}`,
		"top level cipher":  `{"type":"agent_message","content":"ok","encrypted_content":"secret"}`,
		"invalid metadata":  `{"type":"agent_message","role":{"name":"system"},"content":"ok"}`,
		"image":             `{"type":"agent_message","content":[{"type":"input_text","text":"ok"},{"type":"input_image","image_url":"secret"}]}`,
		"mixed part":        `{"type":"agent_message","content":[{"type":"text","text":"ok","encrypted_content":"secret"}]}`,
		"malformed part":    `{"type":"agent_message","content":[{"type":"text","text":42}]}`,
		"missing envelope":  `{"type":"agent_message","content":[{"type":"encrypted_content","encrypted_content":"secret plain text"}]}`,
		"wrong sender":      strings.Replace(siwcAgentTestTask(task), "Sender: /root", "Sender: /other", 1),
		"wrong destination": strings.Replace(siwcAgentTestTask(task), "Task name: /root/alpha_task", "Task name: /root", 1),
		"opaque":            siwcAgentTestTask("gAAAAABsecret=="),
		"mixed ciphertext":  siwcAgentTestTask("secret plain text gAAAAABopaque=="),
		"binary":            siwcAgentTestTask(`secret plain text\u0000`),
		"ambiguous":         siwcAgentTestTask("secret"),
		"encoded":           siwcAgentTestTask("YWJjZGVmZ2hpamtsbW5vcA=="),
		"extra payload":     strings.Replace(siwcAgentTestTask(task), "]}", `,{"type":"text","text":"secret"}]}`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			log := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.AddSync(&logs), zap.InfoLevel))
			ctx := logger.IntoContext(context.Background(), log)
			body := []byte(`{"type":"response.create","input":[{"role":"user","content":"secret"},` + item + `]}`)
			for _, history := range []*siwcWSHistory{nil, {}} {
				out, err := prepareSIWCRequest(ctx, nil, body, history)
				require.Error(t, err)
				require.Nil(t, out)
				code, param := siwcErrorFields(err)
				require.Equal(t, "opaque_history", code)
				require.Equal(t, "input[1]", param)
				require.NotContains(t, err.Error(), "secret")
				require.NotContains(t, logs.String(), "secret")
				require.Contains(t, logs.String(), `"type":"agent_message"`)
				require.Contains(t, logs.String(), "siwc_opaque_history")
				if strings.Contains(item, "encrypted_content") {
					require.Contains(t, logs.String(), `"encrypted_count":1`)
				}
			}
		})
	}
}

func TestSIWCAgentReferenceRejected(t *testing.T) {
	const item = `{"type":"agent_message","id":"amsg_secret","content":"ok"}`
	const ref = `{"type":"item_reference","id":"amsg_secret"}`
	for _, prefix := range []string{`{"type":"response.create",`, `{"type":"response.create","previous_response_id":"resp_1",`} {
		for items, path := range map[string]string{item + "," + ref: "input[1]", ref + "," + item: "input[0]"} {
			out, err := normalizeSIWCRequest([]byte(prefix+`"input":[`+items+"]}"), true, "resp_1")
			require.Error(t, err)
			require.Nil(t, out)
			code, param := siwcErrorFields(err)
			require.Equal(t, "unresolved_reference", code)
			require.Equal(t, path, param)
			require.NotContains(t, err.Error(), "secret")
		}
	}
}
