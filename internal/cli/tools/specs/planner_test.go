// 批次规划：无键并发成步、读上限拆波、占槽单独成步、子代理文件作用域成键。
// 来源：extensions/cli/src/tools/specs/planner.test.ts
package specs_test

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools/specs"
)

type plannedCall struct {
	ID   string
	Name string
	Args map[string]any
}

func planCalls(calls []plannedCall) specs.ExecutionPlan[plannedCall] {
	return specs.PlanToolCalls(calls,
		func(c plannedCall) string { return c.Name },
		func(c plannedCall) map[string]any { return c.Args },
	)
}

func makeCall(name string, args map[string]any) plannedCall {
	if args == nil {
		args = map[string]any{}
	}
	return plannedCall{ID: name, Name: name, Args: args}
}

func TestPlanToolCalls(t *testing.T) {
	t.Run("groups unserialized calls into one concurrent step", func(t *testing.T) {
		plan := planCalls([]plannedCall{makeCall("Read", map[string]any{"path": "a"}), makeCall("Search", nil)})
		if len(plan.Steps) != 1 || plan.Steps[0].Barrier || len(plan.Steps[0].Calls) != 2 {
			t.Fatalf("unexpected plan: %+v", plan)
		}
	})

	t.Run("reports the step size as the parallel count", func(t *testing.T) {
		plan := planCalls([]plannedCall{makeCall("Read", map[string]any{"path": "a"}), makeCall("Read", map[string]any{"path": "b"})})
		got := []int{plan.Steps[0].Calls[0].ParallelCount, plan.Steps[0].Calls[1].ParallelCount}
		if !reflect.DeepEqual(got, []int{2, 2}) {
			t.Fatalf("parallel counts = %v", got)
		}
	})

	t.Run("reports a parallel count of one for a serialized call", func(t *testing.T) {
		plan := planCalls([]plannedCall{makeCall("Write", map[string]any{"path": "a.ts"})})
		if plan.Steps[0].Calls[0].ParallelCount != 1 {
			t.Fatalf("parallel count = %d", plan.Steps[0].Calls[0].ParallelCount)
		}
	})

	t.Run("splits reads into waves at the read cap", func(t *testing.T) {
		calls := make([]plannedCall, 10)
		for i := range calls {
			calls[i] = makeCall("Read", map[string]any{"path": "f" + itoa(i) + ".ts"})
		}
		plan := planCalls(calls)
		if len(plan.Steps) != 2 || len(plan.Steps[0].Calls) != 8 || len(plan.Steps[1].Calls) != 2 {
			t.Fatalf("unexpected plan steps: %d", len(plan.Steps))
		}
	})

	t.Run("keeps original order in the flat view", func(t *testing.T) {
		plan := planCalls([]plannedCall{
			makeCall("Write", map[string]any{"path": "a.ts"}),
			makeCall("Read", map[string]any{"path": "b.ts"}),
			makeCall("Edit", map[string]any{"path": "a.ts"}),
		})
		got := []int{plan.All[0].Index, plan.All[1].Index, plan.All[2].Index}
		if !reflect.DeepEqual(got, []int{0, 1, 2}) {
			t.Fatalf("indexes = %v", got)
		}
	})

	t.Run("marks a step holding a slot as a barrier", func(t *testing.T) {
		plan := planCalls([]plannedCall{makeCall("Subagent", nil)})
		if !plan.Steps[0].Barrier {
			t.Fatal("Subagent step should be a barrier")
		}
	})

	t.Run("gives two edits to the same path the same shard key", func(t *testing.T) {
		plan := planCalls([]plannedCall{
			makeCall("Write", map[string]any{"path": "src/a.ts"}),
			makeCall("Edit", map[string]any{"path": "./src/a.ts"}),
		})
		if len(plan.Steps) != 2 {
			t.Fatalf("steps = %d, want 2", len(plan.Steps))
		}
		if !reflect.DeepEqual(plan.Steps[0].Calls[0].Keys, plan.Steps[1].Calls[0].Keys) {
			t.Fatalf("keys differ: %v vs %v", plan.Steps[0].Calls[0].Keys, plan.Steps[1].Calls[0].Keys)
		}
	})

	t.Run("handles an empty batch", func(t *testing.T) {
		plan := planCalls(nil)
		if len(plan.Steps) != 0 {
			t.Fatalf("steps = %d, want 0", len(plan.Steps))
		}
	})
}

func TestTeamMemberScopesInBatch(t *testing.T) {
	member := func(name string, files []string) plannedCall {
		values := make([]any, len(files))
		for i, file := range files {
			values[i] = file
		}
		return plannedCall{Name: "Subagent", Args: map[string]any{"subagent_name": name, "files": values}}
	}

	t.Run("gives non-overlapping members different keys, so the gate can overlap them", func(t *testing.T) {
		plan := planCalls([]plannedCall{
			member("implementer", []string{"src/a.ts"}),
			member("tester", []string{"src/b.ts"}),
		})
		if !reflect.DeepEqual(plan.All[0].Keys, []string{"src/a.ts"}) || !reflect.DeepEqual(plan.All[1].Keys, []string{"src/b.ts"}) {
			t.Fatalf("keys = %v, %v", plan.All[0].Keys, plan.All[1].Keys)
		}
	})

	t.Run("gives overlapping members the same key, so the gate serializes them", func(t *testing.T) {
		plan := planCalls([]plannedCall{
			member("implementer", []string{"./src/a.ts"}),
			member("tester", []string{"src/a.ts"}),
		})
		if !reflect.DeepEqual(plan.All[0].Keys, plan.All[1].Keys) {
			t.Fatalf("keys differ: %v vs %v", plan.All[0].Keys, plan.All[1].Keys)
		}
	})

	t.Run("keeps a member with no declared files exclusive", func(t *testing.T) {
		plan := planCalls([]plannedCall{member("implementer", nil)})
		if len(plan.Steps) != 1 || !plan.Steps[0].Barrier {
			t.Fatalf("unexpected plan: %+v", plan)
		}
		if !reflect.DeepEqual(plan.All[0].Keys, []string{specs.GlobalSlot}) {
			t.Fatalf("keys = %v", plan.All[0].Keys)
		}
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}
