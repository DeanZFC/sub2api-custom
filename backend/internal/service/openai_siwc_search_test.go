package service

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const siwcProbeSearch = `{"type":"tool_search","execution":"client","description":"Find a tool","parameters":{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}}`
const siwcProbeCall = `{"type":"tool_search_call","id":"tsc_search","execution":"client","call_id":"call_s","status":"completed","arguments":{"query":"git"}}`
const siwcProbeTool = `{"type":"function","name":"list_issues","defer_loading":true,"parameters":{"type":"object","properties":{}}}`
const siwcProbeOutput = `{"type":"tool_search_output","id":"tso_1","execution":"client","call_id":"call_s","status":"completed","tools":[` + siwcProbeTool + `]}`

func TestSIWCSearchHTTPRoundTrip(t *testing.T) {
	const proxy = `{"type":"function_call","id":"fc_search","status":"completed","name":"tool_search","arguments":"{\"query\":\"git\"}","call_id":"call_s"}`
	const response = `{"id":"resp_s","status":"completed","model":"gpt-5.1","output":[` + proxy + `],"usage":{"input_tokens":12,"output_tokens":5},"metadata":{"number":9007199254740993}}`
	const terminal = `{"type":"response.completed","sequence_number":4,"response":` + response + `}`
	for _, mode := range []string{"json", "buffered", "sse", "http-ws"} {
		t.Run(mode, func(t *testing.T) {
			svc, _, conn, fallback := siwcHTTPFixture()
			defer svc.CloseOpenAIWSPool()
			a := siwcTransportTestAccount()
			stream := mode == "sse" || mode == "http-ws"
			svc.cfg.Gateway.OpenAIWS.Enabled = mode == "http-ws"
			frames := []string{
				`{"type":"response.output_item.added","sequence_number":1,"output_index":0,"item":{"type":"function_call","name":"tool_search","id":"fc_search","call_id":"call_s","arguments":""}}`,
				`{"type":"response.function_call_arguments.delta","sequence_number":2,"output_index":0,"item_id":"fc_search","delta":"{\"query\":\"git\"}"}`,
				`{"type":"response.output_item.done","sequence_number":3,"output_index":0,"item":` + proxy + `}`, terminal,
			}
			if mode == "http-ws" {
				for _, f := range frames {
					conn.Send(f)
				}
			} else if mode == "json" {
				fallback.resp.Header.Set("Content-Type", "application/json")
				fallback.resp.Body = io.NopCloser(strings.NewReader(response))
			} else {
				fallback.resp.Body = io.NopCloser(strings.NewReader("data: " + strings.Join(frames, "\n\ndata: ") + "\n\n"))
			}
			request := fmt.Sprintf(`{"model":"gpt-5.1","input":"Find issues","stream":%t,"tools":[%s],"tool_choice":{"type":"tool_search"}}`, stream, siwcProbeSearch)
			result, rec, err := siwcSessionHTTP(svc, a, 12, "s", request)
			require.NoError(t, err, rec.Body.String())
			require.Equal(t, http.StatusOK, rec.Code)
			require.EqualValues(t, 12, result.Usage.InputTokens)
			var sent []byte
			if mode == "http-ws" {
				require.Empty(t, fallback.requests)
				sent = requirePassthroughUpstreamWrite(t, conn, time.Second)
			} else {
				require.Len(t, fallback.requests, 1)
				sent = fallback.lastBody
			}
			require.Equal(t, "tool_search", gjson.GetBytes(sent, "input.1.tools.0.name").Str)
			require.Equal(t, "function", gjson.GetBytes(sent, "input.1.tools.0.type").Str)
			require.Equal(t, "Find a tool", gjson.GetBytes(sent, "input.1.tools.0.description").Str)
			require.JSONEq(t, `{"type":"function","name":"tool_search"}`, gjson.GetBytes(sent, "tool_choice").Raw)
			require.False(t, gjson.GetBytes(sent, "tools").Exists())
			raw := rec.Body.String()
			require.NotContains(t, raw, "function_call_arguments")
			if stream {
				var completed string
				for _, line := range strings.Split(raw, "\n") {
					data, ok := extractOpenAISSEDataLine(line)
					if !ok {
						continue
					}
					switch gjson.Get(data, "type").Str {
					case "response.output_item.done":
						require.Equal(t, "git", gjson.Get(data, "item.arguments.query").Str)
						require.Equal(t, "client", gjson.Get(data, "item.execution").Str)
					case "response.completed":
						completed = gjson.Get(data, "response").Raw
					}
				}
				raw = completed
			}
			require.JSONEq(t, siwcProbeCall, gjson.Get(raw, "output.0").Raw)
			require.Equal(t, "9007199254740993", gjson.Get(raw, "metadata.number").Raw)
		})
	}
}

