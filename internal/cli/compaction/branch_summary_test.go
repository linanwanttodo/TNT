// 分支摘要的测试：提示词结构、超窗裁剪、空摘要拒绝与条目包装。
//
// 来源：extensions/cli/src/compaction/branchSummary.test.ts
package compaction

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	corecompaction "github.com/linanwanttodo/TNT/internal/core/compaction"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func branchTestModel(contextLength, maxTokens float64) utils.ModelConfig {
	return utils.ModelConfig{
		Provider: "test",
		Model:    "test-model",
		DefaultCompletionOptions: &utils.ModelCompletionOptions{
			ContextLength: &contextLength,
			MaxTokens:     &maxTokens,
		},
	}
}

func branchUser(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func branchAssistant(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "assistant", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func TestBranchSummaryPromptReusesCompactionBrief(t *testing.T) {
	prompt := BranchSummaryPrompt()
	if !strings.Contains(prompt, "branch it is leaving") {
		t.Errorf("prompt missing branch wording: %q", prompt)
	}
	if !strings.HasSuffix(prompt, coreutil.CompactionPrompt) {
		t.Error("prompt must end with the compaction brief")
	}
	for _, part := range []string{"Goal", "User asks", "Files", "Resume point"} {
		if !strings.Contains(prompt, part) {
			t.Errorf("prompt missing %q", part)
		}
	}
}

func TestSummarizeBranchAsksSummarizerWithAbandonedTurns(t *testing.T) {
	model := branchTestModel(2000, 200)
	var sent []core.ChatHistoryItem
	content, err := SummarizeBranch(BranchSummaryRequest{
		Items: []core.ChatHistoryItem{branchUser("first ask"), branchAssistant("first answer")},
		Model: model,
		Summarize: func(ctx context.Context, request corecompaction.SummaryRequest) (string, error) {
			sent = request.History
			return validTestSummary, nil
		},
	})
	if err != nil {
		t.Fatalf("SummarizeBranch: %v", err)
	}
	if content != validTestSummary {
		t.Fatalf("content = %q, want valid summary", content)
	}
	if len(sent) != 3 {
		t.Fatalf("sent length = %d, want 3", len(sent))
	}
	if got := sent[0].Message.Content; got != "first ask" {
		t.Fatalf("sent[0] content = %v, want first ask", got)
	}
	if got := sent[2].Message.Content; got != BranchSummaryPrompt() {
		t.Fatalf("sent[2] content = %v, want prompt", got)
	}
	if sent[2].Message.Role != "user" {
		t.Fatalf("sent[2] role = %q, want user", sent[2].Message.Role)
	}
}

func TestSummarizeBranchDropsOldestTurnsWhenLongerThanWindow(t *testing.T) {
	model := branchTestModel(2000, 200)
	items := make([]core.ChatHistoryItem, 0, 13)
	filler := strings.Repeat("word ", 200)
	for index := 0; index < 12; index++ {
		if index%2 == 0 {
			items = append(items, branchUser("old question "+string(rune('0'+index%10))+" "+filler))
		} else {
			items = append(items, branchAssistant("old answer "+string(rune('0'+index%10))))
		}
	}
	items = append(items, branchUser("the last thing asked"))

	var sent []core.ChatHistoryItem
	_, err := SummarizeBranch(BranchSummaryRequest{
		Items: items,
		Model: model,
		Summarize: func(ctx context.Context, request corecompaction.SummaryRequest) (string, error) {
			sent = request.History
			if len(request.History) >= len(items)+1 {
				t.Errorf("history length = %d, want < %d", len(request.History), len(items)+1)
			}
			if len(request.History) >= 2 {
				if got := request.History[len(request.History)-2].Message.Content; got != "the last thing asked" {
					t.Errorf("last context item = %v, want the last thing asked", got)
				}
			}
			return validTestSummary, nil
		},
	})
	if err != nil {
		t.Fatalf("SummarizeBranch: %v", err)
	}
	if len(sent) <= 1 {
		t.Fatalf("sent length = %d, want > 1", len(sent))
	}
}

func TestSummarizeBranchRefusesEmptySummary(t *testing.T) {
	_, err := SummarizeBranch(BranchSummaryRequest{
		Items: []core.ChatHistoryItem{branchUser("ask")},
		Model: branchTestModel(2000, 200),
		Summarize: func(ctx context.Context, request corecompaction.SummaryRequest) (string, error) {
			return "   ", nil
		},
	})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "empty") {
		t.Fatalf("err = %v, want empty summary error", err)
	}
}

func TestBranchSummaryItemWrapsContent(t *testing.T) {
	item := BranchSummaryItem("  what happened\n")
	if item.Message.Role != "assistant" {
		t.Fatalf("role = %q, want assistant", item.Message.Role)
	}
	if got, want := item.Message.Content, BRANCH_SUMMARY_PREAMBLE+"what happened"; got != want {
		t.Fatalf("content = %q, want %q", got, want)
	}
	if len(item.ContextItems) != 0 {
		t.Fatalf("contextItems = %v, want empty", item.ContextItems)
	}
}
