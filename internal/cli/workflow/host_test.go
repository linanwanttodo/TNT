// 文件用途：workflow 宿主派发测试（1:1 翻译自 host.test.ts）：默认会话模型上的
// 通用代理、按名覆盖模型并保留名册人设、未知模型/agentType 报错、worktree
// 隔离与中止透传、失败用量挂在错误上、实时进度上报、schema 透传，以及
// 绑定名册内同名成员解析。
//
// 来源：extensions/cli/src/workflow/host.test.ts
package workflow

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	coreteam "github.com/linanwanttodo/TNT/internal/core/team"
	coreworkflow "github.com/linanwanttodo/TNT/internal/core/workflow"
)

func hostTestModelState() coreworkflow.WorkflowModelState {
	sessionModel := &coreworkflow.WorkflowModelConfig{
		Name:  "main-model",
		Model: "gpt-main",
		Roles: []string{"chat"},
	}
	cheapModel := &coreworkflow.WorkflowModelConfig{
		Name:  "cheap-model",
		Model: "gpt-cheap",
		Roles: []string{"chat"},
	}
	return coreworkflow.WorkflowModelState{
		Model:     sessionModel,
		LLMAPI:    nil,
		Assistant: map[string]any{"models": []any{sessionModel, cheapModel}},
	}
}

func hostTestRoster() coreteam.TeamDefinition {
	return coreteam.TeamDefinition{
		Name: "dev",
		Lead: coreteam.TeamMember{
			Name:          "lead",
			Description:   "lead",
			Team:          "dev",
			Lead:          true,
			SystemMessage: "lead persona",
			Source:        "default",
		},
		Members: []coreteam.TeamMember{
			{
				Name:          "reviewer",
				Description:   "reviews",
				Team:          "dev",
				Lead:          false,
				Restriction:   "readonly",
				DeniedTools:   []string{"Browser"},
				SystemMessage: "reviewer persona",
				Source:        "default",
			},
		},
	}
}

func hostTestOtherRoster() coreteam.TeamDefinition {
	return coreteam.TeamDefinition{
		Name: "other",
		Lead: coreteam.TeamMember{
			Name:          "lead",
			Description:   "lead",
			Team:          "other",
			Lead:          true,
			SystemMessage: "other lead",
			Source:        "default",
		},
		Members: []coreteam.TeamMember{
			{
				Name:          "reviewer",
				Description:   "reviews",
				Team:          "other",
				Lead:          false,
				SystemMessage: "other reviewer persona",
				Source:        "default",
			},
		},
	}
}

// hostTestResolveAgentState 镜像 core/tools/subagent.ts 的 resolveAgentState：
// 团队成员的人设覆盖基础系统消息，模型继承会话模型。
func hostTestResolveAgentState(name string, state coreworkflow.WorkflowModelState, activeTeam *coreteam.TeamDefinition) *coreworkflow.WorkflowModelState {
	if activeTeam == nil || state.Model == nil {
		return nil
	}
	for _, member := range activeTeam.Members {
		if member.Name != name {
			continue
		}
		if member.SystemMessage == "" {
			return nil
		}
		model := *state.Model
		model.Name = name
		model.Roles = []string{"subagent"}
		model.ChatOptions = coreworkflow.WorkflowChatOptions{BaseSystemMessage: member.SystemMessage}
		return &coreworkflow.WorkflowModelState{
			Model:     &model,
			LLMAPI:    state.LLMAPI,
			Assistant: state.Assistant,
		}
	}
	return nil
}

func hostTestResolveDispatchable(name string, state coreworkflow.WorkflowModelState, activeTeam *coreteam.TeamDefinition) *coreworkflow.WorkflowDispatchableAgent {
	if activeTeam == nil {
		return nil
	}
	for _, member := range activeTeam.Members {
		if member.Name == name {
			return &coreworkflow.WorkflowDispatchableAgent{
				Kind:        "team",
				Restriction: string(member.Restriction),
				DeniedTools: member.DeniedTools,
			}
		}
	}
	return nil
}

