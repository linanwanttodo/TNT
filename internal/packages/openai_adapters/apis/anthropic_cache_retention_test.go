// 本文件：Anthropic 缓存保留档位测试（原 anthropicCacheRetention.test.ts 1:1 移植）。
package apis

import (
	"testing"
)

func makeRetentionApi(overrides map[string]string) *AnthropicApi {
	base := "https://api.anthropic.com/v1/"
	if v, ok := overrides["apiBase"]; ok {
		base = v
	}
	return NewAnthropicApi(AnthropicConfig{
		LlmConfig:       LlmConfig{Provider: "anthropic", APIKey: "test-key", APIBase: base},
		CachingStrategy: CachingStrategySystemAndTools,
	})
}

var retentionRequest = ChatCompletionCreateParams{
	Model: "claude-sonnet-4-20250514",
	Messages: []ChatCompletionMessageParam{
		{Role: "system", Content: "You are helpful."},
		{Role: "user", Content: "First question"},
		{Role: "assistant", Content: "First answer"},
		{Role: "user", Content: "Second question"},
	},
}

func collectMarkers(value any, found *[]map[string]any) {
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			collectMarkers(item, found)
		}
	case map[string]any:
		for key, child := range v {
			if key == "cache_control" {
				if m, ok := child.(map[string]any); ok && m != nil {
					*found = append(*found, m)
				}
				continue
			}
			collectMarkers(child, found)
		}
	}
}

func convertRetentionBody(t *testing.T, api *AnthropicApi) map[string]any {
	t.Helper()
	body, err := api.convertBody(retentionRequest)
	if err != nil {
		t.Fatalf("convertBody: %v", err)
	}
	return body
}

func TestAnthropicCacheRetentionDefaultsOneHour(t *testing.T) {
	t.Setenv(CacheRetentionEnv, "")
	api := makeRetentionApi(nil)
	var markers []map[string]any
	collectMarkers(convertRetentionBody(t, api), &markers)
	if len(markers) == 0 {
		t.Fatalf("expected at least one cache marker")
	}
	for _, marker := range markers {
		if marker["type"] != "ephemeral" || marker["ttl"] != "1h" {
			t.Errorf("marker = %#v, want ephemeral ttl 1h", marker)
		}
	}
}

func TestAnthropicCacheRetentionShortKeepsDefault(t *testing.T) {
	t.Setenv(CacheRetentionEnv, "short")
	var markers []map[string]any
	collectMarkers(convertRetentionBody(t, makeRetentionApi(nil)), &markers)
	if len(markers) == 0 {
		t.Fatalf("expected at least one cache marker")
	}
	for _, marker := range markers {
		if marker["type"] != "ephemeral" {
			t.Errorf("marker = %#v", marker)
		}
		if _, ok := marker["ttl"]; ok {
			t.Errorf("marker should not carry ttl: %#v", marker)
		}
	}
}

func TestAnthropicCacheRetentionHonorsConfiguredTTLBelowHour(t *testing.T) {
	t.Setenv(CacheTtlEnv, "30m")
	var markers []map[string]any
	collectMarkers(convertRetentionBody(t, makeRetentionApi(nil)), &markers)
	if len(markers) == 0 {
		t.Fatalf("expected at least one cache marker")
	}
	for _, marker := range markers {
		if _, ok := marker["ttl"]; ok {
			t.Errorf("marker should not carry ttl: %#v", marker)
		}
	}
}

func TestAnthropicCacheRetentionLong(t *testing.T) {
	t.Setenv(CacheRetentionEnv, "long")
	var markers []map[string]any
	collectMarkers(convertRetentionBody(t, makeRetentionApi(nil)), &markers)
	if len(markers) == 0 {
		t.Fatalf("expected at least one cache marker")
	}
	for _, marker := range markers {
		if marker["type"] != "ephemeral" || marker["ttl"] != "1h" {
			t.Errorf("marker = %#v, want ephemeral ttl 1h", marker)
		}
	}
}

func TestAnthropicCacheRetentionNone(t *testing.T) {
	t.Setenv(CacheRetentionEnv, "none")
	api := makeRetentionApi(nil)
	var markers []map[string]any
	collectMarkers(convertRetentionBody(t, api), &markers)
	if len(markers) != 0 {
		t.Errorf("markers = %#v, want none", markers)
	}
	if _, ok := api.getHeaders()["anthropic-beta"]; ok {
		t.Errorf("anthropic-beta should be absent")
	}
}

func TestAnthropicCacheRetentionSkipsDeepSeekEndpoint(t *testing.T) {
	t.Setenv(CacheRetentionEnv, "long")
	api := makeRetentionApi(map[string]string{"apiBase": "https://api.deepseek.com/anthropic"})
	var markers []map[string]any
	collectMarkers(convertRetentionBody(t, api), &markers)
	if len(markers) != 0 {
		t.Errorf("markers = %#v, want none", markers)
	}
}