func TestSIWCSearchFullReplay(t *testing.T) {
	for _, placement := range []string{"top", "additional"} {
		t.Run(placement, func(t *testing.T) {
			tools, extra := "", ""
			if placement == "top" {
				tools = `"tools":[` + siwcProbeSearch + `],`
			} else {
				extra = `{"type":"additional_tools","role":"developer","tools":[` + siwcProbeSearch + `]},`
			}
			body := `{"model":"gpt-5.1",` + tools + `"input":[` + extra + `{"role":"user","content":"find issues"},` + siwcProbeCall + "," + siwcProbeOutput + `,{"type":"function_call","name":"list_issues","call_id":"call_2","arguments":"{}"},{"type":"function_call_output","call_id":"call_2","output":"ticket-42"}]}`
			svc, _, _, fallback := siwcHTTPFixture()
			svc.cfg.Gateway.OpenAIWS.Enabled = false
			res, rec, err := siwcSessionHTTP(svc, siwcTransportTestAccount(), 12, "", body)
			require.NoError(t, err, rec.Body.String())
			require.NotNil(t, res)
			sent := gjson.ParseBytes(fallback.lastBody)
			require.Equal(t, "fc_search", sent.Get(`input.#(name=="tool_search").id`).Str)
			require.Equal(t, "function_call_output", sent.Get(`input.#(type=="function_call_output").type`).Str)
			require.Equal(t, "call_s", sent.Get(`input.#(type=="function_call_output").call_id`).Str)
			declarations := sent.Get(`input.#(type=="additional_tools").tools`)
			require.Len(t, declarations.Array(), 2)
			require.Equal(t, "list_issues", declarations.Get("1.name").Str)
			require.False(t, declarations.Get("1.defer_loading").Exists())
			require.Contains(t, string(fallback.lastBody), "ticket-42")
		})
	}
}

func TestSIWCSearchRejectsAmbiguousHistory(t *testing.T) {
	for name, input := range map[string]string{
		"missing call":       siwcProbeOutput,
		"no result":          siwcProbeCall,
		"duplicate":          siwcProbeCall + "," + siwcProbeOutput + "," + siwcProbeOutput,
		"wrong call":         siwcProbeCall + "," + strings.Replace(siwcProbeOutput, "call_s", "other", 1),
		"null status":        siwcProbeCall + "," + strings.Replace(siwcProbeOutput, `"completed"`, "null", 1),
		"malformed schema":   siwcProbeCall + "," + strings.Replace(siwcProbeOutput, `{"type":"object","properties":{}}`, `"secret"`, 1),
		"wrong execution":    siwcProbeCall + "," + strings.Replace(siwcProbeOutput, "client", "server", 1),
		"forbidden type":     siwcProbeCall + "," + strings.Replace(siwcProbeOutput, siwcProbeTool, `{"type":"web_search"}`, 1),
		"conflict":           siwcProbeCall + "," + strings.Replace(siwcProbeOutput, "list_issues", "tool_search", 1),
		"conflicting format": siwcProbeCall + "," + strings.Replace(siwcProbeOutput, siwcProbeTool, `{"type":"custom","name":"x","format":{"type":"text"}},{"type":"custom","name":"x","format":{"type":"grammar"}}`, 1),
		"unknown member":     siwcProbeCall + "," + strings.Replace(siwcProbeOutput, `"tools":`, `"encrypted_content":"secret","tools":`, 1),
		"referenced":         siwcProbeCall + "," + siwcProbeOutput + `,{"type":"item_reference","id":"tsc_search"}`,
	} {
		t.Run(name, func(t *testing.T) {
			raw := `{"input":[{"role":"user","content":"find"},` + input + `],"tools":[` + siwcProbeSearch + `]}`
			_, err := normalizeSIWCRequest([]byte(raw), false, "")
			require.Error(t, err)
			require.NotContains(t, err.Error(), "secret")
		})
	}
}

func TestSIWCSearchNoStaleDiscovery(t *testing.T) {
	for _, prefix := range []string{"", `{"role":"user","content":"old"},`} {
		body := `{"input":[` + prefix + siwcProbeCall + "," + siwcProbeOutput
		if prefix != "" {
			body += `,{"role":"user","content":"new task"}`
		}
		body += `],"tools":[` + siwcProbeSearch + `]}`
		out, err := normalizeSIWCRequest([]byte(body), false, "")
		require.NoError(t, err)
		require.Len(t, gjson.GetBytes(out, `input.#(type=="additional_tools").tools`).Array(), 1)
		require.Equal(t, "tool_search", gjson.GetBytes(out, `input.#(type=="additional_tools").tools.0.name`).Str)
	}
}

