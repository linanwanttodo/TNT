// 文件用途：OpenAI 类型转换测试（Responses 输入构造、函数调用/推理项净化、附件内联、流式块 index 保留）。
// 来源：core/llm/openaiTypeConverters.vitest.ts
package llm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func tcMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func tcItemsOfType(items []any, typ string) []map[string]any {
	out := make([]map[string]any, 0)
	for _, item := range items {
		if IsItemType(item, typ) {
			if m := tcMap(item); m != nil {
				out = append(out, m)
			}
		}
	}
	return out
}

func tcMessagesByRole(items []any, role string) []map[string]any {
	out := make([]map[string]any, 0)
	for _, item := range items {
		m := tcMap(item)
		if m == nil {
			continue
		}
		if got, _ := m["role"].(string); got != role {
			continue
		}
		if typ, hasType := m["type"]; hasType {
			if s, _ := typ.(string); s != "message" {
				continue
			}
		}
		out = append(out, m)
	}
	return out
}

func tcToolCall(id string, name, args string) core.ToolCallDelta {
	return core.ToolCallDelta{
		ID:       id,
		Type:     "function",
		Function: &core.ToolCallFunction{Name: name, Arguments: args},
	}
}

func TestToResponsesInputToolCalls(t *testing.T) {
	t.Run("should emit function_call items when fc_ ID is in metadata", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "user", Content: "List files in current directory"},
			{
				Role:      "assistant",
				Content:   "",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_abc123", "filesystem_list_directory", `{"path": "."}`)},
				Metadata:  map[string]any{"responsesOutputItemId": "fc_abc123"},
			},
		}
		result := ToResponsesInput(messages, nil)
		functionCalls := tcItemsOfType(result, "function_call")
		if len(functionCalls) != 1 {
			t.Fatalf("got %d function calls", len(functionCalls))
		}
		if functionCalls[0]["id"] != "fc_abc123" || functionCalls[0]["call_id"] != "call_abc123" || functionCalls[0]["name"] != "filesystem_list_directory" {
			t.Fatalf("got %+v", functionCalls[0])
		}
	})

	t.Run("should emit function_call WITHOUT id when no fc_ ID in metadata", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:      "assistant",
				Content:   "I'll help.",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_xyz", "some_tool", "{}")},
			},
		}
		result := ToResponsesInput(messages, nil)
		functionCalls := tcItemsOfType(result, "function_call")
		if len(functionCalls) != 1 {
			t.Fatalf("got %d function calls", len(functionCalls))
		}
		if _, hasID := functionCalls[0]["id"]; hasID {
			t.Fatalf("expected no id, got %v", functionCalls[0]["id"])
		}
		if functionCalls[0]["call_id"] != "call_xyz" {
			t.Fatalf("got %+v", functionCalls[0])
		}
		if got := tcMessagesByRole(result, "assistant"); len(got) != 1 {
			t.Fatalf("got %d assistant messages", len(got))
		}
	})

	t.Run("should emit text content alongside tool calls", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:      "assistant",
				Content:   "Let me help you with that.",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_xyz", "some_tool", "{}")},
				Metadata:  map[string]any{"responsesOutputItemId": "fc_xyz"},
			},
		}
		result := ToResponsesInput(messages, nil)
		if got := tcItemsOfType(result, "function_call"); len(got) != 1 {
			t.Fatalf("got %d function calls", len(got))
		}
		assistantMessages := tcMessagesByRole(result, "assistant")
		if len(assistantMessages) != 1 {
			t.Fatalf("got %d assistant messages", len(assistantMessages))
		}
		if assistantMessages[0]["content"] != "Let me help you with that." {
			t.Fatalf("got %+v", assistantMessages[0])
		}
	})

	t.Run("should filter out msg_ IDs from responsesOutputItemIds", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:      "assistant",
				Content:   "Let me read those files.",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_001", "read_file", `{"path":"test.py"}`)},
				Metadata: map[string]any{
					"responsesOutputItemIds": []any{"msg_abc123", "fc_001"},
					"responsesOutputItemId":  "fc_001",
				},
			},
		}
		result := ToResponsesInput(messages, nil)
		functionCalls := tcItemsOfType(result, "function_call")
		if len(functionCalls) != 1 {
			t.Fatalf("got %d function calls", len(functionCalls))
		}
		if functionCalls[0]["id"] != "fc_001" || functionCalls[0]["call_id"] != "call_001" {
			t.Fatalf("got %+v", functionCalls[0])
		}
	})
}

