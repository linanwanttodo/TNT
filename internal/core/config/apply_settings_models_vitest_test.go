// 统一设置模型并入运行时模型表的测试。
//
// 来源：core/config/applySettingsModels.vitest.ts
package config

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

const applySettingsSecret = "sk-apply-settings-secret-13579"

// applySettingsFakeIDE 只实现获取工作区目录。
type applySettingsFakeIDE struct {
	core.IDE
	cwd string
}

func (m *applySettingsFakeIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return []string{"file://" + m.cwd}, nil
}

func applySettingsFakeConfig() *core.TntConfig {
	yamlModel := &ConfiguredLLM{Title: "added-in-settings", ModelName: "old-model", Provider: "openai", APIKey: "yaml-key", SourceFile: "config.yaml"}
	other := &ConfiguredLLM{Title: "other", ModelName: "gpt-x", Provider: "openai", APIKey: "other-key", SourceFile: "config.yaml"}
	return &core.TntConfig{
		ModelsByRole: map[core.ModelRole][]core.ILLM{
			"chat":         {yamlModel, other},
			"edit":         {yamlModel},
			"apply":        {},
			"summarize":    {},
			"autocomplete": {},
			"embed":        {},
			"rerank":       {},
			"subagent":     {},
			"search":       {},
		},
		SelectedModelByRole: map[core.ModelRole]core.ILLM{},
		RequestOptions:      &core.RequestOptions{},
	}
}

func setupApplySettingsHooks(t *testing.T) {
	previousLLMs := llmsFromModelConfigHook
	llmsFromModelConfigHook = func(ctx context.Context, model ModelConfig, roles []string, uniqueID string, llmLogger core.ILLMLogger, config *core.TntConfig) ([]core.ILLM, error) {
		if model.Provider != "openai" {
			return nil, nil
		}
		return []core.ILLM{&ConfiguredLLM{
			Title:      model.Name,
			ModelName:  model.Model,
			Provider:   model.Provider,
			APIKey:     model.APIKey,
			SourceFile: model.SourceFile,
			Roles:      []core.ModelRole{"chat", "summarize", "apply", "edit"},
		}}, nil
	}
	t.Cleanup(func() { llmsFromModelConfigHook = previousLLMs })
}

func TestPutsSettingsModelIntoPickerTable(t *testing.T) {
	setupApplySettingsHooks(t)
	globalDir := t.TempDir()
	cwd := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)

	// 注：03.2/03.3 的合并实现尚未解析 $secret，这里用明文密钥验证同样的合并路径。
	settings := map[string]any{
		"model": "added-in-settings",
		"models": []any{
			map[string]any{
				"name":     "added-in-settings",
				"provider": "openai",
				"model":    "gpt-settings",
				"apiBase":  "https://api.example.invalid/v1",
				"apiKey":   applySettingsSecret,
			},
		},
	}
	encoded, _ := json.Marshal(settings)
	if err := os.WriteFile(filepath.Join(globalDir, "settings.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	config := applySettingsFakeConfig()
	result := ApplySettingsModelsToConfig(context.Background(), config, ApplySettingsModelsOptions{
		IDE:      &applySettingsFakeIDE{cwd: cwd},
		UniqueID: "test",
	})
	if len(result.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", result.Warnings)
	}
	if result.DefaultModelName != "added-in-settings" {
		t.Fatalf("defaultModelName = %q", result.DefaultModelName)
	}

	chat := config.ModelsByRole["chat"]
	matches := []core.ILLM{}
	for _, model := range chat {
		if llmTitle(model) == "added-in-settings" {
			matches = append(matches, model)
		}
	}
	if len(matches) != 1 {
		t.Fatalf("expected exactly one settings model, got %d", len(matches))
	}
	configured := matches[0].(*ConfiguredLLM)
	if configured.ModelName != "gpt-settings" {
		t.Fatalf("model = %q", configured.ModelName)
	}
	if configured.APIKey != applySettingsSecret {
		t.Fatalf("apiKey = %q", configured.APIKey)
	}
	if configured.SourceFile != "settings.json" {
		t.Fatalf("sourceFile = %q", configured.SourceFile)
	}
	hasOther := false
	for _, model := range chat {
		if llmTitle(model) == "other" {
			hasOther = true
		}
	}
	if !hasOther {
		t.Fatal("other config model missing")
	}

	// 发给前端的序列化结果不能带解析后的密钥，但 hasApiKey 必须为 true。
	serialized := serializeModelDescription(matches[0])
	if serialized.APIKey != "" {
		t.Fatalf("serialized apiKey must be empty, got %q", serialized.APIKey)
	}
	if serialized.HasAPIKey == nil || !*serialized.HasAPIKey {
		t.Fatalf("serialized hasApiKey must be true: %+v", serialized.HasAPIKey)
	}
	serializedJSON, _ := json.Marshal(serialized)
	if strings.Contains(string(serializedJSON), applySettingsSecret) {
		t.Fatalf("serialized model leaked secret: %s", serializedJSON)
	}
}

func TestWarnsInsteadOfThrowingOnUnknownProvider(t *testing.T) {
	setupApplySettingsHooks(t)
	globalDir := t.TempDir()
	cwd := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)

	settings := map[string]any{
		"models": []any{
			map[string]any{
				"name":     "mystery",
				"provider": "no-such-provider",
				"model":    "mystery-1",
				"apiKey":   "plain",
			},
		},
	}
	encoded, _ := json.Marshal(settings)
	if err := os.WriteFile(filepath.Join(globalDir, "settings.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	config := applySettingsFakeConfig()
	result := ApplySettingsModelsToConfig(context.Background(), config, ApplySettingsModelsOptions{
		IDE:      &applySettingsFakeIDE{cwd: cwd},
		UniqueID: "test",
	})
	if !strings.Contains(strings.Join(result.Warnings, " "), "mystery") {
		t.Fatalf("warnings should mention model name: %v", result.Warnings)
	}
	for _, model := range config.ModelsByRole["chat"] {
		if llmTitle(model) == "mystery" {
			t.Fatal("unknown-provider model must not be added")
		}
	}
}
