// 本文件：Vercel AI SDK 流事件 → OpenAI chunk 的转换测试。
// 来源：packages/openai-adapters/src/test/vercelStreamConverter.test.ts
package test

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

var vercelTestOptions = openai_adapters.VercelStreamConverterOptions{Model: "gpt-4o-mini"}

func TestConvertVercelStreamPartTextDelta(t *testing.T) {
	result, err := openai_adapters.ConvertVercelStreamPart(openai_adapters.VercelStreamPart{
		Type: "text-delta", ID: "text-1", Text: "Hello",
	}, vercelTestOptions)
	if err != nil || result == nil {
		t.Fatalf("转换结果为空：%v", err)
	}
	if result.Object != "chat.completion.chunk" || result.Model != "gpt-4o-mini" {
		t.Fatalf("chunk 元数据不符：%#v", result)
	}
	if len(result.Choices) != 1 || result.Choices[0].Delta.Content == nil || *result.Choices[0].Delta.Content != "Hello" {
		t.Fatalf("delta content 不符：%#v", result.Choices)
	}
}

func TestConvertVercelStreamPartReasoningDelta(t *testing.T) {
	result, err := openai_adapters.ConvertVercelStreamPart(openai_adapters.VercelStreamPart{
		Type: "reasoning-delta", ID: "reasoning-1", Text: "Let me think...",
	}, vercelTestOptions)
	if err != nil || result == nil {
		t.Fatalf("转换结果为空：%v", err)
	}
	delta := result.Choices[0].Delta
	if delta.ReasoningContent == nil || *delta.ReasoningContent != "Let me think..." {
		t.Fatalf("reasoning_content = %v", delta.ReasoningContent)
	}
	if delta.Content != nil {
		t.Fatalf("content 应为空")
	}
}

func TestConvertVercelStreamPartToolCallWithoutThoughtSignature(t *testing.T) {
	result, err := openai_adapters.ConvertVercelStreamPart(openai_adapters.VercelStreamPart{
		Type: "tool-call", ToolCallID: "call_abc123", ToolName: "readFile",
		Input: map[string]any{"filepath": "/path/to/file"},
	}, vercelTestOptions)
	if err != nil {
		t.Fatalf("转换失败：%v", err)
	}
	if result != nil {
		t.Fatalf("无 thoughtSignature 的 tool-call 应返回 nil，得到 %#v", result)
	}
}

func TestConvertVercelStreamPartToolCallWithThoughtSignature(t *testing.T) {
	result, err := openai_adapters.ConvertVercelStreamPart(openai_adapters.VercelStreamPart{
		Type: "tool-call", ToolCallID: "call_abc123", ToolName: "readFile",
		Input: map[string]any{"filepath": "/path/to/file"},
		ProviderMetadata: &openai_adapters.VercelProviderMetadata{
			Google: &openai_adapters.VercelThoughtSignature{ThoughtSignature: "sig123"},
		},
	}, vercelTestOptions)
	if err != nil || result == nil {
		t.Fatalf("转换结果为空：%v", err)
	}
	toolCalls := result.Choices[0].Delta.ToolCalls
	if len(toolCalls) != 1 {
		t.Fatalf("tool_calls 数量 = %d", len(toolCalls))
	}
	expectedExtra := map[string]any{"google": map[string]any{"thought_signature": "sig123"}}
	if !reflect.DeepEqual(toolCalls[0].ExtraContent, expectedExtra) {
		t.Fatalf("extra_content = %#v，期望 %#v", toolCalls[0].ExtraContent, expectedExtra)
	}
}

func TestConvertVercelStreamPartToolInputDelta(t *testing.T) {
	result, err := openai_adapters.ConvertVercelStreamPart(openai_adapters.VercelStreamPart{
		Type: "tool-input-delta", ID: "call_abc123", Delta: `{"filepath":`,
	}, vercelTestOptions)
	if err != nil || result == nil {
		t.Fatalf("转换结果为空：%v", err)
	}
	toolCalls := result.Choices[0].Delta.ToolCalls
	if len(toolCalls) != 1 || toolCalls[0].Function.Arguments != `{"filepath":` {
		t.Fatalf("tool_calls = %#v", toolCalls)
	}
}

func TestConvertVercelStreamPartFinish(t *testing.T) {
	result, err := openai_adapters.ConvertVercelStreamPart(openai_adapters.VercelStreamPart{
		Type: "finish", FinishReason: "stop",
		TotalUsage: &openai_adapters.VercelUsage{InputTokens: 100, OutputTokens: 50, TotalTokens: intPtr(150)},
	}, vercelTestOptions)
	if err != nil || result == nil {
		t.Fatalf("转换结果为空：%v", err)
	}
	expected := &apis.CompletionUsage{PromptTokens: 100, CompletionTokens: 50, TotalTokens: 150}
	if !reflect.DeepEqual(result.Usage, expected) {
		t.Fatalf("usage = %#v，期望 %#v", result.Usage, expected)
	}
}

func intPtr(v int) *int { return &v }

func TestConvertVercelStreamPartError(t *testing.T) {
	_, err := openai_adapters.ConvertVercelStreamPart(openai_adapters.VercelStreamPart{
		Type: "error", Error: "Test error",
	}, vercelTestOptions)
	if err == nil || err.Error() != "Test error" {
		t.Fatalf("err = %v，期望 Test error", err)
	}
}

