// /plugins 处理器测试（翻译自 plugins.test.ts）。
package handlers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/plugins"
)

func writePluginManifest(t *testing.T, dir string) {
	t.Helper()
	target := filepath.Join(dir, ".claude-plugin", "marketplace.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{
		"name":    "local-market",
		"owner":   map[string]any{"name": "Ops"},
		"plugins": []map[string]any{{"name": "formatter", "source": "./plugins/formatter"}},
	})
	if err := os.WriteFile(target, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	pluginDir := filepath.Join(dir, "plugins", "formatter")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(map[string]any{"name": "formatter", "description": "Formats code"})
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeOfficialManifest(t *testing.T, dir string) {
	t.Helper()
	target := filepath.Join(dir, ".claude-plugin", "marketplace.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{
		"name":    "fixture-catalogue",
		"owner":   map[string]any{"name": "Anthropic"},
		"plugins": []map[string]any{{"name": "other-tool", "source": "./plugins/other-tool"}},
	})
	if err := os.WriteFile(target, payload, 0o644); err != nil {
		t.Fatal(err)
	}
}

func setupPluginsTest(t *testing.T) (cacheDir, marketDir, officialDir string) {
	t.Helper()
	cacheDir = t.TempDir()
	marketDir = t.TempDir()
	officialDir = t.TempDir()
	writeOfficialManifest(t, officialDir)
	t.Setenv("TNT_PLUGINS_DIR", cacheDir)
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(cacheDir, "global"))
	// 隔开宿主真实的 ~/.claude/plugins，避免测试读到用户已装插件。
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", filepath.Join(cacheDir, "no-claude-plugins"))
	plugins.InvalidatePluginCache()
	t.Cleanup(plugins.InvalidatePluginCache)
	t.Cleanup(func() { _ = indexing.SqliteDb.Close() })
	return cacheDir, marketDir, officialDir
}

