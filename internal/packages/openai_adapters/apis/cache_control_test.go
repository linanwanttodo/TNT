// 本文件：cache_control.go 的单元测试（原 cacheControl.test.ts 1:1 移植）。
package apis

import (
	"encoding/json"
	"reflect"
	"testing"
)

func ccObject(t *testing.T, raw string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("bad json fixture: %v", err)
	}
	return out
}

func ccMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("not an object: %#v", v)
	}
	return m
}

func ccArray(t *testing.T, v any) []any {
	t.Helper()
	a, ok := v.([]any)
	if !ok {
		t.Fatalf("not an array: %#v", v)
	}
	return a
}

func ccHasKey(m map[string]any, key string) bool {
	_, ok := m[key]
	return ok
}

func TestCapBreakpointsKeepsHeadAndNewest(t *testing.T) {
	body := ccObject(t, `{
		"system": [{"type":"text","text":"prompt","cache_control":{"type":"ephemeral"}}],
		"tools": [
			{"name":"Read","cache_control":{"type":"ephemeral"}},
			{"name":"Bash"},
			{"name":"Search","cache_control":{"type":"ephemeral"}}
		],
		"messages": [
			{"role":"user","content":[{"type":"text","text":"old","cache_control":{"type":"ephemeral"}}]},
			{"role":"assistant","content":[{"type":"text","text":"answer"}]},
			{"role":"user","content":[{"type":"text","text":"new","cache_control":{"type":"ephemeral"}}]}
		]
	}`)
	capped := CapBreakpointsForAnthropic(body, 2)

	tools := ccArray(t, capped["tools"])
	if !ccHasKey(ccMap(t, tools[2]), "cache_control") {
		t.Errorf("last tool should keep cache_control")
	}
	messages := ccArray(t, capped["messages"])
	newBlocks := ccArray(t, ccMap(t, messages[2])["content"])
	if !ccHasKey(ccMap(t, newBlocks[0]), "cache_control") {
		t.Errorf("newest message should keep cache_control")
	}
	system := ccArray(t, capped["system"])
	if ccHasKey(ccMap(t, system[0]), "cache_control") {
		t.Errorf("system block should lose cache_control")
	}
	if ccHasKey(ccMap(t, tools[0]), "cache_control") {
		t.Errorf("first tool should lose cache_control")
	}
	oldBlocks := ccArray(t, ccMap(t, messages[0])["content"])
	if ccHasKey(ccMap(t, oldBlocks[0]), "cache_control") {
		t.Errorf("old message should lose cache_control")
	}
}

func TestCapBreakpointsBudgetAcrossSections(t *testing.T) {
	four := ccObject(t, `{
		"system": [{"type":"text","text":"a","cache_control":{"type":"ephemeral"}}],
		"tools": [{"name":"Read","cache_control":{"type":"ephemeral"}}],
		"messages": [
			{"role":"user","content":[{"type":"text","text":"b","cache_control":{"type":"ephemeral"}}]},
			{"role":"user","content":[{"type":"text","text":"c","cache_control":{"type":"ephemeral"}}]}
		]
	}`)
	capped := CapBreakpointsForAnthropic(four, AnthropicBreakpointsKept)
	remaining := 0
	for _, m := range ccToMessages(t, capped["messages"]) {
		remaining += CountMessageBreakpoints([]map[string]any{m})
	}
	for _, b := range ccArray(t, capped["system"]) {
		if ccHasKey(ccMap(t, b), "cache_control") {
			remaining++
		}
	}
	for _, tool := range ccArray(t, capped["tools"]) {
		if ccHasKey(ccMap(t, tool), "cache_control") {
			remaining++
		}
	}
	if remaining > AnthropicBreakpointsKept {
		t.Errorf("remaining breakpoints = %d, want <= %d", remaining, AnthropicBreakpointsKept)
	}
}

func ccToMessages(t *testing.T, v any) []map[string]any {
	t.Helper()
	items := ccArray(t, v)
	out := make([]map[string]any, len(items))
	for i, item := range items {
		out[i] = ccMap(t, item)
	}
	return out
}

func TestCapBreakpointsFallsBackToSystem(t *testing.T) {
	capped := CapBreakpointsForAnthropic(ccObject(t, `{
		"system": [{"type":"text","text":"prompt","cache_control":{"type":"ephemeral"}}],
		"tools": [{"name":"Read"}],
		"messages": [
			{"role":"user","content":[{"type":"text","text":"x","cache_control":{"type":"ephemeral"}}]},
			{"role":"user","content":[{"type":"text","text":"y","cache_control":{"type":"ephemeral"}}]}
		]
	}`), 2)
	if !ccHasKey(ccMap(t, ccArray(t, capped["system"])[0]), "cache_control") {
		t.Errorf("system block should keep cache_control")
	}
	messages := ccArray(t, capped["messages"])
	if !ccHasKey(ccMap(t, ccArray(t, ccMap(t, messages[1])["content"])[0]), "cache_control") {
		t.Errorf("newest message should keep cache_control")
	}
	if ccHasKey(ccMap(t, ccArray(t, ccMap(t, messages[0])["content"])[0]), "cache_control") {
		t.Errorf("older message should lose cache_control")
	}
}

