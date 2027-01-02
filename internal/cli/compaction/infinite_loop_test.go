// 压缩死循环防护测试：无法再裁剪时必须在预算检查处退出，能裁剪时正常完成。
//
// 来源：extensions/cli/src/compaction/infiniteLoop.test.ts
package compaction

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	corecompaction "github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func loopModel(contextLength, maxTokens float64) utils.ModelConfig {
	return utils.ModelConfig{
		Name:     "test-model",
		Provider: "test",
		Model:    "test-model",
		DefaultCompletionOptions: &utils.ModelCompletionOptions{
			MaxTokens:     &maxTokens,
			ContextLength: &contextLength,
		},
	}
}

func TestCompactionDoesNotLoopWhenPruningCannotReduceHistory(t *testing.T) {
	model := loopModel(4000, 1000)
	calls := 0
	summarize := func(ctx context.Context, request corecompaction.SummaryRequest) (string, error) {
		calls++
		return validTestSummary, nil
	}
	history := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "system", Content: strings.Repeat("word ", 5000)}, ContextItems: []core.ContextItemWithID{}},
	}
	_, err := corecompaction.CompactChatHistory(history, model, apis.BaseLlmApi(nil), &corecompaction.CompactionOptions{Summarize: summarize})
	if err == nil || err.Error() != i18n.T("compaction.exceedsBudget", nil) {
		t.Fatalf("err = %v, want exceeds budget", err)
	}
	if calls != 0 {
		t.Fatalf("summarize calls = %d, want 0", calls)
	}
}

func TestCompactionDoesNotLoopWithHistoryEndingInAssistantMessage(t *testing.T) {
	model := loopModel(4000, 1000)
	calls := 0
	summarize := func(ctx context.Context, request corecompaction.SummaryRequest) (string, error) {
		calls++
		return validTestSummary, nil
	}
	big := strings.Repeat("word ", 5000)
	history := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "system", Content: big}, ContextItems: []core.ContextItemWithID{}},
		{Message: core.ChatMessage{Role: "user", Content: big}, ContextItems: []core.ContextItemWithID{}},
		{Message: core.ChatMessage{Role: "assistant", Content: big}, ContextItems: []core.ContextItemWithID{}},
	}
	_, err := corecompaction.CompactChatHistory(history, model, apis.BaseLlmApi(nil), &corecompaction.CompactionOptions{Summarize: summarize})
	if err == nil || err.Error() != i18n.T("compaction.exceedsBudget", nil) {
		t.Fatalf("err = %v, want exceeds budget", err)
	}
	if calls != 0 {
		t.Fatalf("summarize calls = %d, want 0", calls)
	}
}

func TestCompactionPrunesWhenPruningReducesSize(t *testing.T) {
	model := loopModel(4000, 1000)
	calls := 0
	summarize := func(ctx context.Context, request corecompaction.SummaryRequest) (string, error) {
		calls++
		return validTestSummary, nil
	}
	history := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "system", Content: "System message"}, ContextItems: []core.ContextItemWithID{}},
		{Message: core.ChatMessage{Role: "user", Content: strings.Repeat("word ", 5000)}, ContextItems: []core.ContextItemWithID{}},
		{Message: core.ChatMessage{Role: "assistant", Content: "Hi there"}, ContextItems: []core.ContextItemWithID{}},
		{Message: core.ChatMessage{Role: "user", Content: "Another question"}, ContextItems: []core.ContextItemWithID{}},
	}
	result, err := corecompaction.CompactChatHistory(history, model, apis.BaseLlmApi(nil), &corecompaction.CompactionOptions{Summarize: summarize})
	if err != nil {
		t.Fatalf("CompactChatHistory: %v", err)
	}
	if result == nil || result.CompactedHistory == nil {
		t.Fatalf("result = %#v", result)
	}
	if calls == 0 {
		t.Fatal("summarize was never called")
	}
}
