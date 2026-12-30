// 本文件：openaiResponses 的转换与流式翻译测试。
// 来源：packages/openai-adapters/src/test/openai-responses.vitest.ts
package test

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestToResponsesInputAssistantText(t *testing.T) {
	items := apis.ToResponsesInput([]apis.ChatCompletionMessageParam{
		{Role: "assistant", Content: "Hello there!"},
	})
	if len(items) != 1 {
		t.Fatalf("输入项数量 = %d，期望 1", len(items))
	}
	assistant, _ := items[0].(map[string]any)
	if assistant["type"] != "message" || assistant["role"] != "assistant" || assistant["id"] != "msg_0000" {
		t.Fatalf("assistant 结构不符：%#v", assistant)
	}
	content, _ := assistant["content"].([]map[string]any)
	if len(content) != 1 || content[0]["type"] != "output_text" || content[0]["text"] != "Hello there!" {
		t.Fatalf("assistant content = %#v", content)
	}
}

func TestToResponsesInputAssistantRefusal(t *testing.T) {
	// 结构体尚未带 refusal 字段，按内容块里的 refusal 片段验证（等价的输出项）。
	items := apis.ToResponsesInput([]apis.ChatCompletionMessageParam{
		{Role: "assistant", Content: []map[string]any{{"type": "refusal", "refusal": "I must decline."}}},
	})
	if len(items) != 1 {
		t.Fatalf("输入项数量 = %d，期望 1", len(items))
	}
	assistant, _ := items[0].(map[string]any)
	content, _ := assistant["content"].([]map[string]any)
	expected := []map[string]any{{"type": "refusal", "refusal": "I must decline."}}
	if !reflect.DeepEqual(content, expected) {
		t.Fatalf("content = %#v，期望 %#v", content, expected)
	}
}

func TestToResponsesInputAssistantStructuredContent(t *testing.T) {
	items := apis.ToResponsesInput([]apis.ChatCompletionMessageParam{{
		Role:    "assistant",
		Content: []map[string]any{{"type": "text", "text": "Structured hello."}},
	}})
	assistant, _ := items[0].(map[string]any)
	content, _ := assistant["content"].([]map[string]any)
	if len(content) != 1 || content[0]["type"] != "output_text" || content[0]["text"] != "Structured hello." {
		t.Fatalf("content = %#v", content)
	}
}

func TestToResponsesInputMultimodalAndToolInteractions(t *testing.T) {
	items := apis.ToResponsesInput([]apis.ChatCompletionMessageParam{
		{Role: "system", Content: "Stay concise."},
		{
			Role: "user",
			Content: []map[string]any{
				{"type": "text", "text": "Look at this image"},
				{"type": "image_url", "image_url": map[string]any{"url": "https://example.com/cat.png", "detail": "auto"}},
			},
		},
		{
			Role:    "assistant",
			Content: "",
			ToolCalls: []apis.ChatCompletionMessageToolCall{{
				ID:       "fc_call_1",
				Type:     "function",
				Function: apis.ToolCallFunction{Name: "searchDocs", Arguments: `{"query":"vitest expectations"}`},
			}},
		},
		{Role: "tool", ToolCallID: "call_1", Content: "Found 3 relevant documents."},
	})

	if len(items) != 4 {
		t.Fatalf("输入项数量 = %d，期望 4", len(items))
	}
	if items[0].(map[string]any)["role"] != "developer" {
		t.Fatalf("system 应转为 developer 消息")
	}
	user := items[1].(map[string]any)
	userContent := user["content"].([]map[string]any)
	if len(userContent) != 2 || userContent[1]["type"] != "input_image" || userContent[1]["image_url"] != "https://example.com/cat.png" {
		t.Fatalf("user content = %#v", userContent)
	}
	functionCall := items[2].(map[string]any)
	if functionCall["type"] != "function_call" || functionCall["call_id"] != "fc_call_1" || functionCall["id"] != "fc_call_1" {
		t.Fatalf("function_call = %#v", functionCall)
	}
	output := items[3].(map[string]any)
	if output["type"] != "function_call_output" || output["call_id"] != "call_1" || output["output"] != "Found 3 relevant documents." {
		t.Fatalf("function_call_output = %#v", output)
	}
}