func TestCapBreakpointsLeavesWithinBudgetAlone(t *testing.T) {
	body := ccObject(t, `{
		"tools": [{"name":"Read","cache_control":{"type":"ephemeral"}}],
		"messages": [{"role":"user","content":[{"type":"text","text":"x","cache_control":{"type":"ephemeral"}}]}]
	}`)
	got := CapBreakpointsForAnthropic(body, 2)
	if !reflect.DeepEqual(got, body) {
		t.Errorf("body changed: %#v", got)
	}
}

func TestCapBreakpointsZeroStripsButKeepsSiblings(t *testing.T) {
	capped := CapBreakpointsForAnthropic(ccObject(t, `{
		"tools": [{"name":"Read","cache_control":{"type":"ephemeral"},"thinking":{"type":"enabled","budget_tokens":1024}}],
		"messages": [{"role":"user","content":[{"type":"text","text":"x","cache_control":{"type":"ephemeral"}}]}]
	}`), 0)
	tool := ccMap(t, ccArray(t, capped["tools"])[0])
	want := map[string]any{"name": "Read", "thinking": map[string]any{"type": "enabled", "budget_tokens": float64(1024)}}
	if !reflect.DeepEqual(tool, want) {
		t.Errorf("tool = %#v, want %#v", tool, want)
	}
	block := ccMap(t, ccArray(t, ccMap(t, ccArray(t, capped["messages"])[0])["content"])[0])
	if ccHasKey(block, "cache_control") {
		t.Errorf("message block should lose cache_control")
	}
}

func TestCapBreakpointsKeepsOrderAndUntouched(t *testing.T) {
	capped := CapBreakpointsForAnthropic(ccObject(t, `{
		"messages": [
			{"role":"user","content":[{"type":"text","text":"1","cache_control":{"type":"ephemeral"}}]},
			{"role":"assistant","content":[{"type":"text","text":"2"}]},
			{"role":"user","content":[{"type":"text","text":"3","cache_control":{"type":"ephemeral"}}]},
			{"role":"user","content":[{"type":"text","text":"4","cache_control":{"type":"ephemeral"}}]}
		]
	}`), 2)
	var texts []string
	for _, m := range ccArray(t, capped["messages"]) {
		block := ccMap(t, ccArray(t, ccMap(t, m)["content"])[0])
		texts = append(texts, block["text"].(string))
	}
	want := []string{"1", "2", "3", "4"}
	if !reflect.DeepEqual(texts, want) {
		t.Errorf("order = %v, want %v", texts, want)
	}
}

func TestCapBreakpointsBudgetOne(t *testing.T) {
	capped := CapBreakpointsForAnthropic(ccObject(t, `{
		"system": [{"type":"text","text":"prompt","cache_control":{"type":"ephemeral"}}],
		"messages": [{"role":"user","content":[{"type":"text","text":"x","cache_control":{"type":"ephemeral"}}]}]
	}`), 1)
	block := ccMap(t, ccArray(t, ccMap(t, ccArray(t, capped["messages"])[0])["content"])[0])
	if !ccHasKey(block, "cache_control") {
		t.Errorf("message should keep cache_control")
	}
	if ccHasKey(ccMap(t, ccArray(t, capped["system"])[0]), "cache_control") {
		t.Errorf("system should lose cache_control")
	}
}

func TestSanitizeReasoningBlocks(t *testing.T) {
	messages := []map[string]any{
		{
			"role": "assistant",
			"content": []any{
				map[string]any{"type": "thinking", "thinking": "hmm", "signature": "sig"},
				map[string]any{"type": "thinking", "thinking": "no sig"},
				map[string]any{"type": "text", "text": "answer"},
			},
		},
	}
	got := SanitizeReasoningBlocks(messages)
	content := got[0]["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("content = %#v", content)
	}
	if ccMap(t, content[0])["signature"] != "sig" || ccMap(t, content[1])["text"] != "answer" {
		t.Errorf("unexpected content: %#v", content)
	}
}

func TestSanitizeReasoningBlocksStripsBreakpoint(t *testing.T) {
	messages := []map[string]any{
		{
			"role": "assistant",
			"content": []any{
				map[string]any{"type": "thinking", "thinking": "hmm", "signature": "sig", "cache_control": map[string]any{"type": "ephemeral"}},
			},
		},
	}
	got := SanitizeReasoningBlocks(messages)
	block := ccMap(t, got[0]["content"].([]any)[0])
	want := map[string]any{"type": "thinking", "thinking": "hmm", "signature": "sig"}
	if !reflect.DeepEqual(block, want) {
		t.Errorf("block = %#v, want %#v", block, want)
	}
}

