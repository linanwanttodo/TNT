// 动态压缩预算的测试：窗口缩放、配置覆盖、环境变量上限与按保留预算切分。
//
// 来源：extensions/cli/src/compaction/dynamicBudget.test.ts
package compaction

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	corecompaction "github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func budgetItem(role, content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: role, Content: content}, ContextItems: []core.ContextItemWithID{}}
}

func budgetFiller(tokens int) string {
	return strings.Repeat("word ", tokens)
}

func budgetModel() utils.ModelConfig {
	return utils.ModelConfig{
		Provider: "test",
		Model:    "test-model",
		DefaultCompletionOptions: &utils.ModelCompletionOptions{
			ContextLength: float64Pointer(200000),
			MaxTokens:     float64Pointer(64000),
		},
	}
}

func TestCompactionBudgetForWindowScalesWithRealWindow(t *testing.T) {
	budget, err := corecompaction.CompactionBudgetForWindow(200000, map[string]string{})
	if err != nil {
		t.Fatalf("CompactionBudgetForWindow: %v", err)
	}
	if budget.ReserveTokens != 20000 || budget.CompactAtTokens != 180000 ||
		budget.KeepRecentTokens != 20000 || budget.RetainTokens != 20000 {
		t.Fatalf("budget = %+v", budget)
	}

	million, err := corecompaction.CompactionBudgetForWindow(1000000, map[string]string{})
	if err != nil {
		t.Fatalf("CompactionBudgetForWindow(1M): %v", err)
	}
	if million.CompactAtTokens != 936000 {
		t.Fatalf("1M compactAtTokens = %d, want 936000", million.CompactAtTokens)
	}

	small, err := corecompaction.CompactionBudgetForWindow(32000, map[string]string{})
	if err != nil {
		t.Fatalf("CompactionBudgetForWindow(32k): %v", err)
	}
	if small.CompactAtTokens != 16000 || small.RetainTokens != 8000 {
		t.Fatalf("32k budget = %+v", small)
	}
}

func TestCompactionBudgetMovesTriggerWithConfiguredContextWindow(t *testing.T) {
	configured := utils.ModelConfig{Provider: "test", Model: "test-model"}
	defaultWindow := utils.GetModelContextLimit(configured, nil)
	overrideWindow := utils.GetModelContextLimit(configured, &utils.ModelCapabilityDefaults{ContextWindow: float64Pointer(1000000)})
	defaultBudget, err := corecompaction.CompactionBudgetForWindow(float64(defaultWindow), map[string]string{})
	if err != nil {
		t.Fatalf("default budget: %v", err)
	}
	overrideBudget, err := corecompaction.CompactionBudgetForWindow(float64(overrideWindow), map[string]string{})
	if err != nil {
		t.Fatalf("override budget: %v", err)
	}
	if defaultBudget.CompactAtTokens != 180000 {
		t.Fatalf("default compactAtTokens = %d, want 180000", defaultBudget.CompactAtTokens)
	}
	if overrideBudget.CompactAtTokens != 936000 {
		t.Fatalf("override compactAtTokens = %d, want 936000", overrideBudget.CompactAtTokens)
	}
}

func TestCompactionBudgetReadsEnvCeilings(t *testing.T) {
	budget, err := corecompaction.CompactionBudgetForWindow(200000, map[string]string{
		"TNT_COMPACT_CEILING": "100000",
		"TNT_COMPACT_RETAIN":  "5000",
	})
	if err != nil {
		t.Fatalf("CompactionBudgetForWindow: %v", err)
	}
	if budget.CompactAtTokens != 100000 || budget.RetainTokens != 5000 {
		t.Fatalf("budget = %+v", budget)
	}
}

func TestSplitHistoryKeepsNewestInstructionVerbatimWhenLastTurnExceedsRetain(t *testing.T) {
	model := budgetModel()
	instruction := "Do the thing. " + budgetFiller(2000)
	history := []core.ChatHistoryItem{
		budgetItem("system", "system"),
		budgetItem("user", budgetFiller(2000)),
		budgetItem("assistant", budgetFiller(500)),
		budgetItem("user", instruction),
		budgetItem("assistant", budgetFiller(2000)),
		budgetItem("tool", budgetFiller(2000)),
	}
	split := corecompaction.SplitHistoryAtRetainBudget(history, 1000, model)
	if len(split.RetainedHistory) != 1 {
		t.Fatalf("retained length = %d, want 1", len(split.RetainedHistory))
	}
	if got := split.RetainedHistory[0].Message.Content; got != instruction {
		t.Fatalf("retained content = %v, want instruction", got)
	}
	for _, entry := range split.SummaryHistory {
		if entry.Message.Content == instruction {
			t.Fatal("instruction must not be paraphrased into summary history")
		}
	}
	if split.RetainedHistory[0].Message.Role != "user" {
		t.Fatalf("retained role = %q, want user", split.RetainedHistory[0].Message.Role)
	}
}

func TestSplitHistoryDoesNotMistakeHiddenReminderForNewestUserTurn(t *testing.T) {
	model := budgetModel()
	reminder := budgetItem("user", "runtime reminder")
	reminder.Hidden = true
	history := []core.ChatHistoryItem{
		budgetItem("system", "system"),
		budgetItem("user", "old"),
		budgetItem("assistant", budgetFiller(2000)),
		budgetItem("user", "latest question"),
		budgetItem("assistant", budgetFiller(2000)),
		reminder,
	}
	split := corecompaction.SplitHistoryAtRetainBudget(history, 1, model)
	if len(split.RetainedHistory) != 1 {
		t.Fatalf("retained length = %d, want 1", len(split.RetainedHistory))
	}
	if got := split.RetainedHistory[0].Message.Content; got != "latest question" {
		t.Fatalf("retained content = %v, want latest question", got)
	}
	if split.RetainedHistory[0].Hidden {
		t.Fatal("retained reminder should not be hidden")
	}
}

func TestSplitHistoryRetainsWholeRecentTurnsWithinBudget(t *testing.T) {
	model := budgetModel()
	history := []core.ChatHistoryItem{
		budgetItem("user", budgetFiller(2000)),
		budgetItem("assistant", budgetFiller(500)),
		budgetItem("user", "latest question"),
		budgetItem("assistant", "latest answer"),
	}
	split := corecompaction.SplitHistoryAtRetainBudget(history, 1000, model)
	if len(split.RetainedHistory) != 2 {
		t.Fatalf("retained length = %d, want 2", len(split.RetainedHistory))
	}
	if got := []any{split.RetainedHistory[0].Message.Content, split.RetainedHistory[1].Message.Content}; got[0] != "latest question" || got[1] != "latest answer" {
		t.Fatalf("retained contents = %v", got)
	}
	if len(split.SummaryHistory) != 2 {
		t.Fatalf("summary length = %d, want 2", len(split.SummaryHistory))
	}
}
