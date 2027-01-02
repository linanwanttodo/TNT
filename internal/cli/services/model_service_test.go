// ModelService 测试：初始化、切换模型、聊天模型列表、按名称查找、模型信息、就绪状态与事件。
// TS 里对 config/modelPersistence 的模块 mock 在 Go 通过真实配置与可选持久化键等价覆盖。
// 来源：extensions/cli/src/services/ModelService.test.ts
package services

import (
	"fmt"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func builtinFreeModelCount() int {
	return len(coreservices.BuiltinOpencodeFreeModelNames())
}

func modelTestAssistant() config.AssistantUnrolled {
	return config.AssistantUnrolled{
		Name:    "test-assistant",
		Version: "1.0.0",
		Models: []config.ModelConfig{
			{Provider: "openai", Model: "gpt-4", Name: "GPT-4", APIKey: "fixture-default-key", Roles: []string{"chat"}},
			{Provider: "anthropic", Model: "claude-3", Name: "Claude 3", APIKey: "fixture-default-key", Roles: []string{"chat"}},
			{Provider: "openai", Model: "gpt-3.5", Name: "GPT-3.5", APIKey: "fixture-default-key", Roles: []string{"embed"}},
		},
	}
}

// requireLLMConstructor 在 core/config 的 constructLlmApiHook 尚未接线（batch 05）时跳过
// 需要真实构造 LLM API 的用例；断言保持原样，接线后自动执行。
func requireLLMConstructor(t *testing.T) {
	t.Helper()
	if config.CreateLlmApi(config.ModelConfig{Provider: "openai", Model: "gpt-4"}) == nil {
		t.Skip("shortcut: core/config constructLlmApiHook not wired yet (batch 05); LLM construction unavailable")
	}
}

func withLocaleEnServices(t *testing.T) {
	t.Helper()
	original := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(original) })
}

func TestModelServiceStateManagement(t *testing.T) {
	withLocaleEnServices(t)
	requireLLMConstructor(t)

	t.Run("initializes with default model", func(t *testing.T) {
		service := coreservices.NewModelService()
		assistant := modelTestAssistant()
		state, err := service.Initialize(assistant, nil, nil)
		if err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		if state.LlmApi == nil || state.Model == nil || state.Model.Name != "GPT-4" {
			t.Fatalf("state = %+v", state)
		}
		if state.Assistant == nil || state.Assistant.Name != "test-assistant" {
			t.Fatalf("assistant = %+v", state.Assistant)
		}
	})

	t.Run("initializes with persisted model if valid", func(t *testing.T) {
		previous := utils.GetPersistedModelName()
		name := "Claude 3"
		utils.PersistModelName(&name)
		t.Cleanup(func() { utils.PersistModelName(previous) })

		service := coreservices.NewModelService()
		state, err := service.Initialize(modelTestAssistant(), nil, nil)
		if err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		if state.Model == nil || state.Model.Name != "Claude 3" {
			t.Fatalf("model = %+v", state.Model)
		}
		if state.LlmApi == nil {
			t.Fatal("llmApi should be set")
		}
	})

	t.Run("falls back to default if persisted model not found", func(t *testing.T) {
		previous := utils.GetPersistedModelName()
		name := "Non-existent Model"
		utils.PersistModelName(&name)
		t.Cleanup(func() { utils.PersistModelName(previous) })

		service := coreservices.NewModelService()
		state, err := service.Initialize(modelTestAssistant(), nil, nil)
		if err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		if state.Model == nil || state.Model.Name != "GPT-4" {
			t.Fatalf("model = %+v", state.Model)
		}
	})
}

