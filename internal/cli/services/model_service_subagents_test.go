// ModelService 子 agent 模型清单与按名字查找测试。
// shortcut: Go 的 config.ModelConfig 没有 chatOptions / baseSystemMessage 字段，
// TS 对内置 agent 提示词的断言无法在模型配置上复现，这里只断言模型名、角色与继承关系。
// 来源：extensions/cli/src/services/ModelService.subagents.test.ts
package services

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/config"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func subagentSessionModel() config.ModelConfig {
	return config.ModelConfig{
		Name: "work-model", Provider: "openai", Model: "gpt-x", Roles: []string{"chat"},
		DefaultCompletionOptions: &config.YamlCompletionOptions{},
	}
}

func subagentStateOf(model *config.ModelConfig, assistant *config.AssistantUnrolled) coreservices.ModelServiceState {
	return coreservices.ModelServiceState{
		LlmApi:    nil,
		Model:     model,
		Assistant: assistant,
	}
}

func TestSubagentRegistry(t *testing.T) {
	sessionModel := subagentSessionModel()

	t.Run("offers the verifier without any configuration", func(t *testing.T) {
		state := subagentStateOf(&sessionModel, &config.AssistantUnrolled{Models: []config.ModelConfig{}})
		found := coreservices.GetSubagentModels(&state)
		var verifier *coreservices.ModelServiceState
		for i := range found {
			if found[i].Model != nil && found[i].Model.Name == "verification" {
				verifier = &found[i]
				break
			}
		}
		if verifier == nil {
			t.Fatal("verification model missing")
		}
		if len(verifier.Model.Roles) != 1 || verifier.Model.Roles[0] != "subagent" {
			t.Fatalf("roles = %v", verifier.Model.Roles)
		}
		if verifier.Model.Model != "gpt-x" {
			t.Fatalf("model id = %q", verifier.Model.Model)
		}
	})

	t.Run("keeps a configured agent that takes the same name", func(t *testing.T) {
		mine := sessionModel
		mine.Name = "verification"
		mine.Roles = []string{"subagent"}
		state := subagentStateOf(&sessionModel, &config.AssistantUnrolled{Models: []config.ModelConfig{mine}})
		models := []coreservices.ModelServiceState{}
		for _, entry := range coreservices.GetSubagentModels(&state) {
			if entry.Model != nil && entry.Model.Name == "verification" {
				models = append(models, entry)
			}
		}
		if len(models) != 1 || models[0].Model.Provider != "openai" {
			t.Fatalf("verification models = %+v", models)
		}
	})

	t.Run("has nothing to delegate to when no model can run an agent", func(t *testing.T) {
		state := coreservices.ModelServiceState{Model: nil, Assistant: nil}
		if got := coreservices.GetSubagentModels(&state); len(got) != 0 {
			t.Fatalf("models = %+v", got)
		}
	})

	t.Run("gives exploration the configured search model, not the session model", func(t *testing.T) {
		cheap := sessionModel
		cheap.Name = "fast-lookup"
		cheap.Model = "small-model"
		cheap.Roles = []string{"search"}
		state := subagentStateOf(&sessionModel, &config.AssistantUnrolled{Models: []config.ModelConfig{sessionModel, cheap}})
		var explore, verifier *coreservices.ModelServiceState
		models := coreservices.GetSubagentModels(&state)
		for i := range models {
			if models[i].Model == nil {
				continue
			}
			switch models[i].Model.Name {
			case "explore":
				explore = &models[i]
			case "verification":
				verifier = &models[i]
			}
		}
		if explore == nil || explore.Model.Model != "small-model" {
			t.Fatalf("explore = %+v", explore)
		}
		if verifier == nil || verifier.Model.Model != "gpt-x" {
			t.Fatalf("verifier = %+v", verifier)
		}
	})

	t.Run("keeps the session model when no search model is configured", func(t *testing.T) {
		state := subagentStateOf(&sessionModel, &config.AssistantUnrolled{Models: []config.ModelConfig{}})
		models := coreservices.GetSubagentModels(&state)
		var explore *coreservices.ModelServiceState
		for i := range models {
			if models[i].Model != nil && models[i].Model.Name == "explore" {
				explore = &models[i]
			}
		}
		if explore == nil || explore.Model.Model != "gpt-x" {
			t.Fatalf("explore = %+v", explore)
		}
	})
}

func TestFindModelByNameSubagent(t *testing.T) {
	sessionModel := subagentSessionModel()
	other := sessionModel
	other.Name = "cheap-model"
	other.Model = "haiku"

	t.Run("matches the entry name and the model id", func(t *testing.T) {
		state := subagentStateOf(&sessionModel, &config.AssistantUnrolled{Models: []config.ModelConfig{sessionModel, other}})
		byName := coreservices.FindModelByName(&state, "cheap-model")
		if byName == nil || byName.Model == nil || byName.Model.Model != "haiku" {
			t.Fatalf("by name = %+v", byName)
		}
		byID := coreservices.FindModelByName(&state, "haiku")
		if byID == nil || byID.Model == nil || byID.Model.Name != "cheap-model" {
			t.Fatalf("by id = %+v", byID)
		}
	})

	t.Run("returns nil for a name nobody configured", func(t *testing.T) {
		state := subagentStateOf(&sessionModel, &config.AssistantUnrolled{Models: []config.ModelConfig{sessionModel}})
		if got := coreservices.FindModelByName(&state, "ghost"); got != nil {
			t.Fatalf("got = %+v", got)
		}
	})
}
