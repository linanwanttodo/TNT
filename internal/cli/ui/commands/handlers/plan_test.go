// /plan 处理器测试（翻译自 plan.test.ts）。
package handlers

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/plans"
)

const cliPlanTestSessionID = "cli-plan-test"

func TestPlanHandler(t *testing.T) {
	setup := func(t *testing.T) string {
		t.Helper()
		root := t.TempDir()
		plans.SetActiveSessionIDHook(func() string { return cliPlanTestSessionID })
		t.Cleanup(func() { plans.SetActiveSessionIDHook(nil) })
		t.Chdir(root)
		return root
	}

	t.Run("explains where the plan file will be when none exists yet", func(t *testing.T) {
		setup(t)
		result := HandlePlan(nil)
		if !strings.Contains(result.Output, ".tnt/plans/cli-plan-test.md") {
			t.Fatalf("output = %q", result.Output)
		}
		if !strings.Contains(result.Output, "No plan for this session yet") {
			t.Fatalf("output = %q", result.Output)
		}
	})

	t.Run("shows progress, the plan markdown and the current step", func(t *testing.T) {
		root := setup(t)
		if _, err := plans.WritePlanContent("# Plan\n\n- [x] Read the code\n- [ ] Write the fix\n", plans.PlanFileOptions{
			Root:      root,
			SessionID: cliPlanTestSessionID,
		}); err != nil {
			t.Fatal(err)
		}
		result := HandlePlan(nil)
		for _, want := range []string{"1/2 steps done", "- [x] Read the code", "Current step 2: Write the fix"} {
			if !strings.Contains(result.Output, want) {
				t.Fatalf("output = %q, want %q", result.Output, want)
			}
		}
	})

	t.Run("prints the plan path for /plan edit in the terminal", func(t *testing.T) {
		root := setup(t)
		if _, err := plans.WritePlanContent("- [ ] One step\n", plans.PlanFileOptions{
			Root:      root,
			SessionID: cliPlanTestSessionID,
		}); err != nil {
			t.Fatal(err)
		}
		result := HandlePlan([]string{"edit"})
		want := filepath.Join(root, ".tnt", "plans", cliPlanTestSessionID+".md")
		if !strings.Contains(result.Output, want) {
			t.Fatalf("output = %q, want %q", result.Output, want)
		}
	})

	t.Run("rejects an unknown subcommand with the usage", func(t *testing.T) {
		setup(t)
		result := HandlePlan([]string{"bogus"})
		if !strings.Contains(result.Output, "Unknown /plan subcommand: bogus") {
			t.Fatalf("output = %q", result.Output)
		}
		if !strings.Contains(result.Output, "/plan [edit]") {
			t.Fatalf("output = %q", result.Output)
		}
	})
}
