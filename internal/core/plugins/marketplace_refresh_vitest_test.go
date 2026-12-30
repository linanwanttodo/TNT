// 测试市场刷新：变化检测、升级已安装插件、版本未动的保持、跨市场不串版本与仅检查模式。
//
// 来源：core/plugins/marketplaceRefresh.vitest.ts
package plugins

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func refreshTestEnv(t *testing.T) (pluginsDir, marketDir string) {
	t.Helper()
	root := t.TempDir()
	pluginsDir = filepath.Join(root, "plugins")
	marketDir = filepath.Join(root, "market")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.MkdirAll(marketDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", filepath.Join(root, "claude-plugins"))
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("USERPROFILE", filepath.Join(root, "home"))
	InvalidatePluginCache()
	t.Cleanup(InvalidatePluginCache)
	return pluginsDir, marketDir
}

func refreshMarketplaceDeps() MarketplaceDeps {
	return MarketplaceDeps{
		GitAvailable:           func() bool { return false },
		SSHConfiguredForGitHub: func() (bool, error) { return false, nil },
		FetchJSON:              func(string, map[string]string) (any, error) { return nil, errors.New("no fetch in these tests") },
		Run: func(string, []string, CommandOptions) (CommandResult, error) {
			return CommandResult{}, errors.New("no command in these tests")
		},
	}
}

func refreshInstallDeps() PluginInstallDeps {
	return PluginInstallDeps{
		GitAvailable:           func() bool { return false },
		SSHConfiguredForGitHub: func() (bool, error) { return false, nil },
		FetchJson:              func(string, map[string]string) (any, error) { return nil, errors.New("no fetch in these tests") },
		Run: func(string, []string, PluginCommandOptions) (PluginCommandResult, error) {
			return PluginCommandResult{}, errors.New("no command in these tests")
		},
	}
}

func refreshWritePluginSource(t *testing.T, marketDir, name, version string) {
	t.Helper()
	dir := filepath.Join(marketDir, "plugins", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data, err := json.Marshal(map[string]any{"name": name, "version": version, "description": name + " " + version})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func refreshWriteManifest(t *testing.T, marketDir string, plugins []map[string]string, marketplaceName string) {
	t.Helper()
	target := filepath.Join(marketDir, ".claude-plugin", "marketplace.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	entries := make([]any, 0, len(plugins))
	for _, entry := range plugins {
		entries = append(entries, map[string]any{
			"name":    entry["name"],
			"version": entry["version"],
			"source":  "./plugins/" + entry["name"],
		})
	}
	data, err := json.Marshal(map[string]any{
		"name":    marketplaceName,
		"owner":   map[string]any{"name": "Ops"},
		"plugins": entries,
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func refreshAddAndInstall(t *testing.T, marketDir, version string) {
	t.Helper()
	refreshWritePluginSource(t, marketDir, "formatter", version)
	refreshWriteManifest(t, marketDir, []map[string]string{{"name": "formatter", "version": version}}, "team-market")
	if _, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, refreshMarketplaceDeps(), ""); err != nil {
		t.Fatalf("add marketplace: %v", err)
	}
	if _, err := InstallPlugin("team", "formatter", refreshInstallDeps()); err != nil {
		t.Fatalf("install plugin: %v", err)
	}
}

func TestRefreshingMarketplace(t *testing.T) {
	t.Run("reports what changed and updates an installed plugin", func(t *testing.T) {
		_, marketDir := refreshTestEnv(t)
		refreshAddAndInstall(t, marketDir, "1.0.0")
		refreshWritePluginSource(t, marketDir, "reviewer", "1.0.0")
		refreshWritePluginSource(t, marketDir, "formatter", "2.0.0")
		refreshWriteManifest(t, marketDir, []map[string]string{
			{"name": "formatter", "version": "2.0.0"},
			{"name": "reviewer", "version": "1.0.0"},
		}, "team-market")

		summary, err := RefreshMarketplace("team", refreshMarketplaceDeps(), RefreshOptions{})
		if err != nil {
			t.Fatalf("refresh: %v", err)
		}
		if !summary.Changed {
			t.Fatalf("expected changed")
		}
		want := []RefreshedPlugin{{ID: "formatter@team", From: "1.0.0", To: "2.0.0"}}
		if !reflect.DeepEqual(summary.UpdatedPlugins, want) {
			t.Fatalf("updated = %#v, want %#v", summary.UpdatedPlugins, want)
		}
		if len(summary.Failed) != 0 {
			t.Fatalf("failed = %#v", summary.Failed)
		}
	})

	t.Run("points the install record at the new version and discovers it", func(t *testing.T) {
		_, marketDir := refreshTestEnv(t)
		refreshAddAndInstall(t, marketDir, "1.0.0")
		refreshWritePluginSource(t, marketDir, "formatter", "2.0.0")
		refreshWriteManifest(t, marketDir, []map[string]string{{"name": "formatter", "version": "2.0.0"}}, "team-market")

		if _, err := RefreshMarketplace("team", refreshMarketplaceDeps(), RefreshOptions{}); err != nil {
			t.Fatalf("refresh: %v", err)
		}
		installed, err := LoadInstalledPlugins()
		if err != nil {
			t.Fatalf("load installed: %v", err)
		}
		record := installed.Plugins["formatter@team"][0]
		if record.Version != "2.0.0" || !strings.HasSuffix(record.InstallPath, filepath.Join("formatter", "2.0.0")) {
			t.Fatalf("record = %#v", record)
		}
		discovered := false
		for _, plugin := range LoadAllPlugins().Plugins {
			if plugin.ID == "formatter@team" {
				discovered = true
				if !strings.HasSuffix(plugin.Path, filepath.Join("formatter", "2.0.0")) {
					t.Fatalf("plugin path = %q", plugin.Path)
				}
			}
		}
		if !discovered {
			t.Fatalf("formatter@team not discovered")
		}
	})

	t.Run("leaves a plugin alone when its version did not move", func(t *testing.T) {
		_, marketDir := refreshTestEnv(t)
		refreshAddAndInstall(t, marketDir, "1.0.0")
		summary, err := RefreshMarketplace("team", refreshMarketplaceDeps(), RefreshOptions{})
		if err != nil {
			t.Fatalf("refresh: %v", err)
		}
		if len(summary.UpdatedPlugins) != 0 {
			t.Fatalf("updated = %#v", summary.UpdatedPlugins)
		}
		installed, _ := LoadInstalledPlugins()
		if len(installed.Plugins["formatter@team"]) != 1 {
			t.Fatalf("records = %#v", installed.Plugins["formatter@team"])
		}
	})

	t.Run("reports a change without touching an install whose plugin disappeared", func(t *testing.T) {
		_, marketDir := refreshTestEnv(t)
		refreshAddAndInstall(t, marketDir, "1.0.0")
		refreshWriteManifest(t, marketDir, nil, "team-market")
		summary, err := RefreshMarketplace("team", refreshMarketplaceDeps(), RefreshOptions{})
		if err != nil {
			t.Fatalf("refresh: %v", err)
		}
		if !summary.Changed || len(summary.UpdatedPlugins) != 0 {
			t.Fatalf("summary = %#v", summary)
		}
		installed, _ := LoadInstalledPlugins()
		if len(installed.Plugins["formatter@team"]) != 1 {
			t.Fatalf("records = %#v", installed.Plugins["formatter@team"])
		}
	})

	t.Run("reports no change when the manifest is the one already recorded", func(t *testing.T) {
		_, marketDir := refreshTestEnv(t)
		refreshAddAndInstall(t, marketDir, "1.0.0")
		summary, err := RefreshMarketplace("team", refreshMarketplaceDeps(), RefreshOptions{})
		if err != nil {
			t.Fatalf("refresh: %v", err)
		}
		if summary.Changed {
			t.Fatalf("expected unchanged")
		}
	})

	t.Run("can check for changes without updating anything", func(t *testing.T) {
		_, marketDir := refreshTestEnv(t)
		refreshAddAndInstall(t, marketDir, "1.0.0")
		refreshWritePluginSource(t, marketDir, "formatter", "2.0.0")
		refreshWriteManifest(t, marketDir, []map[string]string{{"name": "formatter", "version": "2.0.0"}}, "team-market")
		skip := false
		summary, err := RefreshMarketplace("team", refreshMarketplaceDeps(), RefreshOptions{UpdatePlugins: &skip})
		if err != nil {
			t.Fatalf("refresh: %v", err)
		}
		if !summary.Changed || len(summary.UpdatedPlugins) != 0 {
			t.Fatalf("summary = %#v", summary)
		}
		installed, _ := LoadInstalledPlugins()
		if installed.Plugins["formatter@team"][0].Version != "1.0.0" {
			t.Fatalf("version = %q", installed.Plugins["formatter@team"][0].Version)
		}
	})

	t.Run("refuses an unknown marketplace", func(t *testing.T) {
		refreshTestEnv(t)
		_, err := RefreshMarketplace("ghost", refreshMarketplaceDeps(), RefreshOptions{})
		if err == nil || !strings.Contains(err.Error(), "No marketplace named ghost") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("updates a plugin only from the marketplace it came from", func(t *testing.T) {
		_, marketDir := refreshTestEnv(t)
		refreshAddAndInstall(t, marketDir, "1.0.0")

		otherDir := t.TempDir()
		pluginDir := filepath.Join(otherDir, "plugins", "formatter")
		if err := os.MkdirAll(pluginDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		pluginJSON, _ := json.Marshal(map[string]any{
			"name": "formatter", "version": "9.9.9", "description": "same name, another catalogue",
		})
		if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), pluginJSON, 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		manifestPath := filepath.Join(otherDir, ".claude-plugin", "marketplace.json")
		if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		manifestJSON, _ := json.Marshal(map[string]any{
			"name":  "other-market",
			"owner": map[string]any{"name": "Other"},
			"plugins": []any{
				map[string]any{"name": "formatter", "version": "9.9.9", "source": "./plugins/formatter"},
			},
		})
		if err := os.WriteFile(manifestPath, manifestJSON, 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		if _, err := AddMarketplace("other", MarketplaceSource{Source: "directory", Path: otherDir}, refreshMarketplaceDeps(), ""); err != nil {
			t.Fatalf("add other: %v", err)
		}
		summary, err := RefreshMarketplace("other", refreshMarketplaceDeps(), RefreshOptions{})
		if err != nil {
			t.Fatalf("refresh other: %v", err)
		}
		if len(summary.UpdatedPlugins) != 0 || len(summary.Failed) != 0 {
			t.Fatalf("summary = %#v", summary)
		}
		installed, _ := LoadInstalledPlugins()
		if installed.Plugins["formatter@team"][0].Version != "1.0.0" {
			t.Fatalf("team version = %q", installed.Plugins["formatter@team"][0].Version)
		}
		if _, exists := installed.Plugins["formatter@other"]; exists {
			t.Fatalf("formatter@other should not exist")
		}
	})
}
