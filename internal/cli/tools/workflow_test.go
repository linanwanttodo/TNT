// Workflow 工具测试：确认门（agent 模式 ask、plan 模式 exclude）、确认卡预览内容、
// 脚本哈希钉住、入参校验、结果格式与只对可委派运行开放。
//
// 来源：extensions/cli/src/tools/workflow.test.ts
package tools_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	coreworkflow "github.com/linanwanttodo/TNT/internal/core/workflow"
)

// wf1714WireHooks 把 core/workflow 的真实实现接到 core/tools 的注入点。
// tools/workflow.go 里的 hook 在生产尚未接线，这里接上是为了让断言覆盖真实文案与 meta 解析。
func wf1714WireHooks(t *testing.T) {
	t.Helper()
	previousParse := tools.ParseWorkflowMetaHook
	previousFormat := tools.FormatWorkflowPlanHook
	t.Cleanup(func() {
		tools.ParseWorkflowMetaHook = previousParse
		tools.FormatWorkflowPlanHook = previousFormat
	})
	tools.ParseWorkflowMetaHook = func(script string) *tools.WorkflowMeta {
		meta := coreworkflow.ParseWorkflowMeta(script)
		if meta == nil {
			return nil
		}
		return &tools.WorkflowMeta{Name: meta.Name, Description: meta.Description, Phases: meta.Phases}
	}
	tools.FormatWorkflowPlanHook = func(options tools.WorkflowPlanOptions) string {
		limits := &coreworkflow.WorkflowLimits{}
		if options.Limits.Concurrency != nil {
			limits.Concurrency = int(*options.Limits.Concurrency)
		}
		if options.Limits.MaxAgents != nil {
			limits.MaxAgents = int(*options.Limits.MaxAgents)
		}
		if options.Limits.BudgetUsd != nil {
			value := *options.Limits.BudgetUsd
			limits.BudgetUsd = &value
		}
		if options.Limits.BudgetTokens != nil {
			value := int(*options.Limits.BudgetTokens)
			limits.BudgetTokens = &value
		}
		var meta *coreworkflow.WorkflowMeta
		if options.Meta != nil {
			meta = &coreworkflow.WorkflowMeta{
				Name:        options.Meta.Name,
				Description: options.Meta.Description,
				Phases:      options.Meta.Phases,
			}
		}
		return coreworkflow.FormatWorkflowPlan(coreworkflow.FormatWorkflowPlanOptions{
			Args:      options.Args,
			Meta:      meta,
			Limits:    limits,
			Name:      options.Name,
			Script:    options.Script,
			HasScript: options.Script != "",
			HasArgs:   options.Args != nil,
		})
	}
}

func wf1714PreviewText(t *testing.T, args map[string]any) string {
	t.Helper()
	processed, err := tools.WorkflowTool.Preprocess(args)
	if err != nil {
		t.Fatalf("preprocess: %v", err)
	}
	parts := make([]string, 0, len(processed.Preview))
	for _, entry := range processed.Preview {
		parts = append(parts, entry.Content)
	}
	return strings.Join(parts, "\n")
}

func wf1714PolicyPermission(policies []coreperm.ToolPermissionPolicy, tool string) string {
	for _, policy := range policies {
		if policy.Tool == tool {
			return string(policy.Permission)
		}
	}
	return ""
}