func TestToResponsesInputFunctionCallOutputs(t *testing.T) {
	t.Run("should emit function_call_output when preceded by matching function_call", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:      "assistant",
				Content:   "",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_abc123", "list_files", "{}")},
			},
			{Role: "tool", Content: `{"files": ["a.txt", "b.txt"]}`, ToolCallID: "call_abc123"},
		}
		result := ToResponsesInput(messages, nil)
		outputs := tcItemsOfType(result, "function_call_output")
		if len(outputs) != 1 || outputs[0]["call_id"] != "call_abc123" {
			t.Fatalf("got %+v", outputs)
		}
	})

	t.Run("should remove orphaned function_call_output with no matching function_call", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "tool", Content: `{"files": ["a.txt", "b.txt"]}`, ToolCallID: "call_abc123"},
		}
		result := ToResponsesInput(messages, nil)
		if outputs := tcItemsOfType(result, "function_call_output"); len(outputs) != 0 {
			t.Fatalf("got %+v", outputs)
		}
	})
}

func TestToResponsesInputConversationFlows(t *testing.T) {
	t.Run("should handle full tool call cycle with fc_ IDs", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "user", Content: "List files"},
			{
				Role:      "assistant",
				Content:   "",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_list", "list_files", "{}")},
				Metadata:  map[string]any{"responsesOutputItemId": "fc_list"},
			},
			{Role: "tool", Content: `["file1.txt", "file2.txt"]`, ToolCallID: "call_list"},
		}
		result := ToResponsesInput(messages, nil)
		if got := tcMessagesByRole(result, "user"); len(got) != 1 {
			t.Fatalf("user messages: %d", len(got))
		}
		functionCalls := tcItemsOfType(result, "function_call")
		outputs := tcItemsOfType(result, "function_call_output")
		if len(functionCalls) != 1 || len(outputs) != 1 {
			t.Fatalf("calls=%d outputs=%d", len(functionCalls), len(outputs))
		}
		if functionCalls[0]["id"] != "fc_list" || functionCalls[0]["call_id"] != "call_list" || outputs[0]["call_id"] != "call_list" {
			t.Fatalf("calls=%+v outputs=%+v", functionCalls, outputs)
		}
	})

	t.Run("should handle parallel tool calls merged into ONE message with responsesOutputItemIds array", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "user", Content: "Read these 3 files"},
			{
				Role:    "assistant",
				Content: "",
				ToolCalls: []core.ToolCallDelta{
					tcToolCall("call_001", "read_file", `{"path":"test.py"}`),
					tcToolCall("call_002", "read_file", `{"path":"test.js"}`),
					tcToolCall("call_003", "read_file", `{"path":"test.ts"}`),
				},
				Metadata: map[string]any{
					"responsesOutputItemIds": []any{"fc_001", "fc_002", "fc_003"},
					"responsesOutputItemId":  "fc_003",
				},
			},
			{Role: "tool", Content: "# Python code", ToolCallID: "call_001"},
			{Role: "tool", Content: "// JS code", ToolCallID: "call_002"},
			{Role: "tool", Content: "// TS code", ToolCallID: "call_003"},
		}
		result := ToResponsesInput(messages, nil)
		functionCalls := tcItemsOfType(result, "function_call")
		if len(functionCalls) != 3 {
			t.Fatalf("got %d function calls", len(functionCalls))
		}
		for i, wantID := range []string{"fc_001", "fc_002", "fc_003"} {
			if functionCalls[i]["id"] != wantID || functionCalls[i]["call_id"] != "call_00"+string(rune('1'+i)) {
				t.Fatalf("index %d: %+v", i, functionCalls[i])
			}
		}
		if got := tcItemsOfType(result, "function_call_output"); len(got) != 3 {
			t.Fatalf("got %d outputs", len(got))
		}
	})

	t.Run("should handle 3 parallel tool calls when each has its own fc_ ID (separate messages)", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "user", Content: "Read these 3 files"},
			{
				Role:      "assistant",
				Content:   "",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_001", "read_file", `{"path":"test.py"}`)},
				Metadata:  map[string]any{"responsesOutputItemId": "fc_001"},
			},
			{
				Role:      "assistant",
				Content:   "",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_002", "read_file", `{"path":"test.js"}`)},
				Metadata:  map[string]any{"responsesOutputItemId": "fc_002"},
			},
			{
				Role:      "assistant",
				Content:   "",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_003", "read_file", `{"path":"test.ts"}`)},
				Metadata:  map[string]any{"responsesOutputItemId": "fc_003"},
			},
			{Role: "tool", Content: "# Python code", ToolCallID: "call_001"},
			{Role: "tool", Content: "// JS code", ToolCallID: "call_002"},
			{Role: "tool", Content: "// TS code", ToolCallID: "call_003"},
		}
		result := ToResponsesInput(messages, nil)
		functionCalls := tcItemsOfType(result, "function_call")
		if len(functionCalls) != 3 {
			t.Fatalf("got %d function calls", len(functionCalls))
		}
		ids := map[string]bool{}
		for _, fc := range functionCalls {
			ids[fc["id"].(string)] = true
		}
		for _, want := range []string{"fc_001", "fc_002", "fc_003"} {
			if !ids[want] {
				t.Fatalf("missing %s in %v", want, ids)
			}
		}
		if got := tcItemsOfType(result, "function_call_output"); len(got) != 3 {
			t.Fatalf("got %d outputs", len(got))
		}
	})
}