func TestPluginSlashHandler(t *testing.T) {
	t.Run("opens the browser when called with no arguments", func(t *testing.T) {
		setupPluginsTest(t)
		result := HandlePlugins(nil)
		if !result.OpenPluginsBrowser {
			t.Fatal("openPluginsBrowser = false, want true")
		}
		if result.Output == "" {
			t.Fatal("output = empty")
		}
	})

	t.Run("lists installed plugins in text mode for an unknown subcommand", func(t *testing.T) {
		setupPluginsTest(t)
		result := HandlePlugins([]string{"--text"})
		if !strings.Contains(result.Output, "No plugins installed") {
			t.Fatalf("output = %q", result.Output)
		}
		if !strings.Contains(result.Output, "/plugins marketplace add") {
			t.Fatalf("output = %q", result.Output)
		}
	})

	t.Run("routes the marketplace subcommand", func(t *testing.T) {
		_, marketDir, _ := setupPluginsTest(t)
		empty := HandlePlugins([]string{"marketplace", "list"})
		if empty.Output != "No marketplaces registered." {
			t.Fatalf("output = %q", empty.Output)
		}
		writePluginManifest(t, marketDir)
		added := HandlePlugins([]string{"marketplace", "add", "local", "directory:" + marketDir})
		if !strings.Contains(added.Output, "Added marketplace local") {
			t.Fatalf("output = %q", added.Output)
		}
		listed := HandlePlugins([]string{"marketplace", "list"})
		if !strings.Contains(listed.Output, "local") {
			t.Fatalf("output = %q", listed.Output)
		}
	})

	t.Run("installs a plugin from the single registered marketplace", func(t *testing.T) {
		_, marketDir, _ := setupPluginsTest(t)
		writePluginManifest(t, marketDir)
		HandlePlugins([]string{"marketplace", "add", "local", "directory:" + marketDir})

		installed := HandlePlugins([]string{"install", "formatter", "--yes"})
		if !strings.Contains(installed.Output, "Installed formatter@local") {
			t.Fatalf("output = %q", installed.Output)
		}
		listed := HandlePlugins([]string{"--text"})
		if !strings.Contains(listed.Output, "formatter") {
			t.Fatalf("output = %q", listed.Output)
		}
	})

	t.Run("asks which marketplace when several are registered", func(t *testing.T) {
		_, marketDir, _ := setupPluginsTest(t)
		writePluginManifest(t, marketDir)
		HandlePlugins([]string{"marketplace", "add", "local", "directory:" + marketDir})
		second := filepath.Join(marketDir, "nested")
		writePluginManifest(t, second)
		HandlePlugins([]string{"marketplace", "add", "second", "directory:" + second})

		ambiguous := HandlePlugins([]string{"install", "formatter", "--yes"})
		for _, want := range []string{"Name the marketplace", "local", "second"} {
			if !strings.Contains(ambiguous.Output, want) {
				t.Fatalf("output = %q, want %q", ambiguous.Output, want)
			}
		}
	})

	t.Run("reports a plugin the marketplace does not declare", func(t *testing.T) {
		_, marketDir, _ := setupPluginsTest(t)
		writePluginManifest(t, marketDir)
		HandlePlugins([]string{"marketplace", "add", "local", "directory:" + marketDir})

		missing := HandlePlugins([]string{"install", "ghost@local", "--yes"})
		if !strings.Contains(missing.Output, "Could not install ghost@local") {
			t.Fatalf("output = %q", missing.Output)
		}
	})

	t.Run("uninstalls a recorded plugin", func(t *testing.T) {
		_, marketDir, _ := setupPluginsTest(t)
		writePluginManifest(t, marketDir)
		HandlePlugins([]string{"marketplace", "add", "local", "directory:" + marketDir})
		HandlePlugins([]string{"install", "formatter", "--yes"})

		removed := HandlePlugins([]string{"uninstall", "formatter@local"})
		if !strings.Contains(removed.Output, "Removed formatter@local") {
			t.Fatalf("output = %q", removed.Output)
		}
		again := HandlePlugins([]string{"uninstall", "formatter@local"})
		if !strings.Contains(again.Output, "No installation recorded") {
			t.Fatalf("output = %q", again.Output)
		}
	})

	t.Run("falls back to the official marketplace when installing with none registered", func(t *testing.T) {
		_, _, officialDir := setupPluginsTest(t)
		original := ensureDefaultMarketplaceFn
		ensureDefaultMarketplaceFn = func() (plugins.EnsureDefaultResult, error) {
			if _, err := plugins.AddMarketplace("fixture-catalogue", plugins.MarketplaceSource{
				Source: "directory",
				Path:   officialDir,
			}, plugins.CreateDefaultDeps(), ""); err != nil {
				t.Fatalf("add fixture marketplace: %v", err)
			}
			return plugins.EnsureDefaultResult{
				Registered: true,
				Message:    "Added the default catalogue fixture-catalogue",
			}, nil
		}
		t.Cleanup(func() { ensureDefaultMarketplaceFn = original })

		result := HandlePlugins([]string{"install", "formatter", "--yes"})
		if !strings.Contains(result.Output, "Could not install formatter") {
			t.Fatalf("output = %q", result.Output)
		}
		if strings.Contains(result.Output, "No marketplaces registered") {
			t.Fatalf("output = %q", result.Output)
		}
	})

	t.Run("counts registered marketplaces next to an empty plugin list", func(t *testing.T) {
		_, marketDir, _ := setupPluginsTest(t)
		writePluginManifest(t, marketDir)
		HandlePlugins([]string{"marketplace", "add", "local", "directory:" + marketDir})

		result := HandlePlugins([]string{"--text"})
		if !strings.Contains(result.Output, "1 marketplace(s) registered") {
			t.Fatalf("output = %q", result.Output)
		}
	})

	t.Run("discloses the install source and installs nothing without --yes", func(t *testing.T) {
		_, marketDir, _ := setupPluginsTest(t)
		writePluginManifest(t, marketDir)
		HandlePlugins([]string{"marketplace", "add", "local", "directory:" + marketDir})

		gated := HandlePlugins([]string{"install", "formatter"})
		for _, want := range []string{"formatter@local", "Marketplace source:", "Plugin source: ./plugins/formatter", "--yes"} {
			if !strings.Contains(gated.Output, want) {
				t.Fatalf("output = %q, want %q", gated.Output, want)
			}
		}
		listed := HandlePlugins([]string{"list"})
		if !strings.Contains(listed.Output, "No plugins installed") {
			t.Fatalf("output = %q", listed.Output)
		}
	})

	t.Run("accepts the install alias and updates a plugin to the new marketplace version", func(t *testing.T) {
		_, marketDir, _ := setupPluginsTest(t)
		writePluginManifest(t, marketDir)
		HandlePlugins([]string{"marketplace", "add", "local", "directory:" + marketDir})

		installed := HandlePlugins([]string{"i", "formatter", "--yes"})
		if !strings.Contains(installed.Output, "Installed formatter@local") {
			t.Fatalf("output = %q", installed.Output)
		}

		manifestPath := filepath.Join(marketDir, ".claude-plugin", "marketplace.json")
		payload, _ := json.Marshal(map[string]any{
			"name":    "local-market",
			"owner":   map[string]any{"name": "Ops"},
			"plugins": []map[string]any{{"name": "formatter", "source": "./plugins/formatter", "version": "0.2.0"}},
		})
		if err := os.WriteFile(manifestPath, payload, 0o644); err != nil {
			t.Fatal(err)
		}

		updated := HandlePlugins([]string{"update", "formatter"})
		if !strings.Contains(updated.Output, "Updated formatter@local to 0.2.0") {
			t.Fatalf("output = %q", updated.Output)
		}
	})

	t.Run("routes marketplace update to refresh and reports failures", func(t *testing.T) {
		_, marketDir, _ := setupPluginsTest(t)
		writePluginManifest(t, marketDir)
		HandlePlugins([]string{"marketplace", "add", "local", "directory:" + marketDir})

		updated := HandlePlugins([]string{"marketplace", "update", "local"})
		if !strings.Contains(updated.Output, "Marketplace local") {
			t.Fatalf("output = %q", updated.Output)
		}
	})

	t.Run("enables and disables an installed plugin, and errors on unknown ones", func(t *testing.T) {
		_, marketDir, _ := setupPluginsTest(t)
		writePluginManifest(t, marketDir)
		HandlePlugins([]string{"marketplace", "add", "local", "directory:" + marketDir})
		HandlePlugins([]string{"install", "formatter", "--yes"})

		disabled := HandlePlugins([]string{"disable", "formatter"})
		if !strings.Contains(disabled.Output, "Disabled formatter@local") {
			t.Fatalf("output = %q", disabled.Output)
		}
		listed := HandlePlugins([]string{"list"})
		if !strings.Contains(listed.Output, "formatter") || !strings.Contains(listed.Output, "disabled") {
			t.Fatalf("output = %q", listed.Output)
		}

		enabled := HandlePlugins([]string{"enable", "formatter@local"})
		if !strings.Contains(enabled.Output, "Enabled formatter@local") {
			t.Fatalf("output = %q", enabled.Output)
		}
		if listing := HandlePlugins([]string{"list"}).Output; !strings.Contains(listing, "enabled") {
			t.Fatalf("output = %q", listing)
		}

		unknown := HandlePlugins([]string{"disable", "ghost"})
		if !strings.Contains(unknown.Output, "Could not change plugin ghost") {
			t.Fatalf("output = %q", unknown.Output)
		}
	})
}
