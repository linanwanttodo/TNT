// 历史消息拆分测试：用户消息不拆、大消息按安全边界拆、reasoning 只留首块。
// 来源：extensions/cli/src/ui/utils/historySplitting.test.ts
//
// 本测试针对 19.4 的 internal/cli/ui/utils/historySplitting.go（SplitChatHistory /
// SplitContinuationItem / SPLIT_CONTINUATION）；该源文件尚未落盘时，本包需用
// overlay 补一个临时实现才能单独编译（见完成报告）。
package utils

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func createMockChatHistoryItem(content, role string) core.ChatHistoryItem {
	if role == "" {
		role = "assistant"
	}
	return core.ChatHistoryItem{
		Message: core.ChatMessage{Role: role, Content: content},
	}
}

func TestSplitChatHistoryNeverSplitsUserMessage(t *testing.T) {
	injected := strings.Join(repeatString("<system-reminder>You have superpowers.</system-reminder>", 30), "\n\n")
	chatHistory := []core.ChatHistoryItem{
		createMockChatHistoryItem(injected+"\n\nhi,您是什么模型?", "user"),
	}
	result := SplitChatHistory(chatHistory, 80)
	if len(result) != 1 {
		t.Fatalf("len = %d, want 1", len(result))
	}
	if result[0].SplitContinuation {
		t.Fatalf("user message must not carry continuation marker")
	}
}

func TestSplitChatHistorySplitsLargeMessages(t *testing.T) {
	long1 := strings.Join(repeatString("Long message 1", 30), "\n\n")
	long2 := strings.Join(repeatString("Long message 2", 25), "\n\n")
	chatHistory := []core.ChatHistoryItem{
		createMockChatHistoryItem("Short message 1", "assistant"),
		createMockChatHistoryItem(long1, "assistant"),
		createMockChatHistoryItem("Short message 2", "assistant"),
		createMockChatHistoryItem(long2, "assistant"),
	}
	result := SplitChatHistory(chatHistory, 80)
	if len(result) <= len(chatHistory) {
		t.Fatalf("expected more items after splits, got %d", len(result))
	}
	if result[0].Message.Content != "Short message 1" {
		t.Fatalf("first content = %v", result[0].Message.Content)
	}
}

func TestSplitChatHistoryMaintainsOrder(t *testing.T) {
	chatHistory := []core.ChatHistoryItem{
		createMockChatHistoryItem("First", "assistant"),
		createMockChatHistoryItem(strings.Join(repeatString("Long middle", 30), "\n\n"), "assistant"),
		createMockChatHistoryItem("Last", "assistant"),
	}
	result := SplitChatHistory(chatHistory, 80)
	if result[0].Message.Content != "First" {
		t.Fatalf("first = %v", result[0].Message.Content)
	}
	if result[len(result)-1].Message.Content != "Last" {
		t.Fatalf("last = %v", result[len(result)-1].Message.Content)
	}
}

func TestSplitChatHistoryKeepsReasoningOnFirstChunk(t *testing.T) {
	chatHistory := []core.ChatHistoryItem{
		{
			Message:   core.ChatMessage{Role: "assistant", Content: strings.Join(repeatString("Long middle", 30), "\n\n")},
			Reasoning: &core.Reasoning{Text: "thought"},
		},
	}
	result := SplitChatHistory(chatHistory, 80)
	if len(result) <= 1 {
		t.Fatalf("expected split, got %d", len(result))
	}
	if result[0].Reasoning == nil || result[0].Reasoning.Text != "thought" {
		t.Fatalf("first chunk reasoning = %+v", result[0].Reasoning)
	}
	for _, item := range result[1:] {
		if item.Reasoning != nil {
			t.Fatalf("later chunk must not carry reasoning: %+v", item.Reasoning)
		}
	}
}

func TestSplitChatHistoryMarksContinuations(t *testing.T) {
	chatHistory := []core.ChatHistoryItem{
		createMockChatHistoryItem(strings.Join(repeatString("Long middle", 30), "\n\n"), "assistant"),
	}
	result := SplitChatHistory(chatHistory, 80)
	if len(result) <= 1 {
		t.Fatalf("expected split, got %d", len(result))
	}
	if result[0].SplitContinuation {
		t.Fatal("first chunk must not be marked as continuation")
	}
	for _, item := range result[1:] {
		if !item.SplitContinuation {
			t.Fatal("later chunks must be marked as continuation")
		}
	}
}

func repeatString(s string, count int) []string {
	out := make([]string, count)
	for i := range out {
		out[i] = s
	}
	return out
}