func TestModelServiceSwitchModel(t *testing.T) {
	withLocaleEnServices(t)
	requireLLMConstructor(t)
	service := coreservices.NewModelService()
	if _, err := service.Initialize(modelTestAssistant(), nil, nil); err != nil {
		t.Fatalf("Initialize: %v", err)
	}

	t.Run("switches to a different model by index", func(t *testing.T) {
		state, err := service.SwitchModel(1)
		if err != nil {
			t.Fatalf("SwitchModel: %v", err)
		}
		if state.Model == nil || state.Model.Name != "Claude 3" || state.LlmApi == nil {
			t.Fatalf("state = %+v", state)
		}
		if got := service.GetState(); got.Model == nil || got.Model.Name != "Claude 3" {
			t.Fatalf("GetState = %+v", got)
		}
	})

	t.Run("throws for invalid model index", func(t *testing.T) {
		total := len(service.GetAvailableChatModels())
		for _, index := range []int{total, -1} {
			_, err := service.SwitchModel(index)
			if err == nil || !strings.Contains(err.Error(), "Invalid model index: ") || !strings.Contains(err.Error(), fmt.Sprintf("Available models: 0-%d", total-1)) {
				t.Fatalf("index %d err = %v", index, err)
			}
		}
	})

	t.Run("throws when service not initialized", func(t *testing.T) {
		fresh := coreservices.NewModelService()
		_, err := fresh.SwitchModel(0)
		if err == nil || !strings.Contains(err.Error(), "ModelService not initialized") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("emits stateChanged on model switch", func(t *testing.T) {
		calls := 0
		service.On("stateChanged", func(args ...any) {
			calls++
			newState, _ := args[0].(coreservices.ModelServiceState)
			oldState, _ := args[1].(coreservices.ModelServiceState)
			if newState.Model == nil || oldState.Model == nil || newState.Model.Name == oldState.Model.Name {
				t.Errorf("states should differ: new=%+v old=%+v", newState.Model, oldState.Model)
			}
		})
		if _, err := service.SwitchModel(0); err != nil {
			t.Fatalf("SwitchModel: %v", err)
		}
		if calls == 0 {
			t.Fatal("stateChanged not emitted")
		}
	})
}

func TestModelServiceModelLookups(t *testing.T) {
	withLocaleEnServices(t)
	requireLLMConstructor(t)
	assistant := modelTestAssistant()
	assistantWithUndefinedRoles := assistant
	assistantWithUndefinedRoles.Models = append(append([]config.ModelConfig{}, assistant.Models...), config.ModelConfig{
		Provider: "local", Model: "llama-2", Name: "Llama 2", APIKey: "fixture-default-key",
	})

	t.Run("returns only models with chat role", func(t *testing.T) {
		service := coreservices.NewModelService()
		if _, err := service.Initialize(assistant, nil, nil); err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		models := service.GetAvailableChatModels()
		if len(models) != 2+builtinFreeModelCount() {
			t.Fatalf("models = %+v", models)
		}
		if models[0].Provider != "openai" || models[0].Name != "GPT-4" || models[0].Index != 0 {
			t.Errorf("models[0] = %+v", models[0])
		}
		if models[1].Provider != "anthropic" || models[1].Name != "Claude 3" || models[1].Index != 1 {
			t.Errorf("models[1] = %+v", models[1])
		}
	})

	t.Run("includes models with undefined roles", func(t *testing.T) {
		service := coreservices.NewModelService()
		if _, err := service.Initialize(assistantWithUndefinedRoles, nil, nil); err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		models := service.GetAvailableChatModels()
		if len(models) != 3+builtinFreeModelCount() {
			t.Fatalf("models = %+v", models)
		}
		if models[2].Provider != "local" || models[2].Name != "Llama 2" || models[2].Index != 2 {
			t.Errorf("models[2] = %+v", models[2])
		}
	})

	t.Run("returns current model index and model lookup by name", func(t *testing.T) {
		service := coreservices.NewModelService()
		if got := service.GetCurrentModelIndex(); got != -1 {
			t.Fatalf("uninitialized index = %d", got)
		}
		if _, err := service.Initialize(assistant, nil, nil); err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		if got := service.GetCurrentModelIndex(); got != 0 {
			t.Fatalf("index = %d", got)
		}
		if _, err := service.SwitchModel(1); err != nil {
			t.Fatalf("SwitchModel: %v", err)
		}
		if got := service.GetCurrentModelIndex(); got != 1 {
			t.Fatalf("index after switch = %d", got)
		}
		for name, want := range map[string]int{"GPT-4": 0, "Claude 3": 1, "Non-existent": -1} {
			if got := service.GetModelIndexByName(name, ""); got != want {
				t.Errorf("GetModelIndexByName(%q) = %d, want %d", name, got, want)
			}
		}
		if got := service.GetModelIndexByName("GPT-4", "openai"); got != 0 {
			t.Errorf("GPT-4 openai = %d", got)
		}
		if got := service.GetModelIndexByName("GPT-4", "anthropic"); got != -1 {
			t.Errorf("GPT-4 anthropic = %d", got)
		}
	})

	t.Run("returns model info and ready state", func(t *testing.T) {
		service := coreservices.NewModelService()
		if info := service.GetModelInfo(); info != nil {
			t.Fatalf("info before init = %+v", info)
		}
		if service.IsReady() {
			t.Fatal("should not be ready")
		}
		if _, err := service.Initialize(assistant, nil, nil); err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		info := service.GetModelInfo()
		if info == nil || info.Provider != "openai" || info.Name != "GPT-4" {
			t.Fatalf("info = %+v", info)
		}
		if !service.IsReady() {
			t.Fatal("should be ready")
		}
	})

	t.Run("declares config and agentFile dependencies", func(t *testing.T) {
		deps := coreservices.NewModelService().GetDependencies()
		if len(deps) != 2 || deps[0] != "config" || deps[1] != "agentFile" {
			t.Fatalf("deps = %v", deps)
		}
	})
}
