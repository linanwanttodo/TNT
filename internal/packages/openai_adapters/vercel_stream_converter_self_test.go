// 文件说明：Vercel 流事件转换器的自检测试，对照 TS 的 vercelStreamConverter.test.ts 用例。
// 来源：packages/openai-adapters/src/vercelStreamConverter.ts（TS 测试位于 05.3 批次）
package openai_adapters

import (
	"errors"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func intPtr(v int) *int { return &v }

func TestConvertVercelStreamPartTextDelta(t *testing.T) {
	chunk, err := ConvertVercelStreamPart(VercelStreamPart{Type: "text-delta", ID: "text-1", Text: "Hello"}, VercelStreamConverterOptions{Model: "gpt-4o-mini"})
	if err != nil || chunk == nil {
		t.Fatalf("chunk=%v err=%v", chunk, err)
	}
	if chunk.Object != "chat.completion.chunk" || chunk.Model != "gpt-4o-mini" || len(chunk.Choices) != 1 {
		t.Fatalf("chunk = %+v", chunk)
	}
	if chunk.Choices[0].Delta.Content == nil || *chunk.Choices[0].Delta.Content != "Hello" {
		t.Fatalf("content = %v", chunk.Choices[0].Delta.Content)
	}
	if chunk.Choices[0].FinishReason != nil {
		t.Fatalf("finish reason = %v", *chunk.Choices[0].FinishReason)
	}
}

func TestConvertVercelStreamPartReasoningDelta(t *testing.T) {
	chunk, err := ConvertVercelStreamPart(VercelStreamPart{Type: "reasoning-delta", ID: "r1", Text: "Let me think..."}, VercelStreamConverterOptions{Model: "gpt-4o-mini"})
	if err != nil || chunk == nil {
		t.Fatalf("chunk=%v err=%v", chunk, err)
	}
	delta := chunk.Choices[0].Delta
	if delta.ReasoningContent == nil || *delta.ReasoningContent != "Let me think..." {
		t.Fatalf("reasoning = %v", delta.ReasoningContent)
	}
	if delta.Content != nil {
		t.Fatalf("content should be nil, got %v", *delta.Content)
	}
}

func TestConvertVercelStreamPartToolCall(t *testing.T) {
	// 无 thoughtSignature：返回 nil。
	chunk, err := ConvertVercelStreamPart(VercelStreamPart{Type: "tool-call", ToolCallID: "call_1", ToolName: "readFile", Input: map[string]any{"filepath": "/x"}}, VercelStreamConverterOptions{Model: "gpt-4o-mini"})
	if err != nil || chunk != nil {
		t.Fatalf("chunk=%v err=%v, want nil", chunk, err)
	}

	chunk, err = ConvertVercelStreamPart(VercelStreamPart{
		Type:             "tool-call",
		ToolCallID:       "call_1",
		ToolName:         "readFile",
		ProviderMetadata: &VercelProviderMetadata{Google: &VercelThoughtSignature{ThoughtSignature: "sig123"}},
	}, VercelStreamConverterOptions{Model: "gpt-4o-mini"})
	if err != nil || chunk == nil {
		t.Fatalf("chunk=%v err=%v", chunk, err)
	}
	calls := chunk.Choices[0].Delta.ToolCalls
	if len(calls) != 1 || calls[0].Index == nil || *calls[0].Index != 0 {
		t.Fatalf("calls = %+v", calls)
	}
	google, _ := calls[0].ExtraContent["google"].(map[string]any)
	if google["thought_signature"] != "sig123" {
		t.Fatalf("extra_content = %+v", calls[0].ExtraContent)
	}
}

func TestConvertVercelStreamPartToolInput(t *testing.T) {
	chunk, err := ConvertVercelStreamPart(VercelStreamPart{Type: "tool-input-start", ID: "call_1", ToolName: "readFile"}, VercelStreamConverterOptions{Model: "m"})
	if err != nil || chunk == nil {
		t.Fatalf("chunk=%v err=%v", chunk, err)
	}
	call := chunk.Choices[0].Delta.ToolCalls[0]
	if call.ID != "call_1" || call.Type != "function" || call.Function.Name != "readFile" || call.Function.Arguments != "" {
		t.Fatalf("call = %+v", call)
	}

	chunk, err = ConvertVercelStreamPart(VercelStreamPart{Type: "tool-input-delta", ID: "call_1", Delta: `{"filepath":`}, VercelStreamConverterOptions{Model: "m"})
	if err != nil || chunk == nil {
		t.Fatalf("chunk=%v err=%v", chunk, err)
	}
	call = chunk.Choices[0].Delta.ToolCalls[0]
	if call.Index == nil || *call.Index != 0 || call.Function.Arguments != `{"filepath":` {
		t.Fatalf("call = %+v", call)
	}
}

func TestConvertVercelStreamPartFinishUsage(t *testing.T) {
	chunk, err := ConvertVercelStreamPart(VercelStreamPart{
		Type:         "finish",
		FinishReason: "stop",
		TotalUsage:   &VercelUsage{InputTokens: 100, OutputTokens: 50, TotalTokens: intPtr(150)},
	}, VercelStreamConverterOptions{Model: "m"})
	if err != nil || chunk == nil {
		t.Fatalf("chunk=%v err=%v", chunk, err)
	}
	if chunk.Choices[0].FinishReason == nil || *chunk.Choices[0].FinishReason != "stop" {
		t.Fatalf("finish_reason = %v", chunk.Choices[0].FinishReason)
	}
	if chunk.Usage == nil || chunk.Usage.PromptTokens != 100 || chunk.Usage.CompletionTokens != 50 || chunk.Usage.TotalTokens != 150 {
		t.Fatalf("usage = %+v", chunk.Usage)
	}

	// totalTokens 缺失时由 input+output 求和；length 必须保留。
	chunk, err = ConvertVercelStreamPart(VercelStreamPart{
		Type:         "finish",
		FinishReason: "length",
		TotalUsage: &VercelUsage{
			InputTokens:       10,
			OutputTokens:      5,
			InputTokenDetails: &VercelInputTokenDetails{CacheReadTokens: intPtr(3), CacheWriteTokens: intPtr(4)},
		},
	}, VercelStreamConverterOptions{Model: "m"})
	if err != nil || chunk == nil {
		t.Fatalf("chunk=%v err=%v", chunk, err)
	}
	if chunk.Choices[0].FinishReason == nil || *chunk.Choices[0].FinishReason != "length" {
		t.Fatalf("finish_reason = %v", chunk.Choices[0].FinishReason)
	}
	if chunk.Usage.TotalTokens != 15 {
		t.Fatalf("total_tokens = %d", chunk.Usage.TotalTokens)
	}
	if chunk.Usage.PromptTokensDetails == nil || chunk.Usage.PromptTokensDetails.CachedTokens != 3 ||
		chunk.Usage.PromptTokensDetails.CacheReadTokens != 3 || chunk.Usage.PromptTokensDetails.CacheWriteTokens != 4 {
		t.Fatalf("prompt details = %+v", chunk.Usage.PromptTokensDetails)
	}

	// 无用量时仍返回 finish chunk。
	chunk, err = ConvertVercelStreamPart(VercelStreamPart{Type: "finish", FinishReason: "stop"}, VercelStreamConverterOptions{Model: "m"})
	if err != nil || chunk == nil || chunk.Usage != nil {
		t.Fatalf("chunk=%+v err=%v", chunk, err)
	}
}

func TestConvertVercelStreamPartError(t *testing.T) {
	_, err := ConvertVercelStreamPart(VercelStreamPart{Type: "error", Error: errors.New("Test error")}, VercelStreamConverterOptions{Model: "m"})
	if err == nil || err.Error() != "Test error" {
		t.Fatalf("err = %v", err)
	}
}

func TestConvertVercelStreamPartIgnoredTypes(t *testing.T) {
	types := []string{"start-step", "finish-step", "tool-result", "source", "file", "text-start", "text-end", "reasoning-start", "reasoning-end", "tool-input-end", "start", "abort", "raw", "unknown"}
	for _, typ := range types {
		chunk, err := ConvertVercelStreamPart(VercelStreamPart{Type: typ}, VercelStreamConverterOptions{Model: "m"})
		if err != nil || chunk != nil {
			t.Errorf("type %q: chunk=%v err=%v", typ, chunk, err)
		}
	}
}

func TestConvertVercelStreamMixed(t *testing.T) {
	parts := []VercelStreamPart{
		{Type: "start-step"},
		{Type: "text-delta", ID: "text-1", Text: "Hello "},
		{Type: "text-delta", ID: "text-1", Text: "world"},
		{Type: "tool-input-start", ID: "call_1", ToolName: "test"},
		{Type: "tool-input-delta", ID: "call_1", Delta: `{"arg":"value"}`},
		{Type: "tool-input-end", ID: "call_1"},
		{Type: "tool-call", ToolCallID: "call_1", ToolName: "test"},
		{Type: "finish-step"},
		{Type: "finish", FinishReason: "stop", TotalUsage: &VercelUsage{InputTokens: 10, OutputTokens: 5, TotalTokens: intPtr(15)}},
	}
	in := make(chan VercelStreamPart, len(parts))
	for _, p := range parts {
		in <- p
	}
	close(in)
	stream := ConvertVercelStream(apis.Stream[VercelStreamPart]{Ch: in}, VercelStreamConverterOptions{Model: "gpt-4o-mini"})
	chunks, err := stream.Collect()
	if err != nil {
		t.Fatalf("Collect error: %v", err)
	}
	if len(chunks) != 5 {
		t.Fatalf("chunks = %d, want 5", len(chunks))
	}
	if chunks[0].Choices[0].Delta.Content == nil || *chunks[0].Choices[0].Delta.Content != "Hello " {
		t.Errorf("chunk0 = %+v", chunks[0])
	}
	if chunks[1].Choices[0].Delta.Content == nil || *chunks[1].Choices[0].Delta.Content != "world" {
		t.Errorf("chunk1 = %+v", chunks[1])
	}
	if chunks[2].Choices[0].Delta.ToolCalls[0].ID != "call_1" || chunks[2].Choices[0].Delta.ToolCalls[0].Function.Name != "test" {
		t.Errorf("chunk2 = %+v", chunks[2])
	}
	if chunks[3].Choices[0].Delta.ToolCalls[0].Function.Arguments != `{"arg":"value"}` {
		t.Errorf("chunk3 = %+v", chunks[3])
	}
	if chunks[4].Usage == nil {
		t.Errorf("chunk4 usage missing")
	}
}

func TestConvertVercelStreamErrorMidStream(t *testing.T) {
	parts := []VercelStreamPart{
		{Type: "text-delta", ID: "text-1", Text: "Hello"},
		{Type: "error", Error: errors.New("Stream error")},
	}
	in := make(chan VercelStreamPart, len(parts))
	for _, p := range parts {
		in <- p
	}
	close(in)
	stream := ConvertVercelStream(apis.Stream[VercelStreamPart]{Ch: in}, VercelStreamConverterOptions{Model: "gpt-4o-mini"})
	var chunks []apis.ChatCompletionChunk
	var gotErr error
	for chunk := range stream.Ch {
		chunks = append(chunks, chunk)
	}
	gotErr = <-stream.Err
	if gotErr == nil || gotErr.Error() != "Stream error" {
		t.Fatalf("err = %v", gotErr)
	}
	if len(chunks) != 1 {
		t.Fatalf("chunks = %d, want 1", len(chunks))
	}
}

func TestConvertVercelStreamDropAll(t *testing.T) {
	parts := []VercelStreamPart{
		{Type: "start-step"},
		{Type: "source"},
		{Type: "file"},
		{Type: "tool-result"},
	}
	in := make(chan VercelStreamPart, len(parts))
	for _, p := range parts {
		in <- p
	}
	close(in)
	chunks, err := ConvertVercelStream(apis.Stream[VercelStreamPart]{Ch: in}, VercelStreamConverterOptions{Model: "m"}).Collect()
	if err != nil {
		t.Fatalf("Collect error: %v", err)
	}
	if len(chunks) != 0 {
		t.Fatalf("chunks = %d, want 0", len(chunks))
	}
}