func TestSanitizeReasoningKeepsRedacted(t *testing.T) {
	messages := []map[string]any{
		{"role": "assistant", "content": []any{map[string]any{"type": "redacted_thinking", "data": "xyz"}}},
	}
	got := SanitizeReasoningBlocks(messages)
	block := ccMap(t, got[0]["content"].([]any)[0])
	if block["type"] != "redacted_thinking" || block["data"] != "xyz" {
		t.Errorf("redacted block changed: %#v", block)
	}
}

func TestSanitizeReasoningDropsEmptyMessage(t *testing.T) {
	messages := []map[string]any{
		{"role": "assistant", "content": []any{map[string]any{"type": "thinking", "thinking": "x"}}},
		{"role": "user", "content": []any{map[string]any{"type": "text", "text": "hi"}}},
	}
	got := SanitizeReasoningBlocks(messages)
	if len(got) != 1 || got[0]["role"] != "user" {
		t.Fatalf("got %#v", got)
	}
}

func TestSanitizeReasoningLeavesStringContent(t *testing.T) {
	messages := []map[string]any{{"role": "user", "content": "plain"}}
	got := SanitizeReasoningBlocks(messages)
	if !reflect.DeepEqual(got, messages) {
		t.Errorf("got %#v", got)
	}
}

func TestCountMessageBreakpoints(t *testing.T) {
	messages := []map[string]any{
		{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": "a", "cache_control": map[string]any{"type": "ephemeral"}},
			map[string]any{"type": "text", "text": "b"},
		}},
		{"role": "user", "content": "no blocks"},
	}
	if got := CountMessageBreakpoints(messages); got != 1 {
		t.Errorf("count = %d, want 1", got)
	}
}

func ephemeralToolAndMessageBody(t *testing.T) map[string]any {
	t.Helper()
	return ccObject(t, `{
		"system": [{"type":"text","text":"s","cache_control":{"type":"ephemeral"}}],
		"tools": [{"name":"Read","cache_control":{"type":"ephemeral"}}],
		"messages": [{"role":"user","content":[{"type":"text","text":"m","cache_control":{"type":"ephemeral"}}]}]
	}`)
}

func ccBoolPtr(v bool) *bool { return &v }
func ccIntPtr(v int) *int    { return &v }

func TestApplyCacheControlFormatNoCapabilities(t *testing.T) {
	input := ephemeralToolAndMessageBody(t)
	same := ApplyCacheControlFormat(input, nil)
	if !reflect.DeepEqual(same, input) {
		t.Errorf("nil format changed body")
	}
	if got := ApplyCacheControlFormat(input, &CacheControlFormat{}); !reflect.DeepEqual(got, input) {
		t.Errorf("empty format changed body")
	}
}

func TestApplyCacheControlFormatDropsToolsOnly(t *testing.T) {
	result := ApplyCacheControlFormat(ephemeralToolAndMessageBody(t), &CacheControlFormat{
		AcceptsCacheControlOnTools: ccBoolPtr(false),
	})
	if ccHasKey(ccMap(t, ccArray(t, result["tools"])[0]), "cache_control") {
		t.Errorf("tool should lose cache_control")
	}
	block := ccMap(t, ccArray(t, ccMap(t, ccArray(t, result["messages"])[0])["content"])[0])
	if !ccHasKey(block, "cache_control") {
		t.Errorf("message should keep cache_control")
	}
	if !ccHasKey(ccMap(t, ccArray(t, result["system"])[0]), "cache_control") {
		t.Errorf("system should keep cache_control")
	}
}

func TestApplyCacheControlFormatDropsMessagesOnly(t *testing.T) {
	result := ApplyCacheControlFormat(ephemeralToolAndMessageBody(t), &CacheControlFormat{
		AcceptsCacheControlOnMessages: ccBoolPtr(false),
	})
	block := ccMap(t, ccArray(t, ccMap(t, ccArray(t, result["messages"])[0])["content"])[0])
	if ccHasKey(block, "cache_control") {
		t.Errorf("message should lose cache_control")
	}
	if !ccHasKey(ccMap(t, ccArray(t, result["tools"])[0]), "cache_control") {
		t.Errorf("tool should keep cache_control")
	}
}

