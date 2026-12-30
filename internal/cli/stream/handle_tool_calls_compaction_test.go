// handleToolCalls 在压缩轮次里的助手回复不重复写入会话历史。
//
// 来源：extensions/cli/src/stream/handleToolCalls.compaction.test.ts
package stream

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestCompactionRoundAnswer(t *testing.T) {
	t.Run("stays out of the session history", func(t *testing.T) {
		history := fakeHandleChatHistory{ready: true}
		// Go 把切片按值传入；预留容量让追加落在共享底层数组上，便于观察调用方的本地历史。
		local := make([]core.ChatHistoryItem, 1, 2)
		local[0] = core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "user", Content: "ask"},
			ContextItems: []core.ContextItemWithID{},
		}
		services := &engine.EngineServices{ChatHistory: &history}
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			corestream.HandleToolCalls(ctx, corestream.HandleToolCallsOptions{
				ToolCalls:    []corestream.ToolCall{},
				ChatHistory:  local,
				Content:      "the brief",
				Callbacks:    nil,
				IsHeadless:   true,
				IsCompacting: true,
			})
		})

		// 摘要由调用方自己安装；这里再提交一次会在记录里留下一条没人展示的副本。
		if len(history.assistantCalls) != 0 {
			t.Fatalf("addAssistantMessage called %d times, want 0", len(history.assistantCalls))
		}
		extended := local[:2]
		if extended[0].Message.Content != "ask" || extended[1].Message.Content != "the brief" {
			t.Fatalf("content = %v, %v", extended[0].Message.Content, extended[1].Message.Content)
		}
	})

	t.Run("is still committed by an ordinary turn", func(t *testing.T) {
		history := fakeHandleChatHistory{ready: true}
		local := make([]core.ChatHistoryItem, 1, 2)
		local[0] = core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "user", Content: "ask"},
			ContextItems: []core.ContextItemWithID{},
		}
		services := &engine.EngineServices{ChatHistory: &history}
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			corestream.HandleToolCalls(ctx, corestream.HandleToolCallsOptions{
				ToolCalls:   []corestream.ToolCall{},
				ChatHistory: local,
				Content:     "the answer",
				Callbacks:   nil,
				IsHeadless:  true,
			})
		})

		if len(history.assistantCalls) != 1 {
			t.Fatalf("addAssistantMessage called %d times, want 1", len(history.assistantCalls))
		}
		call := history.assistantCalls[0]
		if call.content != "the answer" {
			t.Fatalf("content = %q, want the answer", call.content)
		}
		if call.toolCalls != nil {
			t.Fatalf("toolCalls = %+v, want nil", call.toolCalls)
		}
		if call.usage != nil || call.reasoning != "" {
			t.Fatalf("usage/reasoning = %+v/%q, want nil/empty", call.usage, call.reasoning)
		}
	})
}
