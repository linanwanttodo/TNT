// 本文件：Responses API 的提示缓存参数与断点标记测试。
// 来源：packages/openai-adapters/src/apis/openaiResponsesCache.test.ts
package apis

import (
	"reflect"
	"testing"
)

func responsesCacheRequest(model string) map[string]any {
	return ToResponsesParams(ChatCompletionCreateParams{
		Model: model,
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "stable instructions"},
			{Role: "user", Content: "first question"},
			{Role: "assistant", Content: "first answer"},
			{Role: "user", Content: "newest question"},
		},
	})
}

func markedResponseParts(body map[string]any) []map[string]any {
	items, _ := body["input"].([]any)
	parts := make([]map[string]any, 0)
	for _, item := range items {
		itemMap, _ := item.(map[string]any)
		if content, ok := itemMap["content"].([]map[string]any); ok {
			for _, part := range content {
				if marked, _ := part["prompt_cache_breakpoint"].(bool); marked {
					parts = append(parts, part)
				}
			}
		}
	}
	return parts
}

func TestResponsesPromptCachingExplicitBreakpoints(t *testing.T) {
	body := responsesCacheRequest("gpt-5.6-sol")

	expectedOptions := map[string]any{"mode": "explicit", "ttl": "30m"}
	if !reflect.DeepEqual(body["prompt_cache_options"], expectedOptions) {
		t.Fatalf("prompt_cache_options = %#v, 期望 %#v", body["prompt_cache_options"], expectedOptions)
	}
	if got := len(markedResponseParts(body)); got != 2 {
		t.Fatalf("断点数 = %d，期望 2", got)
	}
}

func TestResponsesPromptCachingLongRetention(t *testing.T) {
	t.Setenv("TNT_CACHE_RETENTION", "long")

	body := responsesCacheRequest("gpt-5.6-sol")
	expectedOptions := map[string]any{"mode": "explicit", "ttl": "12h"}
	if !reflect.DeepEqual(body["prompt_cache_options"], expectedOptions) {
		t.Fatalf("prompt_cache_options = %#v, 期望 %#v", body["prompt_cache_options"], expectedOptions)
	}
}

func TestResponsesPromptCachingClampsConfiguredTTL(t *testing.T) {
	t.Setenv("TNT_CACHE_TTL", "1h")
	body := responsesCacheRequest("gpt-5.6-sol")
	if !reflect.DeepEqual(body["prompt_cache_options"], map[string]any{"mode": "explicit", "ttl": "30m"}) {
		t.Fatalf("1h 应钳制到 30m，得到 %#v", body["prompt_cache_options"])
	}

	t.Setenv("TNT_CACHE_TTL", "12h")
	body = responsesCacheRequest("gpt-5.6-sol")
	if !reflect.DeepEqual(body["prompt_cache_options"], map[string]any{"mode": "explicit", "ttl": "12h"}) {
		t.Fatalf("12h 应保留 12h，得到 %#v", body["prompt_cache_options"])
	}
}

func TestResponsesPromptCachingOlderModelUsesImplicitCache(t *testing.T) {
	body := responsesCacheRequest("gpt-5")
	if _, ok := body["prompt_cache_options"]; ok {
		t.Fatalf("旧模型不应带 prompt_cache_options，得到 %#v", body["prompt_cache_options"])
	}
	if got := len(markedResponseParts(body)); got != 0 {
		t.Fatalf("旧模型不应有断点，得到 %d", got)
	}
}

func TestResponsesPromptCachingNoneRetention(t *testing.T) {
	t.Setenv("TNT_CACHE_RETENTION", "none")
	body := responsesCacheRequest("gpt-5.6-sol")
	if _, ok := body["prompt_cache_options"]; ok {
		t.Fatalf("none 时不应带 prompt_cache_options，得到 %#v", body["prompt_cache_options"])
	}
	if got := len(markedResponseParts(body)); got != 0 {
		t.Fatalf("none 时不应有断点，得到 %d", got)
	}
}

func TestResponsesPromptCachingMarksHeadAndNewestNeverToolOutput(t *testing.T) {
	body := ToResponsesParams(ChatCompletionCreateParams{
		Model: "gpt-5.6-sol",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "stable instructions"},
			{Role: "user", Content: "question"},
			{
				Role:    "assistant",
				Content: nil,
				ToolCalls: []ChatCompletionMessageToolCall{{
					ID:       "call_1",
					Type:     "function",
					Function: ToolCallFunction{Name: "Read", Arguments: "{}"},
				}},
			},
			{Role: "tool", ToolCallID: "call_1", Content: "file contents"},
		},
	})

	items, _ := body["input"].([]any)
	var output map[string]any
	for _, item := range items {
		m, _ := item.(map[string]any)
		if m["type"] == "function_call_output" {
			output = m
		}
	}
	if output == nil {
		t.Fatalf("缺少 function_call_output 输入项")
	}
	if _, ok := output["prompt_cache_breakpoint"]; ok {
		t.Fatalf("工具输出不应带断点标记")
	}

	markedRoles := make([]string, 0)
	for _, item := range items {
		m, _ := item.(map[string]any)
		content, ok := m["content"].([]map[string]any)
		if !ok {
			continue
		}
		for _, part := range content {
			if marked, _ := part["prompt_cache_breakpoint"].(bool); marked {
				role, _ := m["role"].(string)
				markedRoles = append(markedRoles, role)
				break
			}
		}
	}
	if !reflect.DeepEqual(markedRoles, []string{"developer", "user"}) {
		t.Fatalf("断点所在角色 = %#v，期望 [developer user]", markedRoles)
	}
}

func TestResponsesPromptCachingSkipsImageOnlyNewestTurn(t *testing.T) {
	body := ToResponsesParams(ChatCompletionCreateParams{
		Model: "gpt-5.6-sol",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "stable instructions"},
			{
				Role: "user",
				Content: []map[string]any{{
					"type":      "image_url",
					"image_url": map[string]any{"url": "https://example.com/image.png"},
				}},
			},
		},
	})

	items, _ := body["input"].([]any)
	newest, _ := items[len(items)-1].(map[string]any)
	if newest["role"] != "user" {
		t.Fatalf("最后一项角色 = %v，期望 user", newest["role"])
	}
	content, _ := newest["content"].([]map[string]any)
	for _, part := range content {
		if marked, _ := part["prompt_cache_breakpoint"].(bool); marked {
			t.Fatalf("纯图片轮不应被标记断点")
		}
	}
	if got := len(markedResponseParts(body)); got != 1 {
		t.Fatalf("断点数 = %d，期望 1", got)
	}
}

func TestIsResponsesModel(t *testing.T) {
	for _, model := range []string{"gpt-5", "gpt-5-codex", "gpt-5.6-sol", "gpt-6.1"} {
		if !IsResponsesModel(model) {
			t.Errorf("IsResponsesModel(%q) = false，期望 true", model)
		}
	}
	for _, model := range []string{"gpt-4o", "gpt-4.1", "claude-sonnet"} {
		if IsResponsesModel(model) {
			t.Errorf("IsResponsesModel(%q) = true，期望 false", model)
		}
	}
}
