// 子代理控制工具：列出/停止子运行、向父级求输入、恢复子会话与团队简报的归属校验。
// 来源：extensions/cli/src/tools/subagentControls.test.ts
package tools_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func resetSubagentHooks() {
	tools.ListSubagentRunsHook = nil
	tools.StopSubagentRunHook = nil
	tools.CurrentDispatchScopeHook = nil
	tools.RequestParentInputHook = nil
	tools.ReadSubagentTranscriptHook = nil
	tools.LoadSessionByIDHook = nil
	tools.CanControlSubagentSessionHook = nil
	tools.ShareTeamBriefHook = nil
	tools.ResolveHostedAgentStateHook = nil
	tools.ResumeSubagentRunHook = nil
	tools.CurrentEngineSessionIDProvider = nil
}

func runControl(t *testing.T, tool *tools.Tool, args map[string]any) string {
	t.Helper()
	result, err := tool.Run(args, nil)
	if err != nil {
		t.Fatal(err)
	}
	return tools.ToolResultContent(result)
}

func TestSubagentControlTools(t *testing.T) {
	defer resetSubagentHooks()
	tools.CurrentEngineSessionIDProvider = func() string { return "parent-1" }

	t.Run("lists live runs for the current parent", func(t *testing.T) {
		tools.ListSubagentRunsHook = func(parent string) []tools.SubagentRun {
			if parent == "parent-1" {
				return []tools.SubagentRun{{RunID: "run-1", SessionID: "child-1", ParentSessionID: "parent-1", AgentType: "explore", Status: "running"}}
			}
			return nil
		}
		output := runControl(t, tools.TaskOutputTool, map[string]any{})
		for _, want := range []string{"run-1", "child-1", "running"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q:\n%s", want, output)
			}
		}
	})

	t.Run("stops only the selected child run", func(t *testing.T) {
		var capturedRun, capturedParent string
		tools.StopSubagentRunHook = func(runID, parent string) bool {
			capturedRun, capturedParent = runID, parent
			return true
		}
		output := runControl(t, tools.TaskStopTool, map[string]any{"run_id": "run-1"})
		if capturedRun != "run-1" || capturedParent != "parent-1" {
			t.Fatalf("called with %q %q", capturedRun, capturedParent)
		}
		if !strings.Contains(output, "Stopped") {
			t.Fatalf("output = %s", output)
		}
	})

	t.Run("lets a child pause itself with a parent question", func(t *testing.T) {
		runtimeRun := &tools.SubagentRun{RunID: "run-1", SessionID: "child-1", ParentSessionID: "parent-1", AgentType: "explore"}
		tools.CurrentDispatchScopeHook = func() *tools.DispatchScope {
			return &tools.DispatchScope{Runtime: runtimeRun, MaxDepth: 3}
		}
		var askedRuntime *tools.SubagentRun
		var askedMessage string
		tools.RequestParentInputHook = func(runtime *tools.SubagentRun, message string) {
			askedRuntime, askedMessage = runtime, message
		}
		output := runControl(t, tools.SendMessageTool, map[string]any{"recipient": "parent", "message": "Which file?"})
		if askedRuntime != runtimeRun || askedMessage != "Which file?" {
			t.Fatalf("parent input not requested: %v %q", askedRuntime, askedMessage)
		}
		if !strings.Contains(output, "Waiting for parent input") {
			t.Fatalf("output = %s", output)
		}
		tools.CurrentDispatchScopeHook = nil
	})

	t.Run("resumes a persisted child with a follow-up message", func(t *testing.T) {
		tools.CurrentDispatchScopeHook = nil
		tools.LoadSessionByIDHook = func(sessionID string) *tools.ChildSession {
			return &tools.ChildSession{SubagentType: "explore", HasSubagentType: true, ParentSessionID: "parent-1"}
		}
		tools.CanControlSubagentSessionHook = func(child *tools.ChildSession, parent string, scope *tools.DispatchScope) bool { return true }
		tools.ResolveHostedAgentStateHook = func(name string) *tools.ModelAgentState {
			return &tools.ModelAgentState{Name: name}
		}
		var gotSession, gotParent string
		tools.ResumeSubagentRunHook = func(sessionID, prompt string, agent *tools.ModelAgentState, parentSessionID, teamRunID string, runtimeConfig tools.SubagentRuntimeConfig) *tools.SubagentDispatch {
			gotSession, gotParent = sessionID, parentSessionID
			return &tools.SubagentDispatch{RunID: "run-2", SessionID: sessionID, Status: "running"}
		}
		output := runControl(t, tools.SendMessageTool, map[string]any{"session_id": "child-1", "message": "Check tests too"})
		if gotSession != "child-1" || gotParent != "parent-1" {
			t.Fatalf("resume called with %q %q", gotSession, gotParent)
		}
		if !strings.Contains(output, "run-2") {
			t.Fatalf("output = %s", output)
		}
	})

	t.Run("does not read or stop another parent's run", func(t *testing.T) {
		foreign := tools.SubagentRun{RunID: "foreign-run", SessionID: "foreign-child", ParentSessionID: "foreign-parent", AgentType: "explore", Status: "done", Result: &tools.SubagentRunResult{Success: true, Response: "foreign report"}}
		tools.ListSubagentRunsHook = func(parent string) []tools.SubagentRun {
			if parent == "foreign-parent" {
				return []tools.SubagentRun{foreign}
			}
			return nil
		}
		var stoppedWith string
		tools.StopSubagentRunHook = func(runID, parent string) bool {
			stoppedWith = parent
			return parent == "foreign-parent"
		}
		if got := runControl(t, tools.TaskOutputTool, map[string]any{"run_id": "foreign-run"}); !strings.Contains(got, "not found or not owned") {
			t.Fatalf("output = %s", got)
		}
		if got := runControl(t, tools.TaskStopTool, map[string]any{"run_id": "foreign-run"}); !strings.Contains(got, "not running") {
			t.Fatalf("output = %s", got)
		}
		if stoppedWith != "parent-1" {
			t.Fatalf("stop called with %q", stoppedWith)
		}
	})

	t.Run("does not steer another parent's child", func(t *testing.T) {
		tools.ListSubagentRunsHook = func(parent string) []tools.SubagentRun {
			return []tools.SubagentRun{{RunID: "foreign-run", SessionID: "foreign-child", ParentSessionID: "foreign-parent", AgentType: "explore", Status: "done"}}
		}
		tools.LoadSessionByIDHook = func(sessionID string) *tools.ChildSession {
			return &tools.ChildSession{SubagentType: "explore", HasSubagentType: true, ParentSessionID: "foreign-parent"}
		}
		tools.CanControlSubagentSessionHook = func(child *tools.ChildSession, parent string, scope *tools.DispatchScope) bool {
			return child.ParentSessionID == parent
		}
		resumed := false
		tools.ResumeSubagentRunHook = func(sessionID, prompt string, agent *tools.ModelAgentState, parentSessionID, teamRunID string, runtimeConfig tools.SubagentRuntimeConfig) *tools.SubagentDispatch {
			resumed = true
			return &tools.SubagentDispatch{RunID: "run-x"}
		}
		if got := runControl(t, tools.SendMessageTool, map[string]any{"session_id": "foreign-child", "message": "inject this"}); !strings.Contains(got, "not found or not owned") {
			t.Fatalf("output = %s", got)
		}
		if resumed {
			t.Fatal("must not resume a foreign child")
		}
	})

	t.Run("does not resume a root session as a child", func(t *testing.T) {
		tools.LoadSessionByIDHook = func(sessionID string) *tools.ChildSession {
			return &tools.ChildSession{HasSubagentType: false}
		}
		resumed := false
		tools.ResumeSubagentRunHook = func(sessionID, prompt string, agent *tools.ModelAgentState, parentSessionID, teamRunID string, runtimeConfig tools.SubagentRuntimeConfig) *tools.SubagentDispatch {
			resumed = true
			return &tools.SubagentDispatch{RunID: "run-x"}
		}
		if got := runControl(t, tools.SendMessageTool, map[string]any{"session_id": "root-session", "message": "inject this"}); !strings.Contains(got, "Child session not found") {
			t.Fatalf("output = %s", got)
		}
		if resumed {
			t.Fatal("must not resume a root session")
		}
	})

	t.Run("lets a team member message a sibling in the same team", func(t *testing.T) {
		tools.CurrentEngineSessionIDProvider = func() string { return "child-1" }
		defer func() { tools.CurrentEngineSessionIDProvider = func() string { return "parent-1" } }()
		requester := &tools.SubagentRun{RunID: "run-1", SessionID: "child-1", ParentSessionID: "parent-1", AgentType: "explore", TeamRunID: "team-1"}
		sibling := tools.SubagentRun{RunID: "run-2", SessionID: "child-2", ParentSessionID: "parent-1", AgentType: "tester", TeamRunID: "team-1", Status: "running", Agent: &tools.ModelAgentState{Name: "tester"}}
		tools.CurrentDispatchScopeHook = func() *tools.DispatchScope {
			return &tools.DispatchScope{Runtime: requester, MaxDepth: 3}
		}
		tools.ListSubagentRunsHook = func(parent string) []tools.SubagentRun {
			if parent == "parent-1" {
				return []tools.SubagentRun{sibling}
			}
			return nil
		}
		tools.LoadSessionByIDHook = func(sessionID string) *tools.ChildSession {
			return &tools.ChildSession{SubagentType: "tester", HasSubagentType: true, ParentSessionID: "parent-1"}
		}
		tools.CanControlSubagentSessionHook = func(child *tools.ChildSession, parent string, scope *tools.DispatchScope) bool { return true }
		tools.ResolveHostedAgentStateHook = func(name string) *tools.ModelAgentState { return &tools.ModelAgentState{Name: name} }
		var resumedSession, resumedMessage, resumedParent string
		tools.ResumeSubagentRunHook = func(sessionID, prompt string, agent *tools.ModelAgentState, parentSessionID, teamRunID string, runtimeConfig tools.SubagentRuntimeConfig) *tools.SubagentDispatch {
			resumedSession, resumedMessage, resumedParent = sessionID, prompt, parentSessionID
			return &tools.SubagentDispatch{RunID: "run-3", SessionID: sessionID, Status: "running"}
		}
		output := runControl(t, tools.SendMessageTool, map[string]any{"session_id": "child-2", "message": "Check the new endpoint."})
		if !strings.Contains(output, "Message sent") {
			t.Fatalf("output = %s", output)
		}
		if resumedSession != "child-2" || resumedMessage != "Check the new endpoint." || resumedParent != "parent-1" {
			t.Fatalf("resume args %q %q %q", resumedSession, resumedMessage, resumedParent)
		}
	})
}
