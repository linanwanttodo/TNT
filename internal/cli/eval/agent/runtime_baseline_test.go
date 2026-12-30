// agent 评测运行时基线的单元测试。
// 来源：extensions/cli/eval/agent/runtimeBaseline.test.ts
package agent

import (
	"strings"
	"testing"
)

func baselineOutcome(id string, passed bool, mainRequests int, toolCalls []string) TaskOutcome {
	return TaskOutcome{
		ID:           id,
		Title:        id,
		Passed:       passed,
		DurationMs:   1,
		MainRequests: mainRequests,
		ToolCalls:    toolCalls,
		Failures:     []string{},
		Stdout:       "",
		Stderr:       "",
	}
}

func TestAgentEvalRuntimeBaseline(t *testing.T) {
	t.Run("records the outcome shape of every task", func(t *testing.T) {
		baseline := RuntimeBaselineFromOutcomes([]TaskOutcome{
			baselineOutcome("a", true, 2, []string{"Read"}),
			baselineOutcome("b", true, 2, []string{"Read"}),
		})
		if len(baseline.Tasks) != 2 {
			t.Fatalf("tasks = %d, want 2", len(baseline.Tasks))
		}
		got := baseline.Tasks[0]
		if got.ID != "a" || !got.Passed || got.MainRequests != 2 || strings.Join(got.Tools, ",") != "Read" {
			t.Errorf("task = %+v", got)
		}
	})

	t.Run("matches the recorded baseline file", func(t *testing.T) {
		baseline, err := LoadRuntimeBaseline("")
		if err != nil {
			t.Fatal(err)
		}
		if len(baseline.Tasks) == 0 {
			t.Fatal("baseline has no tasks")
		}
		for _, task := range baseline.Tasks {
			if task.ID == "" {
				t.Error("baseline task with empty id")
			}
		}
	})

	t.Run("records every task in the suite", func(t *testing.T) {
		baseline, err := LoadRuntimeBaseline("")
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, 0, len(baseline.Tasks))
		for _, task := range baseline.Tasks {
			got = append(got, task.ID)
		}
		want := make([]string, 0, len(Tasks))
		for _, task := range Tasks {
			want = append(want, task.ID)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("baseline ids = %v, task ids = %v", got, want)
		}
	})

	t.Run("reports a task that used to pass and fails now", func(t *testing.T) {
		baseline := RuntimeBaseline{Tasks: []RuntimeBaselineTask{
			{ID: "a", Passed: true, MainRequests: 2, Tools: []string{"Read"}},
		}}
		differences := CompareRuntimeBaseline(baseline, []TaskOutcome{
			baselineOutcome("a", false, 2, []string{"Read"}),
		})
		if len(differences) != 1 {
			t.Fatalf("differences = %+v, want 1", differences)
		}
		if differences[0].ID != "a" || differences[0].Kind != "regressed" {
			t.Errorf("difference = %+v", differences[0])
		}
		if !strings.Contains(FormatRuntimeDiff(differences), "regressed") {
			t.Errorf("diff = %q", FormatRuntimeDiff(differences))
		}
	})

	t.Run("reports a task that costs more turns", func(t *testing.T) {
		baseline := RuntimeBaseline{Tasks: []RuntimeBaselineTask{
			{ID: "a", Passed: true, MainRequests: 2, Tools: []string{"Read"}},
		}}
		differences := CompareRuntimeBaseline(baseline, []TaskOutcome{
			baselineOutcome("a", true, 5, []string{"Read"}),
		})
		if len(differences) != 1 {
			t.Fatalf("differences = %+v, want 1", differences)
		}
		if !strings.Contains(differences[0].Detail, "model turns") {
			t.Errorf("detail = %q", differences[0].Detail)
		}
	})

	t.Run("reports a task that drives different tools", func(t *testing.T) {
		baseline := RuntimeBaseline{Tasks: []RuntimeBaselineTask{
			{ID: "a", Passed: true, MainRequests: 2, Tools: []string{"Read"}},
		}}
		differences := CompareRuntimeBaseline(baseline, []TaskOutcome{
			baselineOutcome("a", true, 2, []string{"Read", "Edit"}),
		})
		if len(differences) != 1 {
			t.Fatalf("differences = %+v, want 1", differences)
		}
		if !strings.Contains(differences[0].Detail, "Read, Edit") {
			t.Errorf("detail = %q", differences[0].Detail)
		}
	})

	t.Run("reports a task that appeared or vanished", func(t *testing.T) {
		added := CompareRuntimeBaseline(RuntimeBaseline{Tasks: []RuntimeBaselineTask{}}, []TaskOutcome{
			baselineOutcome("a", true, 2, []string{"Read"}),
		})
		if len(added) == 0 || added[0].ID != "a" || added[0].Kind != "added" {
			t.Errorf("added = %+v", added)
		}
		removed := CompareRuntimeBaseline(RuntimeBaseline{Tasks: []RuntimeBaselineTask{
			{ID: "a", Passed: true, MainRequests: 2, Tools: []string{}},
		}}, []TaskOutcome{})
		if len(removed) == 0 || removed[0].ID != "a" || removed[0].Kind != "removed" {
			t.Errorf("removed = %+v", removed)
		}
	})
}