func hostTestFindModelByName(state coreworkflow.WorkflowModelState, name string) *coreworkflow.WorkflowModelConfig {
	if assistant, ok := state.Assistant.(map[string]any); ok {
		if models, ok := assistant["models"].([]any); ok {
			for _, raw := range models {
				if model, ok := raw.(*coreworkflow.WorkflowModelConfig); ok && model.Name == name {
					return model
				}
			}
		}
	}
	return nil
}

func hostTestDeps(execute func(req coreworkflow.WorkflowSubAgentRequest, onOutput func(string), onHistory func([]any)) coreworkflow.WorkflowSubAgentResult) coreworkflow.WorkflowDispatchDeps {
	return coreworkflow.WorkflowDispatchDeps{
		ResolveAgentState:        hostTestResolveAgentState,
		ResolveDispatchableAgent: hostTestResolveDispatchable,
		FindModelByName:          hostTestFindModelByName,
		ModelServiceState:        func() (coreworkflow.WorkflowModelState, error) { return hostTestModelState(), nil },
		ParentSessionID:          func() string { return "parent-1" },
		Execute:                  execute,
		Teams:                    func() []coreteam.TeamDefinition { return []coreteam.TeamDefinition{hostTestRoster()} },
		ActiveTeamName:           func() string { return "" },
	}
}

func hostTestSuccessExecute(capture *[]coreworkflow.WorkflowSubAgentRequest) func(coreworkflow.WorkflowSubAgentRequest, func(string), func([]any)) coreworkflow.WorkflowSubAgentResult {
	return func(req coreworkflow.WorkflowSubAgentRequest, onOutput func(string), onHistory func([]any)) coreworkflow.WorkflowSubAgentResult {
		if capture != nil {
			*capture = append(*capture, req)
		}
		return coreworkflow.WorkflowSubAgentResult{
			Success:  true,
			Response: "done",
			Usage: &coreworkflow.WorkflowSubAgentUsage{
				PromptTokens:     10,
				CompletionTokens: 5,
				CostUsd:          0.01,
				SessionID:        "child-1",
			},
		}
	}
}

