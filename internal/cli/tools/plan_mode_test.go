// 文件用途：计划模式工具测试：工具面对模型可见、进入/离开计划模式与计划文件写入/勾选进度、
// 工具说明里的边界提示。
//
// 来源：extensions/cli/src/tools/planMode.test.ts
package tools_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/plans"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

const t247PlanSessionID = "plan-mode-test"

func t247PlanServices() *engine.EngineServices {
	return &engine.EngineServices{
		Model: t247ModelPort{state: engine.ModelState{Model: t247ModelConfigPtr("test-model")}},
		MCP:   t247McpPort{},
	}
}

func TestT247PlanModeTools(t *testing.T) {
	setup := func(t *testing.T) string {
		t.Helper()
		root := t.TempDir()
		t.Chdir(root)
		plans.SetActiveSessionIDHook(func() string { return t247PlanSessionID })
		t.Cleanup(func() {
			session.SetSessionPromptProfile("")
			plans.SetActiveSessionIDHook(nil)
		})
		return root
	}

	type planOutcome struct {
		text string
		err  error
	}
	inPlanWorkspace := func(ctx context.Context, task func(context.Context) (string, error)) (string, error) {
		outcome := session.RunWithHostedSession(ctx, session.HostedSession{SessionID: t247PlanSessionID}, func(hosted context.Context) planOutcome {
			text, err := task(hosted)
			return planOutcome{text: text, err: err}
		})
		return outcome.text, outcome.err
	}

	t.Run("is offered to the model, since a tool nobody can call changes nothing", func(t *testing.T) {
		services := t247PlanServices()
		names := engine.RunWithEngineServicesResult(context.Background(), services, func(ctx context.Context) []string {
			list, err := tools.GetAllAvailableTools(ctx, false, false)
			if err != nil {
				t.Fatalf("GetAllAvailableTools: %v", err)
			}
			out := []string{}
			for _, tool := range list {
				out = append(out, tool.Name)
			}
			return out
		})
		for _, want := range []string{"EnterPlanMode", "ExitPlanMode", "UpdatePlan"} {
			found := false
			for _, name := range names {
				if name == want {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing %s in %v", want, names)
			}
		}
	})

	t.Run("enters plan mode when the agent asks for it", func(t *testing.T) {
		root := setup(t)
		message, err := inPlanWorkspace(context.Background(), func(ctx context.Context) (string, error) {
			result, runErr := tools.EnterPlanModeTool.Run(map[string]any{}, &tools.ToolRunContext{Signal: ctx})
			if runErr != nil {
				return "", runErr
			}
			return tools.ToolResultContent(result), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if session.GetSessionPromptProfile() != "plan" {
			t.Fatalf("prompt profile = %q, want plan", session.GetSessionPromptProfile())
		}
		for _, want := range []string{"ExitPlanMode", "Code cannot be modified", ".tnt/plans/plan-mode-test.md"} {
			if !strings.Contains(message, want) {
				t.Fatalf("message %q missing %q", message, want)
			}
		}
		if _, statErr := os.Stat(plans.ResolvePlanFile(plans.PlanFileOptions{Root: root, SessionID: t247PlanSessionID}).Path); statErr != nil {
			t.Fatalf("plan file should exist: %v", statErr)
		}
	})

	t.Run("leaves plan mode and clears the profile on the way out", func(t *testing.T) {
		root := setup(t)
		message, err := inPlanWorkspace(context.Background(), func(ctx context.Context) (string, error) {
			runCtx := &tools.ToolRunContext{Signal: ctx}
			if _, runErr := tools.EnterPlanModeTool.Run(map[string]any{}, runCtx); runErr != nil {
				return "", runErr
			}
			if _, runErr := tools.UpdatePlanTool.Run(map[string]any{
				"action":  "write",
				"content": "# Plan\n\n- [ ] First\n- [ ] Second\n",
			}, runCtx); runErr != nil {
				return "", runErr
			}
			result, runErr := tools.ExitPlanModeTool.Run(map[string]any{}, runCtx)
			if runErr != nil {
				return "", runErr
			}
			return tools.ToolResultContent(result), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if session.GetSessionPromptProfile() != "" {
			t.Fatalf("prompt profile = %q, want empty", session.GetSessionPromptProfile())
		}
		if !strings.Contains(message, "changes are allowed again") || !strings.Contains(message, "0/2 steps done") {
			t.Fatalf("message = %q", message)
		}
		if _, statErr := os.Stat(plans.ResolvePlanFile(plans.PlanFileOptions{Root: root, SessionID: t247PlanSessionID}).Path); statErr != nil {
			t.Fatalf("plan file should remain: %v", statErr)
		}
	})

	t.Run("writes the plan file and advances its checkbox progress", func(t *testing.T) {
		setup(t)
		saved, err := inPlanWorkspace(context.Background(), func(ctx context.Context) (string, error) {
			result, runErr := tools.UpdatePlanTool.Run(map[string]any{
				"action":  "write",
				"content": "# Plan\n\n- [ ] First step\n- [ ] Second step\n",
			}, &tools.ToolRunContext{Signal: ctx})
			if runErr != nil {
				return "", runErr
			}
			return tools.ToolResultContent(result), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(saved, "Progress: 0/2 steps done.") || !strings.Contains(saved, "Current step #1: First step") {
			t.Fatalf("saved = %q", saved)
		}
		checked, err := inPlanWorkspace(context.Background(), func(ctx context.Context) (string, error) {
			result, runErr := tools.UpdatePlanTool.Run(map[string]any{"action": "check", "step": float64(1)}, &tools.ToolRunContext{Signal: ctx})
			if runErr != nil {
				return "", runErr
			}
			return tools.ToolResultContent(result), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(checked, "Progress: 1/2 steps done.") || !strings.Contains(checked, "Current step #2: Second step") {
			t.Fatalf("checked = %q", checked)
		}
		planFile := plans.ResolvePlanFile(plans.PlanFileOptions{}).Path
		content, readErr := os.ReadFile(planFile)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if !strings.Contains(string(content), "- [x] First step") {
			t.Fatalf("plan file = %q", content)
		}
	})

	t.Run("says when to enter, and when the request is already clear", func(t *testing.T) {
		description := tools.EnterPlanModeTool.Description
		for _, want := range []string{"more than two or three files", "More than one approach would work", "a typo", "Write the plan to a documentation file"} {
			if !strings.Contains(description, want) {
				t.Fatalf("description missing %q", want)
			}
		}
	})

	t.Run("says what the exit tool is not for", func(t *testing.T) {
		description := tools.ExitPlanModeTool.Description
		for _, want := range []string{"does not carry the plan as an argument", "nothing to plan"} {
			if !strings.Contains(description, want) {
				t.Fatalf("description missing %q", want)
			}
		}
	})
}