func TestToResponsesInputReasoningSanitization(t *testing.T) {
	t.Run("should remove reasoning items without encrypted_content", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:    "thinking",
				Content: "",
				ReasoningDetails: []map[string]any{
					{"type": "reasoning_id", "id": "rs_001"},
					{"type": "summary_text", "text": "Thinking about the problem"},
				},
				Metadata: map[string]any{"reasoningId": "rs_001"},
			},
			{Role: "assistant", Content: "Here is the answer.", Metadata: map[string]any{"responsesOutputItemId": "msg_001"}},
		}
		result := ToResponsesInput(messages, nil)
		if got := tcItemsOfType(result, "reasoning"); len(got) != 0 {
			t.Fatalf("got %+v", got)
		}
		if got := tcMessagesByRole(result, "assistant"); len(got) != 1 {
			t.Fatalf("got %d assistant messages", len(got))
		}
	})

	t.Run("should keep reasoning items WITH encrypted_content followed by function_call", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:    "thinking",
				Content: "",
				ReasoningDetails: []map[string]any{
					{"type": "reasoning_id", "id": "rs_001"},
					{"type": "summary_text", "text": "Let me use a tool"},
					{"type": "encrypted_content", "encrypted_content": "encrypted_data_here"},
				},
				Metadata: map[string]any{"reasoningId": "rs_001"},
			},
			{
				Role:      "assistant",
				Content:   "",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_001", "read_file", `{"path":"a.txt"}`)},
				Metadata:  map[string]any{"responsesOutputItemIds": []any{"fc_001"}},
			},
		}
		result := ToResponsesInput(messages, nil)
		reasoning := tcItemsOfType(result, "reasoning")
		if len(reasoning) != 1 || reasoning[0]["id"] != "rs_001" {
			t.Fatalf("got %+v", reasoning)
		}
		functionCalls := tcItemsOfType(result, "function_call")
		if len(functionCalls) != 1 || functionCalls[0]["id"] != "fc_001" {
			t.Fatalf("got %+v", functionCalls)
		}
	})

	t.Run("should strip fc_ id from function_calls after removed reasoning", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:             "thinking",
				Content:          "",
				ReasoningDetails: []map[string]any{{"type": "reasoning_id", "id": "rs_001"}},
				Metadata:         map[string]any{"reasoningId": "rs_001"},
			},
			{
				Role:      "assistant",
				Content:   "",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_001", "read_file", `{"path":"a.txt"}`)},
				Metadata:  map[string]any{"responsesOutputItemIds": []any{"fc_001"}},
			},
			{Role: "tool", Content: "file contents", ToolCallID: "call_001"},
		}
		result := ToResponsesInput(messages, nil)
		if got := tcItemsOfType(result, "reasoning"); len(got) != 0 {
			t.Fatalf("got %+v", got)
		}
		functionCalls := tcItemsOfType(result, "function_call")
		if len(functionCalls) != 1 {
			t.Fatalf("got %d function calls", len(functionCalls))
		}
		if _, hasID := functionCalls[0]["id"]; hasID {
			t.Fatalf("expected no id, got %v", functionCalls[0]["id"])
		}
		if functionCalls[0]["call_id"] != "call_001" {
			t.Fatalf("got %+v", functionCalls[0])
		}
		outputs := tcItemsOfType(result, "function_call_output")
		if len(outputs) != 1 || outputs[0]["call_id"] != "call_001" {
			t.Fatalf("got %+v", outputs)
		}
	})

	t.Run("should strip msg_ id from message after removed reasoning", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:             "thinking",
				Content:          "",
				ReasoningDetails: []map[string]any{{"type": "reasoning_id", "id": "rs_001"}},
				Metadata:         map[string]any{"reasoningId": "rs_001"},
			},
			{Role: "assistant", Content: "Here is the answer.", Metadata: map[string]any{"responsesOutputItemId": "msg_001"}},
		}
		result := ToResponsesInput(messages, nil)
		if got := tcItemsOfType(result, "reasoning"); len(got) != 0 {
			t.Fatalf("got %+v", got)
		}
		assistantMsgs := tcMessagesByRole(result, "assistant")
		if len(assistantMsgs) != 1 {
			t.Fatalf("got %d assistant messages", len(assistantMsgs))
		}
		if _, hasID := assistantMsgs[0]["id"]; hasID {
			t.Fatalf("expected no id, got %v", assistantMsgs[0]["id"])
		}
	})

	t.Run("should recover encrypted_content from metadata fallback", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:    "thinking",
				Content: "",
				ReasoningDetails: []map[string]any{
					{"type": "reasoning_id", "id": "rs_001"},
					{"type": "summary_text", "text": "Thinking..."},
				},
				Metadata: map[string]any{
					"reasoningId":       "rs_001",
					"encrypted_content": "recovered_encrypted_data",
				},
			},
			{
				Role:      "assistant",
				Content:   "",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_001", "read_file", `{"path":"a.txt"}`)},
				Metadata:  map[string]any{"responsesOutputItemIds": []any{"fc_001"}},
			},
		}
		result := ToResponsesInput(messages, nil)
		reasoning := tcItemsOfType(result, "reasoning")
		if len(reasoning) != 1 || reasoning[0]["encrypted_content"] != "recovered_encrypted_data" {
			t.Fatalf("got %+v", reasoning)
		}
		functionCalls := tcItemsOfType(result, "function_call")
		if len(functionCalls) != 1 || functionCalls[0]["id"] != "fc_001" {
			t.Fatalf("got %+v", functionCalls)
		}
	})

	t.Run("should remove trailing reasoning items (no valid successor)", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "user", Content: "Hello"},
			{
				Role:    "thinking",
				Content: "",
				ReasoningDetails: []map[string]any{
					{"type": "reasoning_id", "id": "rs_001"},
					{"type": "encrypted_content", "encrypted_content": "encrypted_data"},
				},
				Metadata: map[string]any{"reasoningId": "rs_001"},
			},
		}
		result := ToResponsesInput(messages, nil)
		if got := tcItemsOfType(result, "reasoning"); len(got) != 0 {
			t.Fatalf("got %+v", got)
		}
	})
}

