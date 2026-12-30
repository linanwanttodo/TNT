// 本文件：AnthropicUtils 的 Go 端行为测试（Azure 端点识别、请求头）。
// 来源：packages/openai-adapters/src/apis/AnthropicUtils.test.ts
package apis

import (
	"strings"
	"testing"
)

func TestIsAzureAnthropicEndpoint(t *testing.T) {
	trueCases := []struct {
		name string
		url  string
	}{
		{"Azure AI Foundry", "https://my-resource.services.ai.azure.com/anthropic"},
		{"Azure Cognitive Services", "https://my-resource.cognitiveservices.azure.com/anthropic"},
		{"大小写不敏感", "https://my-resource.SERVICES.AI.AZURE.COM/anthropic"},
		{"混合大小写", "https://My-Resource.Services.AI.Azure.Com/anthropic/v1/messages"},
	}
	for _, tc := range trueCases {
		if !IsAzureAnthropicEndpoint(tc.url) {
			t.Errorf("%s: 期望 true，得到 false（%s）", tc.name, tc.url)
		}
	}

	falseCases := []struct {
		name string
		url  string
	}{
		{"标准 Anthropic 端点", "https://api.anthropic.com"},
		{"空串（undefined 语义）", ""},
		{"非法 URL", "not-a-valid-url"},
		{"其他提供商", "https://api.openai.com/v1"},
		{"Azure 字样在路径而非主机名", "https://evil.com/services.ai.azure.com/anthropic"},
		{"Azure 域名作为非 Azure 域名的子域", "https://services.ai.azure.com.evil.com/anthropic"},
	}
	for _, tc := range falseCases {
		if IsAzureAnthropicEndpoint(tc.url) {
			t.Errorf("%s: 期望 false，得到 true（%s）", tc.name, tc.url)
		}
	}
}

func TestGetAnthropicHeadersAuth(t *testing.T) {
	cases := []struct {
		name       string
		apiKey     string
		apiBase    string
		wantHeader string
		wantKey    string
	}{
		{"标准 Anthropic 端点", "test-key", "https://api.anthropic.com", "x-api-key", "test-key"},
		{"Azure AI Foundry 端点", "azure-key", "https://my-resource.services.ai.azure.com/anthropic", "x-api-key", "azure-key"},
		{"Azure 认知服务端点", "azure-key", "https://my-resource.cognitiveservices.azure.com/anthropic", "api-key", "azure-key"},
		{"apiBase 为空", "test-key", "", "x-api-key", "test-key"},
	}
	for _, tc := range cases {
		headers := GetAnthropicHeaders(tc.apiKey, false, tc.apiBase)
		if headers[tc.wantHeader] != tc.wantKey {
			t.Errorf("%s: %s 头应为 %q，得到 %q", tc.name, tc.wantHeader, tc.wantKey, headers[tc.wantHeader])
		}
		other := "x-api-key"
		if tc.wantHeader == "x-api-key" {
			other = "api-key"
		}
		if _, exists := headers[other]; exists {
			t.Errorf("%s: 不应出现 %s 头", tc.name, other)
		}
	}
}

func TestGetAnthropicHeadersCachingAndStandard(t *testing.T) {
	headers := GetAnthropicHeaders("test-key", true, "")
	if headers["anthropic-beta"] != "prompt-caching-2024-07-31" {
		t.Errorf("开启缓存应有 anthropic-beta，得到 %q", headers["anthropic-beta"])
	}
	if headers["anthropic-version"] != "2023-06-01" {
		t.Errorf("anthropic-version 应为 2023-06-01，得到 %q", headers["anthropic-version"])
	}
	if headers["Content-Type"] != "application/json" || headers["Accept"] != "application/json" {
		t.Errorf("Content-Type/Accept 头不符合预期：%#v", headers)
	}

	noCache := GetAnthropicHeaders("test-key", false, "")
	if _, exists := noCache["anthropic-beta"]; exists {
		t.Error("关闭缓存时不应有 anthropic-beta")
	}

	azure := GetAnthropicHeaders("azure-key", true, "https://my-resource.services.ai.azure.com/anthropic")
	if azure["anthropic-beta"] != "prompt-caching-2024-07-31" {
		t.Errorf("Azure 端点开启缓存也应有 anthropic-beta，得到 %q", azure["anthropic-beta"])
	}

	ctx := GetAnthropicHeaders("test-key", true, "", true)
	if ctx["anthropic-beta"] != "prompt-caching-2024-07-31,context-management-2025-06-27" {
		t.Errorf("context management beta 未按预期拼接：%q", ctx["anthropic-beta"])
	}
}

