// 本文件：Bedrock 缓存点测试（原 bedrockCachePoint.test.ts 1:1 移植）。
package apis

import "testing"

func bedrockConvertBody(t *testing.T, model string, withTools bool) map[string]any {
	t.Helper()
	api, err := NewBedrockApi(LlmConfig{APIKey: "test-key"})
	if err != nil {
		t.Fatalf("NewBedrockApi: %v", err)
	}
	body := ChatCompletionCreateParams{
		Model: model,
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "stable instructions"},
			{Role: "user", Content: "first question"},
			{Role: "assistant", Content: "first answer"},
			{Role: "user", Content: "newest question"},
		},
	}
	if withTools {
		body.Tools = []ChatCompletionTool{{
			Type: "function",
			Function: ChatCompletionFunction{
				Name:        "Read",
				Description: "read a file",
				Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		}}
	}
	converted, err := api.convertBody(body)
	if err != nil {
		t.Fatalf("convertBody: %v", err)
	}
	return converted
}

func bedrockCachePoints(value any) []map[string]any {
	var found []map[string]any
	var walk func(any)
	walk = func(v any) {
		switch item := v.(type) {
		case []any:
			for _, element := range item {
				walk(element)
			}
		case map[string]any:
			if cp, ok := item["cachePoint"].(map[string]any); ok {
				found = append(found, cp)
			}
			for _, child := range item {
				walk(child)
			}
		}
	}
	walk(value)
	return found
}

func TestBedrockCachePointsDefaultOneHour(t *testing.T) {
	body := bedrockConvertBody(t, "anthropic.claude-sonnet-4-5-20250929-v1:0", true)
	points := bedrockCachePoints(body)
	if len(points) != 3 {
		t.Fatalf("cache points = %d, want 3", len(points))
	}
	for _, point := range points {
		if point["ttl"] != "1h" {
			t.Errorf("point ttl = %#v, want 1h", point["ttl"])
		}
	}
}

func TestBedrockCachePointsExtendedTTL(t *testing.T) {
	t.Setenv(CacheRetentionEnv, "long")
	body := bedrockConvertBody(t, "anthropic.claude-opus-4-5-20251101-v1:0", true)
	points := bedrockCachePoints(body)
	if len(points) != 3 {
		t.Fatalf("cache points = %d, want 3", len(points))
	}
	for _, point := range points {
		if point["ttl"] != "1h" {
			t.Errorf("point ttl = %#v, want 1h", point["ttl"])
		}
	}
}

func TestBedrockCachePointsFiveMinutesWithoutExtendedRetention(t *testing.T) {
	t.Setenv(CacheRetentionEnv, "long")
	body := bedrockConvertBody(t, "anthropic.claude-3-7-sonnet-20250219-v1:0", true)
	points := bedrockCachePoints(body)
	if len(points) != 3 {
		t.Fatalf("cache points = %d, want 3", len(points))
	}
	for _, point := range points {
		if point["ttl"] != "5m" {
			t.Errorf("point ttl = %#v, want 5m", point["ttl"])
		}
	}
}

func TestBedrockCachePointsNone(t *testing.T) {
	t.Setenv(CacheRetentionEnv, "none")
	if points := bedrockCachePoints(bedrockConvertBody(t, "anthropic.claude-sonnet-4-5", true)); len(points) != 0 {
		t.Errorf("cache points = %#v, want none", points)
	}
}

func TestBedrockCachePointsUnsupportedModel(t *testing.T) {
	if points := bedrockCachePoints(bedrockConvertBody(t, "meta.llama3-70b-instruct-v1:0", true)); len(points) != 0 {
		t.Errorf("cache points = %#v, want none", points)
	}
}

func TestBedrockCachePointsNoTools(t *testing.T) {
	body := bedrockConvertBody(t, "amazon.nova-pro-v1:0", false)
	if points := bedrockCachePoints(body); len(points) != 2 {
		t.Errorf("cache points = %d, want 2", len(points))
	}
	if _, ok := body["toolConfig"]; ok {
		t.Errorf("toolConfig should be absent")
	}
}
