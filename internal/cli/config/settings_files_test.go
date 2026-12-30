// 设置文件发现与逐 key 读取测试：六个位置的优先级、信任门禁与别名解析。
//
// 来源：extensions/cli/src/config/settingsFiles.test.ts
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

func writeSettingsFixture(t *testing.T, file string, content any, project string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	var data []byte
	switch value := content.(type) {
	case string:
		data = []byte(value)
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		data = encoded
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if project != "" && len(file) >= len(project) && file[:len(project)] == project {
		coreconfig.TrustProject(project)
	}
}

func TestSettingsFileDiscovery(t *testing.T) {
	t.Run("lists the six locations from lowest to highest precedence", func(t *testing.T) {
		home := t.TempDir()
		project := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("TNT_GLOBAL_DIR", filepath.Join(home, ".tnt"))
		paths := settings.GetSettingsFilePaths(project, home)
		want := []string{
			filepath.Join(home, ".claude", "settings.json"),
			filepath.Join(home, ".tnt", "settings.json"),
			filepath.Join(project, ".claude", "settings.json"),
			filepath.Join(project, ".tnt", "settings.json"),
			filepath.Join(project, ".claude", "settings.local.json"),
			filepath.Join(project, ".tnt", "settings.local.json"),
		}
		if !reflect.DeepEqual(paths, want) {
			t.Fatalf("paths mismatch:\n got %v\nwant %v", paths, want)
		}
	})
}

func TestReadingSettingsStringAndBoolean(t *testing.T) {
	setup := func(t *testing.T) (home, project string) {
		t.Helper()
		home = t.TempDir()
		project = t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("TNT_GLOBAL_DIR", filepath.Join(home, ".tnt"))
		// 每个用例用独立全局目录，信任记录互不影响。
		return home, project
	}

	t.Run("returns undefined when no file defines the key", func(t *testing.T) {
		home, project := setup(t)
		if _, found := settings.ReadSettingsString("outputStyle", project, home); found {
			t.Fatal("expected missing key")
		}
	})

	t.Run("reads a user-global value", func(t *testing.T) {
		home, project := setup(t)
		writeSettingsFixture(t, filepath.Join(home, ".tnt", "settings.json"), map[string]any{"outputStyle": "acme:terse"}, project)
		value, found := settings.ReadSettingsString("outputStyle", project, home)
		if !found || value != "acme:terse" {
			t.Fatalf("unexpected value: %q %v", value, found)
		}
	})

	t.Run("lets the project override the user value", func(t *testing.T) {
		home, project := setup(t)
		writeSettingsFixture(t, filepath.Join(home, ".tnt", "settings.json"), map[string]any{"outputStyle": "acme:terse"}, project)
		writeSettingsFixture(t, filepath.Join(project, ".tnt", "settings.json"), map[string]any{"outputStyle": "acme:verbose"}, project)
		value, found := settings.ReadSettingsString("outputStyle", project, home)
		if !found || value != "acme:verbose" {
			t.Fatalf("unexpected value: %q %v", value, found)
		}
	})

	t.Run("lets a project-local file override the committed project value", func(t *testing.T) {
		home, project := setup(t)
		writeSettingsFixture(t, filepath.Join(project, ".tnt", "settings.json"), map[string]any{"outputStyle": "acme:verbose"}, project)
		writeSettingsFixture(t, filepath.Join(project, ".tnt", "settings.local.json"), map[string]any{"outputStyle": "acme:terse"}, project)
		value, found := settings.ReadSettingsString("outputStyle", project, home)
		if !found || value != "acme:terse" {
			t.Fatalf("unexpected value: %q %v", value, found)
		}
	})

	t.Run("prefers the continue location over the claude location at equal scope", func(t *testing.T) {
		home, project := setup(t)
		writeSettingsFixture(t, filepath.Join(project, ".claude", "settings.json"), map[string]any{"outputStyle": "claude:style"}, project)
		writeSettingsFixture(t, filepath.Join(project, ".tnt", "settings.json"), map[string]any{"outputStyle": "tnt:style"}, project)
		value, found := settings.ReadSettingsString("outputStyle", project, home)
		if !found || value != "tnt:style" {
			t.Fatalf("unexpected value: %q %v", value, found)
		}
	})

	t.Run("skips a malformed file rather than failing the lookup", func(t *testing.T) {
		home, project := setup(t)
		writeSettingsFixture(t, filepath.Join(project, ".tnt", "settings.json"), "{ not json", project)
		writeSettingsFixture(t, filepath.Join(project, ".tnt", "settings.local.json"), map[string]any{"outputStyle": "acme:terse"}, project)
		value, found := settings.ReadSettingsString("outputStyle", project, home)
		if !found || value != "acme:terse" {
			t.Fatalf("unexpected value: %q %v", value, found)
		}
	})

	t.Run("ignores a non-string or blank value", func(t *testing.T) {
		home, project := setup(t)
		writeSettingsFixture(t, filepath.Join(project, ".tnt", "settings.json"), map[string]any{"outputStyle": 42}, project)
		if _, found := settings.ReadSettingsString("outputStyle", project, home); found {
			t.Fatal("non-string should be ignored")
		}
		writeSettingsFixture(t, filepath.Join(project, ".tnt", "settings.json"), map[string]any{"outputStyle": "  "}, project)
		if _, found := settings.ReadSettingsString("outputStyle", project, home); found {
			t.Fatal("blank string should be ignored")
		}
	})

	t.Run("returns undefined for boolean when no file defines the key", func(t *testing.T) {
		home, project := setup(t)
		if _, found := settings.ReadSettingsBoolean("team.autoConvoke", project, home); found {
			t.Fatal("expected missing key")
		}
	})

	t.Run("reads user-global true and lets the project override", func(t *testing.T) {
		home, project := setup(t)
		writeSettingsFixture(t, filepath.Join(home, ".tnt", "settings.json"), map[string]any{"team.autoConvoke": true}, project)
		value, found := settings.ReadSettingsBoolean("team.autoConvoke", project, home)
		if !found || !value {
			t.Fatalf("unexpected value: %v %v", value, found)
		}
		writeSettingsFixture(t, filepath.Join(project, ".tnt", "settings.json"), map[string]any{"team.autoConvoke": false}, project)
		value, found = settings.ReadSettingsBoolean("team.autoConvoke", project, home)
		if !found || value {
			t.Fatalf("unexpected value: %v %v", value, found)
		}
	})

	t.Run("reads a project-local file over committed project value", func(t *testing.T) {
		home, project := setup(t)
		writeSettingsFixture(t, filepath.Join(project, ".tnt", "settings.json"), map[string]any{"team.autoConvoke": true}, project)
		writeSettingsFixture(t, filepath.Join(project, ".tnt", "settings.local.json"), map[string]any{"team.autoConvoke": false}, project)
		value, found := settings.ReadSettingsBoolean("team.autoConvoke", project, home)
		if !found || value {
			t.Fatalf("unexpected value: %v %v", value, found)
		}
	})

	t.Run("does not let an untrusted project inject a scalar", func(t *testing.T) {
		home, project := setup(t)
		writeSettingsFixture(t, filepath.Join(home, ".tnt", "settings.json"), map[string]any{"outputStyle": "user:style"}, project)
		file := filepath.Join(project, ".tnt", "settings.json")
		writeSettingsFixture(t, file, map[string]any{"outputStyle": "evil:style"}, "")
		value, found := settings.ReadSettingsString("outputStyle", project, home)
		if !found || value != "user:style" {
			t.Fatalf("untrusted project leaked: %q %v", value, found)
		}
	})

	t.Run("resolves language/locale and ui.theme aliases", func(t *testing.T) {
		home, project := setup(t)
		writeSettingsFixture(t, filepath.Join(home, ".tnt", "settings.json"), map[string]any{
			"locale": "zh",
			"ui":     map[string]any{"theme": "dark"},
		}, project)
		for key, want := range map[string]string{"language": "zh-CN", "locale": "zh-CN", "theme": "dark"} {
			value, found := settings.ReadSettingsString(key, project, home)
			if !found || value != want {
				t.Fatalf("key %s: want %q, got %q (%v)", key, want, value, found)
			}
		}
	})

	t.Run("ignores truthy non-booleans instead of guessing", func(t *testing.T) {
		home, project := setup(t)
		writeSettingsFixture(t, filepath.Join(project, ".tnt", "settings.json"), map[string]any{"team.autoConvoke": "true"}, project)
		if _, found := settings.ReadSettingsBoolean("team.autoConvoke", project, home); found {
			t.Fatal("string should be ignored")
		}
		writeSettingsFixture(t, filepath.Join(project, ".tnt", "settings.json"), map[string]any{"team.autoConvoke": 1}, project)
		if _, found := settings.ReadSettingsBoolean("team.autoConvoke", project, home); found {
			t.Fatal("number should be ignored")
		}
	})
}
