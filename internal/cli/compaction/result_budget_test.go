// 工具结果预算测试：五类结果分类、各类窗口占比、按类别环境变量覆盖与钳制。
// 来源：extensions/cli/src/compaction/resultBudget.test.ts
package compaction_test

import (
	"math"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/compaction"
)

func TestResultBudgets(t *testing.T) {
	cases := []struct {
		name string
		run  func(t *testing.T)
	}{
		{"classifies the built-in tools into the five result kinds", func(t *testing.T) {
			for tool, want := range map[string]compaction.ResultClass{
				"Read":     compaction.ResultClassRead,
				"Bash":     compaction.ResultClassCommand,
				"Search":   compaction.ResultClassSearch,
				"ViewDiff": compaction.ResultClassImage,
				"Todo":     compaction.ResultClassOther,
			} {
				if got := compaction.ClassifyResult(tool); got != want {
					t.Errorf("ClassifyResult(%q) = %q, want %q", tool, got, want)
				}
			}
		}},
		{"gives each class a share of the window", func(t *testing.T) {
			const window = 100_000.0
			for class, want := range map[compaction.ResultClass]int{
				compaction.ResultClassRead:    20_000,
				compaction.ResultClassCommand: 12_000,
				compaction.ResultClassSearch:  10_000,
				compaction.ResultClassImage:   5_000,
				compaction.ResultClassOther:   8_000,
			} {
				if got := compaction.ResultBudget(class, window, nil); got != want {
					t.Errorf("ResultBudget(%q) = %d, want %d", class, got, want)
				}
			}
		}},
		{"accepts per-class overrides and clamps them", func(t *testing.T) {
			cases := []struct {
				raw  string
				want float64
			}{
				{"0.3", 0.3},
				{"9", 0.5},
				{"0", 0.01},
				{"nope", 0.2},
			}
			for _, c := range cases {
				got := compaction.ResultBudgetRatio(compaction.ResultClassRead, map[string]string{"RESULT_BUDGET_READ": c.raw})
				if got != c.want {
					t.Errorf("ratio(%q) = %v, want %v", c.raw, got, c.want)
				}
			}
		}},
		{"returns a safe number for a missing or absurd window", func(t *testing.T) {
			if got := compaction.ResultBudget(compaction.ResultClassRead, 0, nil); got != 0 {
				t.Errorf("zero window = %d", got)
			}
			if got := compaction.ResultBudget(compaction.ResultClassRead, math.NaN(), nil); got != 0 {
				t.Errorf("NaN window = %d", got)
			}
			if got := compaction.ResultBudgetForTool("Bash", 10, nil); got < 1 {
				t.Errorf("small window = %d", got)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, c.run)
	}
}