func TestApplyCacheControlFormatBudget(t *testing.T) {
	result := ApplyCacheControlFormat(ephemeralToolAndMessageBody(t), &CacheControlFormat{
		MaxBreakpoints: ccIntPtr(1),
	})
	block := ccMap(t, ccArray(t, ccMap(t, ccArray(t, result["messages"])[0])["content"])[0])
	if !ccHasKey(block, "cache_control") {
		t.Errorf("newest message should keep cache_control")
	}
	if ccHasKey(ccMap(t, ccArray(t, result["tools"])[0]), "cache_control") {
		t.Errorf("tool should lose cache_control")
	}
	if ccHasKey(ccMap(t, ccArray(t, result["system"])[0]), "cache_control") {
		t.Errorf("system should lose cache_control")
	}
	if !reflect.DeepEqual(block["cache_control"], map[string]any{"type": "ephemeral"}) {
		t.Errorf("kept marker = %#v", block["cache_control"])
	}
}

func TestApplyCacheControlFormatBudgetZero(t *testing.T) {
	result := ApplyCacheControlFormat(ephemeralToolAndMessageBody(t), &CacheControlFormat{
		MaxBreakpoints: ccIntPtr(0),
	})
	if got := CountMessageBreakpoints(ccToMessages(t, result["messages"])); got != 0 {
		t.Errorf("message breakpoints = %d, want 0", got)
	}
	if ccHasKey(ccMap(t, ccArray(t, result["tools"])[0]), "cache_control") {
		t.Errorf("tool should lose cache_control")
	}
	if ccHasKey(ccMap(t, ccArray(t, result["system"])[0]), "cache_control") {
		t.Errorf("system should lose cache_control")
	}
}

func TestApplyCacheTtlStampsMarkers(t *testing.T) {
	result := ApplyCacheTtl(ccObject(t, `{
		"system": [{"type":"text","text":"s","cache_control":{"type":"ephemeral"}}],
		"tools": [{"name":"Read","cache_control":{"type":"ephemeral"}},{"name":"Bash"}],
		"messages": [
			{"role":"user","content":[{"type":"text","text":"m","cache_control":{"type":"ephemeral"}}]},
			{"role":"assistant","content":"plain"}
		]
	}`), "1h")
	want := map[string]any{"type": "ephemeral", "ttl": "1h"}
	if got := ccMap(t, ccArray(t, result["system"])[0])["cache_control"]; !reflect.DeepEqual(got, want) {
		t.Errorf("system ttl = %#v", got)
	}
	tools := ccArray(t, result["tools"])
	if got := ccMap(t, tools[0])["cache_control"]; !reflect.DeepEqual(got, want) {
		t.Errorf("tool ttl = %#v", got)
	}
	block := ccMap(t, ccArray(t, ccMap(t, ccArray(t, result["messages"])[0])["content"])[0])
	if got := block["cache_control"]; !reflect.DeepEqual(got, want) {
		t.Errorf("message block ttl = %#v", got)
	}
	if ccHasKey(ccMap(t, tools[1]), "cache_control") {
		t.Errorf("unmarked tool should stay unmarked")
	}
	plain := ccMap(t, ccArray(t, result["messages"])[1])
	if !reflect.DeepEqual(plain, map[string]any{"role": "assistant", "content": "plain"}) {
		t.Errorf("plain message changed: %#v", plain)
	}
}

func TestApplyCacheTtlDoesNotMutateInput(t *testing.T) {
	input := ccObject(t, `{
		"system": [{"type":"text","text":"s","cache_control":{"type":"ephemeral"}}],
		"tools": [{"name":"Read","cache_control":{"type":"ephemeral"}}],
		"messages": [{"role":"user","content":[{"type":"text","text":"m","cache_control":{"type":"ephemeral"}}]}]
	}`)
	ApplyCacheTtl(input, "1h")
	marked := map[string]any{"type": "ephemeral"}
	if got := ccMap(t, ccArray(t, input["system"])[0])["cache_control"]; !reflect.DeepEqual(got, marked) {
		t.Errorf("input system mutated: %#v", got)
	}
	if got := ccMap(t, ccArray(t, input["tools"])[0])["cache_control"]; !reflect.DeepEqual(got, marked) {
		t.Errorf("input tools mutated: %#v", got)
	}
	block := ccMap(t, ccArray(t, ccMap(t, ccArray(t, input["messages"])[0])["content"])[0])
	if got := block["cache_control"]; !reflect.DeepEqual(got, marked) {
		t.Errorf("input message mutated: %#v", got)
	}
}

func TestApplyCacheTtlMessageLevelBreakpoint(t *testing.T) {
	result := ApplyCacheTtl(ccObject(t, `{
		"messages": [{"role":"user","content":"plain","cache_control":{"type":"ephemeral"}}]
	}`), "1h")
	message := ccMap(t, ccArray(t, result["messages"])[0])
	want := map[string]any{"type": "ephemeral", "ttl": "1h"}
	if !reflect.DeepEqual(message["cache_control"], want) {
		t.Errorf("message cache_control = %#v", message["cache_control"])
	}
}