func TestToResponsesInputOrphanedOutputs(t *testing.T) {
	t.Run("should remove function_call_output with no matching function_call", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "user", Content: "Hello"},
			{Role: "tool", Content: "result data", ToolCallID: "call_orphan"},
			{Role: "assistant", Content: "Here are the results."},
		}
		result := ToResponsesInput(messages, nil)
		if got := tcItemsOfType(result, "function_call_output"); len(got) != 0 {
			t.Fatalf("got %+v", got)
		}
		if got := tcMessagesByRole(result, "user"); len(got) != 1 {
			t.Fatalf("got %d user messages", len(got))
		}
		if got := tcMessagesByRole(result, "assistant"); len(got) != 1 {
			t.Fatalf("got %d assistant messages", len(got))
		}
	})

	t.Run("should keep function_call_output that has a matching function_call", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:      "assistant",
				Content:   "",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_valid", "tool", "{}")},
				Metadata:  map[string]any{"responsesOutputItemIds": []any{"fc_valid"}},
			},
			{Role: "tool", Content: "result", ToolCallID: "call_valid"},
		}
		result := ToResponsesInput(messages, nil)
		outputs := tcItemsOfType(result, "function_call_output")
		if len(outputs) != 1 || outputs[0]["call_id"] != "call_valid" {
			t.Fatalf("got %+v", outputs)
		}
	})
}

