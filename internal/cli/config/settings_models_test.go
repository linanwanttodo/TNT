// settings 模型合并进运行时模型表的测试。
//
// 来源：extensions/cli/src/config/settingsModels.test.ts
package config

import (
	"encoding/json"
	"os"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	coresettings "github.com/linanwanttodo/TNT/internal/core/settings"
)

func settingsEmptyConfig() map[string]any {
	return map[string]any{
		"name":    "Agent",
		"version": "0.0.1",
		"schema":  "v1",
		"models": []any{
			map[string]any{
				"name":     "yaml-model",
				"provider": "openai",
				"model":    "gpt-x",
				"apiKey":   "yaml-key",
			},
		},
	}
}

func settingsModelsByName(merged map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	models, _ := merged["models"].([]any)
	for _, item := range models {
		if record, ok := item.(map[string]any); ok {
			if name, ok := record["name"].(string); ok {
				out[name] = record
			}
		}
	}
	return out
}

func TestSettingsModelsInCLIRuntimeTable(t *testing.T) {
	setup := func(t *testing.T) {
		t.Helper()
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		t.Setenv("HOME", t.TempDir())
		t.Setenv("TNT_DISABLE_SETTINGS_MIGRATION", "1")
	}
	writeSettings := func(t *testing.T, value any) {
		t.Helper()
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(coreconfig.SettingsPath(""), encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("merges settings models with $env and provider-fallback keys", func(t *testing.T) {
		setup(t)
		t.Setenv("TNT_TEST_MODEL_KEY", "env-resolved-key")
		writeSettings(t, map[string]any{
			"model": "settings-model",
			"providers": map[string]any{
				"deepseek": map[string]any{
					"apiBase": "https://api.deepseek.example",
					"apiKey":  map[string]any{"$env": "TNT_TEST_MODEL_KEY"},
				},
			},
			"models": []any{
				map[string]any{
					"name":          "settings-model",
					"provider":      "deepseek",
					"model":         "deepseek-chat",
					"roles":         []any{"chat", "bogus-role"},
					"contextLength": 128000,
				},
				map[string]any{
					"name":     "plain-model",
					"provider": "openai",
					"model":    "gpt-y",
					"apiKey":   "plain-key",
					"apiBase":  "https://api.openai.example",
				},
			},
		})
		merged, err := coreconfig.MergeSettingsModels(settingsEmptyConfig(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		byName := settingsModelsByName(merged)
		if byName["yaml-model"]["apiKey"] != "yaml-key" {
			t.Fatalf("yaml model key lost: %v", byName["yaml-model"])
		}
		settingsModel := byName["settings-model"]
		if settingsModel["provider"] != "deepseek" || settingsModel["model"] != "deepseek-chat" ||
			settingsModel["apiBase"] != "https://api.deepseek.example" ||
			settingsModel["apiKey"] != "env-resolved-key" {
			t.Fatalf("unexpected settings model: %v", settingsModel)
		}
		if roles, _ := settingsModel["roles"].([]any); len(roles) != 1 || roles[0] != "chat" {
			t.Fatalf("invalid role should be dropped: %v", settingsModel["roles"])
		}
		if byName["plain-model"]["apiKey"] != "plain-key" {
			t.Fatalf("plain model key lost: %v", byName["plain-model"])
		}
	})

	t.Run("settings entry wins over a same-name config.yaml model", func(t *testing.T) {
		setup(t)
		writeSettings(t, map[string]any{
			"models": []any{
				map[string]any{
					"name":     "yaml-model",
					"provider": "anthropic",
					"model":    "claude-x",
					"apiKey":   "settings-key",
				},
			},
		})
		merged, err := coreconfig.MergeSettingsModels(settingsEmptyConfig(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		models, _ := merged["models"].([]any)
		if len(models) != 1 {
			t.Fatalf("expected 1 model, got %d", len(models))
		}
		record, _ := models[0].(map[string]any)
		if record["provider"] != "anthropic" || record["model"] != "claude-x" || record["apiKey"] != "settings-key" {
			t.Fatalf("settings entry should win: %v", record)
		}
	})

	t.Run("$secret model resolves its key from the shared secret store", func(t *testing.T) {
		setup(t)
		store := coresettings.CreateSharedSecretStore(os.Getenv("TNT_GLOBAL_DIR"))
		if err := store.Store("model:secret-model", "shared-secret-key"); err != nil {
			t.Fatal(err)
		}
		writeSettings(t, map[string]any{
			"models": []any{
				map[string]any{
					"name":     "secret-model",
					"provider": "openai",
					"model":    "gpt-z",
					"apiKey":   map[string]any{"$secret": "model:secret-model"},
				},
			},
		})
		merged, err := coreconfig.MergeSettingsModels(settingsEmptyConfig(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		model := settingsModelsByName(merged)["secret-model"]
		if model["apiKey"] != "shared-secret-key" {
			t.Fatalf("secret not resolved: %v", model)
		}
	})

	t.Run("a $secret missing from the shared store is listed keyless", func(t *testing.T) {
		setup(t)
		writeSettings(t, map[string]any{
			"models": []any{
				map[string]any{
					"name":     "secret-model",
					"provider": "openai",
					"model":    "gpt-z",
					"apiKey":   map[string]any{"$secret": "model:secret-model"},
				},
			},
		})
		merged, err := coreconfig.MergeSettingsModels(settingsEmptyConfig(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		model := settingsModelsByName(merged)["secret-model"]
		if model == nil {
			t.Fatal("model should still be listed")
		}
		if _, hasKey := model["apiKey"]; hasKey && model["apiKey"] != "" {
			t.Fatalf("key should be absent: %v", model)
		}
	})

	t.Run("skips a settings model without provider/model", func(t *testing.T) {
		setup(t)
		writeSettings(t, map[string]any{"models": []any{map[string]any{"name": "broken"}}})
		merged, err := coreconfig.MergeSettingsModels(settingsEmptyConfig(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if len(settingsModelsByName(merged)) != 1 || settingsModelsByName(merged)["yaml-model"] == nil {
			t.Fatalf("broken entry should be skipped: %v", merged["models"])
		}
	})
}