func TestGetAnthropicHeadersMismatchWarning(t *testing.T) {
	var warnings []string
	original := anthropicWarn
	anthropicWarn = func(msg string) { warnings = append(warnings, msg) }
	t.Cleanup(func() { anthropicWarn = original })

	GetAnthropicHeaders("sk-ant-test-key", false, "https://my-resource.services.ai.azure.com/anthropic")
	if len(warnings) == 0 || !strings.Contains(warnings[0], "Azure endpoint detected") {
		t.Fatalf("Azure 端点配 Anthropic key 应告警，得到 %#v", warnings)
	}

	warnings = nil
	GetAnthropicHeaders("azure-api-key-12345", false, "https://my-resource.services.ai.azure.com/anthropic")
	if len(warnings) != 0 {
		t.Fatalf("Azure 端点配 Azure key 不应告警，得到 %#v", warnings)
	}

	warnings = nil
	GetAnthropicHeaders("sk-ant-test-key", false, "https://api.anthropic.com")
	if len(warnings) != 0 {
		t.Fatalf("标准端点配 Anthropic key 不应告警，得到 %#v", warnings)
	}
}

func TestGetAnthropicErrorMessage(t *testing.T) {
	cases := map[string]string{
		"api_error":             "An unexpected error has occurred internal to Anthropic's systems.",
		"invalid_request_error": "There was an issue with the format or content of your request.",
		"authentication_error":  "There's an issue with your API key.",
		"permission_error":      "Your API key does not have permission to use the specified resource.",
		"not_found_error":       "The requested resource was not found.",
		"rate_limit_error":      "Your account has hit a rate limit.",
		"overloaded_error":      "Anthropic's API is temporarily overloaded. Please check their status page: https://status.anthropic.com/#past-incidents",
		"timeout_error":         "Anthropic API timed out. Please check their status page: https://status.anthropic.com/#past-incidents",
		"billing_error":         "raw billing message",
		"unknown":               "raw unknown message",
	}
	for typ, want := range cases {
		raw := "raw " + typ + " message"
		if typ == "billing_error" || typ == "unknown" {
			raw = want
		}
		if got := GetAnthropicErrorMessage(typ, raw); got != want {
			t.Errorf("%s: got %q want %q", typ, got, want)
		}
	}
}

func TestGetAnthropicMediaTypeFromDataUrl(t *testing.T) {
	cases := []struct {
		url  string
		want string
	}{
		{"data:image/png;base64,AAAA", "image/png"},
		{"data:image/gif;base64,AAAA", "image/gif"},
		{"data:image/webp;base64,AAAA", "image/webp"},
		{"data:image/bmp;base64,AAAA", "image/jpeg"},
		{"https://example.com/a.png", "image/jpeg"},
		{"", "image/jpeg"},
	}
	for _, tc := range cases {
		if got := GetAnthropicMediaTypeFromDataUrl(tc.url); got != tc.want {
			t.Errorf("%q: got %q want %q", tc.url, got, tc.want)
		}
	}
}

