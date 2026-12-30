// 压缩后自动续写测试：只有真正缩短历史的摘要才追加 continue，工具轮不续写。
//
// 来源：extensions/cli/src/stream/streamChatResponse.autoContinuation.test.ts
package stream_test

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestHandleAutoContinuationContinuesAfterUsefulCompaction(t *testing.T) {
	history := testUserHistory("Hello")
	result := stream.HandleAutoContinuation(context.Background(), true, false, history, true)
	if !result.ShouldAutoContinue {
		t.Fatal("should auto-continue")
	}
	if len(result.ChatHistory) != 2 || result.ChatHistory[1].Message.Content != "continue" {
		t.Fatalf("history = %#v", result.ChatHistory)
	}
}

func TestHandleAutoContinuationDoesNotContinueWithPendingToolCalls(t *testing.T) {
	history := testUserHistory("Hello")
	result := stream.HandleAutoContinuation(context.Background(), true, true, history, true)
	if result.ShouldAutoContinue || len(result.ChatHistory) != 1 {
		t.Fatalf("result = %#v", result)
	}
}

func TestHandleAutoContinuationDoesNotLoopAfterContinuation(t *testing.T) {
	history := testUserHistory("Hello")
	result := stream.HandleAutoContinuation(context.Background(), false, false, history, false)
	if result.ShouldAutoContinue {
		t.Fatal("should not continue again")
	}
}

func TestHandleAutoContinuationSkipsTrimmingOnlyCompaction(t *testing.T) {
	history := testUserHistory("Hello")
	result := stream.HandleAutoContinuation(context.Background(), false, false, history, false)
	for _, item := range result.ChatHistory {
		if strings.TrimSpace(stringifyContent(item.Message.Content)) == "continue" {
			t.Fatal("trimming-only compaction added continue")
		}
	}
}

func TestHandleAutoContinuationSkipsToolResultTrim(t *testing.T) {
	history := []core.ChatHistoryItem{{Message: core.ChatMessage{Role: "tool", Content: "trimmed"}}}
	result := stream.HandleAutoContinuation(context.Background(), false, false, history, false)
	if result.ShouldAutoContinue {
		t.Fatal("tool-result trim must not continue")
	}
}

func stringifyContent(content core.MessageContent) string {
	if text, ok := content.(string); ok {
		return text
	}
	return ""
}
