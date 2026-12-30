// settingsState 畸形 settings.json 测试：损坏文件拒绝覆盖，合法文件保留其它键。
//
// 来源：extensions/cli/src/config/settingsState.test.ts
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

func TestSettingsStateMalformedSettings(t *testing.T) {
	setup := func(t *testing.T) string {
		t.Helper()
		root := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", root)
		t.Setenv("TNT_DISABLE_SETTINGS_MIGRATION", "1")
		return filepath.Join(root, "settings.json")
	}

	t.Run("refuses to overwrite a malformed file on toggle write", func(t *testing.T) {
		settingsFile := setup(t)
		original := "{ broken json, keep me"
		if err := os.WriteFile(settingsFile, []byte(original), 0o644); err != nil {
			t.Fatal(err)
		}
		if value, found := coreconfig.ReadSettingsSection("memory"); found || value != nil {
			t.Fatalf("expected missing section, got %v %v", value, found)
		}
		coreconfig.WriteSettingsSection("memory", map[string]any{"enabled": false})
		raw, _ := os.ReadFile(settingsFile)
		if string(raw) != original {
			t.Fatalf("malformed file overwritten: %q", string(raw))
		}
	})

	t.Run("refuses to overwrite a non-object root", func(t *testing.T) {
		settingsFile := setup(t)
		original := `["not", "an", "object"]`
		if err := os.WriteFile(settingsFile, []byte(original), 0o644); err != nil {
			t.Fatal(err)
		}
		coreconfig.WriteSettingsSection("skills", map[string]any{"disabled": []any{}})
		raw, _ := os.ReadFile(settingsFile)
		if string(raw) != original {
			t.Fatalf("non-object root overwritten: %q", string(raw))
		}
	})

	t.Run("still writes when the file is missing or valid, preserving keys", func(t *testing.T) {
		settingsFile := setup(t)
		coreconfig.WriteSettingsSection("memory", map[string]any{"enabled": true})
		raw, err := os.ReadFile(settingsFile)
		if err != nil {
			t.Fatal(err)
		}
		var parsed map[string]any
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(parsed, map[string]any{"memory": map[string]any{"enabled": true}}) {
			t.Fatalf("unexpected contents: %v", parsed)
		}

		initial := map[string]any{
			"language": "zh-CN",
			"memory":   map[string]any{"enabled": true},
		}
		encoded, _ := json.Marshal(initial)
		if err := os.WriteFile(settingsFile, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
		coreconfig.WriteSettingsSection("commands", map[string]any{"disabled": []any{"x"}})
		raw, _ = os.ReadFile(settingsFile)
		parsed = nil
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{
			"language": "zh-CN",
			"memory":   map[string]any{"enabled": true},
			"commands": map[string]any{"disabled": []any{"x"}},
		}
		if !reflect.DeepEqual(parsed, want) {
			t.Fatalf("want %v, got %v", want, parsed)
		}
		language, found := coreconfig.ReadSettingsSection("language")
		if !found || language != "zh-CN" {
			t.Fatalf("unexpected language: %v %v", language, found)
		}
	})
}
