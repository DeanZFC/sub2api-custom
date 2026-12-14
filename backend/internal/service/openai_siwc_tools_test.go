package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSIWCToolsMaterializesCurrentDeclarations(t *testing.T) {
	const body = `{
		"tools":[
			{"type":"tool_search","execution":"server"},
			{"type":"function","name":"lookup","defer_loading":true,"parameters":{"type":"object","properties":{"defer_loading":{"type":"boolean"}}}},
			{"type":"custom","name":"edit","format":{"type":"text"}},
			{"type":"namespace","name":"team","defer_loading":true,"tools":[{"type":"function","name":"list","defer_loading":true}]},
			{"type":"web_search"}
		],
		"tool_choice":{"type":"function","name":"lookup"},
		"input":[
			{"type":"message","role":"user","content":"test"},
			{"type":"additional_tools","role":"developer","id":"at_existing","tools":[
				{"type":"tool_search"},{"type":"custom","name":"edit","defer_loading":false,"format":{"type":"text"}}
			]},
			{"type":"function_call","name":"lookup","call_id":"call_1","arguments":"{}"},
			{"type":"function_call_output","call_id":"call_1","output":"ok"}
		]
	}`
	var request map[string]any
	require.NoError(t, decodeOpenAIJSONUseNumber([]byte(body), &request))
	require.NoError(t, normalizeSIWCTools(request))
	out, err := marshalOpenAIUpstreamJSON(request)
	require.NoError(t, err)
	require.JSONEq(t, `[
		{"type":"namespace","name":"team","tools":[{"type":"function","name":"list"}]},
		{"type":"web_search"}
	]`, gjson.GetBytes(out, "tools").Raw)
	require.JSONEq(t, `{"type":"additional_tools","role":"developer","id":"at_existing","tools":[
		{"type":"custom","name":"edit","format":{"type":"text"}},
		{"type":"function","name":"lookup","parameters":{"type":"object","properties":{"defer_loading":{"type":"boolean"}}}}
	]}`, gjson.GetBytes(out, "input.1").Raw)
	require.Equal(t, int64(4), gjson.GetBytes(out, "input.#").Int())
	for _, path := range []string{"input.0", "input.2", "input.3", "tool_choice"} {
		require.JSONEq(t, gjson.Get(body, path).Raw, gjson.GetBytes(out, path).Raw, path)
	}
	require.NoError(t, normalizeSIWCTools(request))
	again, err := marshalOpenAIUpstreamJSON(request)
	require.NoError(t, err)
	require.JSONEq(t, string(out), string(again))
}

func TestSIWCToolsPreservesUserFunctionNamedToolSearch(t *testing.T) {
	const body = `{"tools":[{"type":"function","name":"tool_search"}],"input":"hello","tool_choice":{"type":"function","name":"tool_search"}}`
	var request map[string]any
	require.NoError(t, decodeOpenAIJSONUseNumber([]byte(body), &request))
	require.NoError(t, normalizeSIWCTools(request))
	out, err := marshalOpenAIUpstreamJSON(request)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(out, "tools").Exists())
	require.Equal(t, "hello", gjson.GetBytes(out, "input.0.content").Str)
	require.JSONEq(t, gjson.Get(body, "tools").Raw, gjson.GetBytes(out, "input.1.tools").Raw)
	require.JSONEq(t, gjson.Get(body, "tool_choice").Raw, gjson.GetBytes(out, "tool_choice").Raw)
}

func TestSIWCToolsMergesBeforeRemovingUnreferencedSearchGroups(t *testing.T) {
	const body = `{
		"tools":[{"type":"function","name":"lookup","defer_loading":true}],
		"input":[
			{"type":"additional_tools","id":"at_keep","tools":[{"type":"tool_search"}]},
			{"type":"additional_tools","role":"developer","tools":[{"type":"tool_search"}]},
			{"role":"user","content":"first"},
			{"type":"additional_tools","tools":[{"type":"tool_search"}]},
			{"role":"user","content":"next"}
		]
	}`
	var request map[string]any
	require.NoError(t, decodeOpenAIJSONUseNumber([]byte(body), &request))
	require.NoError(t, normalizeSIWCTools(request))
	out, err := marshalOpenAIUpstreamJSON(request)
	require.NoError(t, err)
	require.JSONEq(t, `{"input":[
		{"type":"additional_tools","id":"at_keep","tools":[{"type":"function","name":"lookup"}]},
		{"role":"user","content":"first"},
		{"role":"user","content":"next"}
	]}`, string(out))
}

func TestSIWCToolsRejectsUnresolvedDiscoveryAndConflicts(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
	}{
		{"no explicit declarations", `{"tools":[{"type":"tool_search"},{"type":"web_search"}]}`, "tool_search"},
		{"client search", `{"tools":[{"type":"tool_search","execution":"client"},{"type":"function","name":"private"}]}`, "tool_search"},
		{"unknown dependency", `{"tools":[{"type":"tool_search","parameters":{"description":"private"}}]}`, "tools[0]"},
		{"forced", `{"tool_choice":{"type":"tool_search"}}`, "tool_choice"},
		{"forced string", `{"tool_choice":"tool_search"}`, "tool_choice"},
		{"allow list", `{"tool_choice":{"type":"allowed_tools","tools":[{"type":"tool_search"}]}}`, "tool_choice"},
		{"nested search", `{"tools":[{"type":"namespace","name":"private","tools":[{"type":"tool_search"}]}]}`, "tool_search"},
		{"missing namespace members", `{"tools":[{"type":"namespace","name":"private","defer_loading":true}]}`, "namespace"},
		{"carrier", `{"input":[{"type":"additional_tools","tools":[{"type":"tool_search","execution":"client"}]}]}`, "input[0]"},
		{"referenced carrier", `{"input":[{"type":"additional_tools","tools":[{"type":"function","name":"lookup"}]},{"type":"additional_tools","id":"private","tools":[{"type":"tool_search"}]}]}`, "input[1]"},
		{"opaque carrier", `{"input":[{"type":"additional_tools","tools":[{"type":"custom","name":"lookup"}]},{"type":"additional_tools","opaque":"private","tools":[{"type":"tool_search"}]}]}`, "input[1]"},
		{"bad flag", `{"tools":[{"type":"function","name":"private","defer_loading":"true"}]}`, "defer_loading"},
		{"conflict", `{"tools":[{"type":"function","name":"private","description":"one"}],"input":[{"type":"additional_tools","tools":[{"type":"function","name":"private","description":"two","defer_loading":true}]}]}`, "conflicting"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var request map[string]any
			require.NoError(t, decodeOpenAIJSONUseNumber([]byte(tc.body), &request))
			err := normalizeSIWCTools(request)
			require.ErrorContains(t, err, tc.want)
			require.NotContains(t, strings.ToLower(err.Error()), "siwc")
			require.NotContains(t, err.Error(), "private")
			require.LessOrEqual(t, len(err.Error()), 120)
			after, err := marshalOpenAIUpstreamJSON(request)
			require.NoError(t, err)
			require.JSONEq(t, tc.body, string(after))
		})
	}
}
