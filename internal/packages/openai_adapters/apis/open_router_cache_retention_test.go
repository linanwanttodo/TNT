// 本文件：OpenRouter 的缓存保留档位测试（标记上的 ttl 是否为 1h）。
// 来源：packages/openai-adapters/src/apis/openRouterCacheRetention.test.ts
package apis

import (
	"encoding/json"
	"testing"
)

func openRouterTestAPI() *OpenRouterApi {
	return NewOpenRouterApi(OpenRouterConfig{
		LlmConfig:       LlmConfig{Provider: "openrouter", APIKey: "test-key"},
		CachingStrategy: "systemAndTools",
	})
}

func openRouterTestRequest() ChatCompletionCreateParams {
	return ChatCompletionCreateParams{
		Model: "anthropic/claude-sonnet-4",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "stable instructions"},
			{Role: "user", Content: "first question"},
			{Role: "assistant", Content: "first answer"},
			{Role: "user", Content: "newest question"},
		},
		Stream: false,
	}
}

// collectCacheMarkers 递归收集请求体（JSON 化后）中的 cache_control 对象。
func collectCacheMarkers(value any, found *[]map[string]any) {
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			collectCacheMarkers(item, found)
		}
	case map[string]any:
		for key, child := range v {
			if key == "cache_control" {
				if marker, ok := child.(map[string]any); ok && marker != nil {
					*found = append(*found, marker)
					continue
				}
			}
			collectCacheMarkers(child, found)
		}
	}
}

func openRouterMarkers(body ChatCompletionCreateParams) []map[string]any {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil
	}
	found := make([]map[string]any, 0)
	collectCacheMarkers(decoded, &found)
	return found
}

func TestOpenRouterCacheRetentionDefaultOneHour(t *testing.T) {
	found := openRouterMarkers(openRouterTestAPI().ModifyChatBody(openRouterTestRequest()))
	if len(found) == 0 {
		t.Fatalf("应至少有一个缓存标记")
	}
	for _, marker := range found {
		if marker["ttl"] != "1h" {
			t.Fatalf("标记 ttl = %v，期望 1h", marker["ttl"])
		}
	}
}

func TestOpenRouterCacheRetentionShortKeepsFiveMinutes(t *testing.T) {
	t.Setenv("TNT_CACHE_RETENTION", "short")
	found := openRouterMarkers(openRouterTestAPI().ModifyChatBody(openRouterTestRequest()))
	if len(found) == 0 {
		t.Fatalf("应至少有一个缓存标记")
	}
	for _, marker := range found {
		if _, ok := marker["ttl"]; ok {
			t.Fatalf("short 模式不应带 ttl，得到 %#v", marker)
		}
	}
}

func TestOpenRouterCacheRetentionLongExtendsEveryMarker(t *testing.T) {
	t.Setenv("TNT_CACHE_RETENTION", "long")
	found := openRouterMarkers(openRouterTestAPI().ModifyChatBody(openRouterTestRequest()))
	if len(found) == 0 {
		t.Fatalf("应至少有一个缓存标记")
	}
	for _, marker := range found {
		if marker["ttl"] != "1h" {
			t.Fatalf("long 模式标记 ttl = %v，期望 1h", marker["ttl"])
		}
	}
}

func TestOpenRouterCacheRetentionNoneSendsNoMarkers(t *testing.T) {
	t.Setenv("TNT_CACHE_RETENTION", "none")
	found := openRouterMarkers(openRouterTestAPI().ModifyChatBody(openRouterTestRequest()))
	if len(found) != 0 {
		t.Fatalf("none 模式不应有缓存标记，得到 %#v", found)
	}
}
