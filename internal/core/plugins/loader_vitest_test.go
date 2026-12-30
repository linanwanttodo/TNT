// 测试插件目录、保留市场名、加载器发现/指纹记忆化/贡献投影与启用列表。
//
// 来源：core/plugins/loader.vitest.ts
package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func loaderTestEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	claude := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", claude)
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(home, ".tnt"))
	if previous, exists := os.LookupEnv("TNT_PLUGINS_DIR"); exists {
		if err := os.Unsetenv("TNT_PLUGINS_DIR"); err != nil {
			t.Fatalf("unset: %v", err)
		}
		t.Cleanup(func() { _ = os.Setenv("TNT_PLUGINS_DIR", previous) })
	}
	InvalidatePluginCache()
	t.Cleanup(InvalidatePluginCache)
	return GetPluginCacheDirectory()
}

func loaderWriteJSON(t *testing.T, target string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func loaderWriteFile(t *testing.T, target, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(target, []byte(value), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func loaderInstallRoot(cacheRoot, marketplace, plugin, version string) string {
	return filepath.Join(cacheRoot, marketplace, plugin, version)
}

func TestPluginDirectories(t *testing.T) {
	t.Run("places plugins under the TNT home", func(t *testing.T) {
		loaderTestEnv(t)
		want := filepath.Join(util.Env.ContinueHome(), "plugins")
		if got := GetPluginsDirectory(); got != want {
			t.Fatalf("GetPluginsDirectory() = %q, want %q", got, want)
		}
	})

	t.Run("honours the cache dir override with tilde expansion", func(t *testing.T) {
		loaderTestEnv(t)
		t.Setenv("TNT_PLUGINS_DIR", "~/custom-plugins")
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatalf("home: %v", err)
		}
		want := filepath.Join(home, "custom-plugins")
		if got := GetPluginsDirectory(); got != want {
			t.Fatalf("GetPluginsDirectory() = %q, want %q", got, want)
		}
	})
}

func TestIsBlockedMarketplaceName(t *testing.T) {
	cases := []struct {
		name    string
		blocked bool
	}{
		{"claude-plugins-official", false},
		{"claude-official", true},
		{"official-anthropic-plugins", true},
		{"аnthropic", true},
		{"acme-tools", false},
	}
	for _, tc := range cases {
		if got := IsBlockedMarketplaceName(tc.name); got != tc.blocked {
			t.Errorf("IsBlockedMarketplaceName(%q) = %v, want %v", tc.name, got, tc.blocked)
		}
	}
}

func TestLoadAllPlugins(t *testing.T) {
	t.Run("returns nothing when no plugins are installed", func(t *testing.T) {
		loaderTestEnv(t)
		result := LoadAllPlugins()
		if result.Plugins == nil || len(result.Plugins) != 0 {
			t.Fatalf("plugins = %#v", result.Plugins)
		}
	})

	t.Run("picks up a plugin installed after the memoized load", func(t *testing.T) {
		cacheRoot := loaderTestEnv(t)
		if got := loadAllPluginsCount(t); got != 0 {
			t.Fatalf("plugins = %d", got)
		}
		root := loaderInstallRoot(cacheRoot, "acme", "late", "1.0.0")
		loaderWriteJSON(t, filepath.Join(root, ".claude-plugin", "plugin.json"), map[string]any{
			"name":        "late",
			"version":     "1.0.0",
			"description": "Installed after the first load",
		})
		found := false
		for _, plugin := range LoadAllPlugins().Plugins {
			if plugin.Name == "late" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected late plugin to load")
		}
	})

	t.Run("picks up an in-place plugin file edit without an explicit invalidation", func(t *testing.T) {
		cacheRoot := loaderTestEnv(t)
		root := loaderInstallRoot(cacheRoot, "acme", "edited", "1.0.0")
		loaderWriteJSON(t, filepath.Join(root, ".claude-plugin", "plugin.json"), map[string]any{
			"name":        "edited",
			"version":     "1.0.0",
			"description": "Edited in place",
		})
		loaderWriteFile(t, filepath.Join(root, "commands", "sync.md"), "first body")
		if got := loadAllPluginsCommand(t, "edited:sync"); got != "first body" {
			t.Fatalf("content = %q", got)
		}
		loaderWriteFile(t, filepath.Join(root, "commands", "sync.md"), "second body edited longer")
		if got := loadAllPluginsCommand(t, "edited:sync"); got != "second body edited longer" {
			t.Fatalf("content = %q", got)
		}
	})

	t.Run("loads manifest, hooks, commands, agents, skills and mcp servers", func(t *testing.T) {
		cacheRoot := loaderTestEnv(t)
		root := loaderInstallRoot(cacheRoot, "acme", "demo", "1.0.0")
		loaderWriteJSON(t, filepath.Join(root, ".claude-plugin", "plugin.json"), map[string]any{
			"name":        "demo",
			"version":     "1.0.0",
			"description": "Demo plugin",
			"mcpServers": map[string]any{
				"docs": map[string]any{"command": "node", "args": []any{"${CLAUDE_PLUGIN_ROOT}/server.js"}},
			},
		})
		loaderWriteJSON(t, filepath.Join(root, "hooks", "hooks.json"), map[string]any{
			"hooks": map[string]any{
				"PreToolUse": []any{map[string]any{
					"matcher": "Bash",
					"hooks":   []any{map[string]any{"type": "command", "command": "echo guard"}},
				}},
			},
		})
		loaderWriteFile(t, filepath.Join(root, "commands", "sync.md"), "Sync the project using ${CLAUDE_PLUGIN_ROOT}")
		loaderWriteFile(t, filepath.Join(root, "agents", "reviewer.md"), "You review code.")
		loaderWriteFile(t, filepath.Join(root, "skills", "helper", "SKILL.md"), "name: helper\ndescription: Helps out\n")

		result := LoadAllPlugins()
		if len(result.Plugins) != 1 || result.Plugins[0].ID != "demo@acme" || result.Plugins[0].Path != root {
			t.Fatalf("plugins = %#v", result.Plugins)
		}
		groups := result.Hooks.Config["PreToolUse"]
		if len(groups) != 1 || groups[0].Matcher != "Bash" {
			t.Fatalf("hooks = %#v", result.Hooks.Config)
		}
		if len(result.Commands) == 0 || result.Commands[0].Name != "demo:sync" || !strings.Contains(result.Commands[0].Content, root) {
			t.Fatalf("commands = %#v", result.Commands)
		}
		if len(result.Agents) == 0 || result.Agents[0].Name != "demo:reviewer" {
			t.Fatalf("agents = %#v", result.Agents)
		}
		if len(result.Skills) == 0 || result.Skills[0].Name != "helper" || result.Skills[0].Description != "Helps out" {
			t.Fatalf("skills = %#v", result.Skills)
		}
		mcpServer, ok := result.MCPServers["demo-docs"].(map[string]any)
		if !ok {
			t.Fatalf("mcpServers = %#v", result.MCPServers)
		}
		if mcpServer["command"] != "node" {
			t.Fatalf("command = %#v", mcpServer["command"])
		}
		args := mcpServer["args"].([]any)
		gotPath, _ := filepath.Abs(args[0].(string))
		wantPath := filepath.Join(root, "server.js")
		if gotPath != wantPath {
			t.Fatalf("arg path = %q, want %q", gotPath, wantPath)
		}
	})

	t.Run("keeps two plugins that both ship agents/reviewer.md apart", func(t *testing.T) {
		cacheRoot := loaderTestEnv(t)
		first := loaderInstallRoot(cacheRoot, "acme", "one", "1.0.0")
		second := loaderInstallRoot(cacheRoot, "acme", "two", "1.0.0")
		loaderWriteJSON(t, filepath.Join(first, ".claude-plugin", "plugin.json"), map[string]any{"name": "one"})
		loaderWriteJSON(t, filepath.Join(second, ".claude-plugin", "plugin.json"), map[string]any{"name": "two"})
		loaderWriteFile(t, filepath.Join(first, "agents", "reviewer.md"), "review as one")
		loaderWriteFile(t, filepath.Join(second, "agents", "reviewer.md"), "review as two")

		names := make([]string, 0)
		for _, agent := range LoadAllPlugins().Agents {
			names = append(names, agent.Name)
		}
		want := []string{"one:reviewer", "two:reviewer"}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("agents = %#v, want %#v", names, want)
		}
	})

	t.Run("lists contributed files in name order, not in directory order", func(t *testing.T) {
		cacheRoot := loaderTestEnv(t)
		root := loaderInstallRoot(cacheRoot, "acme", "ordered", "1.0.0")
		loaderWriteJSON(t, filepath.Join(root, ".claude-plugin", "plugin.json"), map[string]any{"name": "ordered"})
		loaderWriteFile(t, filepath.Join(root, "commands", "zeta.md"), "z")
		loaderWriteFile(t, filepath.Join(root, "commands", "alpha.md"), "a")
		loaderWriteFile(t, filepath.Join(root, "commands", "middle.md"), "m")

		names := make([]string, 0)
		for _, command := range LoadAllPlugins().Commands {
			names = append(names, command.Name)
		}
		want := []string{"ordered:alpha", "ordered:middle", "ordered:zeta"}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("commands = %#v, want %#v", names, want)
		}
	})

	t.Run("keeps the first of two files that name the same command", func(t *testing.T) {
		cacheRoot := loaderTestEnv(t)
		root := loaderInstallRoot(cacheRoot, "acme", "doubled", "1.0.0")
		loaderWriteJSON(t, filepath.Join(root, ".claude-plugin", "plugin.json"), map[string]any{
			"name":     "doubled",
			"commands": []any{"./commands", "./commands"},
		})
		loaderWriteFile(t, filepath.Join(root, "commands", "sync.md"), "first body")

		commands := LoadAllPlugins().Commands
		if len(commands) != 1 || commands[0].Content != "first body" {
			t.Fatalf("commands = %#v", commands)
		}
	})

	t.Run("uses the newest version directory", func(t *testing.T) {
		cacheRoot := loaderTestEnv(t)
		older := loaderInstallRoot(cacheRoot, "acme", "versioned", "1.0.0")
		newer := loaderInstallRoot(cacheRoot, "acme", "versioned", "2.0.0")
		loaderWriteJSON(t, filepath.Join(older, "plugin.json"), map[string]any{"name": "versioned"})
		loaderWriteJSON(t, filepath.Join(newer, "plugin.json"), map[string]any{"name": "versioned", "version": "2.0.0"})

		for _, plugin := range LoadAllPlugins().Plugins {
			if plugin.Name == "versioned" {
				if plugin.Path != newer || plugin.Version != "2.0.0" {
					t.Fatalf("plugin = %#v", plugin)
				}
				return
			}
		}
		t.Fatalf("versioned plugin not found")
	})

	t.Run("skips a plugin whose manifest is invalid", func(t *testing.T) {
		cacheRoot := loaderTestEnv(t)
		root := loaderInstallRoot(cacheRoot, "acme", "broken", "1.0.0")
		loaderWriteFile(t, filepath.Join(root, "plugin.json"), "not json")
		for _, plugin := range LoadAllPlugins().Plugins {
			if plugin.Name == "broken" {
				t.Fatalf("broken plugin should be skipped")
			}
		}
	})

	t.Run("loads manifest output styles and replaces the default scan", func(t *testing.T) {
		cacheRoot := loaderTestEnv(t)
		root := loaderInstallRoot(cacheRoot, "acme", "stylepack", "1.0.0")
		loaderWriteJSON(t, filepath.Join(root, ".claude-plugin", "plugin.json"), map[string]any{
			"name":         "stylepack",
			"version":      "1.0.0",
			"outputStyles": "./styles/extra.md",
		})
		loaderWriteFile(t, filepath.Join(root, "output-styles", "terse.md"),
			"---\nname: terse\ndescription: Short answers\nforce-for-plugin: true\n---\n\nAnswer in one line.\n")
		loaderWriteFile(t, filepath.Join(root, "styles", "extra.md"),
			"Explain your reasoning using ${CLAUDE_PLUGIN_ROOT} notes.")

		styles := make([]PluginOutputStyle, 0)
		for _, style := range LoadAllPlugins().OutputStyles {
			if style.Plugin == "stylepack" {
				styles = append(styles, style)
			}
		}
		if len(styles) != 1 || styles[0].Name != "stylepack:extra" {
			t.Fatalf("styles = %#v", styles)
		}
		if styles[0].Description != "Output style from stylepack" {
			t.Fatalf("description = %q", styles[0].Description)
		}
		if styles[0].ForceForPlugin != nil {
			t.Fatalf("forceForPlugin = %#v", styles[0].ForceForPlugin)
		}
		if !strings.Contains(styles[0].Prompt, root) {
			t.Fatalf("prompt = %q", styles[0].Prompt)
		}
	})

	t.Run("reads the force flag written as a string", func(t *testing.T) {
		cacheRoot := loaderTestEnv(t)
		root := loaderInstallRoot(cacheRoot, "acme", "stringflag", "1.0.0")
		loaderWriteJSON(t, filepath.Join(root, "plugin.json"), map[string]any{"name": "stringflag"})
		loaderWriteFile(t, filepath.Join(root, "output-styles", "loud.md"),
			"---\nforce-for-plugin: \"true\"\n---\n\nBe loud.\n")
		styles := make([]PluginOutputStyle, 0)
		for _, style := range LoadAllPlugins().OutputStyles {
			if style.Plugin == "stringflag" {
				styles = append(styles, style)
			}
		}
		if len(styles) != 1 {
			t.Fatalf("styles = %#v", styles)
		}
		if styles[0].ForceForPlugin == nil || !*styles[0].ForceForPlugin {
			t.Fatalf("forceForPlugin = %#v", styles[0].ForceForPlugin)
		}
	})

	t.Run("selects the forced style and ignores the offered ones", func(t *testing.T) {
		offered := PluginOutputStyle{Name: "demo:offered", Plugin: "demo", Prompt: "offered"}
		forcedTrue := true
		forced := PluginOutputStyle{Name: "demo:forced", Plugin: "demo", Prompt: "forced", ForceForPlugin: &forcedTrue}
		if SelectForcedOutputStyle([]PluginOutputStyle{offered}) != nil {
			t.Fatalf("expected nil")
		}
		chosen := SelectForcedOutputStyle([]PluginOutputStyle{offered, forced})
		if chosen == nil || chosen.Name != "demo:forced" {
			t.Fatalf("chosen = %#v", chosen)
		}
	})

	t.Run("loads lsp servers from an inline entry and a config file", func(t *testing.T) {
		cacheRoot := loaderTestEnv(t)
		root := loaderInstallRoot(cacheRoot, "acme", "lspack", "1.0.0")
		loaderWriteJSON(t, filepath.Join(root, ".claude-plugin", "plugin.json"), map[string]any{
			"name":    "lspack",
			"version": "1.0.0",
			"lspServers": []any{
				map[string]any{
					"typescript": map[string]any{
						"command": "typescript-language-server",
						"args":    []any{"--stdio"},
						"root":    "${CLAUDE_PLUGIN_ROOT}",
					},
				},
				"./lsp/python.json",
			},
		})
		loaderWriteJSON(t, filepath.Join(root, "lsp", "python.json"), map[string]any{
			"pyright": map[string]any{"command": "pyright-langserver", "args": []any{"--stdio"}},
		})

		servers := make([]PluginLspServer, 0)
		for _, server := range LoadAllPlugins().LSPServers {
			if server.Plugin == "lspack" {
				servers = append(servers, server)
			}
		}
		names := make([]string, 0)
		for _, server := range servers {
			names = append(names, server.Name)
		}
		if !containsString(names, "lspack-typescript") || !containsString(names, "lspack-pyright") {
			t.Fatalf("names = %#v", names)
		}
		for _, server := range servers {
			if server.Name == "lspack-typescript" {
				if server.Config["command"] != "typescript-language-server" || server.Config["root"] != root {
					t.Fatalf("config = %#v", server.Config)
				}
			}
		}
	})

	t.Run("installs without enabling when the settings list is in charge", func(t *testing.T) {
		cacheRoot := loaderTestEnv(t)
		root := loaderInstallRoot(cacheRoot, "market", "idle", "1.0.0")
		loaderWriteJSON(t, filepath.Join(root, ".claude-plugin", "plugin.json"), map[string]any{
			"name":        "idle",
			"version":     "1.0.0",
			"description": "Installed and idle",
		})
		settingsFile := settings.GetUserSettingsPath("")
		loaderWriteJSON(t, settingsFile, map[string]any{"enabledPlugins": []any{"someone-else", "typo"}})

		result := LoadAllPlugins()
		for _, plugin := range result.Plugins {
			if plugin.Name == "idle" {
				t.Fatalf("idle should not load")
			}
		}
		if !reflect.DeepEqual(result.DisabledPlugins, []string{"idle"}) {
			t.Fatalf("disabledPlugins = %#v", result.DisabledPlugins)
		}
		if !reflect.DeepEqual(result.UnknownEnabledPlugins, []string{"someone-else", "typo"}) {
			t.Fatalf("unknownEnabledPlugins = %#v", result.UnknownEnabledPlugins)
		}
	})

	t.Run("loads the same plugin once the list names it", func(t *testing.T) {
		cacheRoot := loaderTestEnv(t)
		root := loaderInstallRoot(cacheRoot, "market", "allowed", "1.0.0")
		loaderWriteJSON(t, filepath.Join(root, ".claude-plugin", "plugin.json"), map[string]any{
			"name":        "allowed",
			"version":     "1.0.0",
			"description": "Installed and enabled",
		})
		result := LoadAllPlugins()
		found := false
		for _, plugin := range result.Plugins {
			if plugin.Name == "allowed" {
				found = true
			}
		}
		if !found || len(result.DisabledPlugins) != 0 {
			t.Fatalf("plugins = %#v disabled = %#v", result.Plugins, result.DisabledPlugins)
		}
	})
}

func loadAllPluginsCount(t *testing.T) int {
	t.Helper()
	return len(LoadAllPlugins().Plugins)
}

func loadAllPluginsCommand(t *testing.T, name string) string {
	t.Helper()
	for _, command := range LoadAllPlugins().Commands {
		if command.Name == name {
			return command.Content
		}
	}
	return ""
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
