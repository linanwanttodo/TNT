// 文件用途：Bedrock provider 测试（构造默认值、消息转换、缓存点、多模态与思考块）。
// 来源：core/llm/llms/Bedrock.vitest.ts
package llms

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

func newTestBedrock(options llm.LLMOptions) *Bedrock {
	if options.APIKey == "" {
		options.APIKey = "test-key"
	}
	if options.Model == "" {
		options.Model = "anthropic.claude-3-sonnet-20240229-v1:0"
	}
	if options.Region == "" {
		options.Region = "us-east-1"
	}
	return NewBedrock(options)
}

func TestBedrockProviderContract(t *testing.T) {
	t.Run("默认选项初始化", func(t *testing.T) {
		b := newTestBedrock(llm.LLMOptions{})
		if b.Region != "us-east-1" {
			t.Fatalf("region = %q", b.Region)
		}
		if b.Profile != "bedrock" {
			t.Fatalf("profile = %q", b.Profile)
		}
		if strings.TrimSuffix(b.APIBase, "/") != "https://bedrock-runtime.us-east-1.amazonaws.com" {
			t.Fatalf("apiBase = %q", b.APIBase)
		}
	})

	t.Run("自定义选项生效", func(t *testing.T) {
		b := newTestBedrock(llm.LLMOptions{
			Region:  "us-west-2",
			Profile: "custom-profile",
			APIBase: "https://custom-endpoint.amazonaws.com/",
		})
		if b.Region != "us-west-2" || b.Profile != "custom-profile" {
			t.Fatalf("region/profile = %q/%q", b.Region, b.Profile)
		}
		if b.APIBase != "https://custom-endpoint.amazonaws.com/" {
			t.Fatalf("apiBase = %q", b.APIBase)
		}
	})

	t.Run("空输入重排报错", func(t *testing.T) {
		b := newTestBedrock(llm.LLMOptions{})
		if _, err := b.Rerank(context.Background(), "", nil); err == nil || err.Error() != "Query and chunks must not be empty" {
			t.Fatalf("rerank error = %v", err)
		}
	})
}

