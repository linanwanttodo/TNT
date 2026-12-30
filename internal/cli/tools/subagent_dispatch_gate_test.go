// 团队成员的派发解析：名单成员、配置同名覆盖、未知名拒绝、团队运行默认等待前台结果。
// 来源：extensions/cli/src/tools/subagent.dispatchGate.test.ts
package tools_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestDispatchableTeamMember(t *testing.T) {
	sessionModel := &subagent.SubAgentModel{Name: "work-model", Model: "gpt-x"}
	state := &subagent.ModelServiceState{Model: sessionModel}

	devTeam := &subagent.TeamDefinition{
		Name: "dev",
		Members: []subagent.TeamMember{
			{Name: "implementer", SystemMessage: "先写失败的测试", Model: "cheap-model"},
			{Name: "tester", SystemMessage: "write tests"},
		},
	}

	t.Run("resolves a team member with its roster prompt", func(t *testing.T) {
		agent := subagent.ResolveDispatchableAgent("implementer", state, devTeam)
		if agent == nil || agent.Kind != "team" || agent.SystemMessage != "先写失败的测试" {
			t.Fatalf("agent = %+v", agent)
		}
		if agent.Model == nil || *agent.Model != "cheap-model" {
			t.Fatalf("model = %v", agent.Model)
		}
	})

	t.Run("lets a configured agent of the same name shadow the member", func(t *testing.T) {
		configured := &subagent.SubAgentModel{Name: "implementer", Model: "claude-configured", ChatOptions: &subagent.ChatOptions{BaseSystemMessage: "configured implementer persona"}}
		stateWithConfigured := &subagent.ModelServiceState{Model: sessionModel, SubagentModels: []*subagent.ModelServiceState{{Model: configured}}}
		agent := subagent.ResolveDispatchableAgent("implementer", stateWithConfigured, devTeam)
		if agent == nil || agent.Kind != "model" || agent.SystemMessage != "configured implementer persona" {
			t.Fatalf("agent = %+v", agent)
		}
	})

	t.Run("inherits the session model when the member names none", func(t *testing.T) {
		team := &subagent.TeamDefinition{Name: "dev", Members: []subagent.TeamMember{{Name: "implementer", SystemMessage: "persona"}}}
		agent := subagent.ResolveDispatchableAgent("implementer", state, team)
		if agent == nil || agent.Model == nil || *agent.Model != "" {
			t.Fatalf("agent = %+v", agent)
		}
	})

	t.Run("returns nil for a name nothing resolves", func(t *testing.T) {
		if agent := subagent.ResolveDispatchableAgent("no-such-agent", state, devTeam); agent != nil {
			t.Fatalf("agent = %+v", agent)
		}
	})
}

func TestSubagentToolDispatchGate(t *testing.T) {
	defer resetSubagentToolHooks()
	tools.CurrentEngineSessionIDProvider = func() string { return "parent-session-id" }
	tool := tools.SubagentTool

	t.Run("preprocess accepts a team member name the model service does not know", func(t *testing.T) {
		tools.ResolveHostedAgentStateHook = func(name string) *tools.ModelAgentState {
			return &tools.ModelAgentState{Name: name, Description: "implementer persona"}
		}
		result, err := tool.Preprocess(map[string]any{
			"description":   "implement the change",
			"prompt":        "do it",
			"subagent_name": "implementer",
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Preview) == 0 || result.Preview[0].Type != "text" || !strings.Contains(result.Preview[0].Content, "implementer") {
			t.Fatalf("preview = %+v", result.Preview)
		}
	})

	t.Run("waits for team members by default so the lead cannot finish early", func(t *testing.T) {
		tools.GetCurrentTeamRunIDProvider = func() string { return "team-1" }
		defer func() { tools.GetCurrentTeamRunIDProvider = nil }()
		called := false
		tools.ExecuteSubAgentHook = func(agent *tools.ModelAgentState, prompt, parentSessionID string, runtimeConfig tools.SubagentRuntimeConfig, onOutput func(string)) tools.SubagentRunResult {
			called = true
			return tools.SubagentRunResult{Success: true, Response: "done"}
		}
		result, err := tool.Run(map[string]any{"prompt": "do it", "subagent_name": "implementer"}, &tools.ToolRunContext{ToolCallID: "call-1", ParallelToolCallCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		if !called {
			t.Fatal("team member must run in foreground")
		}
		if !strings.Contains(tools.ToolResultContent(result), "done") {
			t.Fatalf("output = %s", tools.ToolResultContent(result))
		}
	})

	t.Run("still throws for a name nothing resolves", func(t *testing.T) {
		tools.ResolveHostedAgentStateHook = nil
		_, err := tool.Preprocess(map[string]any{"description": "x", "prompt": "y", "subagent_name": "no-such-agent"})
		if err == nil {
			t.Fatal("expected error")
		}
	})

	// TS 还覆盖 roster 模型（cheap-model/haiku）与会话模型覆盖的解析顺序；Go 端该解析
	// 位于 core/subagent 执行器（本次未落盘模型解析），在 tools 层通过注入状态完成。
	t.Log("shortcut: roster model/session override resolution lives in core/subagent executor, not in the tool layer")
}
