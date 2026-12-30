// 本文件：Moonshot 的 prompt_cache_options 策略测试。
// 来源：packages/openai-adapters/src/apis/moonshotCache.test.ts
package apis

import (
	"reflect"
	"testing"
)

func moonshotChatBody(model string) ChatCompletionCreateParams {
	return ChatCompletionCreateParams{
		Model:    model,
		Messages: []ChatCompletionMessageParam{{Role: "user", Content: "hello"}},
		Stream:   false,
	}
}

func TestMoonshotCacheDefaultOneHour(t *testing.T) {
	api := NewMoonshotApi(LlmConfig{APIKey: "test-key"})
	body := api.ModifyChatBody(moonshotChatBody("kimi-k3.1-pro"))
	expected := map[string]any{"mode": "implicit", "ttl": "1h"}
	if !reflect.DeepEqual(body.PromptCacheOptions, expected) {
		t.Fatalf("prompt_cache_options = %#v，期望 %#v", body.PromptCacheOptions, expected)
	}
}

func TestMoonshotCacheShortRetention(t *testing.T) {
	t.Setenv("TNT_CACHE_RETENTION", "short")
	api := NewMoonshotApi(LlmConfig{APIKey: "test-key"})
	body := api.ModifyChatBody(moonshotChatBody("kimi-k3"))
	expected := map[string]any{"mode": "implicit", "ttl": "5m"}
	if !reflect.DeepEqual(body.PromptCacheOptions, expected) {
		t.Fatalf("short 模式 = %#v，期望 %#v", body.PromptCacheOptions, expected)
	}
}

func TestMoonshotCacheShortTTL(t *testing.T) {
	t.Setenv("TNT_CACHE_TTL_MS", "300000")
	api := NewMoonshotApi(LlmConfig{APIKey: "test-key"})
	body := api.ModifyChatBody(moonshotChatBody("kimi-k3"))
	expected := map[string]any{"mode": "implicit", "ttl": "5m"}
	if !reflect.DeepEqual(body.PromptCacheOptions, expected) {
		t.Fatalf("300000ms TTL = %#v，期望 %#v", body.PromptCacheOptions, expected)
	}
}

func TestMoonshotCacheUnknownKimiModel(t *testing.T) {
	api := NewMoonshotApi(LlmConfig{APIKey: "test-key"})
	body := api.ModifyChatBody(moonshotChatBody("kimi-latest"))
	expected := map[string]any{"mode": "implicit", "ttl": "1h"}
	if !reflect.DeepEqual(body.PromptCacheOptions, expected) {
		t.Fatalf("未知 Kimi 模型 = %#v，期望 %#v", body.PromptCacheOptions, expected)
	}
}

func TestMoonshotCacheLongRetention(t *testing.T) {
	t.Setenv("TNT_CACHE_RETENTION", "long")
	api := NewMoonshotApi(LlmConfig{APIKey: "test-key"})
	body := api.ModifyChatBody(moonshotChatBody("kimi-k3"))
	expected := map[string]any{"mode": "implicit", "ttl": "1h"}
	if !reflect.DeepEqual(body.PromptCacheOptions, expected) {
		t.Fatalf("long 模式 = %#v，期望 %#v", body.PromptCacheOptions, expected)
	}
}

func TestMoonshotCacheLeavesOldModelsUntouched(t *testing.T) {
	api := NewMoonshotApi(LlmConfig{APIKey: "test-key"})
	body := api.ModifyChatBody(moonshotChatBody("kimi-k2.5"))
	if body.PromptCacheOptions != nil {
		t.Fatalf("kimi-k2.5 不应带 prompt_cache_options，得到 %#v", body.PromptCacheOptions)
	}
}

func TestMoonshotCacheNoneRetentionStripsOptions(t *testing.T) {
	t.Setenv("TNT_CACHE_RETENTION", "none")
	api := NewMoonshotApi(LlmConfig{APIKey: "test-key"})
	raw := moonshotChatBody("kimi-k3")
	raw.PromptCacheOptions = map[string]any{"mode": "implicit", "ttl": "1h"}
	body := api.ModifyChatBody(raw)
	if body.PromptCacheOptions != nil {
		t.Fatalf("none 模式应清除 prompt_cache_options，得到 %#v", body.PromptCacheOptions)
	}
}