func TestSIWCSearchAmbiguousContinuation(t *testing.T) {
	const ordinary = `{"type":"function_call_output","call_id":"call_s","output":"ordinary"}`
	const duplicate = `{"type":"function_call","name":"tool_search","call_id":"call_s","arguments":"{}"}`
	for _, input := range []string{ordinary, ordinary + "," + siwcProbeOutput, siwcProbeOutput + "," + ordinary, duplicate + "," + siwcProbeOutput, siwcProbeCall + "," + siwcProbeOutput} {
		var req map[string]any
		require.NoError(t, decodeOpenAIJSONUseNumber([]byte(`{"tools":[`+siwcProbeSearch+`],"input":[`+input+`]}`), &req))
		_, err := lowerSIWCClientSearch(req, siwcSearchCalls{"call_s": true})
		require.Error(t, err)
		code, _ := siwcErrorFields(err)
		require.Equal(t, "tool_search_history", code)
	}
	var req map[string]any
	require.NoError(t, decodeOpenAIJSONUseNumber([]byte(`{"tools":[`+siwcProbeSearch+`],"input":[{"type":"compaction_summary"},`+siwcProbeOutput+`]}`), &req))
	_, err := lowerSIWCClientSearch(req, siwcSearchCalls{"call_s": true})
	require.NoError(t, err)
	require.Len(t, req["tools"], 1)

	raw := `{"tools":[` + siwcProbeSearch + `],"input":[` + siwcProbeCall + "," + strings.Replace(siwcProbeCall, "call_s", "call_x", 1) + `]}`
	_, err = normalizeSIWCRequest([]byte(raw), false, "")
	require.ErrorContains(t, err, "input[0]")
}

func TestSIWCSearchCodexNamespace(t *testing.T) {
	const declaration = `{"type":"tool_search","execution":"client","description":"Find a tool","parameters":{"type":"object","properties":{"limit":{"type":"number"},"query":{"type":"string"}},"required":["query"],"additionalProperties":false}}`
	const member = `{"type":"function","name":"lookup_fruit_1","description":"Look up a fruit","strict":false,"defer_loading":true,"parameters":{"type":"object","properties":{"key":{"type":"string"}},"required":["key"]}}`
	const namespace = `{"type":"namespace","name":"mcp__fruit","description":"Fruit","tools":[` + member + `]}`
	call := strings.Replace(siwcProbeCall, `"query":"git"`, `"query":"lookup_fruit_1","limit":1`, 1)
	result := strings.Replace(siwcProbeOutput, siwcProbeTool, namespace, 1)
	body := `{"tools":[` + declaration + `],"input":[{"role":"user","content":"look up fruit"},` + call + "," + result + `]}`
	out, err := normalizeSIWCRequest([]byte(body), false, "")
	require.NoError(t, err)
	require.JSONEq(t, strings.Replace(namespace, `"defer_loading":true,`, "", 1), gjson.GetBytes(out, "tools.0").Raw)
	require.JSONEq(t, gjson.Get(declaration, "parameters").Raw, gjson.GetBytes(out, `input.#(type=="additional_tools").tools.0.parameters`).Raw)
	require.JSONEq(t, `{"query":"lookup_fruit_1","limit":1}`, gjson.GetBytes(out, "input.1.arguments").Str)
	require.JSONEq(t, "["+namespace+"]", gjson.GetBytes(out, "input.2.output").Str)
	for _, model := range []string{"gpt-5.5", "gpt-6.3-astra"} {
		require.Equal(t, "true", string(accountCodexToolCapabilities(siwcTransportTestAccount(), model)["supports_search_tool"]))
	}
}

func TestSIWCSearchMultipleNamespaceResults(t *testing.T) {
	const lookup = `{"type":"function","name":"lookup","strict":false}`
	const add = `{"type":"function","name":"add"}`
	result := func(num, members string) string {
		s := strings.NewReplacer("call_s", "call_"+num, "tsc_search", "tsc_"+num, "tso_1", "tso_"+num)
		return s.Replace(siwcProbeCall + "," + strings.Replace(siwcProbeOutput, siwcProbeTool, `{"type":"namespace","name":"team","tools":[`+members+`]}`, 1))
	}
	body := `{"tools":[` + siwcProbeSearch + `],"input":[{"role":"user","content":"find"},` + result("a", lookup) + "," + result("b", lookup+","+add) + `]}`
	out, err := normalizeSIWCRequest([]byte(body), false, "")
	require.NoError(t, err)
	require.Len(t, gjson.GetBytes(out, "tools").Array(), 1)
	require.JSONEq(t, "["+lookup+","+add+"]", gjson.GetBytes(out, "tools.0.tools").Raw)
	// Keep each result exactly as it was returned to the model at that point.
	require.JSONEq(t, "["+lookup+"]", gjson.Get(gjson.GetBytes(out, "input.2.output").Str, "0.tools").Raw)
	for _, bad := range []string{
		strings.Replace(body, `"strict":false`, `"strict":true`, 1),
		strings.Replace(body, `"name":"team"`, `"name":"team","description":"different"`, 1),
	} {
		_, err = normalizeSIWCRequest([]byte(bad), false, "")
		require.ErrorContains(t, err, "Conflicting")
	}
}
