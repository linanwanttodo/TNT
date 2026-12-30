// 旧 config.yaml 模型聚合测试。
//
// 来源：core/settings/legacyConfigModels.vitest.ts
package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func tempGlobalDir(t *testing.T, configYaml string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(configYaml), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestMergeLegacyConfigModels(t *testing.T) {
	t.Run("brings models only in config.yaml into settings view", func(t *testing.T) {
		dir := tempGlobalDir(t, `name: TNT
model: from-yaml
models:
  - name: cli-deepseek
    provider: deepseek
    model: deepseek-chat
`)
		merged := MergeLegacyConfigModels(map[string]any{
			"models": []any{map[string]any{"name": "from-settings", "provider": "openai"}},
		}, dir)
		models, _ := anySliceOK(merged["models"])
		names := []string{}
		for _, model := range models {
			entry, _ := asRecord(model)
			names = append(names, entry["name"].(string))
		}
		mustJSONEqual(t, names, []string{"cli-deepseek", "from-settings"})
		mustJSONEqual(t, merged["model"], "from-yaml")
	})

	t.Run("settings entries win by name", func(t *testing.T) {
		dir := tempGlobalDir(t, `models:
  - name: deepseek
    provider: deepseek
    model: legacy-model
`)
		merged := MergeLegacyConfigModels(map[string]any{
			"models": []any{map[string]any{"name": "deepseek", "provider": "deepseek", "model": "settings-model"}},
		}, dir)
		mustJSONEqual(t, merged["models"], []any{
			map[string]any{"name": "deepseek", "provider": "deepseek", "model": "settings-model"},
		})
	})

	t.Run("missing config.yaml degrades to settings entries", func(t *testing.T) {
		dir := t.TempDir()
		mustJSONEqual(t, ReadLegacyConfigModels(dir), LegacyConfigModels{})
		settings := map[string]any{"models": []any{map[string]any{"name": "only"}}, "model": "only"}
		mustJSONEqual(t, MergeLegacyConfigModels(settings, dir), settings)
	})
}
