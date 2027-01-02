// ModelService 直接测试：未初始化切换报错、非代理模型切换与无效索引。
// 来源：extensions/cli/src/services/ModelService.direct.test.ts
package services

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/config"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func directTestAssistant() config.AssistantUnrolled {
	return config.AssistantUnrolled{
		Name:    "Test Assistant",
		Version: "1.0.0",
		Models: []config.ModelConfig{
			{Name: "claude-3.5-sonnet", Provider: "anthropic", Model: "claude-3.5-sonnet", APIKey: "fixture-anthropic-key", Roles: []string{"chat"}},
			{Name: "GPT-4", Provider: "openai", Model: "gpt-4", APIKey: "fixture-openai-key", Roles: []string{"chat"}},
		},
	}
}

func TestModelServiceDirect(t *testing.T) {
	withLocaleEnServices(t)
	requireLLMConstructor(t)

	t.Run("throws when switching without initialization", func(t *testing.T) {
		service := coreservices.NewModelService()
		if got := service.GetCurrentModelIndex(); got != -1 {
			t.Fatalf("index = %d", got)
		}
		_, err := service.SwitchModel(0)
		if err == nil || err.Error() != "ModelService not initialized - assistant data missing" {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("handles model switching for non-proxy models", func(t *testing.T) {
		service := coreservices.NewModelService()
		assistant := directTestAssistant()
		initial, err := service.Initialize(assistant, nil, nil)
		if err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		if initial.Assistant == nil || initial.Assistant.Name != "Test Assistant" {
			t.Fatalf("assistant = %+v", initial.Assistant)
		}
		if initial.Model == nil || initial.Model.Name != "claude-3.5-sonnet" {
			t.Fatalf("model = %+v", initial.Model)
		}
		switched, err := service.SwitchModel(1)
		if err != nil {
			t.Fatalf("SwitchModel: %v", err)
		}
		if switched.Model == nil || switched.Model.Name != "GPT-4" {
			t.Fatalf("switched = %+v", switched)
		}
		if switched.Assistant == nil || switched.Assistant.Name != "Test Assistant" {
			t.Fatalf("assistant = %+v", switched.Assistant)
		}
		info := service.GetModelInfo()
		if info == nil || info.Name != "GPT-4" || info.Provider != "openai" {
			t.Fatalf("info = %+v", info)
		}
	})

	t.Run("successfully switches model after proper initialization", func(t *testing.T) {
		service := coreservices.NewModelService()
		assistant := config.AssistantUnrolled{
			Name: "Test Assistant", Version: "1.0.0",
			Models: []config.ModelConfig{
				{Name: "GPT-4", Provider: "openai", Model: "gpt-4", APIKey: "fixture-one-key", Roles: []string{"chat"}},
				{Name: "GPT-3.5", Provider: "openai", Model: "gpt-3.5-turbo", APIKey: "fixture-two-key", Roles: []string{"chat"}},
			},
		}
		initial, err := service.Initialize(assistant, nil, nil)
		if err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		models := service.GetAvailableChatModels()
		if len(models) != 2+builtinFreeModelCount() {
			t.Fatalf("models = %+v", models)
		}
		if initial.Model == nil || initial.Model.Name != "GPT-4" {
			t.Fatalf("initial model = %+v", initial.Model)
		}
		if _, err := service.SwitchModel(1); err != nil {
			t.Fatalf("SwitchModel: %v", err)
		}
		if service.GetCurrentModelIndex() != 1 {
			t.Fatalf("index = %d", service.GetCurrentModelIndex())
		}
		info := service.GetModelInfo()
		if info == nil || info.Name != "GPT-3.5" {
			t.Fatalf("info = %+v", info)
		}
	})

	t.Run("handles switching to invalid model index", func(t *testing.T) {
		service := coreservices.NewModelService()
		assistant := config.AssistantUnrolled{
			Name: "Test Assistant", Version: "1.0.0",
			Models: []config.ModelConfig{
				{Name: "GPT-4", Provider: "openai", Model: "gpt-4", APIKey: "fixture-default-key"},
			},
		}
		if _, err := service.Initialize(assistant, nil, nil); err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		_, err := service.SwitchModel(len(service.GetAvailableChatModels()))
		if err == nil || !strings.Contains(err.Error(), "Invalid model index") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("switches model when initialized and reports ready", func(t *testing.T) {
		service := coreservices.NewModelService()
		assistant := config.AssistantUnrolled{
			Name: "Test Assistant", Version: "1.0.0",
			Models: []config.ModelConfig{
				{Name: "GPT-4", Provider: "openai", Model: "gpt-4", APIKey: "fixture-one-key", Roles: []string{"chat"}},
				{Name: "GPT-3.5", Provider: "openai", Model: "gpt-3.5-turbo", APIKey: "fixture-two-key", Roles: []string{"chat"}},
			},
		}
		if _, err := service.Initialize(assistant, nil, nil); err != nil {
			t.Fatalf("Initialize: %v", err)
		}
		if !service.IsReady() || service.GetCurrentModelIndex() != 0 {
			t.Fatalf("ready=%v index=%d", service.IsReady(), service.GetCurrentModelIndex())
		}
		next, err := service.SwitchModel(1)
		if err != nil {
			t.Fatalf("SwitchModel: %v", err)
		}
		if service.GetCurrentModelIndex() != 1 || next.Model == nil || next.Model.Name != "GPT-3.5" {
			t.Fatalf("next = %+v", next)
		}
		info := service.GetModelInfo()
		if info == nil || info.Provider != "openai" || info.Name != "GPT-3.5" {
			t.Fatalf("info = %+v", info)
		}
	})
}