func TestToResponsesInputOmitsFunctionCallIDWithoutFCPrefix(t *testing.T) {
	items := apis.ToResponsesInput([]apis.ChatCompletionMessageParam{{
		Role:    "assistant",
		Content: "",
		ToolCalls: []apis.ChatCompletionMessageToolCall{{
			ID:       "call_custom",
			Type:     "function",
			Function: apis.ToolCallFunction{Name: "lookup", Arguments: "{}"},
		}},
	}})
	var functionCall map[string]any
	for _, item := range items {
		m, _ := item.(map[string]any)
		if m["type"] == "function_call" {
			functionCall = m
		}
	}
	if functionCall == nil {
		t.Fatalf("缺少 function_call 项")
	}
	if functionCall["call_id"] != "call_custom" {
		t.Fatalf("call_id = %v，期望 call_custom", functionCall["call_id"])
	}
	if _, ok := functionCall["id"]; ok {
		t.Fatalf("不应带 id 字段")
	}
}

func collectResponsesChunks(events []map[string]any) []apis.ChatCompletionChunk {
	state := apis.CreateResponsesStreamState("gpt-5-preview")
	created := int64(1710000000)
	state.Context.Created = &created
	state.Context.ID = "resp_123"
	chunks := make([]apis.ChatCompletionChunk, 0)
	for _, event := range events {
		if chunk := apis.FromResponsesChunk(state, event); chunk != nil {
			chunks = append(chunks, *chunk)
		}
	}
	return chunks
}

func TestFromResponsesChunkTextDeltasAndFinish(t *testing.T) {
	chunks := collectResponsesChunks([]map[string]any{
		{
			"type":         "response.output_item.added",
			"output_index": float64(0),
			"item":         map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "content": []any{}},
		},
		{"type": "response.output_text.delta", "item_id": "msg_1", "output_index": float64(0), "delta": "Hello"},
		{"type": "response.output_text.delta", "item_id": "msg_1", "output_index": float64(0), "delta": " world"},
		{
			"type":         "response.output_item.done",
			"output_index": float64(0),
			"item":         map[string]any{"id": "msg_1", "type": "message", "role": "assistant"},
		},
		{
			"type": "response.completed",
			"response": map[string]any{
				"id":         "resp_123",
				"model":      "gpt-5-preview",
				"created_at": float64(1710000000),
				"usage": map[string]any{
					"input_tokens":          float64(12),
					"input_tokens_details":  map[string]any{"cached_tokens": float64(0)},
					"output_tokens":         float64(9),
					"output_tokens_details": map[string]any{"reasoning_tokens": float64(0)},
					"total_tokens":          float64(21),
				},
			},
		},
	})

	if len(chunks) < 3 {
		t.Fatalf("块数量 = %d，期望至少 3", len(chunks))
	}
	if chunks[0].Choices[0].Delta.Content == nil || *chunks[0].Choices[0].Delta.Content != "Hello" {
		t.Fatalf("第一块 content 不符")
	}
	if *chunks[1].Choices[0].Delta.Content != " world" {
		t.Fatalf("第二块 content 不符")
	}
	var finishChunk *apis.ChatCompletionChunk
	for i := range chunks {
		if chunks[i].Choices[0].FinishReason != nil {
			finishChunk = &chunks[i]
			break
		}
	}
	if finishChunk == nil || *finishChunk.Choices[0].FinishReason != "stop" {
		t.Fatalf("未找到 finish_reason=stop 的块")
	}
	usageChunk := chunks[len(chunks)-1]
	if usageChunk.Usage == nil || usageChunk.Usage.PromptTokens != 12 || usageChunk.Usage.CompletionTokens != 9 || usageChunk.Usage.TotalTokens != 21 {
		t.Fatalf("usage = %#v", usageChunk.Usage)
	}
}

func TestFromResponsesChunkToolCallDeltas(t *testing.T) {
	chunks := collectResponsesChunks([]map[string]any{
		{
			"type":         "response.output_item.added",
			"output_index": float64(0),
			"item": map[string]any{
				"id": "tool_item_1", "type": "function_call", "call_id": "call_99",
				"name": "searchDocs", "arguments": "", "status": "in_progress",
			},
		},
		{"type": "response.function_call_arguments.delta", "item_id": "tool_item_1", "output_index": float64(0), "delta": `{"query":"vit`},
		{"type": "response.function_call_arguments.delta", "item_id": "tool_item_1", "output_index": float64(0), "delta": `est"}`},
		{"type": "response.function_call_arguments.done", "item_id": "tool_item_1", "output_index": float64(0), "arguments": `{"query":"vitest"}`},
		{
			"type":         "response.output_item.done",
			"output_index": float64(0),
			"item": map[string]any{
				"id": "tool_item_1", "type": "function_call", "call_id": "call_99",
				"name": "searchDocs", "arguments": `{"query":"vitest"}`, "status": "completed",
			},
		},
	})

	if len(chunks) < 3 {
		t.Fatalf("块数量 = %d，期望至少 3", len(chunks))
	}
	firstToolCalls := chunks[0].Choices[0].Delta.ToolCalls
	if len(firstToolCalls) != 1 || firstToolCalls[0].Function.Arguments != `{"query":"vit` {
		t.Fatalf("首个工具增量不符：%#v", firstToolCalls)
	}
	secondToolCalls := chunks[1].Choices[0].Delta.ToolCalls
	if len(secondToolCalls) != 1 || secondToolCalls[0].Function.Arguments != `est"}` {
		t.Fatalf("第二个工具增量不符：%#v", secondToolCalls)
	}
	toolFinish := chunks[len(chunks)-1]
	if toolFinish.Choices[0].FinishReason == nil || *toolFinish.Choices[0].FinishReason != "tool_calls" {
		t.Fatalf("工具结束 finish_reason 应为 tool_calls")
	}
}

