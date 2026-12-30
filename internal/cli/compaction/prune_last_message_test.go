// pruneLastMessage 测试：末尾裁剪到助手或工具结果结尾，覆盖单条、成对与复杂序列。
//
// 来源：extensions/cli/src/compaction/pruneLastMessage.test.ts
package compaction

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	corecompaction "github.com/linanwanttodo/TNT/internal/core/compaction"
)

func pruneItem(role, content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: role, Content: content}, ContextItems: []core.ContextItemWithID{}}
}

func pruneAssistantWithTool(content, id string) core.ChatHistoryItem {
	toolCall := core.ToolCall{ID: id, Type: "function", Function: core.ToolCallFunction{Name: "", Arguments: ""}}
	return core.ChatHistoryItem{
		Message: core.ChatMessage{
			Role:      "assistant",
			Content:   content,
			ToolCalls: []core.ToolCallDelta{{ID: id, Type: "function", Function: &core.ToolCallFunction{Name: "", Arguments: ""}}},
		},
		ContextItems: []core.ContextItemWithID{},
		ToolCallStates: []core.ToolCallState{{
			ToolCallID: id,
			ToolCall:   toolCall,
			Status:     "done",
			ParsedArgs: "",
			Output: []core.ContextItem{{
				Content:     "Tool result",
				Name:        "Tool Result: ",
				Description: "Tool execution result",
			}},
		}},
	}
}

func TestPruneLastMessageReturnsEmptyForEmptyInput(t *testing.T) {
	result := corecompaction.PruneLastMessage(nil)
	if len(result) != 0 {
		t.Fatalf("result = %v, want empty", result)
	}
}

func TestPruneLastMessageRemovesSingleMessages(t *testing.T) {
	cases := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: "Hello"}},
		{Message: core.ChatMessage{Role: "system", Content: "System"}},
		{Message: core.ChatMessage{Role: "assistant", Content: "Hello"}},
		{Message: core.ChatMessage{Role: "tool", Content: "Tool output", ToolCallID: "1"}},
	}
	for _, item := range cases {
		result := corecompaction.PruneLastMessage([]core.ChatHistoryItem{item})
		if len(result) != 0 {
			t.Errorf("role %s: result = %v, want empty", item.Message.Role, result)
		}
	}
}

func TestPruneLastMessageRemovesLastWhenSecondToLastIsUser(t *testing.T) {
	history := []core.ChatHistoryItem{
		pruneItem("system", "System"),
		pruneItem("user", "Hello"),
		pruneItem("assistant", "Hi there"),
	}
	result := corecompaction.PruneLastMessage(history)
	want := []core.ChatHistoryItem{history[0]}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %#v, want %#v", result, want)
	}
}

func TestPruneLastMessageRemovesAssistantToolSequence(t *testing.T) {
	history := []core.ChatHistoryItem{
		pruneItem("system", "System"),
		pruneItem("user", "Run command"),
		pruneAssistantWithTool("Running...", "1"),
	}
	result := corecompaction.PruneLastMessage(history)
	want := []core.ChatHistoryItem{history[0]}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %#v, want %#v", result, want)
	}
}

func TestPruneLastMessagePrunesWhenSecondToLastIsNotUserOrToolCallAssistant(t *testing.T) {
	history := []core.ChatHistoryItem{
		pruneItem("system", "System"),
		pruneItem("assistant", "Hi there"),
		pruneItem("user", "Another question"),
	}
	result := corecompaction.PruneLastMessage(history)
	want := []core.ChatHistoryItem{history[0], history[1]}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %#v, want %#v", result, want)
	}
}

func TestPruneLastMessageRemovesTwoConsecutiveUserMessages(t *testing.T) {
	history := []core.ChatHistoryItem{
		pruneItem("system", "System"),
		pruneItem("user", "Question 1"),
		pruneItem("user", "Question 2"),
	}
	result := corecompaction.PruneLastMessage(history)
	want := []core.ChatHistoryItem{history[0]}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %#v, want %#v", result, want)
	}
}

func TestPruneLastMessageHandlesToolCallSequenceFollowedByUser(t *testing.T) {
	history := []core.ChatHistoryItem{
		pruneItem("system", "System"),
		pruneItem("user", "Do something"),
		pruneAssistantWithTool("I'll help", "1"),
		pruneItem("user", "Follow up question"),
	}
	result := corecompaction.PruneLastMessage(history)
	if len(result) != 2 {
		t.Fatalf("len = %d, want 2", len(result))
	}
	if result[0].Message.Role != "system" || result[1].Message.Role != "user" {
		t.Fatalf("roles = %q, %q", result[0].Message.Role, result[1].Message.Role)
	}
}

func TestPruneLastMessageRemovesBothConsecutiveUserMessages(t *testing.T) {
	history := []core.ChatHistoryItem{
		pruneItem("user", "Hello"),
		pruneItem("user", "Another message"),
	}
	if result := corecompaction.PruneLastMessage(history); len(result) != 0 {
		t.Fatalf("result = %v, want empty", result)
	}
}

func TestPruneLastMessageHandlesComplexConversationFlow(t *testing.T) {
	history := []core.ChatHistoryItem{
		pruneItem("system", "System"),
		pruneItem("user", "Request 1"),
		pruneItem("assistant", "Response 1"),
		pruneItem("user", "Request 2"),
		pruneAssistantWithTool("Using tool", "1"),
		pruneItem("assistant", "Final response"),
		pruneItem("user", "Follow up 1"),
		pruneItem("user", "Follow up 2"),
	}
	result := corecompaction.PruneLastMessage(history)
	want := history[:6]
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %#v, want %#v", result, want)
	}
}

func TestPruneLastMessageHandlesHistoryStartingWithNonSystemMessage(t *testing.T) {
	history := []core.ChatHistoryItem{
		pruneItem("user", "Hello"),
		pruneItem("assistant", "Hi"),
		pruneItem("user", "Follow up"),
	}
	result := corecompaction.PruneLastMessage(history)
	want := history[:2]
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %#v, want %#v", result, want)
	}
}