func TestWorkflowHostDispatchesGeneralPurposeOnSessionModel(t *testing.T) {
	var captured []coreworkflow.WorkflowSubAgentRequest
	dispatch := coreworkflow.CreateWorkflowDispatch(hostTestDeps(hostTestSuccessExecute(&captured)))
	outcome, err := dispatch(coreworkflow.WorkflowAgentRequest{Prompt: "look at the code", Attempt: 1}, make(chan struct{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Text != "done" || outcome.SessionID != "child-1" {
		t.Fatalf("outcome = %#v", outcome)
	}
	wantUsage := coreworkflow.UsageTotals{PromptTokens: 10, CompletionTokens: 5, CostUsd: 0.01}
	if outcome.Usage == nil || *outcome.Usage != wantUsage {
		t.Fatalf("usage = %#v", outcome.Usage)
	}
	if len(captured) != 1 {
		t.Fatalf("execute calls = %d", len(captured))
	}
	req := captured[0]
	if req.State.Model == nil || req.State.Model.Name != "general-purpose" || req.State.Model.Model != "gpt-main" {
		t.Fatalf("model = %#v", req.State.Model)
	}
	if req.ParentSessionID != "parent-1" {
		t.Fatalf("parentSessionID = %s", req.ParentSessionID)
	}
}

func TestWorkflowHostOverridesModelAndKeepsRosterPersona(t *testing.T) {
	var captured []coreworkflow.WorkflowSubAgentRequest
	dispatch := coreworkflow.CreateWorkflowDispatch(hostTestDeps(hostTestSuccessExecute(&captured)))
	_, err := dispatch(coreworkflow.WorkflowAgentRequest{
		Prompt:    "review this",
		AgentType: "reviewer",
		Model:     "cheap-model",
		Attempt:   1,
	}, make(chan struct{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	req := captured[0]
	if req.State.Model.Model != "gpt-cheap" || req.State.Model.Name != "reviewer" {
		t.Fatalf("model = %#v", req.State.Model)
	}
	base, _ := req.State.Model.ChatOptions.BaseSystemMessage.(string)
	if !strings.Contains(base, "reviewer persona") {
		t.Fatalf("baseSystemMessage = %v", req.State.Model.ChatOptions.BaseSystemMessage)
	}
	if !req.HasAllowedTools {
		t.Fatal("allowedTools undefined")
	}
	contains := func(tools []string, name string) bool {
		for _, tool := range tools {
			if tool == name {
				return true
			}
		}
		return false
	}
	for _, excluded := range []string{"Edit", "Delete", "NotebookEdit", "Exit", "Bash", "Browser", "Workflow"} {
		if contains(req.AllowedTools, excluded) {
			t.Fatalf("allowedTools unexpectedly contains %s: %v", excluded, req.AllowedTools)
		}
	}
	if !contains(req.AllowedTools, "Read") {
		t.Fatalf("allowedTools missing Read: %v", req.AllowedTools)
	}
}

func TestWorkflowHostRejectsUnknownModel(t *testing.T) {
	var captured []coreworkflow.WorkflowSubAgentRequest
	dispatch := coreworkflow.CreateWorkflowDispatch(hostTestDeps(hostTestSuccessExecute(&captured)))
	_, err := dispatch(coreworkflow.WorkflowAgentRequest{Prompt: "x", Model: "no-such-model", Attempt: 1}, make(chan struct{}), nil)
	if err == nil || !strings.Contains(err.Error(), `Unknown workflow model "no-such-model"`) {
		t.Fatalf("err = %v", err)
	}
	if len(captured) != 0 {
		t.Fatalf("execute calls = %d", len(captured))
	}
}

func TestWorkflowHostRejectsUnknownAgentType(t *testing.T) {
	var captured []coreworkflow.WorkflowSubAgentRequest
	dispatch := coreworkflow.CreateWorkflowDispatch(hostTestDeps(hostTestSuccessExecute(&captured)))
	_, err := dispatch(coreworkflow.WorkflowAgentRequest{Prompt: "x", AgentType: "ghost", Attempt: 1}, make(chan struct{}), nil)
	if err == nil || !strings.Contains(err.Error(), `Unknown workflow agentType "ghost"`) || !strings.Contains(err.Error(), "reviewer") {
		t.Fatalf("err = %v", err)
	}
	if len(captured) != 0 {
		t.Fatalf("execute calls = %d", len(captured))
	}
}

func TestWorkflowHostPassesWorktreeIsolationAndAbort(t *testing.T) {
	var captured []coreworkflow.WorkflowSubAgentRequest
	dispatch := coreworkflow.CreateWorkflowDispatch(hostTestDeps(hostTestSuccessExecute(&captured)))
	signal := make(chan struct{})
	close(signal)
	_, err := dispatch(coreworkflow.WorkflowAgentRequest{Prompt: "x", Isolation: "worktree", Attempt: 1}, signal, nil)
	if err != nil {
		t.Fatal(err)
	}
	req := captured[0]
	if req.Isolation != "worktree" {
		t.Fatalf("isolation = %s", req.Isolation)
	}
	select {
	case <-req.AbortSignal:
	default:
		t.Fatal("abort signal not propagated")
	}
}

func TestWorkflowHostRejectsUnsupportedIsolationAndFailedAgents(t *testing.T) {
	dispatch := coreworkflow.CreateWorkflowDispatch(hostTestDeps(hostTestSuccessExecute(nil)))
	_, err := dispatch(coreworkflow.WorkflowAgentRequest{Prompt: "x", Isolation: "container", Attempt: 1}, make(chan struct{}), nil)
	if err == nil || !strings.Contains(err.Error(), "Unsupported workflow isolation") {
		t.Fatalf("err = %v", err)
	}

	failing := coreworkflow.CreateWorkflowDispatch(hostTestDeps(func(req coreworkflow.WorkflowSubAgentRequest, onOutput func(string), onHistory func([]any)) coreworkflow.WorkflowSubAgentResult {
		return coreworkflow.WorkflowSubAgentResult{Success: false, Response: "", Error: "boom"}
	}))
	_, err = failing(coreworkflow.WorkflowAgentRequest{Prompt: "x", Attempt: 1}, make(chan struct{}), nil)
	if err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v", err)
	}
}

func TestWorkflowHostCarriesFailedAgentUsageOnError(t *testing.T) {
	failing := coreworkflow.CreateWorkflowDispatch(hostTestDeps(func(req coreworkflow.WorkflowSubAgentRequest, onOutput func(string), onHistory func([]any)) coreworkflow.WorkflowSubAgentResult {
		return coreworkflow.WorkflowSubAgentResult{
			Success: false,
			Error:   "boom",
			Usage: &coreworkflow.WorkflowSubAgentUsage{
				PromptTokens:     40,
				CompletionTokens: 10,
				CostUsd:          1.2,
				SessionID:        "child-9",
			},
		}
	}))
	_, err := failing(coreworkflow.WorkflowAgentRequest{Prompt: "x", Attempt: 1}, make(chan struct{}), nil)
	if err == nil {
		t.Fatal("expected error")
	}
	dispatchErr, ok := err.(*coreworkflow.WorkflowDispatchError)
	if !ok {
		t.Fatalf("err type = %T", err)
	}
	if dispatchErr.Error() != "boom" {
		t.Fatalf("message = %s", dispatchErr.Error())
	}
	want := coreworkflow.UsageTotals{PromptTokens: 40, CompletionTokens: 10, CostUsd: 1.2}
	if dispatchErr.Usage == nil || *dispatchErr.Usage != want {
		t.Fatalf("usage = %#v", dispatchErr.Usage)
	}
}

func TestWorkflowHostReportsProgressAndReturnsDetail(t *testing.T) {
	execute := func(req coreworkflow.WorkflowSubAgentRequest, onOutput func(string), onHistory func([]any)) coreworkflow.WorkflowSubAgentResult {
		onHistory([]any{
			map[string]any{
				"message":      map[string]any{"role": "assistant", "content": ""},
				"contextItems": []any{},
				"toolCallStates": []any{
					map[string]any{
						"toolCallId": "call-1",
						"toolCall":   map[string]any{"function": map[string]any{"name": "Read"}},
						"status":     "calling",
					},
				},
			},
		})
		onOutput("partial")
		onOutput("partial answer")
		onHistory([]any{
			map[string]any{
				"message":      map[string]any{"role": "assistant", "content": ""},
				"contextItems": []any{},
				"toolCallStates": []any{
					map[string]any{
						"toolCallId": "call-1",
						"toolCall":   map[string]any{"function": map[string]any{"name": "Read"}},
						"status":     "done",
					},
				},
			},
		})
		return coreworkflow.WorkflowSubAgentResult{
			Success:  true,
			Response: "partial answer",
			Usage: &coreworkflow.WorkflowSubAgentUsage{
				PromptTokens:     10,
				CompletionTokens: 5,
				CostUsd:          0.01,
				SessionID:        "child-9",
			},
		}
	}
	dispatch := coreworkflow.CreateWorkflowDispatch(hostTestDeps(execute))
	reports := []coreworkflow.WorkflowAgentProgress{}
	outcome, err := dispatch(coreworkflow.WorkflowAgentRequest{Prompt: "look", Attempt: 1}, make(chan struct{}), func(progress coreworkflow.WorkflowAgentProgress) {
		reports = append(reports, progress)
	})
	if err != nil {
		t.Fatal(err)
	}
	runningCall := &coreworkflow.WorkflowToolCallInfo{ID: "call-1", Name: "Read", Status: "running"}
	completedCall := &coreworkflow.WorkflowToolCallInfo{ID: "call-1", Name: "Read", Status: "completed"}
	wantReports := []coreworkflow.WorkflowAgentProgress{
		{Model: "gpt-main"},
		{ToolCall: runningCall},
		{OutputDelta: "partial"},
		{OutputDelta: " answer"},
		{ToolCall: completedCall},
	}
	if !reflect.DeepEqual(reports, wantReports) {
		t.Fatalf("reports = %#v, want %#v", reports, wantReports)
	}
	if outcome.SessionID != "child-9" || !outcome.SessionOpenable || outcome.Model != "gpt-main" {
		t.Fatalf("outcome = %#v", outcome)
	}
	wantCalls := []coreworkflow.WorkflowToolCallInfo{{ID: "call-1", Name: "Read", Status: "completed"}}
	if !reflect.DeepEqual(outcome.ToolCalls, wantCalls) {
		t.Fatalf("toolCalls = %#v", outcome.ToolCalls)
	}
}

func TestWorkflowHostPassesSchemaToSubagent(t *testing.T) {
	var captured []coreworkflow.WorkflowSubAgentRequest
	dispatch := coreworkflow.CreateWorkflowDispatch(hostTestDeps(hostTestSuccessExecute(&captured)))
	_, err := dispatch(coreworkflow.WorkflowAgentRequest{
		Prompt:  "count the files",
		Attempt: 1,
		Schema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"count": map[string]any{"type": "number"}},
			"required":   []any{"count"},
		},
	}, make(chan struct{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	prompt := captured[0].Prompt
	for _, want := range []string{"count the files", "JSON Schema", `"count"`, "single JSON value"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q: %s", want, prompt)
		}
	}
}

func TestWorkflowHostBoundTeamResolvesSameNamedMembersInRoster(t *testing.T) {
	roster := hostTestRoster()
	other := hostTestOtherRoster()
	var captured []coreworkflow.WorkflowSubAgentRequest
	deps := coreworkflow.WorkflowDispatchDeps{
		ResolveAgentState:        hostTestResolveAgentState,
		ResolveDispatchableAgent: hostTestResolveDispatchable,
		FindModelByName:          hostTestFindModelByName,
		BoundTeam:                &roster,
		ModelServiceState:        func() (coreworkflow.WorkflowModelState, error) { return hostTestModelState(), nil },
		ParentSessionID:          func() string { return "parent-1" },
		Execute: func(req coreworkflow.WorkflowSubAgentRequest, onOutput func(string), onHistory func([]any)) coreworkflow.WorkflowSubAgentResult {
			captured = append(captured, req)
			return coreworkflow.WorkflowSubAgentResult{
				Success:  true,
				Response: "done",
				Usage:    &coreworkflow.WorkflowSubAgentUsage{PromptTokens: 1, CompletionTokens: 1, CostUsd: 0.01},
			}
		},
		// 即使另一个名册排在前面且是活动团队，绑定团队仍然胜出。
		Teams:          func() []coreteam.TeamDefinition { return []coreteam.TeamDefinition{other, roster} },
		ActiveTeamName: func() string { return "other" },
	}
	dispatch := coreworkflow.CreateWorkflowDispatch(deps)
	_, err := dispatch(coreworkflow.WorkflowAgentRequest{Prompt: "review", AgentType: "reviewer", Attempt: 1}, make(chan struct{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	req := captured[0]
	base := fmt.Sprint(req.State.Model.ChatOptions.BaseSystemMessage)
	if !strings.Contains(base, "reviewer persona") || strings.Contains(base, "other reviewer persona") {
		t.Fatalf("baseSystemMessage = %s", base)
	}
	// 绑定团队算活动团队，执行器自己重新解析成员（宿主不收窄白名单）。
	if req.AllowedTools != nil || req.HasAllowedTools {
		t.Fatalf("allowedTools = %v has=%v", req.AllowedTools, req.HasAllowedTools)
	}
}