func TestFromResponsesChunkReasoningDeltas(t *testing.T) {
	chunks := collectResponsesChunks([]map[string]any{
		{
			"type":         "response.output_item.added",
			"output_index": float64(0),
			"item":         map[string]any{"id": "reason_1", "type": "reasoning", "summary": []any{}, "content": []any{}},
		},
		{
			"type":         "response.reasoning_text.delta",
			"item_id":      "reason_1",
			"output_index": float64(0),
			"delta":        "First, inspect the repository structure.",
		},
	})
	if len(chunks) != 1 {
		t.Fatalf("块数量 = %d，期望 1", len(chunks))
	}
	reasoning := chunks[0].Choices[0].Delta.ReasoningContent
	if reasoning == nil || *reasoning != "First, inspect the repository structure." {
		t.Fatalf("推理增量 = %v", reasoning)
	}
}

func TestResponseToChatCompletion(t *testing.T) {
	response := &apis.Response{
		ID:     "resp_final",
		Object: "response",
		Model:  "gpt-5-mini",
		Output: []any{
			map[string]any{
				"id": "reason_final", "type": "reasoning", "summary": []any{},
				"content": []any{map[string]any{"type": "reasoning_text", "text": "Identify missing unit tests first."}},
			},
			map[string]any{
				"id": "tool_item_final", "type": "function_call", "call_id": "call_final",
				"name": "searchDocs", "arguments": `{"query":"unit tests"}`, "status": "completed",
			},
			map[string]any{
				"id": "msg_final", "type": "message", "role": "assistant",
				"content": []any{map[string]any{"type": "output_text", "text": "Triggering searchDocs tool with the provided query."}},
			},
		},
		Usage: map[string]any{
			"input_tokens":          float64(100),
			"input_tokens_details":  map[string]any{"cached_tokens": float64(4)},
			"output_tokens":         float64(42),
			"output_tokens_details": map[string]any{"reasoning_tokens": float64(10)},
			"total_tokens":          float64(142),
		},
	}

	result := apis.ResponseToChatCompletion(response)
	if result == nil {
		t.Fatalf("结果为空")
	}
	if result.Choices[0].Message.Content == nil || *result.Choices[0].Message.Content != "Triggering searchDocs tool with the provided query." {
		t.Fatalf("content = %v", result.Choices[0].Message.Content)
	}
	expectedCalls := []apis.ChatCompletionMessageToolCall{{
		ID:       "call_final",
		Type:     "function",
		Function: apis.ToolCallFunction{Name: "searchDocs", Arguments: `{"query":"unit tests"}`},
	}}
	if !reflect.DeepEqual(result.Choices[0].Message.ToolCalls, expectedCalls) {
		t.Fatalf("tool_calls = %#v", result.Choices[0].Message.ToolCalls)
	}
	if result.Choices[0].FinishReason == nil || *result.Choices[0].FinishReason != "tool_calls" {
		t.Fatalf("finish_reason = %v", result.Choices[0].FinishReason)
	}
	expectedUsage := &apis.CompletionUsage{
		PromptTokens: 100, CompletionTokens: 42, TotalTokens: 142,
		PromptTokensDetails:     &apis.PromptTokensDetails{CachedTokens: 4, CacheReadTokens: 4},
		CompletionTokensDetails: &apis.CompletionDetails{ReasoningTokens: 10},
	}
	if !reflect.DeepEqual(result.Usage, expectedUsage) {
		t.Fatalf("usage = %#v，期望 %#v", result.Usage, expectedUsage)
	}
}
