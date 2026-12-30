// doLoadConfig 的预读内容旁路测试：带 content 时走 YAML，否则回退 JSON。
//
// 来源：core/config/profile/doLoadConfig.vitest.ts
package profile

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

// mockIDE 仅实现测试路径用到的方法，其余通过嵌入接口占位。
type mockIDE struct {
	core.IDE
	ideInfo     core.IdeInfo
	uniqueID    string
	ideSettings core.IdeSettings
}

func (m *mockIDE) GetIdeInfo(ctx context.Context) (core.IdeInfo, error) {
	return m.ideInfo, nil
}
func (m *mockIDE) GetUniqueID(ctx context.Context) (string, error) { return m.uniqueID, nil }
func (m *mockIDE) GetIdeSettings(ctx context.Context) (core.IdeSettings, error) {
	return m.ideSettings, nil
}
func (m *mockIDE) IsTelemetryEnabled(ctx context.Context) (bool, error) { return true, nil }
func (m *mockIDE) IsWorkspaceRemote(ctx context.Context) (bool, error)  { return true, nil }
func (m *mockIDE) ShowToast(ctx context.Context, toastType core.ToastType, message string, otherParams ...any) (any, error) {
	return nil, nil
}

func stubConfig() *core.TntConfig {
	return &core.TntConfig{
		ModelsByRole:        map[string][]core.ILLM{},
		SelectedModelByRole: map[string]core.ILLM{},
	}
}

func TestUsesYamlWhenPackageIdentifierHasPreReadContent(t *testing.T) {
	yamlCalls, jsonCalls := 0, 0
	originalYaml, originalJSON := LoadTntConfigFromYamlFn, LoadTntConfigFromJSONFn
	defer func() {
		LoadTntConfigFromYamlFn = originalYaml
		LoadTntConfigFromJSONFn = originalJSON
	}()
	LoadTntConfigFromYamlFn = func(ctx context.Context, options YamlLoadOptions) (ConfigResult, error) {
		yamlCalls++
		return ConfigResult{Config: stubConfig()}, nil
	}
	LoadTntConfigFromJSONFn = func(ctx context.Context, options JSONLoadOptions) (ConfigResult, error) {
		jsonCalls++
		return ConfigResult{Config: stubConfig()}, nil
	}

	content := "name: Test\nversion: 1.0.0\nschema: v1\n"
	identifier := PackageIdentifier{
		URIType: "file",
		FileURI: "vscode-remote://wsl+Ubuntu/home/user/.tnt/agents/test.yaml",
		Content: &content,
	}
	ide := &mockIDE{ideInfo: core.IdeInfo{IdeType: "vscode", Name: "VS Code"}}
	_, err := DoLoadConfig(context.Background(), DoLoadConfigOptions{
		IDE:                      ide,
		LLMLogger:                nil,
		ProfileID:                "test-profile",
		OverrideConfigYamlByPath: identifier.FileURI,
		PackageIdentifier:        identifier,
	})
	if err != nil {
		t.Fatal(err)
	}
	if yamlCalls == 0 {
		t.Fatalf("expected YAML loader to be called")
	}
	if jsonCalls != 0 {
		t.Fatalf("JSON loader must not be called")
	}
	_ = coreconfig.ConfigValidationError{}
}

func TestFallsBackToJSONWhenNoContentAndFileMissing(t *testing.T) {
	yamlCalls, jsonCalls := 0, 0
	originalYaml, originalJSON := LoadTntConfigFromYamlFn, LoadTntConfigFromJSONFn
	defer func() {
		LoadTntConfigFromYamlFn = originalYaml
		LoadTntConfigFromJSONFn = originalJSON
	}()
	LoadTntConfigFromYamlFn = func(ctx context.Context, options YamlLoadOptions) (ConfigResult, error) {
		yamlCalls++
		return ConfigResult{Config: stubConfig()}, nil
	}
	LoadTntConfigFromJSONFn = func(ctx context.Context, options JSONLoadOptions) (ConfigResult, error) {
		jsonCalls++
		return ConfigResult{Config: stubConfig()}, nil
	}

	identifier := PackageIdentifier{
		URIType: "file",
		FileURI: "vscode-remote://wsl+Ubuntu/home/user/.tnt/agents/test.yaml",
	}
	ide := &mockIDE{ideInfo: core.IdeInfo{IdeType: "vscode", Name: "VS Code"}}
	_, err := DoLoadConfig(context.Background(), DoLoadConfigOptions{
		IDE:                      ide,
		LLMLogger:                nil,
		ProfileID:                "test-profile",
		OverrideConfigYamlByPath: identifier.FileURI,
		PackageIdentifier:        identifier,
	})
	if err != nil {
		t.Fatal(err)
	}
	if yamlCalls != 0 {
		t.Fatalf("YAML loader must not be called")
	}
	if jsonCalls == 0 {
		t.Fatalf("expected JSON loader to be called")
	}
}
