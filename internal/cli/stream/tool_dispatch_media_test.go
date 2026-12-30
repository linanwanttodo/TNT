// 带图片的工具结果派发测试：文本作为结果发布，图片作为附件观察消息发布。
//
// 来源：extensions/cli/src/stream/toolDispatch.media.test.ts
package stream_test

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

type dispatchMediaHistory struct {
	toolResults  []dispatchToolResultCall
	userMessages []core.MessageContent
}

type dispatchToolResultCall struct {
	id     string
	result string
	status string
}

func (h *dispatchMediaHistory) IsReady() bool { return true }
func (h *dispatchMediaHistory) GetHistory() []core.ChatHistoryItem {
	return nil
}
func (h *dispatchMediaHistory) GetHistoryForLLM(*int) []core.ChatHistoryItem { return nil }
func (h *dispatchMediaHistory) AddUserMessage(content core.MessageContent, _ ...any) core.ChatHistoryItem {
	h.userMessages = append(h.userMessages, content)
	return core.ChatHistoryItem{}
}
func (h *dispatchMediaHistory) AddAssistantMessage(string, any, any, string) core.ChatHistoryItem {
	return core.ChatHistoryItem{}
}
func (h *dispatchMediaHistory) AddToolResult(toolCallID string, result string, status string) {
	h.toolResults = append(h.toolResults, dispatchToolResultCall{id: toolCallID, result: result, status: status})
}
func (h *dispatchMediaHistory) AddHistoryItem(item core.ChatHistoryItem) core.ChatHistoryItem {
	return item
}
func (h *dispatchMediaHistory) SetHistory([]core.ChatHistoryItem) {}
func (h *dispatchMediaHistory) UpdateToolStatus(string, string)   {}
func (h *dispatchMediaHistory) GetSessionID() string              { return "dispatch-media-session" }

func dispatchMediaCall(name string, run func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error)) tools.PreprocessedToolCall {
	return tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{ID: "call-1", Name: name, Arguments: map[string]any{}, ArgumentsStr: "{}"},
		Tool:     tools.Tool{Name: name, Run: run},
	}
}

func TestDispatchOfImageBearingToolResult(t *testing.T) {
	t.Setenv("TNT_ATTACHMENTS_DIR", t.TempDir())

	dispatch := func(t *testing.T, name string, run func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error)) (corestream.ToolResultWithStatus, *dispatchMediaHistory) {
		t.Helper()
		call := dispatchMediaCall(name, run)
		history := &dispatchMediaHistory{}
		entries := map[int]corestream.ToolResultWithStatus{}
		engine.RunWithEngineServices(context.Background(), &engine.EngineServices{ChatHistory: history}, func(ctx context.Context) {
			corestream.DispatchApprovedCall(corestream.DispatchApprovedCallOptions{
				Ctx: ctx, Index: 0, Call: call, EffectiveCall: call,
				PlannedKeys: []string{}, ParallelCount: 1, EntriesByIndex: entries,
			})
		})
		return entries[0], history
	}

	t.Run("publishes the text as the result and the image as an observation", func(t *testing.T) {
		entry, history := dispatch(t, "Computer", func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			return tools.ToolResult{
				Content: "Captured the desktop.",
				Images:  []tools.ToolImage{{MimeType: "image/png", Data: "aGVsbG8="}},
			}, nil
		})
		if entry.Content != "Captured the desktop." {
			t.Fatalf("entry.Content = %q", entry.Content)
		}
		if len(history.toolResults) != 1 || history.toolResults[0].id != "call-1" ||
			history.toolResults[0].result != "Captured the desktop." || history.toolResults[0].status != "done" {
			t.Fatalf("toolResults = %+v", history.toolResults)
		}
		if len(history.userMessages) != 1 {
			t.Fatalf("addUserMessage called %d times, want 1", len(history.userMessages))
		}
		parts, ok := history.userMessages[0].([]core.MessagePart)
		if !ok || len(parts) != 2 {
			t.Fatalf("content = %#v", history.userMessages[0])
		}
		if parts[0].Type != "text" || parts[1].Type != "attachment" || parts[1].Attachment == nil {
			t.Fatalf("parts = %+v", parts)
		}
		attachment := parts[1].Attachment
		if attachment.Kind != "image" || attachment.Mime != "image/png" || attachment.Size != 5 || attachment.Ref == "" {
			t.Fatalf("attachment = %+v", attachment)
		}
	})

	t.Run("adds no observation for a text-only result", func(t *testing.T) {
		entry, history := dispatch(t, "Read", func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			return "plain answer", nil
		})
		if entry.Content != "plain answer" {
			t.Fatalf("entry.Content = %q", entry.Content)
		}
		if len(history.userMessages) != 0 {
			t.Fatalf("addUserMessage called %d times, want 0", len(history.userMessages))
		}
	})

	t.Run("reports a failure without an observation when the result is malformed", func(t *testing.T) {
		entry, history := dispatch(t, "Computer", func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			return map[string]any{"images": []any{map[string]any{}}}, nil
		})
		if entry.Status != "errored" {
			t.Fatalf("entry.Status = %q, want errored", entry.Status)
		}
		content, _ := entry.Content.(string)
		if !strings.Contains(content, "string content") {
			t.Fatalf("entry.Content = %q, want string content note", content)
		}
		if len(history.userMessages) != 0 {
			t.Fatalf("addUserMessage called %d times, want 0", len(history.userMessages))
		}
	})
}