func TestIsDeepSeekEndpoint(t *testing.T) {
	if !IsDeepSeekEndpoint("https://api.deepseek.com/anthropic", "") {
		t.Error("api.deepseek.com 应识别为 DeepSeek")
	}
	if !IsDeepSeekEndpoint("", "deepseek-chat") {
		t.Error("模型名含 deepseek 应识别为 DeepSeek")
	}
	if IsDeepSeekEndpoint("https://api.anthropic.com", "claude-sonnet-4-6") {
		t.Error("Anthropic 请求不应识别为 DeepSeek")
	}
}

func TestCountCacheBreakpointsAndToolChoice(t *testing.T) {
	body := map[string]any{
		"system": []any{ghTextBlockCached("sys")},
		"tools":  []any{map[string]any{"name": "t", "cache_control": ghEphemeral()}},
		"messages": []any{
			map[string]any{"role": "user", "content": []any{ghTextBlockCached("u")}},
		},
	}
	if got := CountCacheBreakpoints(body); got != 3 {
		t.Fatalf("断点数应为 3，得到 %d", got)
	}

	if got := OpenAIToolChoiceToAnthropicToolChoice(nil); got != nil {
		t.Errorf("nil tool_choice 应返回 nil，得到 %#v", got)
	}
	if got := OpenAIToolChoiceToAnthropicToolChoice("none"); got != nil {
		t.Errorf("none tool_choice 应返回 nil，得到 %#v", got)
	}
	ghAssertEqual(t, OpenAIToolChoiceToAnthropicToolChoice("required"), map[string]any{"type": "any"}, "required")
	ghAssertEqual(t, OpenAIToolChoiceToAnthropicToolChoice("auto"), map[string]any{"type": "auto"}, "auto")
	ghAssertEqual(t, OpenAIToolChoiceToAnthropicToolChoice(map[string]any{
		"type":     "function",
		"function": map[string]any{"name": "foo"},
	}), map[string]any{"type": "tool", "name": "foo"}, "function")
	ghAssertEqual(t, OpenAIToolChoiceToAnthropicToolChoice(map[string]any{
		"type":          "allowed_tools",
		"allowed_tools": map[string]any{"mode": "auto"},
	}), map[string]any{"type": "auto"}, "allowed_tools/auto")
	ghAssertEqual(t, OpenAIToolChoiceToAnthropicToolChoice(map[string]any{
		"type":          "allowed_tools",
		"allowed_tools": map[string]any{"mode": "required"},
	}), map[string]any{"type": "any"}, "allowed_tools/required")
}

func TestOpenAIToolToAnthropicTool(t *testing.T) {
	tool := OpenAIToolToAnthropicTool(ChatCompletionTool{
		Type: "function",
		Function: ChatCompletionFunction{
			Name:        "get_weather",
			Description: "weather",
			Parameters:  map[string]any{"type": "object"},
		},
	})
	ghAssertEqual(t, tool, map[string]any{
		"name":         "get_weather",
		"description":  "weather",
		"input_schema": map[string]any{"type": "object"},
	}, "tool")

	if got := OpenAIToolToAnthropicTool(ChatCompletionTool{Type: "custom"}); got != nil {
		t.Fatal("非 function 工具应返回 nil（TS 抛错）")
	}
}

func TestAddCacheControlToLastTwoUserMessagesIdempotent(t *testing.T) {
	messages := []any{
		ghUserTextBlock("first"),
		ghUserTextBlock("second"),
		ghUserTextBlock("third"),
	}
	AddCacheControlToLastTwoUserMessages(messages)
	AddCacheControlToLastTwoUserMessages(messages)
	cached := 0
	for _, raw := range messages {
		msg := raw.(map[string]any)
		for _, block := range msg["content"].([]any) {
			if _, exists := block.(map[string]any)["cache_control"]; exists {
				cached++
			}
		}
	}
	if cached != 2 {
		t.Fatalf("幂等调用后应恰有 2 个断点，得到 %d", cached)
	}
}
