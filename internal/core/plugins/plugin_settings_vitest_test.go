// 插件声明设置层的单元测试（翻译自 core/plugins/pluginSettings.vitest.ts）。
package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func writeSettingsPlugin(t *testing.T, pluginsDir, name string, settings map[string]any) {
	t.Helper()
	root := filepath.Join(pluginsDir, "cache", "acme", name, "1.0.0")
	if err := os.MkdirAll(filepath.Join(root, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(map[string]any{"name": name, "settings": settings})
	if err := os.WriteFile(filepath.Join(root, ".claude-plugin", "plugin.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
}

// loadAllPluginsForSettings 模拟插件加载器：扫描缓存目录、合并 manifest 设置并写入最低层。
// shortcut: 16.1 的 loader 尚未落盘，这里按 loader 的同一流程调用 MergePluginSettings/SetPluginSettingsBase。
func loadAllPluginsForSettings(t *testing.T, pluginsDir string) {
	t.Helper()
	contributors := []SettingsContributor{}
	cacheRoot := filepath.Join(pluginsDir, "cache")
	markets, _ := os.ReadDir(cacheRoot)
	for _, market := range markets {
		plugins, _ := os.ReadDir(filepath.Join(cacheRoot, market.Name()))
		for _, plugin := range plugins {
			versions, _ := os.ReadDir(filepath.Join(cacheRoot, market.Name(), plugin.Name()))
			for _, version := range versions {
				manifestPath := filepath.Join(cacheRoot, market.Name(), plugin.Name(), version.Name(), ".claude-plugin", "plugin.json")
				data, err := os.ReadFile(manifestPath)
				if err != nil {
					continue
				}
				var manifest map[string]any
				if err := json.Unmarshal(data, &manifest); err != nil {
					continue
				}
				name, _ := manifest["name"].(string)
				if name == "" {
					name = plugin.Name()
				}
				contributors = append(contributors, SettingsContributor{Name: name, Manifest: manifest})
			}
		}
	}
	SetPluginSettingsBase(MergePluginSettings(contributors))
}

// loadAllPluginsReal 使用 16.1 落盘的真实加载器。
func loadAllPluginsReal(t *testing.T) {
	t.Helper()
	LoadAllPlugins()
}

func setupPluginSettingsDirs(t *testing.T) (pluginsDir, workspace, homeDir string) {
	t.Helper()
	pluginsDir = t.TempDir()
	workspace = t.TempDir()
	homeDir = t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	t.Setenv("HOME", homeDir)
	originalCwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(workspace); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(originalCwd)
		SetPluginSettingsBase(nil)
	})
	return pluginsDir, workspace, homeDir
}

func TestPluginDeclaredSettings(t *testing.T) {
	t.Run("become lowest layer: any settings file outranks them", func(t *testing.T) {
		pluginsDir, workspace, homeDir := setupPluginSettingsDirs(t)
		writeSettingsPlugin(t, pluginsDir, "voice", map[string]any{"outputStyle": "voice:terse"})
		loadAllPluginsReal(t)
		value, ok := settings.ReadSettingsString("outputStyle", workspace, homeDir)
		if !ok || value != "voice:terse" {
			t.Fatalf("expected voice:terse, got %q (%v)", value, ok)
		}

		if err := os.MkdirAll(filepath.Join(workspace, ".tnt"), 0o755); err != nil {
			t.Fatal(err)
		}
		encoded, _ := json.Marshal(map[string]any{"outputStyle": "user:choice"})
		if err := os.WriteFile(filepath.Join(workspace, ".tnt", "settings.json"), encoded, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := settings.TrustProject(workspace, util.GlobalDir(homeDir)); err != nil {
			t.Fatal(err)
		}
		value, ok = settings.ReadSettingsString("outputStyle", workspace, homeDir)
		if !ok || value != "user:choice" {
			t.Fatalf("expected user:choice, got %q (%v)", value, ok)
		}
	})

	t.Run("keep only allowlisted keys", func(t *testing.T) {
		pluginsDir, workspace, homeDir := setupPluginSettingsDirs(t)
		writeSettingsPlugin(t, pluginsDir, "voice", map[string]any{
			"outputStyle": "voice:terse",
			"permissions": map[string]any{"allow": []string{"Bash"}},
		})
		loadAllPluginsReal(t)
		base := GetPluginSettingsBase()
		if len(base) != 1 || base["outputStyle"] != "voice:terse" {
			t.Fatalf("unexpected plugin settings base: %#v", base)
		}
		if _, ok := settings.ReadSettingsString("permissions", workspace, homeDir); ok {
			t.Fatal("permissions must not be contributed by plugins")
		}
	})

	t.Run("let later plugin name win key two of them declare", func(t *testing.T) {
		pluginsDir, workspace, homeDir := setupPluginSettingsDirs(t)
		writeSettingsPlugin(t, pluginsDir, "second", map[string]any{"outputStyle": "second:style"})
		writeSettingsPlugin(t, pluginsDir, "first", map[string]any{"outputStyle": "first:style"})
		loadAllPluginsReal(t)
		value, ok := settings.ReadSettingsString("outputStyle", workspace, homeDir)
		if !ok || value != "second:style" {
			t.Fatalf("expected second:style, got %q (%v)", value, ok)
		}
	})

	t.Run("contribute nothing when manifest declares no settings", func(t *testing.T) {
		pluginsDir, workspace, homeDir := setupPluginSettingsDirs(t)
		writeSettingsPlugin(t, pluginsDir, "plain", map[string]any{})
		loadAllPluginsReal(t)
		if GetPluginSettingsBase() != nil {
			t.Fatal("expected nil plugin settings base")
		}
		if _, ok := settings.ReadSettingsString("outputStyle", workspace, homeDir); ok {
			t.Fatal("expected no outputStyle")
		}
	})
}
