// 上下文预算提示的测试：阈值、计数时机、保留空间与条目接线。
//
// 来源：extensions/cli/src/compaction/contextBudget.test.ts
package compaction

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func TestBudgetNoteStaysQuietWhenMeasuredRequestIsFarFromLimit(t *testing.T) {
	countCalls := 0
	measured := 1000
	note := BudgetNoteFrom(BudgetInput{
		Measured: &measured,
		Count:    func() int { countCalls++; return 9999 },
		Limit:    10000,
		Reserve:  1000,
	})
	if note != nil {
		t.Fatalf("note = %q, want nil", *note)
	}
	if countCalls != 0 {
		t.Fatalf("count calls = %d, want 0", countCalls)
	}
}

func TestBudgetNoteSpeaksOnceUsableWindowIsThreeQuartersFull(t *testing.T) {
	measured := 7000
	note := BudgetNoteFrom(BudgetInput{
		Measured: &measured,
		Count:    func() int { return 7200 },
		Limit:    10000,
		Reserve:  1000,
	})
	if note == nil {
		t.Fatal("note = nil, want text")
	}
	for _, part := range []string{"Context budget", "7200 of 9000", "1800"} {
		if !strings.Contains(*note, part) {
			t.Errorf("note missing %q: %q", part, *note)
		}
	}
}

func TestBudgetNoteCountsHistoryWhenProviderHasNotMeasuredIt(t *testing.T) {
	countCalls := 0
	note := BudgetNoteFrom(BudgetInput{
		Count:   func() int { countCalls++; return 8000 },
		Limit:   10000,
		Reserve: 1000,
	})
	if countCalls != 1 {
		t.Fatalf("count calls = %d, want 1", countCalls)
	}
	if note == nil || !strings.Contains(*note, "8000 of 9000") {
		t.Fatalf("note = %v, want 8000 of 9000", note)
	}
}

func TestBudgetNoteSaysNothingWhenReserveLeavesNoUsableWindow(t *testing.T) {
	measured := 9000
	if note := BudgetNoteFrom(BudgetInput{
		Measured: &measured,
		Count:    func() int { return 9000 },
		Limit:    1000,
		Reserve:  1000,
	}); note != nil {
		t.Fatalf("note = %q, want nil", *note)
	}
}

func TestDescribeContextBudgetReadsModelSettings(t *testing.T) {
	model := utils.ModelConfig{
		Name:     "test",
		Provider: "openai",
		Model:    "gpt-4",
		DefaultCompletionOptions: &utils.ModelCompletionOptions{
			ContextLength: float64Pointer(10000),
			MaxTokens:     float64Pointer(1000),
		},
	}
	if note := DescribeContextBudget(nil, model); note != nil {
		t.Fatalf("empty history note = %q, want nil", *note)
	}
}

func TestDescribeContextBudgetSpeaksForHistoryThatFillsWindow(t *testing.T) {
	smallModel := utils.ModelConfig{
		Name:     "small",
		Provider: "openai",
		Model:    "gpt-4",
		DefaultCompletionOptions: &utils.ModelCompletionOptions{
			ContextLength: float64Pointer(400),
			MaxTokens:     float64Pointer(100),
		},
	}
	history := make([]core.ChatHistoryItem, 0, 12)
	for i := 0; i < 12; i++ {
		history = append(history, core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "user", Content: strings.Repeat("x", 200)},
			ContextItems: []core.ContextItemWithID{},
		})
	}
	note := DescribeContextBudget(history, smallModel)
	if note == nil {
		t.Fatal("note = nil, want text")
	}
	if !strings.Contains(*note, "Context budget") {
		t.Errorf("note missing Context budget: %q", *note)
	}
	// Reserve 是动态预算（小窗口的一半），不是模型的 100 token 输出上限，所以可用 200。
	if !strings.Contains(*note, "of 200") {
		t.Errorf("note missing of 200: %q", *note)
	}
}

func TestDescribeContextBudgetIsWiredIntoBothSessionEntries(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	// 这两处分别属于 17.4 与 batch 20；文件尚未落盘时跳过，落盘后恢复断言。
	for _, file := range []string{
		filepath.Join(root, "internal", "cli", "commands", "chat.go"),
		filepath.Join(root, "internal", "cli", "ui", "hooks", "use_chat.go"),
	} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Skipf("wiring source %s not ported yet: %v", file, err)
		}
		if !strings.Contains(string(data), "DescribeContextBudget(") {
			t.Errorf("%s does not call DescribeContextBudget(", file)
		}
	}
}

func float64Pointer(value float64) *float64 { return &value }