func TestBedrockMessageConversion(t *testing.T) {
	b := newTestBedrock(llm.LLMOptions{})

	t.Run("简单 user/assistant 消息转换", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "user", Content: "Hello"},
			{Role: "assistant", Content: "Hi there"},
		}
		converted, err := b.convertMessages(messages, map[string]bool{})
		if err != nil {
			t.Fatal(err)
		}
		want := []map[string]any{
			{"role": "user", "content": []map[string]any{{"text": "Hello"}}},
			{"role": "assistant", "content": []map[string]any{{"text": "Hi there"}}},
		}
		assertJSONEqual(t, converted, want)
	})

	t.Run("tool 响应转换", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "user", Content: "Use a tool"},
			{Role: "assistant", Content: "", ToolCalls: []core.ToolCallDelta{{
				ID: "tool-1", Type: "function",
				Function: &core.ToolCallFunction{Name: "test_tool", Arguments: `{"arg":"value"}`},
			}}},
			{Role: "tool", Content: "Tool result", ToolCallID: "tool-1"},
		}
		converted, err := b.convertMessages(messages, map[string]bool{"test_tool": true})
		if err != nil {
			t.Fatal(err)
		}
		want := []map[string]any{
			{"role": "user", "content": []map[string]any{{"text": "Use a tool"}}},
			{"role": "assistant", "content": []map[string]any{
				{"toolUse": map[string]any{
					"toolUseId": "tool-1", "name": "test_tool",
					"input": map[string]any{"arg": "value"},
				}},
			}},
			{"role": "user", "content": []map[string]any{
				{"toolResult": map[string]any{
					"toolUseId": "tool-1",
					"content":   []any{map[string]any{"text": "Tool result"}},
				}},
			}},
		}
		assertJSONEqual(t, converted, want)
	})

	t.Run("不可用工具调用转成文本", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "user", Content: "Use a tool"},
			{Role: "assistant", Content: "", ToolCalls: []core.ToolCallDelta{{
				ID: "tool-1", Type: "function",
				Function: &core.ToolCallFunction{Name: "unavailable_tool", Arguments: `{"arg":"value"}`},
			}}},
		}
		converted, err := b.convertMessages(messages, map[string]bool{})
		if err != nil {
			t.Fatal(err)
		}
		if len(converted) != 2 {
			t.Fatalf("len = %d", len(converted))
		}
		blocks := converted[1]["content"].([]map[string]any)
		text, _ := blocks[0]["text"].(string)
		if !strings.Contains(text, "Assistant tool call:") {
			t.Fatalf("text = %q", text)
		}
	})

	t.Run("thinking 消息转换", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "user", Content: "Think about this"},
			{Role: "thinking", Content: "I am thinking about the solution"},
			{Role: "assistant", Content: "Here's my answer"},
		}
		converted, err := b.convertMessages(messages, map[string]bool{})
		if err != nil {
			t.Fatal(err)
		}
		want := []map[string]any{
			{"role": "user", "content": []map[string]any{{"text": "Think about this"}}},
			{"role": "assistant", "content": []map[string]any{
				{"reasoningContent": map[string]any{
					"reasoningText": map[string]any{"text": "I am thinking about the solution", "signature": ""},
				}},
				{"text": "Here's my answer"},
			}},
		}
		assertJSONEqual(t, converted, want)
	})

	t.Run("redacted thinking 消息转换", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "user", Content: "Think about this"},
			{Role: "thinking", Content: "", RedactedThinking: "redacted-content-bytes"},
			{Role: "assistant", Content: "Here's my answer"},
		}
		converted, err := b.convertMessages(messages, map[string]bool{})
		if err != nil {
			t.Fatal(err)
		}
		blocks := converted[1]["content"].([]map[string]any)
		reasoning, _ := blocks[0]["reasoningContent"].(map[string]any)
		raw, ok := reasoning["redactedContent"].([]byte)
		if !ok {
			t.Fatalf("redactedContent type = %T", reasoning["redactedContent"])
		}
		if string(raw) != "redacted-content-bytes" {
			t.Fatalf("redactedContent = %q", string(raw))
		}
	})

	t.Run("多模态内容转换", func(t *testing.T) {
		messages := []core.ChatMessage{{Role: "user", Content: []core.MessagePart{
			{Type: "text", Text: "Look at this image:"},
			{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: "data:image/jpeg;base64,/9j/4AAQSkZJRg=="}},
		}}}
		converted, err := b.convertMessages(messages, map[string]bool{})
		if err != nil {
			t.Fatal(err)
		}
		blocks := converted[0]["content"].([]map[string]any)
		if len(blocks) != 2 {
			t.Fatalf("blocks = %d", len(blocks))
		}
		image := blocks[1]["image"].(map[string]any)
		if image["format"] != "jpeg" {
			t.Fatalf("format = %v", image["format"])
		}
		source := image["source"].(map[string]any)
		bytes := source["bytes"].([]byte)
		encoded, _ := json.Marshal(bytes)
		var decoded string
		_ = json.Unmarshal(encoded, &decoded)
		if decoded != "/9j/4AAQSkZJRg==" {
			t.Fatalf("bytes base64 = %q", decoded)
		}
	})

	t.Run("cacheConversation 开启时给最后两条 user 消息加缓存点", func(t *testing.T) {
		cached := newTestBedrock(llm.LLMOptions{
			CacheBehavior: &core.CacheBehavior{CacheConversation: ptrBool(true), CacheSystemMessage: ptrBool(true)},
		})
		messages := []core.ChatMessage{
			{Role: "system", Content: "You are a helpful assistant"},
			{Role: "user", Content: "First message"},
			{Role: "assistant", Content: "First response"},
			{Role: "user", Content: "Second message"},
		}
		converted, err := cached.convertMessages(messages, map[string]bool{})
		if err != nil {
			t.Fatal(err)
		}
		if len(converted) != 3 {
			t.Fatalf("len = %d, want 3", len(converted))
		}
		for _, index := range []int{0, 2} {
			blocks := converted[index]["content"].([]map[string]any)
			found := false
			for _, block := range blocks {
				if block["cachePoint"] != nil {
					found = true
				}
			}
			if !found {
				t.Fatalf("message %d has no cachePoint", index)
			}
		}
		firstText := converted[0]["content"].([]map[string]any)[0]["text"].(string)
		if !strings.HasPrefix(firstText, "First message") || firstText == "First message" {
			t.Fatalf("first text = %q", firstText)
		}
	})

	t.Run("promptCaching 开启时同样加缓存点", func(t *testing.T) {
		cached := newTestBedrock(llm.LLMOptions{
			CompletionOptions: &core.CompletionOptions{
				BaseCompletionOptions: core.BaseCompletionOptions{PromptCaching: ptrBool(true)},
			},
		})
		messages := []core.ChatMessage{
			{Role: "user", Content: "First message"},
			{Role: "assistant", Content: "First response"},
			{Role: "user", Content: "Second message"},
		}
		converted, err := cached.convertMessages(messages, map[string]bool{})
		if err != nil {
			t.Fatal(err)
		}
		if len(converted) != 3 {
			t.Fatalf("len = %d, want 3", len(converted))
		}
		blocks := converted[0]["content"].([]map[string]any)
		if blocks[len(blocks)-1]["cachePoint"] == nil {
			t.Fatalf("missing cachePoint: %v", blocks)
		}
	})

	t.Run("都关闭时不加缓存点", func(t *testing.T) {
		plain := newTestBedrock(llm.LLMOptions{
			CacheBehavior:     &core.CacheBehavior{CacheConversation: ptrBool(false), CacheSystemMessage: ptrBool(false)},
			CompletionOptions: &core.CompletionOptions{BaseCompletionOptions: core.BaseCompletionOptions{PromptCaching: ptrBool(false)}},
		})
		messages := []core.ChatMessage{
			{Role: "user", Content: "First message"},
			{Role: "assistant", Content: "First response"},
			{Role: "user", Content: "Second message"},
		}
		converted, err := plain.convertMessages(messages, map[string]bool{})
		if err != nil {
			t.Fatal(err)
		}
		for _, message := range converted {
			for _, block := range message["content"].([]map[string]any) {
				if block["cachePoint"] != nil {
					t.Fatalf("unexpected cachePoint: %v", block)
				}
			}
		}
		text := converted[0]["content"].([]map[string]any)[0]["text"]
		if text != "First message" {
			t.Fatalf("text = %v", text)
		}
	})
}

// TestBedrockRerankErrorPaths 校验重排错误语义。
func TestBedrockProviderRerankEmpty(t *testing.T) {
	b := newTestBedrock(llm.LLMOptions{})
	if _, err := b.Rerank(context.Background(), "", []core.Chunk{{ChunkWithoutID: core.ChunkWithoutID{Content: "doc"}}}); err == nil {
		t.Fatal("expected error for empty query")
	}
}

func assertJSONEqual(t *testing.T, got, want any) {
	t.Helper()
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if !reflect.DeepEqual(normalizeJSON(t, gotJSON), normalizeJSON(t, wantJSON)) {
		t.Fatalf("JSON mismatch:\n got: %s\nwant: %s", gotJSON, wantJSON)
	}
}

func normalizeJSON(t *testing.T, data []byte) any {
	t.Helper()
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("invalid JSON %s: %v", data, err)
	}
	return parsed
}
