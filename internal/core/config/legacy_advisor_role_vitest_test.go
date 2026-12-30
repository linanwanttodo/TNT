// 旧版 config.json 加载时 advisor 角色分桶测试。
//
// 来源：core/config/legacyAdvisorRole.vitest.ts
package config

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

// advisorTestIDE 是只提供配置加载所需最小方法的 IDE 桩。
type advisorTestIDE struct {
	core.IDE
}

func (m *advisorTestIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return []string{}, nil
}
func (m *advisorTestIDE) ReadFile(ctx context.Context, uri string) (string, error) {
	return "", nil
}
func (m *advisorTestIDE) ShowToast(ctx context.Context, toastType core.ToastType, message string, otherParams ...any) (any, error) {
	return nil, nil
}

func TestPutsAdvisorModelIntoAdvisorBucket(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())

	previousLLMsFromDescription := llmFromDescriptionHook
	previousMCP := mcpManagerSetConnectionsHook
	previousJSONMCP := loadJsonMcpConfigsHook
	previousTools := getBaseToolDefinitionsHook
	previousPlugins := getPluginContributionsHook
	llmFromDescriptionHook = func(ctx context.Context, desc core.JSONModelDescription, uniqueID string, ideSettings core.IdeSettings, llmLogger core.ILLMLogger, completionOptions *core.BaseCompletionOptions) (core.ILLM, error) {
		roles := []core.ModelRole{}
		// 旧版 JSON 模型不带 roles 字段；mock 里通过 tile 注入，与 TS 测试的 mock 注入等价。
		if desc.Title == "reviewer" {
			roles = []core.ModelRole{"advisor"}
		}
		return &ConfiguredLLM{
			Title:      desc.Title,
			ModelName:  desc.Model,
			Provider:   desc.Provider,
			Roles:      roles,
			SourceFile: "config.json",
		}, nil
	}
	mcpManagerSetConnectionsHook = func(options []core.TransportOptions, waitForConnections bool) {}
	loadJsonMcpConfigsHook = func(ctx context.Context, ide core.IDE, silent bool, requestOptions *core.RequestOptions) ([]ConfigValidationError, []core.TransportOptions) {
		return nil, nil
	}
	getBaseToolDefinitionsHook = func() []core.Tool { return []core.Tool{} }
	getPluginContributionsHook = func() *PluginContributions { return nil }
	t.Cleanup(func() {
		llmFromDescriptionHook = previousLLMsFromDescription
		mcpManagerSetConnectionsHook = previousMCP
		loadJsonMcpConfigsHook = previousJSONMCP
		getBaseToolDefinitionsHook = previousTools
		getPluginContributionsHook = previousPlugins
	})

	override := &core.SerializedTntConfig{
		Models: []core.JSONModelDescription{
			{Title: "worker", Provider: "openai", Model: "gpt-4o"},
			{Title: "reviewer", Provider: "openai", Model: "o3"},
		},
	}
	result, err := LoadTntConfigFromJson(
		context.Background(),
		&advisorTestIDE{},
		core.IdeSettings{},
		core.IdeInfo{IdeType: "cli"},
		"test",
		nil,
		override,
	)
	if err != nil {
		t.Fatalf("LoadTntConfigFromJson: %v", err)
	}
	if len(result.Errors) != 0 {
		t.Fatalf("errors = %+v, want none", result.Errors)
	}
	if result.Config == nil {
		t.Fatal("config is nil")
	}
	advisorModels := result.Config.ModelsByRole["advisor"]
	if len(advisorModels) != 1 || llmTitle(advisorModels[0]) != "reviewer" {
		t.Fatalf("advisor bucket = %+v", advisorModels)
	}
	roles := llmRoles(advisorModels[0])
	if len(roles) != 1 || roles[0] != "advisor" {
		t.Fatalf("advisor roles = %v", roles)
	}
}
