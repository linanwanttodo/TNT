// 本文件：Anthropic 形状请求最终留下的缓存断点数测试。
// 来源：packages/openai-adapters/src/test/anthropic-breakpoints.vitest.ts
package test

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func anthropicStableHeadRequest() apis.ChatCompletionCreateParams {
	return apis.ChatCompletionCreateParams{
		Model: "claude-sonnet-4-5",
		Messages: []apis.ChatCompletionMessageParam{
			{Role: "system", Content: "the standing instructions for this session"},
			{Role: "user", Content: "first question"},
			{Role: "assistant", Content: "first answer"},
			{Role: "user", Content: "second question"},
		},
		Tools: []apis.ChatCompletionTool{{
			Type: "function",
			Function: apis.ChatCompletionFunction{
				Name:        "Read",
				Description: "read a file",
				Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		}},
		Stream: false,
	}
}

func countBreakpointsInList(items any) int {
	list, ok := items.([]any)
	if !ok {
		return 0
	}
	total := 0
	for _, item := range list {
		entry, _ := item.(map[string]any)
		if entry == nil {
			continue
		}
		if entry["cache_control"] != nil {
			total++
		}
		if content, ok := entry["content"].([]any); ok {
			for _, block := range content {
				if bm, ok := block.(map[string]any); ok && bm["cache_control"] != nil {
					total++
				}
			}
		}
	}
	return total
}

func countAnthropicBreakpoints(body map[string]any) int {
	return countBreakpointsInList(body["system"]) +
		countBreakpointsInList(body["tools"]) +
		countBreakpointsInList(body["messages"])
}

// captureAnthropicBody 用 TLS mock 服务器抓取 Anthropic 适配器真正发出的请求体。
// 通过重定向 http.DefaultTransport 的拨号地址，保留原始 apiBase（适配器按
// apiBase 判定 DeepSeek 等缓存策略）。
func captureAnthropicBody(t *testing.T, api *apis.AnthropicApi, body apis.ChatCompletionCreateParams) (map[string]any, string) {
	t.Helper()
	var captured map[string]any
	var rawBody string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		rawBody = string(raw)
		_ = json.Unmarshal(raw, &captured)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg_test","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"model":"claude-sonnet-4-5","stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	}))
	defer server.Close()

	originalTransport := http.DefaultTransport
	dialer := &net.Dialer{}
	http.DefaultTransport = &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, server.Listener.Addr().String())
		},
	}
	defer func() { http.DefaultTransport = originalTransport }()

	if _, err := api.ChatCompletionNonStream(context.Background(), body); err != nil {
		t.Fatalf("请求失败：%v", err)
	}
	return captured, rawBody
}

func newAnthropicForTest(config apis.AnthropicConfig) *apis.AnthropicApi {
	if config.Provider == "" {
		config.Provider = "anthropic"
	}
	if config.APIKey == "" {
		config.APIKey = "test-key"
	}
	if config.APIBase == "" {
		config.APIBase = "https://api.anthropic.com/v1/"
	}
	return apis.NewAnthropicApi(config)
}

func TestAnthropicBreakpointsKeepAtMostTwo(t *testing.T) {
	api := newAnthropicForTest(apis.AnthropicConfig{LlmConfig: apis.LlmConfig{APIBase: "https://api.anthropic.com/v1/"}})
	body, _ := captureAnthropicBody(t, api, anthropicStableHeadRequest())
	count := countAnthropicBreakpoints(body)
	if count > 2 {
		t.Fatalf("断点数 = %d，期望 <= 2", count)
	}
	if count == 0 {
		t.Fatalf("至少应留下 1 个断点")
	}
}

func TestAnthropicBreakpointsKeepNewestTurn(t *testing.T) {
	api := newAnthropicForTest(apis.AnthropicConfig{LlmConfig: apis.LlmConfig{APIBase: "https://api.anthropic.com/v1/"}})
	body, _ := captureAnthropicBody(t, api, anthropicStableHeadRequest())
	messages, _ := body["messages"].([]any)
	if len(messages) == 0 {
		t.Fatalf("缺少 messages")
	}
	last, _ := messages[len(messages)-1].(map[string]any)
	content, _ := last["content"].([]any)
	marked := false
	for _, block := range content {
		if bm, ok := block.(map[string]any); ok && bm["cache_control"] != nil {
			marked = true
		}
	}
	if !marked {
		t.Fatalf("最新一轮应带 cache_control")
	}
}

func TestAnthropicBreakpointsNoneForDeepSeekEndpoint(t *testing.T) {
	api := newAnthropicForTest(apis.AnthropicConfig{LlmConfig: apis.LlmConfig{APIBase: "https://api.deepseek.com/anthropic/"}})
	body, rawBody := captureAnthropicBody(t, api, anthropicStableHeadRequest())
	if count := countAnthropicBreakpoints(body); count != 0 {
		t.Fatalf("DeepSeek 端点断点数 = %d，期望 0", count)
	}
	if strings.Contains(rawBody, "cache_control") {
		t.Fatalf("DeepSeek 端点请求体不应包含 cache_control")
	}
}

func TestAnthropicBreakpointsNoneForDeepSeekModelBehindGateway(t *testing.T) {
	api := newAnthropicForTest(apis.AnthropicConfig{LlmConfig: apis.LlmConfig{APIBase: "https://gateway.internal/anthropic/"}})
	request := anthropicStableHeadRequest()
	request.Model = "deepseek-chat"
	body, _ := captureAnthropicBody(t, api, request)
	if count := countAnthropicBreakpoints(body); count != 0 {
		t.Fatalf("DeepSeek 模型断点数 = %d，期望 0", count)
	}
}

func TestAnthropicBreakpointsHonoursCallerBudget(t *testing.T) {
	api := newAnthropicForTest(apis.AnthropicConfig{
		LlmConfig:          apis.LlmConfig{APIBase: "https://api.anthropic.com/v1/"},
		CacheControlFormat: &apis.CacheControlFormat{MaxBreakpoints: intPtr(1)},
	})
	body, _ := captureAnthropicBody(t, api, anthropicStableHeadRequest())
	if count := countAnthropicBreakpoints(body); count != 1 {
		t.Fatalf("自定义预算断点数 = %d，期望 1", count)
	}
}

func TestAnthropicBreakpointsDisabledCaching(t *testing.T) {
	api := newAnthropicForTest(apis.AnthropicConfig{
		LlmConfig:       apis.LlmConfig{APIBase: "https://api.anthropic.com/v1/"},
		CachingStrategy: apis.CachingStrategyNone,
	})
	body, _ := captureAnthropicBody(t, api, anthropicStableHeadRequest())
	if count := countAnthropicBreakpoints(body); count != 0 {
		t.Fatalf("关闭缓存时断点数 = %d，期望 0", count)
	}
}
