// 守卫：让 agent 循环退化的任务会在这里变红，失败文本点出移动的调用或文件。
//
// 来源：extensions/cli/eval/agent/agentEval.test.ts
package agent

import (
	"strings"
	"testing"
)

func TestAgentEvalBaseline(t *testing.T) {
	outcomes := []TaskOutcome{}

	t.Run("has one id per task", func(t *testing.T) {
		seen := map[string]struct{}{}
		for _, task := range Tasks {
			seen[task.ID] = struct{}{}
		}
		if len(seen) != len(Tasks) {
			t.Errorf("duplicate task ids: %d unique of %d", len(seen), len(Tasks))
		}
		if len(Tasks) < 5 {
			t.Errorf("tasks = %d, want >= 5", len(Tasks))
		}
	})

	t.Run("keeps a task for every covered category", func(t *testing.T) {
		grouped := TasksByCategory(nil)
		for _, category := range CoveredCategories {
			if len(grouped[category]) == 0 {
				t.Errorf("category %s has no task", category)
			}
		}
		covered := map[AgentEvalCategory]struct{}{}
		for _, category := range CoveredCategories {
			covered[category] = struct{}{}
		}
		expectedUncovered := []AgentEvalCategory{}
		for _, category := range EvalCategories {
			if _, ok := covered[category]; !ok {
				expectedUncovered = append(expectedUncovered, category)
			}
		}
		gotUncovered := UncoveredCategories(nil)
		if strings.Join(categoryStrings(gotUncovered), ",") != strings.Join(categoryStrings(expectedUncovered), ",") {
			t.Errorf("uncovered = %v, want %v", gotUncovered, expectedUncovered)
		}
	})

	for _, task := range Tasks {
		t.Run(task.ID+": "+task.Title, func(t *testing.T) {
			outcome := RunAgentTask(task)
			outcomes = append(outcomes, outcome)
			if len(outcome.Failures) != 0 {
				t.Errorf("%s failed:\n%s", task.ID, strings.Join(outcome.Failures, "\n"))
			}
		})
	}

	t.Run("costs the same turns and drives the same tools as the recorded baseline", func(t *testing.T) {
		baseline, err := LoadRuntimeBaseline("")
		if err != nil {
			t.Fatal(err)
		}
		differences := CompareRuntimeBaseline(baseline, outcomes)
		if got := FormatRuntimeDiff(differences); got != "the run matches the runtime baseline" {
			t.Errorf("diff = %s", got)
		}
	})

	t.Log(FormatReport(outcomes))
}

func categoryStrings(categories []AgentEvalCategory) []string {
	out := make([]string, 0, len(categories))
	for _, category := range categories {
		out = append(out, string(category))
	}
	return out
}
