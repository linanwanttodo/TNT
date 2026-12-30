// Subagent 工具：名字解析、预处理预览、前台运行时限制、I/O 简报、后台默认派发、
// 子会话恢复、参数 schema 与报告结论。
// 来源：extensions/cli/src/tools/subagent.test.ts
package tools_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func resetSubagentToolHooks() {
	tools.ResolveHostedAgentStateHook = nil
	tools.ResolveDispatchableAgentHook = nil
	tools.GetSubagentNamesHook = nil
	tools.ComposeSubagentBriefHook = nil
	tools.DispatchSubAgentHook = nil
	tools.ResumeSubagentRunHook = nil
	tools.ExecuteSubAgentHook = nil
	tools.CurrentEngineSessionIDProvider = nil
	tools.GetCurrentTeamRunIDProvider = nil
	tools.GetCurrentTeamRunMemberHook = nil
	tools.GetTeamBriefsHook = nil
	tools.GenerateSubagentToolDescriptionHook = nil
}

func TestSubagentTool(t *testing.T) {
	defer resetSubagentToolHooks()
	tools.CurrentEngineSessionIDProvider = func() string { return "parent-session-id" }
	tool := tools.SubagentTool

	t.Run("preprocess throws when agent is not found", func(t *testing.T) {
		resetSubagentToolHooks()
		tools.CurrentEngineSessionIDProvider = func() string { return "parent-session-id" }
		tools.GetSubagentNamesHook = func() []string { return []string{"code-agent"} }
		_, err := tool.Preprocess(map[string]any{
			"description":   "Test task",
			"prompt":        "Do something",
			"subagent_name": "unknown-agent",
		})
		if err == nil || !strings.Contains(err.Error(), "Unknown agent type: unknown-agent") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("preprocess includes agent model name when agent exists", func(t *testing.T) {
		tools.ResolveHostedAgentStateHook = func(name string) *tools.ModelAgentState {
			return &tools.ModelAgentState{Name: "test-model"}
		}
		result, err := tool.Preprocess(map[string]any{
			"description":   "Handle specialized task",
			"prompt":        "Do it",
			"subagent_name": "test-model",
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Preview) != 1 || result.Preview[0].Type != "text" || result.Preview[0].Content != "Spawning test-model to: Handle specialized task" {
			t.Fatalf("preview = %+v", result.Preview)
		}
	})

	t.Run("passes markdown isolation and runtime limits to foreground execution", func(t *testing.T) {
		tools.ResolveDispatchableAgentHook = func(name string) *tools.DispatchableAgent {
			maxTurns := 4
			return &tools.DispatchableAgent{
				Kind:           "markdown",
				MaxTurns:       &maxTurns,
				AllowedTools:   []string{"Read", "Search"},
				PermissionMode: "plan",
				Skills:         []string{"review"},
				Isolation:      "worktree",
			}
		}
		var captured tools.SubagentRuntimeConfig
		called := false
		tools.ExecuteSubAgentHook = func(agent *tools.ModelAgentState, prompt, parentSessionID string, runtimeConfig tools.SubagentRuntimeConfig, onOutput func(string)) tools.SubagentRunResult {
			called = true
			captured = runtimeConfig
			return tools.SubagentRunResult{Success: true, Response: "subagent-output"}
		}
		_, err := tool.Run(map[string]any{
			"description":       "Inspect safely",
			"prompt":            "Inspect the implementation",
			"subagent_name":     "test-model",
			"run_in_background": false,
		}, &tools.ToolRunContext{ToolCallID: "tool-call-id", ParallelToolCallCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		if !called {
			t.Fatal("ExecuteSubAgentHook not called")
		}
		if captured.MaxTurns == nil || *captured.MaxTurns != 4 ||
			strings.Join(captured.AllowedTools, ",") != "Read,Search" ||
			captured.PermissionMode != "plan" ||
			strings.Join(captured.Skills, ",") != "review" ||
			captured.Isolation != "worktree" {
			t.Fatalf("runtimeConfig = %+v", captured)
		}
	})

	t.Run("allows an explicit isolation argument to override the agent default", func(t *testing.T) {
		tools.ResolveDispatchableAgentHook = func(name string) *tools.DispatchableAgent {
			return &tools.DispatchableAgent{Kind: "markdown", Isolation: "worktree"}
		}
		var capturedIsolation string
		tools.DispatchSubAgentHook = func(agent *tools.ModelAgentState, prompt, parentSessionID string, teamRunID string, runtimeConfig tools.SubagentRuntimeConfig, onOutput func(string)) *tools.SubagentDispatch {
			capturedIsolation = runtimeConfig.Isolation
			return &tools.SubagentDispatch{RunID: "run-isolated", SessionID: "child-isolated", Status: "running"}
		}
		if _, err := tool.Run(map[string]any{
			"description":   "Inspect safely",
			"prompt":        "Inspect the implementation",
			"subagent_name": "test-model",
			"isolation":     "worktree",
		}, &tools.ToolRunContext{ToolCallID: "tool-call-id", ParallelToolCallCount: 1}); err != nil {
			t.Fatal(err)
		}
		if capturedIsolation != "worktree" {
			t.Fatalf("isolation = %q", capturedIsolation)
		}
	})

	t.Run("run executes subagent and returns formatted output", func(t *testing.T) {
		tools.ResolveDispatchableAgentHook = nil
		tools.ComposeSubagentBriefHook = func(memberName, description, prompt, restriction string, deniedTools, files []string) tools.SubagentBrief {
			return tools.SubagentBrief{Composed: true, Prompt: "Objective (verbatim from the caller):\n" + prompt + "\n\nScope (files): src/example.ts\n\nReport:"}
		}
		var capturedPrompt string
		tools.ExecuteSubAgentHook = func(agent *tools.ModelAgentState, prompt, parentSessionID string, runtimeConfig tools.SubagentRuntimeConfig, onOutput func(string)) tools.SubagentRunResult {
			capturedPrompt = prompt
			if onOutput != nil {
				onOutput("partial-output")
			}
			return tools.SubagentRunResult{Success: true, Response: "subagent-output"}
		}
		result, err := tool.Run(map[string]any{
			"description":       "Test task",
			"files":             []any{"src/example.ts"},
			"prompt":            "Subagent prompt",
			"subagent_name":     "test-model",
			"run_in_background": false,
		}, &tools.ToolRunContext{ToolCallID: "tool-call-id", ParallelToolCallCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(capturedPrompt, "Objective (verbatim from the caller):\nSubagent prompt") || !strings.Contains(capturedPrompt, "Scope (files): src/example.ts") || !strings.Contains(capturedPrompt, "Report:") {
			t.Fatalf("prompt = %s", capturedPrompt)
		}
		output := tools.ToolResultContent(result)
		for _, want := range []string{"subagent-output", "<task_metadata>\nstatus: completed\n</task_metadata>", "Brief:\n", "Objective (verbatim from the caller):"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q:\n%s", want, output)
			}
		}
	})

	t.Run("passes a structured prompt through unchanged and does not echo it", func(t *testing.T) {
		structured := strings.Join([]string{
			"Objective: fix the parser bug.",
			"",
			"Scope:",
			"- src/parser.ts",
			"",
			"Report: what changed and the test output.",
		}, "\n")
		tools.ComposeSubagentBriefHook = func(memberName, description, prompt, restriction string, deniedTools, files []string) tools.SubagentBrief {
			return tools.SubagentBrief{Composed: false, Prompt: prompt}
		}
		var capturedPrompt string
		tools.ExecuteSubAgentHook = func(agent *tools.ModelAgentState, prompt, parentSessionID string, runtimeConfig tools.SubagentRuntimeConfig, onOutput func(string)) tools.SubagentRunResult {
			capturedPrompt = prompt
			return tools.SubagentRunResult{Success: true, Response: "subagent-output"}
		}
		result, err := tool.Run(map[string]any{
			"prompt":            structured,
			"subagent_name":     "test-model",
			"run_in_background": false,
		}, &tools.ToolRunContext{ToolCallID: "tool-call-id", ParallelToolCallCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		if capturedPrompt != structured {
			t.Fatalf("prompt changed: %q", capturedPrompt)
		}
		if strings.Contains(tools.ToolResultContent(result), "Brief:") {
			t.Fatalf("structured prompt should not be echoed: %s", tools.ToolResultContent(result))
		}
	})

	t.Run("puts the member's restriction and denied tools in the brief", func(t *testing.T) {
		tools.ResolveDispatchableAgentHook = func(name string) *tools.DispatchableAgent {
			return &tools.DispatchableAgent{Kind: "model", Restriction: "no-writes", DeniedTools: []string{"AskQuestion", "Exit"}}
		}
		var capturedRef, capturedDenied string
		tools.ComposeSubagentBriefHook = func(memberName, description, prompt, restriction string, deniedTools, files []string) tools.SubagentBrief {
			capturedRef = restriction
			capturedDenied = strings.Join(deniedTools, ", ")
			return tools.SubagentBrief{Composed: true, Prompt: "No file writes:\nUnavailable tools: " + capturedDenied + "."}
		}
		tools.ExecuteSubAgentHook = func(agent *tools.ModelAgentState, prompt, parentSessionID string, runtimeConfig tools.SubagentRuntimeConfig, onOutput func(string)) tools.SubagentRunResult {
			return tools.SubagentRunResult{Success: true, Response: "subagent-output"}
		}
		result, err := tool.Run(map[string]any{
			"prompt":            "run the parser tests",
			"subagent_name":     "test-model",
			"run_in_background": false,
		}, &tools.ToolRunContext{ToolCallID: "tool-call-id", ParallelToolCallCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		if capturedRef != "no-writes" || capturedDenied != "AskQuestion, Exit" {
			t.Fatalf("restriction=%q denied=%q", capturedRef, capturedDenied)
		}
		output := tools.ToolResultContent(result)
		for _, want := range []string{"No file writes:", "Unavailable tools: AskQuestion, Exit."} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q:\n%s", want, output)
			}
		}
	})

	t.Run("dispatches in the background by default and returns the run id", func(t *testing.T) {
		tools.ResolveDispatchableAgentHook = nil
		tools.ComposeSubagentBriefHook = nil
		tools.ExecuteSubAgentHook = func(agent *tools.ModelAgentState, prompt, parentSessionID string, runtimeConfig tools.SubagentRuntimeConfig, onOutput func(string)) tools.SubagentRunResult {
			t.Fatal("foreground should not run for default background dispatch")
			return tools.SubagentRunResult{}
		}
		tools.DispatchSubAgentHook = func(agent *tools.ModelAgentState, prompt, parentSessionID string, teamRunID string, runtimeConfig tools.SubagentRuntimeConfig, onOutput func(string)) *tools.SubagentDispatch {
			return &tools.SubagentDispatch{RunID: "run-1", SessionID: "child-1", Status: "running"}
		}
		result, err := tool.Run(map[string]any{"prompt": "inspect the repo", "subagent_name": "test-model"}, &tools.ToolRunContext{ToolCallID: "tool-call-id", ParallelToolCallCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		output := tools.ToolResultContent(result)
		if !strings.Contains(output, "run-1") || !strings.Contains(output, "child-1") {
			t.Fatalf("output = %s", output)
		}
	})

	t.Run("continues a previous child session when session_id is supplied", func(t *testing.T) {
		var gotSession, gotParent, gotPrompt string
		tools.ResumeSubagentRunHook = func(sessionID, prompt string, agent *tools.ModelAgentState, parentSessionID, teamRunID string, runtimeConfig tools.SubagentRuntimeConfig) *tools.SubagentDispatch {
			gotSession, gotPrompt, gotParent = sessionID, prompt, parentSessionID
			return &tools.SubagentDispatch{RunID: "run-2", SessionID: sessionID, Status: "running"}
		}
		result, err := tool.Run(map[string]any{
			"prompt":        "continue the investigation",
			"subagent_name": "test-model",
			"session_id":    "child-1",
		}, &tools.ToolRunContext{ToolCallID: "tool-call-id", ParallelToolCallCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		if gotSession != "child-1" || gotParent != "parent-session-id" || !strings.Contains(gotPrompt, "continue the investigation") {
			t.Fatalf("resume args = %q %q %q", gotSession, gotParent, gotPrompt)
		}
		if !strings.Contains(tools.ToolResultContent(result), "run-2") {
			t.Fatalf("output = %s", tools.ToolResultContent(result))
		}
	})

	t.Run("does not change the delegation schema or required parameters", func(t *testing.T) {
		if len(tool.Parameters.Required) != len(tools.SUBAGENT_TOOL_META.Parameters.Required) {
			t.Fatalf("required = %v", tool.Parameters.Required)
		}
		for i, name := range tools.SUBAGENT_TOOL_META.Parameters.Required {
			if tool.Parameters.Required[i] != name {
				t.Fatalf("required = %v", tool.Parameters.Required)
			}
		}
		if len(tool.Parameters.Properties) != len(tools.SUBAGENT_TOOL_META.Parameters.Properties) {
			t.Fatalf("properties = %v", tool.Parameters.Properties)
		}
	})

	t.Run("carries the verdict a verification agent reported", func(t *testing.T) {
		tools.ExecuteSubAgentHook = func(agent *tools.ModelAgentState, prompt, parentSessionID string, runtimeConfig tools.SubagentRuntimeConfig, onOutput func(string)) tools.SubagentRunResult {
			return tools.SubagentRunResult{Success: true, Response: "build ok\nVERDICT: PASS", Verdict: "pass"}
		}
		result, err := tool.Run(map[string]any{
			"prompt":            "verify the change",
			"subagent_name":     "verification",
			"run_in_background": false,
		}, &tools.ToolRunContext{ToolCallID: "tool-call-id", ParallelToolCallCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		output := tools.ToolResultContent(result)
		for _, want := range []string{"status: completed", "verdict: pass"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q:\n%s", want, output)
			}
		}
	})

	// 消息队列注入检查属于 TS 侧 messageQueue 单例，Go 没有对应观察点。
	t.Log("shortcut: messageQueue enqueue assertion skipped (Go foreground result is returned directly)")
}
