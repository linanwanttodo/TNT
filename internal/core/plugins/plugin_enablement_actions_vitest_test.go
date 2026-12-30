// 测试插件启用/禁用操作与插件页快照：计数、物化启用列表、保留未知名字与错误。
//
// 来源：core/plugins/pluginEnablementActions.vitest.ts
package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/settings"
)

type enablementActionsOptions struct {
	Command        bool
	Agent          bool
	Skill          bool
	MCP            bool
	DefaultEnabled *bool
}

func enablementActionsSetup(t *testing.T) (pluginsDir, projectDir string) {
	t.Helper()
	root := t.TempDir()
	pluginsDir = filepath.Join(root, "plugins")
	projectDir = filepath.Join(root, "project")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", filepath.Join(root, "claude-plugins"))
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("USERPROFILE", filepath.Join(root, "home"))
	InvalidatePluginCache()
	_ = os.Remove(settings.GetUserSettingsPath(""))
	t.Cleanup(func() {
		InvalidatePluginCache()
		_ = os.Remove(settings.GetUserSettingsPath(""))
	})
	return pluginsDir, projectDir
}

func enablementActionsInstallPlugin(t *testing.T, pluginsDir, marketplace, name string, options enablementActionsOptions) string {
	t.Helper()
	pluginRoot := filepath.Join(pluginsDir, "cache", marketplace, name, "1.0.0")
	if err := os.MkdirAll(filepath.Join(pluginRoot, ".claude-plugin"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	manifest := map[string]any{
		"name":        name,
		"version":     "1.0.0",
		"description": name + " plugin",
	}
	if options.DefaultEnabled != nil {
		manifest["defaultEnabled"] = *options.DefaultEnabled
	}
	if options.MCP {
		manifest["mcpServers"] = map[string]any{
			"docs": map[string]any{"command": "node", "args": []any{"server.js"}},
		}
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginRoot, ".claude-plugin", "plugin.json"), data, 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	write := func(relative, content string) {
		target := filepath.Join(pluginRoot, relative)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if options.Command {
		write(filepath.Join("commands", "run.md"), "Run the thing.")
	}
	if options.Agent {
		write(filepath.Join("agents", "review.md"), "Review the thing.")
	}
	if options.Skill {
		write(filepath.Join("skills", "helper", "SKILL.md"), "name: helper\ndescription: Helps out\n")
	}
	return pluginRoot
}

func enablementActionsFindPlugin(t *testing.T, snapshot PluginsSnapshot, name string) PluginSummary {
	t.Helper()
	for _, plugin := range snapshot.Plugins {
		if plugin.Name == name {
			return plugin
		}
	}
	t.Fatalf("plugin %q not found", name)
	return PluginSummary{}
}

func enablementActionsReadEnabledPlugins(t *testing.T) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(settings.GetUserSettingsPath(""))
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	var parsed struct {
		EnabledPlugins map[string]bool `json:"enabledPlugins"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return parsed.EnabledPlugins
}

func TestPluginEnablementActions(t *testing.T) {
	t.Run("lists enabled and disabled plugins with per-plugin contribution counts", func(t *testing.T) {
		pluginsDir, projectDir := enablementActionsSetup(t)
		enablementActionsInstallPlugin(t, pluginsDir, "acme", "alpha", enablementActionsOptions{Command: true, Agent: true, Skill: true, MCP: true})
		enablementActionsInstallPlugin(t, pluginsDir, "acme", "beta", enablementActionsOptions{})

		snapshot, err := ListInstalledPlugins(projectDir)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(snapshot.Plugins) != 2 {
			t.Fatalf("plugins = %d", len(snapshot.Plugins))
		}
		alpha := enablementActionsFindPlugin(t, snapshot, "alpha")
		if !alpha.Enabled || alpha.Skills != 1 || alpha.Commands != 1 || alpha.Agents != 1 || alpha.MCPServers != 1 {
			t.Fatalf("alpha = %#v", alpha)
		}
		beta := enablementActionsFindPlugin(t, snapshot, "beta")
		if !beta.Enabled || beta.Skills != 0 || beta.Commands != 0 || beta.Agents != 0 || beta.MCPServers != 0 {
			t.Fatalf("beta = %#v", beta)
		}
		if len(snapshot.Skills) == 0 || snapshot.Skills[0].Name != "helper" || snapshot.Skills[0].Plugin != "alpha" {
			t.Fatalf("skills = %#v", snapshot.Skills)
		}
		if len(snapshot.Commands) == 0 || snapshot.Commands[0].Plugin != "alpha" {
			t.Fatalf("commands = %#v", snapshot.Commands)
		}
		if len(snapshot.Agents) == 0 || snapshot.Agents[0].Plugin != "alpha" {
			t.Fatalf("agents = %#v", snapshot.Agents)
		}
		if snapshot.SettingsPath != settings.GetUserSettingsPath("") {
			t.Fatalf("settingsPath = %q", snapshot.SettingsPath)
		}
		if snapshot.PluginsDir != pluginsDir {
			t.Fatalf("pluginsDir = %q, want %q", snapshot.PluginsDir, pluginsDir)
		}
	})

	t.Run("disables one plugin by materializing the project enablement list", func(t *testing.T) {
		pluginsDir, projectDir := enablementActionsSetup(t)
		enablementActionsInstallPlugin(t, pluginsDir, "acme", "alpha", enablementActionsOptions{Command: true, Skill: true})
		enablementActionsInstallPlugin(t, pluginsDir, "acme", "beta", enablementActionsOptions{})

		snapshot, err := SetPluginEnabled("alpha", false, projectDir)
		if err != nil {
			t.Fatalf("set: %v", err)
		}
		alpha := enablementActionsFindPlugin(t, snapshot, "alpha")
		if alpha.Enabled || alpha.Skills != 0 || alpha.Commands != 0 {
			t.Fatalf("alpha = %#v", alpha)
		}
		if !enablementActionsFindPlugin(t, snapshot, "beta").Enabled {
			t.Fatalf("beta should stay enabled")
		}
		if !reflect.DeepEqual(snapshot.DisabledPlugins, []string{"alpha"}) {
			t.Fatalf("disabledPlugins = %#v", snapshot.DisabledPlugins)
		}
		if len(snapshot.Skills) != 0 {
			t.Fatalf("skills = %#v", snapshot.Skills)
		}
		want := map[string]bool{"beta": true, "alpha": false, "alpha@acme": false}
		if got := enablementActionsReadEnabledPlugins(t); !reflect.DeepEqual(got, want) {
			t.Fatalf("enabledPlugins = %#v, want %#v", got, want)
		}
	})

	t.Run("does not switch on a default-disabled plugin when materializing the list", func(t *testing.T) {
		pluginsDir, projectDir := enablementActionsSetup(t)
		enablementActionsInstallPlugin(t, pluginsDir, "acme", "alpha", enablementActionsOptions{})
		disabled := false
		enablementActionsInstallPlugin(t, pluginsDir, "acme", "shadow", enablementActionsOptions{DefaultEnabled: &disabled})

		snapshot, err := ListInstalledPlugins(projectDir)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if enablementActionsFindPlugin(t, snapshot, "shadow").Enabled {
			t.Fatalf("shadow should be disabled")
		}
		if _, err := SetPluginEnabled("alpha", false, projectDir); err != nil {
			t.Fatalf("set: %v", err)
		}
		want := map[string]bool{"alpha": false, "alpha@acme": false}
		if got := enablementActionsReadEnabledPlugins(t); !reflect.DeepEqual(got, want) {
			t.Fatalf("enabledPlugins = %#v, want %#v", got, want)
		}
	})

	t.Run("enables a disabled plugin and keeps unknown names intact", func(t *testing.T) {
		pluginsDir, projectDir := enablementActionsSetup(t)
		enablementActionsInstallPlugin(t, pluginsDir, "acme", "alpha", enablementActionsOptions{})
		enablementActionsInstallPlugin(t, pluginsDir, "acme", "beta", enablementActionsOptions{})
		settingsPath := settings.GetUserSettingsPath("")
		if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(settingsPath, []byte(`{"enabledPlugins":["beta","typo"]}`), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}

		snapshot, err := SetPluginEnabled("alpha", true, projectDir)
		if err != nil {
			t.Fatalf("set: %v", err)
		}
		if !enablementActionsFindPlugin(t, snapshot, "alpha").Enabled {
			t.Fatalf("alpha should be enabled")
		}
		foundTypo := false
		for _, name := range snapshot.UnknownEnabledPlugins {
			if name == "typo" {
				foundTypo = true
			}
		}
		if !foundTypo {
			t.Fatalf("unknownEnabledPlugins = %#v", snapshot.UnknownEnabledPlugins)
		}
		want := map[string]bool{"beta": true, "typo": true, "alpha": true}
		if got := enablementActionsReadEnabledPlugins(t); !reflect.DeepEqual(got, want) {
			t.Fatalf("enabledPlugins = %#v, want %#v", got, want)
		}
	})

	t.Run("refuses an unknown plugin", func(t *testing.T) {
		pluginsDir, projectDir := enablementActionsSetup(t)
		enablementActionsInstallPlugin(t, pluginsDir, "acme", "alpha", enablementActionsOptions{})
		_, err := SetPluginEnabled("missing", true, projectDir)
		if err == nil || !strings.Contains(err.Error(), "not installed") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("re-reads the listing after a plugin is installed on disk", func(t *testing.T) {
		pluginsDir, projectDir := enablementActionsSetup(t)
		enablementActionsInstallPlugin(t, pluginsDir, "acme", "alpha", enablementActionsOptions{})
		snapshot, err := ListInstalledPlugins(projectDir)
		if err != nil || len(snapshot.Plugins) != 1 {
			t.Fatalf("first list = %d, %v", len(snapshot.Plugins), err)
		}
		enablementActionsInstallPlugin(t, pluginsDir, "acme", "beta", enablementActionsOptions{})
		InvalidatePluginCache()
		snapshot, err = ListInstalledPlugins(projectDir)
		if err != nil || len(snapshot.Plugins) != 2 {
			t.Fatalf("second list = %d, %v", len(snapshot.Plugins), err)
		}
	})
}
