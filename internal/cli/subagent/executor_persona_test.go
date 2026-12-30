// 文件用途：团队成员派发的人设提示词测试（1:1 翻译自 executor.persona.test.ts）：
// 团队成员用名册人设而不是空提示词；配置 agent 自己的 baseSystemMessage 仍然
// 优先。
//
// 来源：extensions/cli/src/subagent/executor.persona.test.ts
package subagent

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
	coreteam "github.com/linanwanttodo/TNT/internal/core/team"
)

func personaSessionModelState(name string) *subagent.ModelServiceState {
	return &subagent.ModelServiceState{
		Model: &subagent.SubAgentModel{
			Name:  name,
			Model: "gpt-x",
		},
	}
}

func personaTeamMemberState() *subagent.ModelServiceState {
	state := personaSessionModelState("implementer")
	state.Model.ChatOptions = nil
	return state
}

func personaTeamDefinition(t *testing.T) *subagent.TeamDefinition {
	t.Helper()
	for _, def := range coreteam.DefaultTeams {
		if def.Name != "dev" {
			continue
		}
		members := make([]subagent.TeamMember, 0, len(def.Members))
		for _, member := range def.Members {
			members = append(members, subagent.TeamMember{
				Name:          member.Name,
				SystemMessage: member.SystemMessage,
			})
		}
		return &subagent.TeamDefinition{Name: def.Name, Members: members}
	}
	t.Fatal("default dev team missing")
	return nil
}

func personaRunAs(t *testing.T, agentName string, modelState *subagent.ModelServiceState, configure func()) string {
	t.Helper()
	installExecEventsHarness(t)
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	if configure != nil {
		configure()
	}
	var systemMessage string
	captured := false
	subagent.RunAgentTurnHook = func(ctx context.Context, request subagent.AgentTurnRequest) error {
		systemMessage = request.Overrides.SystemMessage
		captured = true
		request.ChatHistory.AddAssistantMessage("done", nil, nil, "")
		return nil
	}
	subagent.ExecuteSubAgent(context.Background(), subagent.SubAgentExecutionOptions{
		Agent:           modelState,
		Prompt:          "do the work",
		ParentSessionID: "parent",
		AbortContext:    context.Background(),
	})
	if !captured {
		t.Fatal("the delegated run never reached the engine")
	}
	return systemMessage
}

func TestTeamMemberDispatchCarriesPersonaPrompt(t *testing.T) {
	team := personaTeamDefinition(t)
	systemMessage := personaRunAs(t, "implementer", personaTeamMemberState(), func() {
		subagent.GetSessionActiveTeamHook = func(ctx context.Context) string { return "dev" }
		subagent.LoadTeamsHook = func(workspaceRoot string) []*subagent.TeamDefinition {
			return []*subagent.TeamDefinition{team}
		}
	})
	if !strings.Contains(systemMessage, "先写失败的测试") {
		t.Fatalf("systemMessage = %s", systemMessage)
	}
}

func TestTeamMemberDispatchUsesConfiguredBaseSystemMessage(t *testing.T) {
	state := personaSessionModelState("code-explorer")
	state.Model.ChatOptions = &subagent.ChatOptions{BaseSystemMessage: "configured persona"}
	systemMessage := personaRunAs(t, "code-explorer", state, nil)
	if !strings.Contains(systemMessage, "configured persona") {
		t.Fatalf("systemMessage = %s", systemMessage)
	}
	if strings.Contains(systemMessage, "先写失败的测试") {
		t.Fatalf("systemMessage = %s", systemMessage)
	}
}
