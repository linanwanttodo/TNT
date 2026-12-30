// 尾部待办提醒随工具结果回传：提醒附在模型下一次读到的结果里、位于缓存前缀之后。
//
// 来源：extensions/cli/src/stream/streamChatResponse.todoReminder.test.ts
package stream_test

import (
	"context"
	"strings"
	"testing"

	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func todoReminderCall() tools.PreprocessedToolCall {
	return tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{
			ID:           "call_1",
			Name:         "Read",
			Arguments:    map[string]any{"filepath": "/x.txt"},
			ArgumentsStr: `{"filepath":"/x.txt"}`,
		},
		Tool: tools.Tool{
			Name: "Read",
			Run: func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
				return "file body", nil
			},
		},
	}
}

func TestTailReminderRidesToolResult(t *testing.T) {
	t.Run("appends the reminder to the result and passes the tool name in", func(t *testing.T) {
		var seen []string
		result := stream.ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{todoReminderCall()},
			&stream.StreamCallbacks{
				OnTailReminder: func(toolName string, _ string) *string {
					seen = append(seen, toolName)
					reminder := "keep the list truthful"
					return &reminder
				},
			}, false, nil, &stream.ToolExecutionOptions{Permissions: ptrPermissions(allowAllPermissions())})

		if len(seen) != 1 || seen[0] != "Read" {
			t.Fatalf("seen = %#v, want [Read]", seen)
		}
		if len(result.ChatHistoryEntries) != 1 {
			t.Fatalf("entries = %#v", result.ChatHistoryEntries)
		}
		content, _ := result.ChatHistoryEntries[0].Content.(string)
		for _, want := range []string{"file body", "keep the list truthful", "<system-reminder>"} {
			if !strings.Contains(content, want) {
				t.Fatalf("content = %q, want %q", content, want)
			}
		}
	})

	t.Run("leaves the result untouched when nothing is due", func(t *testing.T) {
		result := stream.ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{todoReminderCall()},
			&stream.StreamCallbacks{
				OnTailReminder: func(string, string) *string { return nil },
			}, false, nil, &stream.ToolExecutionOptions{Permissions: ptrPermissions(allowAllPermissions())})

		if len(result.ChatHistoryEntries) != 1 {
			t.Fatalf("entries = %#v", result.ChatHistoryEntries)
		}
		content, _ := result.ChatHistoryEntries[0].Content.(string)
		if content != "file body" {
			t.Fatalf("content = %q, want %q", content, "file body")
		}
		if strings.Contains(content, "system-reminder") {
			t.Fatalf("content = %q, should not carry a reminder", content)
		}
	})
}
