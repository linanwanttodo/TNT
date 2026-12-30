// 设置模型合并进运行时配置的测试：$secret 解析、同名覆盖、缺密钥告警、
// 删除模型、坏条目与坏文件容错。
//
// 来源：core/settings/settingsModels.vitest.ts
package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	config_yaml "github.com/linanwanttodo/TNT/internal/packages/config_yaml"
)

const settingsModelTestSecret = "sk-settings-model-secret-9876543210"

func baseYamlConfig() config_yaml.AssistantUnrolled {
	return config_yaml.AssistantUnrolled{
		Name: "Agent",
		Models: []config_yaml.ModelConfig{
			{Name: "yaml-model", Provider: "openai", Model: "gpt-x", APIKey: "yaml-key"},
		},
	}
}

func TestMergeSettingsModelsIntoConfig(t *testing.T) {
	newEnv := func(t *testing.T) (globalDir, cwd string) {
		t.Helper()
		globalDir = t.TempDir()
		cwd = t.TempDir()
		return
	}
	writeSettings := func(t *testing.T, globalDir string, value any) {
		t.Helper()
		writeJSONFile(t, filepath.Join(globalDir, "settings.json"), value)
	}

	t.Run("resolves $secret key from shared store", func(t *testing.T) {
		globalDir, cwd := newEnv(t)
		if err := CreateSharedSecretStore(globalDir).Store("model:added-in-settings", settingsModelTestSecret); err != nil {
			t.Fatal(err)
		}
		writeSettings(t, globalDir, map[string]any{
			"model": "added-in-settings",
			"models": []any{
				map[string]any{
					"name":          "added-in-settings",
					"provider":      "deepseek",
					"model":         "deepseek-chat",
					"apiBase":       "https://api.deepseek.example",
					"apiKey":        map[string]any{"$secret": "model:added-in-settings"},
					"roles":         []any{"chat", "bogus"},
					"contextLength": 128000,
				},
			},
		})
		result := MergeSettingsModelsIntoConfig(baseYamlConfig(), MergeSettingsModelsIntoConfigOptions{GlobalDir: globalDir, Cwd: cwd})
		if len(result.Warnings) != 0 {
			t.Fatalf("warnings = %v", result.Warnings)
		}
		if result.DefaultModelName != "added-in-settings" {
			t.Fatalf("default model = %q", result.DefaultModelName)
		}
		mustJSONEqual(t, result.SettingsModelNames, []string{"added-in-settings"})
		var found *config_yaml.ModelConfig
		for i := range result.Config.Models {
			if result.Config.Models[i].Name == "added-in-settings" {
				found = &result.Config.Models[i]
			}
		}
		if found == nil {
			t.Fatal("settings model not found")
		}
		if found.Provider != "deepseek" || found.Model != "deepseek-chat" || found.APIKey != settingsModelTestSecret ||
			found.ContextLength == nil || *found.ContextLength != 128000 || found.SourceFile != "settings.json" {
			t.Fatalf("model = %+v", found)
		}
		mustJSONEqual(t, found.Roles, []string{"chat"})
		survives := false
		for _, model := range result.Config.Models {
			if model.Name == "yaml-model" {
				survives = true
			}
		}
		if !survives {
			t.Fatal("config-file model should survive")
		}
	})

	t.Run("settings entry wins over same-name config model", func(t *testing.T) {
		globalDir, cwd := newEnv(t)
		writeSettings(t, globalDir, map[string]any{
			"models": []any{map[string]any{
				"name": "yaml-model", "provider": "anthropic", "model": "claude-x", "apiKey": "settings-key",
			}},
		})
		result := MergeSettingsModelsIntoConfig(baseYamlConfig(), MergeSettingsModelsIntoConfigOptions{GlobalDir: globalDir, Cwd: cwd})
		if len(result.Config.Models) != 1 {
			t.Fatalf("models = %d, want 1", len(result.Config.Models))
		}
		if result.Config.Models[0].Provider != "anthropic" || result.Config.Models[0].APIKey != "settings-key" {
			t.Fatalf("model = %+v", result.Config.Models[0])
		}
	})

	t.Run("missing $secret warns by name and lists keyless", func(t *testing.T) {
		globalDir, cwd := newEnv(t)
		writeSettings(t, globalDir, map[string]any{
			"models": []any{map[string]any{
				"name": "keyless", "provider": "openai", "model": "gpt-z", "apiKey": map[string]any{"$secret": "model:keyless"},
			}},
		})
		result := MergeSettingsModelsIntoConfig(baseYamlConfig(), MergeSettingsModelsIntoConfigOptions{GlobalDir: globalDir, Cwd: cwd})
		var found *config_yaml.ModelConfig
		for i := range result.Config.Models {
			if result.Config.Models[i].Name == "keyless" {
				found = &result.Config.Models[i]
			}
		}
		if found == nil {
			t.Fatal("keyless model should still be listed")
		}
		if found.APIKey != "" {
			t.Fatalf("apiKey = %q, want empty", found.APIKey)
		}
		joined := strings.Join(result.Warnings, " ")
		if !strings.Contains(joined, "keyless") || strings.Contains(joined, settingsModelTestSecret) {
			t.Fatalf("warnings = %v", result.Warnings)
		}
	})

	t.Run("removeModel clears entry, default, and reports secret", func(t *testing.T) {
		globalDir, cwd := newEnv(t)
		writeSettings(t, globalDir, map[string]any{
			"model": "added-in-settings",
			"models": []any{
				map[string]any{"name": "added-in-settings", "provider": "openai", "model": "gpt-z", "apiKey": map[string]any{"$secret": "model:added-in-settings"}},
				map[string]any{"name": "keep", "provider": "openai", "model": "gpt-y"},
			},
		})
		service := NewSettingsService(SettingsServiceOptions{GlobalDir: globalDir, Cwd: cwd})
		removed, err := service.RemoveModel("added-in-settings")
		if err != nil {
			t.Fatal(err)
		}
		if removed.SecretName != "model:added-in-settings" {
			t.Fatalf("secretName = %q", removed.SecretName)
		}
		raw := readJSONMap(t, filepath.Join(globalDir, "settings.json"))
		models, _ := anySliceOK(raw["models"])
		names := []string{}
		for _, model := range models {
			entry, _ := asRecord(model)
			names = append(names, entry["name"].(string))
		}
		mustJSONEqual(t, names, []string{"keep"})
		if _, exists := raw["model"]; exists {
			t.Fatal("default model should be removed")
		}
		if _, err := service.RemoveModel("added-in-settings"); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("second remove error = %v", err)
		}
	})

	t.Run("skips unusable entries and survives malformed file", func(t *testing.T) {
		globalDir, cwd := newEnv(t)
		writeSettings(t, globalDir, map[string]any{"models": []any{map[string]any{"name": "broken"}}})
		skipped := MergeSettingsModelsIntoConfig(baseYamlConfig(), MergeSettingsModelsIntoConfigOptions{GlobalDir: globalDir, Cwd: cwd})
		names := []string{}
		for _, model := range skipped.Config.Models {
			names = append(names, model.Name)
		}
		mustJSONEqual(t, names, []string{"yaml-model"})
		if !strings.Contains(strings.Join(skipped.Warnings, " "), "broken") {
			t.Fatalf("warnings = %v", skipped.Warnings)
		}
		if err := os.WriteFile(filepath.Join(globalDir, "settings.json"), []byte("{oops"), 0o644); err != nil {
			t.Fatal(err)
		}
		malformed := MergeSettingsModelsIntoConfig(baseYamlConfig(), MergeSettingsModelsIntoConfigOptions{GlobalDir: globalDir, Cwd: cwd})
		names = []string{}
		for _, model := range malformed.Config.Models {
			names = append(names, model.Name)
		}
		mustJSONEqual(t, names, []string{"yaml-model"})
	})
}
