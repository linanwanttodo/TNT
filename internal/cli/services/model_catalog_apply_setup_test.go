// add-model 界面应用 provider setup 的行为测试：新增/更新模型并切换过去。
// 来源：extensions/cli/src/services/modelCatalog.applySetup.test.ts
package services

import (
	"strings"
	"testing"

	cliConfig "github.com/linanwanttodo/TNT/internal/cli/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

type applySetupMocks struct {
	*modelCatalogMocks
	declared    []DeclaredModel
	addCalls    []ModelConfigInput
	updateCalls []struct {
		name  string
		patch ModelConfigPatch
	}
	list []coreservices.ChatModelInfo
}

func setupApplySetupMocks(t *testing.T) *applySetupMocks {
	t.Helper()
	base := setupModelCatalogMocks(t)
	m := &applySetupMocks{modelCatalogMocks: base}
	i18n.SetLocale(i18n.LocaleEn)

	origRead := modelCatalogReadDeclaredFn
	origAdd := modelCatalogAddDeclaredFn
	origUpdate := modelCatalogUpdateDeclaredFn
	t.Cleanup(func() {
		modelCatalogReadDeclaredFn = origRead
		modelCatalogAddDeclaredFn = origAdd
		modelCatalogUpdateDeclaredFn = origUpdate
	})

	modelCatalogReadDeclaredFn = func() ([]DeclaredModel, error) { return m.declared, nil }
	modelCatalogAddDeclaredFn = func(input ModelConfigInput) (ModelConfigMutationResult, error) {
		m.addCalls = append(m.addCalls, input)
		return ModelConfigMutationResult{}, nil
	}
	modelCatalogUpdateDeclaredFn = func(name string, patch ModelConfigPatch) (ModelConfigMutationResult, error) {
		m.updateCalls = append(m.updateCalls, struct {
			name  string
			patch ModelConfigPatch
		}{name: name, patch: patch})
		return ModelConfigMutationResult{}, nil
	}
	modelCatalogListFn = func() []coreservices.ChatModelInfo { return m.list }
	modelCatalogCurrentIndexFn = func() int { return 0 }
	modelCatalogModelInfoFn = func() *struct{ Provider, Name string } {
		return &struct{ Provider, Name string }{Provider: "openai", Name: "gpt-4o"}
	}
	return m
}

func applySetupFixture() cliConfig.ProviderSetup {
	return cliConfig.ProviderSetup{
		Protocol: "openai-chat-completions",
		APIBase:  "https://api.example.com/v1",
		APIKey:   "sk-test",
		Model:    "gpt-4o",
	}
}

func listedModels(names ...string) []coreservices.ChatModelInfo {
	out := make([]coreservices.ChatModelInfo, len(names))
	for i, name := range names {
		out[i] = coreservices.ChatModelInfo{Provider: "openai", Name: name, Index: i}
	}
	return out
}

func TestApplyProviderSetup(t *testing.T) {
	t.Run("adds a model that is not declared yet and switches to it", func(t *testing.T) {
		m := setupApplySetupMocks(t)
		m.list = listedModels("gpt-4o")

		result, err := ApplyProviderSetup(applySetupFixture())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(m.addCalls) != 1 || m.addCalls[0].Name != "gpt-4o" || m.addCalls[0].Model != "gpt-4o" {
			t.Fatalf("unexpected add calls: %+v", m.addCalls)
		}
		if len(m.updateCalls) != 0 {
			t.Fatalf("update should not be called")
		}
		if m.writtenName != "gpt-4o" {
			t.Fatalf("expected switch to gpt-4o, wrote %q", m.writtenName)
		}
		if len(result.Models) != 1 || result.Models[0] != "gpt-4o" {
			t.Fatalf("unexpected models: %v", result.Models)
		}
		if result.Selected == nil || *result.Selected != "gpt-4o" {
			t.Fatalf("unexpected selected: %v", result.Selected)
		}
	})

	// 重新运行向导修正 URL 或 key 过去会因重名失败，并被记录后关闭界面。
	t.Run("updates an existing entry instead of failing on its name", func(t *testing.T) {
		m := setupApplySetupMocks(t)
		m.declared = []DeclaredModel{
			{Name: "gpt-4o", Roles: []string{"edit"}, ContextLength: intPtr(32_000)},
		}
		m.list = listedModels("gpt-4o")

		result, err := ApplyProviderSetup(applySetupFixture())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(m.updateCalls) != 1 {
			t.Fatalf("expected one update, got %d", len(m.updateCalls))
		}
		call := m.updateCalls[0]
		if call.name != "gpt-4o" {
			t.Fatalf("expected update for gpt-4o, got %q", call.name)
		}
		if call.patch.Model == nil || *call.patch.Model != "gpt-4o" ||
			call.patch.Provider == nil || *call.patch.Provider != "openai" ||
			call.patch.APIBase == nil || *call.patch.APIBase != "https://api.example.com/v1" ||
			call.patch.APIKey == nil || *call.patch.APIKey != "sk-test" {
			t.Fatalf("unexpected patch: %+v", call.patch)
		}
		if len(call.patch.Roles) != 2 || call.patch.Roles[0] != "edit" || call.patch.Roles[1] != "chat" {
			t.Fatalf("unexpected roles: %v", call.patch.Roles)
		}
		if call.patch.ContextLength != nil {
			t.Fatalf("context length must not be overwritten")
		}
		if len(m.addCalls) != 0 {
			t.Fatalf("add should not be called")
		}
		if result.Selected == nil || *result.Selected != "gpt-4o" {
			t.Fatalf("unexpected selected: %v", result.Selected)
		}
	})

	t.Run("registers a name typed twice only once", func(t *testing.T) {
		m := setupApplySetupMocks(t)
		m.list = listedModels("gpt-4o")

		setup := applySetupFixture()
		setup.Model = "gpt-4o gpt-4o"
		if _, err := ApplyProviderSetup(setup); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(m.addCalls) != 1 {
			t.Fatalf("expected one add, got %d", len(m.addCalls))
		}
	})

	t.Run("says the process did not pick the model up instead of closing quietly", func(t *testing.T) {
		m := setupApplySetupMocks(t)
		m.list = listedModels("claude")

		_, err := ApplyProviderSetup(applySetupFixture())
		if err == nil {
			t.Fatalf("expected error")
		}
		if !strings.Contains(err.Error(), "Restart tnt to use the new model") {
			t.Fatalf("unexpected error: %v", err)
		}
		if m.writtenName != "" {
			t.Fatalf("switch should not be called")
		}
	})
}

func intPtr(v int) *int { return &v }
