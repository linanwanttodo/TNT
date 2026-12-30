// 可派发 agent 解析测试（对应 extensions/cli/src/subagent/dispatch.test.ts）。
//
// 来源：extensions/cli/src/subagent/dispatch.test.ts
package subagent

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

var dispatchTestSessionModel = &subagent.SubAgentModel{
	Name:        "work-model",
	Model:       "gpt-x",
	ChatOptions: &subagent.ChatOptions{},
}

// stateOf 模拟 TS 的 ModelService.getState()：配置条目之外，ModelService 会
// 把内置角色合成为可派发的模型条目（Verification / Explore …）。
// Go 侧该 ModelService 合成尚未落盘，测试夹具在这里补出被用例引用的内置角色。
func stateOf(models ...*subagent.ModelServiceState) *subagent.ModelServiceState {
	all := append([]*subagent.ModelServiceState{}, models...)
	all = append(all, &subagent.ModelServiceState{
		Model: &subagent.SubAgentModel{
			Name:        subagent.VERIFICATION_AGENT.Name,
			Model:       "gpt-x",
			ChatOptions: &subagent.ChatOptions{BaseSystemMessage: subagent.VERIFICATION_AGENT.SystemMessage},
		},
	})
	return &subagent.ModelServiceState{
		Model:          dispatchTestSessionModel,
		SubagentModels: all,
	}
}

func modelAgentState(name, baseSystemMessage string) *subagent.ModelServiceState {
	return &subagent.ModelServiceState{
		Model: &subagent.SubAgentModel{
			Name:        name,
			Model:       "gpt-x",
			ChatOptions: &subagent.ChatOptions{BaseSystemMessage: baseSystemMessage},
		},
	}
}

func teamWith(name string, members ...subagent.TeamMember) *subagent.TeamDefinition {
	return &subagent.TeamDefinition{Name: name, Members: members}
}

func TestResolveDispatchableAgent(t *testing.T) {
	t.Run("resolves a configured model agent as kind model", func(t *testing.T) {
		mine := modelAgentState("researcher", "my researcher prompt")
		agent := subagent.ResolveDispatchableAgent("researcher", stateOf(mine), nil)
		if agent == nil {
			t.Fatal("agent = nil")
		}
		if agent.Kind != "model" || agent.SystemMessage != "my researcher prompt" {
			t.Fatalf("agent = %+v", agent)
		}
	})

	t.Run("resolves a built-in role as kind model", func(t *testing.T) {
		agent := subagent.ResolveDispatchableAgent("verification", stateOf(), nil)
		if agent == nil {
			t.Fatal("agent = nil")
		}
		if agent.Kind != "model" {
			t.Fatalf("kind = %q", agent.Kind)
		}
		if !strings.Contains(agent.SystemMessage, "VERDICT: PASS") {
			t.Fatalf("systemMessage = %q", agent.SystemMessage)
		}
		if agent.Restriction == nil || *agent.Restriction != subagent.RestrictionNoWrites {
			t.Fatalf("restriction = %v", agent.Restriction)
		}
	})

	t.Run("resolves an active team member as kind team", func(t *testing.T) {
		dev := teamWith("dev", subagent.TeamMember{
			Name:          "implementer",
			SystemMessage: "implementer prompt",
		})
		agent := subagent.ResolveDispatchableAgent("implementer", stateOf(), dev)
		if agent == nil {
			t.Fatal("agent = nil")
		}
		if agent.Kind != "team" || agent.SystemMessage != "implementer prompt" {
			t.Fatalf("agent = %+v", agent)
		}
	})

	t.Run("carries the model an active team member was assigned", func(t *testing.T) {
		dev := teamWith("dev", subagent.TeamMember{
			Name:          "implementer",
			Model:         "cheap-model",
			SystemMessage: "implementer prompt",
		})
		agent := subagent.ResolveDispatchableAgent("implementer", stateOf(), dev)
		if agent == nil || agent.Kind != "team" || agent.Model == nil || *agent.Model != "cheap-model" {
			t.Fatalf("agent = %+v", agent)
		}
	})

	t.Run("resolves a team member that references a built-in from the registry", func(t *testing.T) {
		dev := teamWith("dev", subagent.TeamMember{
			Name:          "team-verifier",
			BuiltInRef:    "verification",
			SystemMessage: "",
		})
		agent := subagent.ResolveDispatchableAgent("team-verifier", stateOf(), dev)
		if agent == nil {
			t.Fatal("agent = nil")
		}
		if agent.Kind != "team" || !strings.Contains(agent.SystemMessage, "VERDICT: PASS") {
			t.Fatalf("agent = %+v", agent)
		}
		if agent.Restriction == nil || *agent.Restriction != subagent.RestrictionNoWrites {
			t.Fatalf("restriction = %v", agent.Restriction)
		}
	})

	t.Run("returns null for a team member when no team is active", func(t *testing.T) {
		if agent := subagent.ResolveDispatchableAgent("implementer", stateOf(), nil); agent != nil {
			t.Fatalf("agent = %+v", agent)
		}
	})

	t.Run("prefers the ModelService entry over an active team member of the same name", func(t *testing.T) {
		mine := modelAgentState("architect", "configured architect")
		dev := teamWith("dev", subagent.TeamMember{
			Name:          "architect",
			SystemMessage: "team architect prompt",
		})
		agent := subagent.ResolveDispatchableAgent("architect", stateOf(mine), dev)
		if agent == nil || agent.Kind != "model" || agent.SystemMessage != "configured architect" {
			t.Fatalf("agent = %+v", agent)
		}
	})

	t.Run("resolves a plugin agent by its namespaced name with no-writes default", func(t *testing.T) {
		previous := subagent.LoadPluginAgents
		subagent.LoadPluginAgents = func() ([]subagent.PluginAgent, error) {
			return []subagent.PluginAgent{{Name: "foo:reviewer", Content: "plugin reviewer prompt"}}, nil
		}
		t.Cleanup(func() { subagent.LoadPluginAgents = previous })

		agent := subagent.ResolveDispatchableAgent("plugin:foo:reviewer", stateOf(), nil)
		if agent == nil {
			t.Fatal("agent = nil")
		}
		if agent.Kind != "plugin" || agent.SystemMessage != "plugin reviewer prompt" {
			t.Fatalf("agent = %+v", agent)
		}
		if agent.Restriction == nil || *agent.Restriction != subagent.RestrictionNoWrites {
			t.Fatalf("restriction = %v", agent.Restriction)
		}
	})

	t.Run("returns null for a plugin name no plugin provides", func(t *testing.T) {
		previous := subagent.LoadPluginAgents
		subagent.LoadPluginAgents = func() ([]subagent.PluginAgent, error) {
			return []subagent.PluginAgent{{Name: "foo:reviewer", Content: "plugin reviewer prompt"}}, nil
		}
		t.Cleanup(func() { subagent.LoadPluginAgents = previous })
		if agent := subagent.ResolveDispatchableAgent("plugin:missing:agent", stateOf(), nil); agent != nil {
			t.Fatalf("agent = %+v", agent)
		}
	})

	t.Run("returns null for an unknown name", func(t *testing.T) {
		if agent := subagent.ResolveDispatchableAgent("nobody", stateOf(), nil); agent != nil {
			t.Fatalf("agent = %+v", agent)
		}
	})
}

func TestModelServiceInheritanceSanity(t *testing.T) {
	if dispatchTestSessionModel.Model != "gpt-x" {
		t.Fatalf("model = %q", dispatchTestSessionModel.Model)
	}
}
