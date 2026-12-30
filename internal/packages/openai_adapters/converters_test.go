// 本文件：OpenAI→Vercel 转换工具的自检（tool_choice、消息转换）。
package openai_adapters

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestConvertToolChoiceToVercel(t *testing.T) {
	if got := ConvertToolChoiceToVercel(nil); got != nil {
		t.Fatalf("nil 应返回 nil，得到 %#v", got)
	}
	for _, value := range []string{"auto", "none", "required"} {
		if got := ConvertToolChoiceToVercel(value); got != value {
			t.Fatalf("字符串 %q 应透传，得到 %#v", value, got)
		}
	}
	got := ConvertToolChoiceToVercel(map[string]any{
		"type":     "function",
		"function": map[string]any{"name": "readFile"},
	})
	expected := VercelToolChoice{Type: "tool", ToolName: "readFile"}
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("对象形式 = %#v，期望 %#v", got, expected)
	}
	if got := ConvertToolChoiceToVercel(map[string]any{"type": "other"}); got != nil {
		t.Fatalf("未知形状应返回 nil，得到 %#v", got)
	}
}

func TestConvertOpenAIMessagesToVercel(t *testing.T) {
	messages := []apis.ChatCompletionMessageParam{
		{Role: "system", Content: "rules"},
		{Role: "user", Content: "hi"},
		{
			Role: "assistant",
			ToolCalls: []apis.ChatCompletionMessageToolCall{{
				ID: "call_1", Type: "function",
				Function: apis.ToolCallFunction{Name: "readFile", Arguments: `{"path":"a.ts"}`},
			}},
		},
		{Role: "tool", ToolCallID: "call_1", Content: "contents"},
	}

	converted := ConvertOpenAIMessagesToVercel(messages)
	if len(converted) != 4 {
		t.Fatalf("消息数量 = %d，期望 4", len(converted))
	}
	if converted[0].Role != "system" || converted[0].Content != "rules" {
		t.Fatalf("system 消息不符：%#v", converted[0])
	}
	parts, ok := converted[2].Content.([]any)
	if !ok || len(parts) != 1 {
		t.Fatalf("assistant 内容块 = %#v", converted[2].Content)
	}
	toolCall, _ := parts[0].(map[string]any)
	if toolCall["type"] != "tool-call" || toolCall["toolCallId"] != "call_1" || toolCall["toolName"] != "readFile" {
		t.Fatalf("tool-call 块不符：%#v", toolCall)
	}
	input, _ := toolCall["input"].(map[string]any)
	if input["path"] != "a.ts" {
		t.Fatalf("tool-call input 未解析 JSON：%#v", toolCall["input"])
	}
	toolParts, ok := converted[3].Content.([]any)
	if !ok || len(toolParts) != 1 {
		t.Fatalf("tool 结果块 = %#v", converted[3].Content)
	}
	toolResult, _ := toolParts[0].(map[string]any)
	if toolResult["type"] != "tool-result" || toolResult["toolName"] != "readFile" {
		t.Fatalf("tool-result 块不符：%#v", toolResult)
	}
}