func TestToResponsesInputEdgeCases(t *testing.T) {
	t.Run("should handle empty messages array", func(t *testing.T) {
		if result := ToResponsesInput(nil, nil); len(result) != 0 {
			t.Fatalf("got %+v", result)
		}
	})

	t.Run("should handle assistant message with empty toolCalls array", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:      "assistant",
				Content:   "No tools needed",
				ToolCalls: []core.ToolCallDelta{},
				Metadata:  map[string]any{"responsesOutputItemId": "msg_empty"},
			},
		}
		result := ToResponsesInput(messages, nil)
		if got := tcItemsOfType(result, "function_call"); len(got) != 0 {
			t.Fatalf("got %+v", got)
		}
		if got := tcMessagesByRole(result, "assistant"); len(got) != 1 {
			t.Fatalf("got %d assistant messages", len(got))
		}
	})

	t.Run("should handle assistant message with undefined metadata", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:      "assistant",
				Content:   "Hello",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_test", "test_tool", "{}")},
			},
		}
		result := ToResponsesInput(messages, nil)
		functionCalls := tcItemsOfType(result, "function_call")
		if len(functionCalls) != 1 {
			t.Fatalf("got %d function calls", len(functionCalls))
		}
		if _, hasID := functionCalls[0]["id"]; hasID {
			t.Fatalf("expected no id")
		}
		if functionCalls[0]["call_id"] != "call_test" {
			t.Fatalf("got %+v", functionCalls[0])
		}
	})

	t.Run("should handle more toolCalls than responsesOutputItemIds", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:    "assistant",
				Content: "",
				ToolCalls: []core.ToolCallDelta{
					tcToolCall("call_001", "tool1", "{}"),
					tcToolCall("call_002", "tool2", "{}"),
					tcToolCall("call_003", "tool3", "{}"),
				},
				Metadata: map[string]any{"responsesOutputItemIds": []any{"fc_001", "fc_002"}},
			},
		}
		result := ToResponsesInput(messages, nil)
		functionCalls := tcItemsOfType(result, "function_call")
		if len(functionCalls) != 3 {
			t.Fatalf("got %d function calls", len(functionCalls))
		}
		if functionCalls[0]["id"] != "fc_001" || functionCalls[1]["id"] != "fc_002" {
			t.Fatalf("got %+v", functionCalls)
		}
		if _, hasID := functionCalls[2]["id"]; hasID {
			t.Fatalf("expected no id on third call")
		}
	})

	t.Run("should handle toolCall with missing function name", func(t *testing.T) {
		messages := []core.ChatMessage{
			{
				Role:      "assistant",
				Content:   "",
				ToolCalls: []core.ToolCallDelta{tcToolCall("call_001", "", "{}")},
				Metadata:  map[string]any{"responsesOutputItemIds": []any{"fc_001"}},
			},
		}
		result := ToResponsesInput(messages, nil)
		if got := tcItemsOfType(result, "function_call"); len(got) != 0 {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("should handle user message with various content types", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "user", Content: "Simple string"},
			{Role: "user", Content: []core.MessagePart{{Type: "text", Text: "Array content"}}},
		}
		result := ToResponsesInput(messages, nil)
		if got := tcMessagesByRole(result, "user"); len(got) != 2 {
			t.Fatalf("got %d user messages", len(got))
		}
	})

	t.Run("should handle system message (converted to developer role)", func(t *testing.T) {
		messages := []core.ChatMessage{{Role: "system", Content: "You are a helpful assistant"}}
		result := ToResponsesInput(messages, nil)
		if got := tcMessagesByRole(result, "developer"); len(got) != 1 {
			t.Fatalf("got %d developer messages", len(got))
		}
	})
}