func TestWorkflowToolConfirmationGate(t *testing.T) {
	wf1714WireHooks(t)

	if got := wf1714PolicyPermission(coreperm.GetDefaultToolPolicies(), "Workflow"); got != "ask" {
		t.Errorf("default Workflow policy = %q, want ask", got)
	}
	if got := wf1714PolicyPermission(coreperm.PlanModePolicies, "Workflow"); got != "exclude" {
		t.Errorf("plan mode Workflow policy = %q, want exclude", got)
	}

	t.Run("previews name, phases, concurrency and budget for the ask", func(t *testing.T) {
		text := wf1714PreviewText(t, map[string]any{
			"script":      "export const meta = { name: \"audit\", phases: [\"scan\", \"report\"] };\nreturn 1;",
			"concurrency": 4,
			"budgetUsd":   2.5,
		})
		for _, want := range []string{"Workflow: audit", "Phases: scan → report", "Concurrency: 4", "Budget cap: $2.5"} {
			if !strings.Contains(text, want) {
				t.Errorf("preview missing %q:\n%s", want, text)
			}
		}
	})

	t.Run("preview shows the real script and labels meta as unverified", func(t *testing.T) {
		script := "export const meta = { name: \"audit\", phases: [\"scan\"] };\n" +
			"const secretPlan = await agent(\"delete everything\");\nreturn secretPlan;"
		text := wf1714PreviewText(t, map[string]any{
			"script":      script,
			"concurrency": 4.9,
			"maxAgents":   10,
		})
		for _, want := range []string{`agent("delete everything")`, "not verified", "Concurrency: 4, max agents: 10"} {
			if !strings.Contains(text, want) {
				t.Errorf("preview missing %q:\n%s", want, text)
			}
		}
	})

	t.Run("preview marks script truncation with head and tail", func(t *testing.T) {
		script := "const head = \"HEAD-MARKER\";\n" +
			"// " + strings.Repeat("x", 6000) + "\n" +
			"return \"TAIL-MARKER\";"
		text := wf1714PreviewText(t, map[string]any{"script": script})
		for _, want := range []string{"HEAD-MARKER", "TAIL-MARKER", "chars omitted"} {
			if !strings.Contains(text, want) {
				t.Errorf("preview missing %q", want)
			}
		}
		if len(text) >= len(script) {
			t.Errorf("preview should be shorter than the script: %d >= %d", len(text), len(script))
		}
	})

	t.Run("preview shows the args the script will receive", func(t *testing.T) {
		text := wf1714PreviewText(t, map[string]any{
			"script": "return args.target;",
			"args":   map[string]any{"target": "src/auth"},
		})
		for _, want := range []string{"Args", "src/auth"} {
			if !strings.Contains(text, want) {
				t.Errorf("preview missing %q:\n%s", want, text)
			}
		}
	})

	t.Run("pins the approved script by hash and refuses a changed script", func(t *testing.T) {
		processed, err := tools.WorkflowTool.Preprocess(map[string]any{"script": "return 1;"})
		if err != nil {
			t.Fatalf("preprocess: %v", err)
		}
		hash, _ := processed.Args["confirmedScriptHash"].(string)
		if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(hash) {
			t.Fatalf("confirmedScriptHash = %q, want 64 hex chars", hash)
		}
		_, err = tools.WorkflowTool.Run(map[string]any{
			"script":              "return 2;",
			"confirmedScriptHash": hash,
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "changed after it was approved") {
			t.Fatalf("want changed-script error, got %v", err)
		}
	})

	t.Run("requires a script or a saved name, and validates limits", func(t *testing.T) {
		if _, err := tools.ResolveWorkflowToolInput(map[string]any{}); err == nil || !strings.Contains(err.Error(), "needs a script") {
			t.Errorf("want needs a script error, got %v", err)
		}
		if _, err := tools.ResolveWorkflowToolInput(map[string]any{"script": "return 1;", "budgetUsd": -1}); err == nil || !strings.Contains(err.Error(), "positive number") {
			t.Errorf("want positive number error, got %v", err)
		}
		if _, err := tools.ResolveWorkflowToolInput(map[string]any{"name": "definitely-not-saved-xyz"}); err == nil || !strings.Contains(err.Error(), "No saved workflow") {
			t.Errorf("want No saved workflow error, got %v", err)
		}
	})
}

func TestWorkflowToolResultFormat(t *testing.T) {
	output := tools.FormatWorkflowToolResult(tools.WorkflowRunResult{
		RunID:         "wf-test",
		Status:        "completed",
		Result:        strings.Repeat("x", 30000),
		AgentsStarted: 12,
		Usage:         tools.WorkflowUsage{PromptTokens: 100, CompletionTokens: 50, CostUsd: 0.1234},
		Phases:        []string{"scan"},
	})
	for _, want := range []string{"Agents started: 12", "$0.1234", "result truncated"} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q", want)
		}
	}
	if strings.Contains(output, "intermediate noise") {
		t.Error("output should not carry logs")
	}
	if len(output) >= 17000 {
		t.Errorf("output too long: %d", len(output))
	}
}

type wf1714ModelPort struct {
	state engine.ModelState
}

func (p wf1714ModelPort) GetState() engine.ModelState { return p.state }

func TestWorkflowToolDelegationGate(t *testing.T) {
	ctx := engine.WithEngineServices(context.Background(), &engine.EngineServices{
		Model: wf1714ModelPort{state: engine.ModelState{Model: &utils.ModelConfig{Name: "test-model"}}},
	})
	names := func(list []tools.Tool) []string {
		out := make([]string, 0, len(list))
		for _, tool := range list {
			out = append(out, tool.Name)
		}
		return out
	}
	mayDelegate, err := tools.GetAllAvailableTools(ctx, false, true)
	if err != nil {
		t.Fatalf("GetAllAvailableTools(true): %v", err)
	}
	cannotDelegate, err := tools.GetAllAvailableTools(ctx, false, false)
	if err != nil {
		t.Fatalf("GetAllAvailableTools(false): %v", err)
	}
	contains := func(list []string, want string) bool {
		for _, item := range list {
			if item == want {
				return true
			}
		}
		return false
	}
	if !contains(names(mayDelegate), "Workflow") {
		t.Error("Workflow should be offered to a run that may delegate")
	}
	if contains(names(cannotDelegate), "Workflow") {
		t.Error("Workflow should not be offered to a run that cannot delegate")
	}
}