func TestConvertVercelStreamPartIgnoredEvents(t *testing.T) {
	cases := []openai_adapters.VercelStreamPart{
		{Type: "start-step"},
		{Type: "finish-step", FinishReason: "stop", Usage: &openai_adapters.VercelUsage{InputTokens: 100, OutputTokens: 50}},
		{Type: "tool-result", ToolCallID: "call_abc123", Result: map[string]any{"success": true}},
		{Type: "source", Source: map[string]any{"url": "https://example.com"}},
		{Type: "file", File: map[string]any{"name": "output.txt", "content": "file content"}},
	}
	for _, part := range cases {
		result, err := openai_adapters.ConvertVercelStreamPart(part, vercelTestOptions)
		if err != nil {
			t.Errorf("%s: 转换意外失败：%v", part.Type, err)
		}
		if result != nil {
			t.Errorf("%s: 应返回 nil，得到 %#v", part.Type, result)
		}
	}
}

func TestConvertVercelStreamPartToolInputStart(t *testing.T) {
	result, err := openai_adapters.ConvertVercelStreamPart(openai_adapters.VercelStreamPart{
		Type: "tool-input-start", ID: "call_abc123", ToolName: "readFile",
	}, vercelTestOptions)
	if err != nil || result == nil {
		t.Fatalf("转换结果为空：%v", err)
	}
	toolCalls := result.Choices[0].Delta.ToolCalls
	if len(toolCalls) != 1 {
		t.Fatalf("tool_calls 数量 = %d", len(toolCalls))
	}
	if toolCalls[0].ID != "call_abc123" || toolCalls[0].Type != "function" || toolCalls[0].Function.Name != "readFile" || toolCalls[0].Function.Arguments != "" {
		t.Fatalf("tool_calls = %#v", toolCalls[0])
	}
}

func runVercelStream(t *testing.T, parts []openai_adapters.VercelStreamPart) ([]apis.ChatCompletionChunk, error) {
	t.Helper()
	in := make(chan openai_adapters.VercelStreamPart, len(parts))
	for _, part := range parts {
		in <- part
	}
	close(in)
	errCh := make(chan error, 1)
	stream := apis.Stream[openai_adapters.VercelStreamPart]{Ch: in, Err: errCh}
	go func() { errCh <- nil }()
	converted := openai_adapters.ConvertVercelStream(stream, vercelTestOptions)
	chunks := make([]apis.ChatCompletionChunk, 0)
	for chunk := range converted.Ch {
		chunks = append(chunks, chunk)
	}
	err := converted.ReadErr()
	if err != nil {
		return chunks, err
	}
	return chunks, nil
}

func TestConvertVercelStreamMixedEvents(t *testing.T) {
	chunks, err := runVercelStream(t, []openai_adapters.VercelStreamPart{
		{Type: "start-step"},
		{Type: "text-delta", ID: "text-1", Text: "Hello "},
		{Type: "text-delta", ID: "text-1", Text: "world"},
		{Type: "tool-input-start", ID: "call_1", ToolName: "test"},
		{Type: "tool-input-delta", ID: "call_1", Delta: `{"arg":"value"}`},
		{Type: "tool-input-end", ID: "call_1"},
		{Type: "tool-call", ToolCallID: "call_1", ToolName: "test", Input: map[string]any{"arg": "value"}},
		{Type: "finish-step", FinishReason: "stop", Usage: &openai_adapters.VercelUsage{InputTokens: 10, OutputTokens: 5}},
		{Type: "finish", FinishReason: "stop", TotalUsage: &openai_adapters.VercelUsage{InputTokens: 10, OutputTokens: 5}},
	})
	if err != nil {
		t.Fatalf("流转换失败：%v", err)
	}
	if len(chunks) != 5 {
		t.Fatalf("块数量 = %d，期望 5", len(chunks))
	}
	if *chunks[0].Choices[0].Delta.Content != "Hello " || *chunks[1].Choices[0].Delta.Content != "world" {
		t.Fatalf("文本块不符")
	}
	if chunks[2].Choices[0].Delta.ToolCalls[0].ID != "call_1" || chunks[2].Choices[0].Delta.ToolCalls[0].Function.Name != "test" {
		t.Fatalf("tool-input-start 块不符：%#v", chunks[2])
	}
	if chunks[3].Choices[0].Delta.ToolCalls[0].Function.Arguments != `{"arg":"value"}` {
		t.Fatalf("tool-input-delta 块不符：%#v", chunks[3])
	}
	if chunks[4].Usage == nil {
		t.Fatalf("最后一块应带 usage")
	}
}

func TestConvertVercelStreamErrorEvent(t *testing.T) {
	chunks, err := runVercelStream(t, []openai_adapters.VercelStreamPart{
		{Type: "text-delta", ID: "text-1", Text: "Hello"},
		{Type: "error", Error: "Stream error"},
	})
	if err == nil || err.Error() != "Stream error" {
		t.Fatalf("err = %v，期望 Stream error", err)
	}
	if len(chunks) != 1 {
		t.Fatalf("错误前应只得到 1 个块，得到 %d", len(chunks))
	}
}

func TestConvertVercelStreamFiltersAllEvents(t *testing.T) {
	chunks, err := runVercelStream(t, []openai_adapters.VercelStreamPart{
		{Type: "start-step"},
		{Type: "source", Source: map[string]any{}},
		{Type: "file", File: map[string]any{"name": "test.txt", "content": "content"}},
		{Type: "tool-result", ToolCallID: "call_1", Result: map[string]any{}},
	})
	if err != nil {
		t.Fatalf("流转换失败：%v", err)
	}
	if len(chunks) != 0 {
		t.Fatalf("应被全部过滤，得到 %d 块", len(chunks))
	}
}