func TestFromChatCompletionChunkPreservesToolCallIndex(t *testing.T) {
	index := 1
	arguments := `{"target":"B"}`
	name := "tool_b"
	chunk := apis.ChatCompletionChunk{
		Choices: []apis.ChatCompletionChunkChoice{{
			Delta: apis.ChatCompletionDelta{
				ToolCalls: []apis.ChatCompletionMessageToolCall{{
					Index: &index,
					Function: apis.ToolCallFunction{
						Name:      name,
						Arguments: arguments,
					},
				}},
			},
		}},
	}
	msg := FromChatCompletionChunk(chunk)
	if msg == nil || len(msg.ToolCalls) == 0 {
		t.Fatal("expected tool calls")
	}
	if msg.ToolCalls[0].Index == nil || *msg.ToolCalls[0].Index != 1 {
		t.Fatalf("index: %+v", msg.ToolCalls[0].Index)
	}
	if msg.ToolCalls[0].Function == nil || msg.ToolCalls[0].Function.Arguments != arguments {
		t.Fatalf("arguments: %+v", msg.ToolCalls[0].Function)
	}
}

func TestAttachmentInlineImagesPassthrough(t *testing.T) {
	messages := []core.ChatMessage{{
		Role: "user",
		Content: []core.MessagePart{{
			Type: "attachment",
			Attachment: &core.AttachmentRef{
				Kind: "image",
				Path: "/tmp/shot.png",
				Mime: "image/png",
				Size: 10,
			},
		}},
	}}

	attachmentReadAsDataURL = func(ref core.AttachmentRef) string {
		return "data:image/png;base64,AAAA"
	}
	defer func() { attachmentReadAsDataURL = nil }()

	byPath := ToChatBody(messages, core.CompletionOptions{Model: "m"}, nil)
	data, _ := json.Marshal(byPath.Messages)
	if !strings.Contains(string(data), "[Image: /tmp/shot.png]") {
		t.Fatalf("by path: %s", data)
	}
	inlined := ToChatBody(messages, core.CompletionOptions{Model: "m"}, &ProviderFlags{InlineImages: true})
	data, _ = json.Marshal(inlined.Messages)
	if !strings.Contains(string(data), "data:image/png;base64,AAAA") {
		t.Fatalf("inlined: %s", data)
	}

	responsesByPath := ToResponsesInput(messages, nil)
	data, _ = json.Marshal(responsesByPath)
	if !strings.Contains(string(data), "[Image: /tmp/shot.png]") {
		t.Fatalf("responses by path: %s", data)
	}
	responsesInlined := ToResponsesInput(messages, &ResponsesInputOptions{InlineImages: true})
	data, _ = json.Marshal(responsesInlined)
	if !strings.Contains(string(data), "data:image/png;base64,AAAA") {
		t.Fatalf("responses inlined: %s", data)
	}
}
