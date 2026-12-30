// ModelService 模型选择优先级测试：agent 文件 > config.yaml 选定模型 > 持久化键 > 默认。
// TS 里 mock 的 createLlmApi/getLlmApi 在 Go 由真实配置构造代替（不联网）。
// 来源：extensions/cli/src/services/ModelService.workflow-priority.test.ts
package services

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/config"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

func workflowAssistant() config.AssistantUnrolled {
	return config.AssistantUnrolled{Models: []config.ModelConfig{
		{Provider: "anthropic", Name: "claude-3-sonnet", Model: "claude-3-sonnet", APIKey: "fixture-key", Roles: []string{"chat"}},
		{Provider: "openai", Name: "gpt-4", Model: "gpt-4", APIKey: "fixture-key", Roles: []string{"chat"}},
		{Provider: "anthropic", Name: "claude-3-haiku", Model: "claude-3-haiku", APIKey: "fixture-key", Roles: []string{"chat"}},
	}}
}

func agentFileFixture(name string, withModel bool) *markdown.AgentFile {
	file := &markdown.AgentFile{Name: "test-agent", Prompt: "Test agent"}
	if withModel {
		model := name
		file.Model = &model
	}
	return file
}

func agentFileStateWithModel(name string) coreservices.AgentFileServiceState {
	return coreservices.AgentFileServiceState{
		AgentFile:      agentFileFixture(name, true),
		Slug:           workflowStringPtr("test/agent"),
		AgentFileModel: &coreservices.AgentFileModel{Name: name},
	}
}

func TestModelServiceAgentFileModelPrioritization(t *testing.T) {
	withLocaleEnServices(t)
	requireLLMConstructor(t)

	t.Run("prioritizes agent file model over default", func(t *testing.T) {
		service := coreservices.NewModelService()
		state := agentFileStateWithModel("gpt-4")
		result, err := service.DoInitialize(workflowAssistant(), &state, nil)
		if err != nil {
			t.Fatalf("DoInitialize: %v", err)
		}
		if result.Model == nil || result.Model.Name != "gpt-4" || result.Model.Provider != "openai" {
			t.Fatalf("model = %+v", result.Model)
		}
	})

	t.Run("falls back to persisted model when no agent file model is specified", func(t *testing.T) {
		previous := utils.GetPersistedModelName()
		persisted := "claude-3-sonnet"
		utils.PersistModelName(&persisted)
		t.Cleanup(func() { utils.PersistModelName(previous) })

		service := coreservices.NewModelService()
		state := coreservices.AgentFileServiceState{AgentFile: agentFileFixture("", false), Slug: workflowStringPtr("test/agent")}
		result, err := service.DoInitialize(workflowAssistant(), &state, nil)
		if err != nil {
			t.Fatalf("DoInitialize: %v", err)
		}
		if result.Model == nil || result.Model.Name != "claude-3-sonnet" || result.Model.Provider != "anthropic" {
			t.Fatalf("model = %+v", result.Model)
		}
	})

	t.Run("falls back to default model when agent file model is not available", func(t *testing.T) {
		service := coreservices.NewModelService()
		state := agentFileStateWithModel("non-existent-model")
		result, err := service.DoInitialize(workflowAssistant(), &state, nil)
		if err != nil {
			t.Fatalf("DoInitialize: %v", err)
		}
		if result.Model == nil || result.Model.Name != "claude-3-sonnet" || result.Model.Provider != "anthropic" {
			t.Fatalf("model = %+v", result.Model)
		}
	})

	t.Run("uses default model when no agent file exists", func(t *testing.T) {
		previous := utils.GetPersistedModelName()
		utils.PersistModelName(nil)
		t.Cleanup(func() { utils.PersistModelName(previous) })

		service := coreservices.NewModelService()
		empty := coreservices.EmptyAgentFileState()
		result, err := service.DoInitialize(workflowAssistant(), &empty, nil)
		if err != nil {
			t.Fatalf("DoInitialize: %v", err)
		}
		if result.Model == nil || result.Model.Name != "claude-3-sonnet" || result.Model.Provider != "anthropic" {
			t.Fatalf("model = %+v", result.Model)
		}
	})

	t.Run("prioritizes agent file model over persisted model", func(t *testing.T) {
		previous := utils.GetPersistedModelName()
		persisted := "claude-3-haiku"
		utils.PersistModelName(&persisted)
		t.Cleanup(func() { utils.PersistModelName(previous) })

		service := coreservices.NewModelService()
		state := agentFileStateWithModel("gpt-4")
		result, err := service.DoInitialize(workflowAssistant(), &state, nil)
		if err != nil {
			t.Fatalf("DoInitialize: %v", err)
		}
		if result.Model == nil || result.Model.Name != "gpt-4" || result.Model.Provider != "openai" {
			t.Fatalf("model = %+v", result.Model)
		}
	})

	t.Run("uses the config.yaml selection ahead of the legacy persisted name", func(t *testing.T) {
		previous := utils.GetPersistedModelName()
		persisted := "claude-3-sonnet"
		utils.PersistModelName(&persisted)
		t.Cleanup(func() { utils.PersistModelName(previous) })

		service := coreservices.NewModelService()
		selected := "gpt-4"
		result, err := service.DoInitialize(workflowAssistant(), nil, &selected)
		if err != nil {
			t.Fatalf("DoInitialize: %v", err)
		}
		if result.Model == nil || result.Model.Name != "gpt-4" || result.Model.Provider != "openai" {
			t.Fatalf("model = %+v", result.Model)
		}
	})

	t.Run("keeps the agent file model ahead of the config.yaml selection", func(t *testing.T) {
		service := coreservices.NewModelService()
		state := agentFileStateWithModel("claude-3-haiku")
		selected := "gpt-4"
		result, err := service.DoInitialize(workflowAssistant(), &state, &selected)
		if err != nil {
			t.Fatalf("DoInitialize: %v", err)
		}
		if result.Model == nil || result.Model.Name != "claude-3-haiku" || result.Model.Provider != "anthropic" {
			t.Fatalf("model = %+v", result.Model)
		}
	})

	t.Run("falls back to the default model when the selection is missing", func(t *testing.T) {
		previous := utils.GetPersistedModelName()
		utils.PersistModelName(nil)
		t.Cleanup(func() { utils.PersistModelName(previous) })

		service := coreservices.NewModelService()
		selected := "not-configured"
		result, err := service.DoInitialize(workflowAssistant(), nil, &selected)
		if err != nil {
			t.Fatalf("DoInitialize: %v", err)
		}
		if result.Model == nil || result.Model.Name != "claude-3-sonnet" {
			t.Fatalf("model = %+v", result.Model)
		}
	})
}

func workflowStringPtr(value string) *string { return &value }
