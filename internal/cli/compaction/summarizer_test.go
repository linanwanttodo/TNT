// 压缩摘要器测试：结构化交接提示词、使用传入的摘要函数、缺少摘要函数时报错。
// 来源：extensions/cli/src/compaction/summarizer.test.ts
package compaction_test

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
)

func summarizerHistory() []core.ChatHistoryItem {
	return []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: strings.Repeat("word ", 400) + "\n"}, ContextItems: []core.ContextItemWithID{}},
		{Message: core.ChatMessage{Role: "assistant", Content: "acknowledged"}, ContextItems: []core.ContextItemWithID{}},
	}
}

func TestCompactionSummarizer(t *testing.T) {
	model := testModel(2000, 200)

	t.Run("asks for a structured handoff instead of a recap", func(t *testing.T) {
		var sent []core.ChatHistoryItem
		_, err := compaction.CompactChatHistory(summarizerHistory(), model, nil, &compaction.CompactionOptions{
			Summarize: func(ctx context.Context, request compaction.SummaryRequest) (string, error) {
				sent = request.History
				return validTestSummary, nil
			},
		})
		if err != nil {
			t.Fatalf("CompactChatHistory error: %v", err)
		}
		if len(sent) == 0 {
			t.Fatal("no summary request history")
		}
		instruction, ok := sent[len(sent)-1].Message.Content.(string)
		if !ok {
			t.Fatalf("instruction content is not a string: %#v", sent[len(sent)-1].Message.Content)
		}
		for _, part := range []string{
			"Goal",
			"User asks",
			"Done",
			"Work in progress",
			"Pending",
			"Files",
			"Decisions",
			"Errors",
			"State",
			"Resume point",
			"Preserve exact identifiers verbatim",
			"Distinguish what was verified",
		} {
			if !strings.Contains(instruction, part) {
				t.Errorf("instruction missing %q", part)
			}
		}
	})

	t.Run("writes the summary with the function it was given", func(t *testing.T) {
		result, err := compaction.CompactChatHistory(summarizerHistory(), model, nil, &compaction.CompactionOptions{
			Summarize: func(ctx context.Context, request compaction.SummaryRequest) (string, error) {
				if request.Callbacks.OnContent != nil {
					request.Callbacks.OnContent(validTestSummary)
				}
				if request.Callbacks.OnContentComplete != nil {
					request.Callbacks.OnContentComplete()
				}
				return validTestSummary, nil
			},
		})
		if err != nil {
			t.Fatalf("CompactChatHistory error: %v", err)
		}
		if result.CompactionContent != validTestSummary {
			t.Fatalf("CompactionContent = %q", result.CompactionContent)
		}
	})

	t.Run("refuses when nobody gave it a way to summarize", func(t *testing.T) {
		_, err := compaction.CompactChatHistory(summarizerHistory(), model, nil, &compaction.CompactionOptions{})
		if err == nil || !strings.Contains(err.Error(), "no summarizer") {
			t.Fatalf("err = %v, want no summarizer", err)
		}
	})
}
