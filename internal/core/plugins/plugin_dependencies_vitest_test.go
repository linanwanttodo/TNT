// 测试带依赖安装：依赖顺序、共享依赖、循环检测、跨市场许可、回滚与来源披露。
//
// 来源：core/plugins/pluginDependencies.vitest.ts
package plugins

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func dependenciesTestEnv(t *testing.T) (pluginsDir, marketDir, secondMarketDir string) {
	t.Helper()
	root := t.TempDir()
	pluginsDir = filepath.Join(root, "plugins")
	marketDir = filepath.Join(root, "market")
	secondMarketDir = filepath.Join(root, "second-market")
	for _, dir := range []string{pluginsDir, marketDir, secondMarketDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	InvalidatePluginCache()
	t.Cleanup(InvalidatePluginCache)
	return pluginsDir, marketDir, secondMarketDir
}

func dependenciesMarketplaceDeps() MarketplaceDeps {
	return MarketplaceDeps{
		GitAvailable:           func() bool { return false },
		SSHConfiguredForGitHub: func() (bool, error) { return false, nil },
		FetchJSON:              func(string, map[string]string) (any, error) { return nil, errors.New("no fetch in these tests") },
		Run: func(string, []string, CommandOptions) (CommandResult, error) {
			return CommandResult{}, errors.New("no command in these tests")
		},
	}
}

func dependenciesInstallDeps() PluginInstallDeps {
	return PluginInstallDeps{
		GitAvailable:           func() bool { return false },
		SSHConfiguredForGitHub: func() (bool, error) { return false, nil },
		FetchJson:              func(string, map[string]string) (any, error) { return nil, errors.New("no fetch in these tests") },
		Run: func(string, []string, PluginCommandOptions) (PluginCommandResult, error) {
			return PluginCommandResult{}, errors.New("no command in these tests")
		},
	}
}

func dependenciesWritePlugin(t *testing.T, root, name string) {
	t.Helper()
	dir := filepath.Join(root, "plugins", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data, _ := json.Marshal(map[string]any{"name": name, "description": name})
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

type dependenciesManifestEntry struct {
	Name         string
	Dependencies []string
}

func dependenciesWriteManifest(t *testing.T, root, name string, plugins []dependenciesManifestEntry, extra map[string]any) {
	t.Helper()
	target := filepath.Join(root, ".claude-plugin", "marketplace.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	entries := make([]any, 0, len(plugins))
	for _, entry := range plugins {
		payload := map[string]any{
			"name":   entry.Name,
			"source": "./plugins/" + entry.Name,
		}
		if entry.Dependencies != nil {
			payload["dependencies"] = entry.Dependencies
		}
		entries = append(entries, payload)
	}
	manifest := map[string]any{
		"name":    name,
		"owner":   map[string]any{"name": "Ops"},
		"plugins": entries,
	}
	for key, value := range extra {
		manifest[key] = value
	}
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(target, data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestInstallingWithDependencies(t *testing.T) {
	t.Run("installs a dependency before the plugin that needs it", func(t *testing.T) {
		_, marketDir, _ := dependenciesTestEnv(t)
		dependenciesWritePlugin(t, marketDir, "formatter")
		dependenciesWritePlugin(t, marketDir, "reviewer")
		dependenciesWriteManifest(t, marketDir, "team", []dependenciesManifestEntry{
			{Name: "formatter"},
			{Name: "reviewer", Dependencies: []string{"formatter"}},
		}, nil)
		if _, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, dependenciesMarketplaceDeps(), ""); err != nil {
			t.Fatalf("add: %v", err)
		}
		plan, err := InstallPluginWithDependencies("team", "reviewer", dependenciesInstallDeps())
		if err != nil {
			t.Fatalf("install: %v", err)
		}
		ids := make([]string, 0, len(plan.Installed))
		for _, entry := range plan.Installed {
			ids = append(ids, entry.ID)
		}
		if !reflect.DeepEqual(ids, []string{"formatter@team", "reviewer@team"}) {
			t.Fatalf("ids = %#v", ids)
		}
		installed, _ := LoadInstalledPlugins()
		keys := make([]string, 0, len(installed.Plugins))
		for id := range installed.Plugins {
			keys = append(keys, id)
		}
		sort.Strings(keys)
		if !reflect.DeepEqual(keys, []string{"formatter@team", "reviewer@team"}) {
			t.Fatalf("keys = %#v", keys)
		}
	})

	t.Run("installs a shared dependency once", func(t *testing.T) {
		_, marketDir, _ := dependenciesTestEnv(t)
		dependenciesWritePlugin(t, marketDir, "shared")
		dependenciesWritePlugin(t, marketDir, "left")
		dependenciesWritePlugin(t, marketDir, "right")
		dependenciesWriteManifest(t, marketDir, "team", []dependenciesManifestEntry{
			{Name: "shared"},
			{Name: "left", Dependencies: []string{"shared"}},
			{Name: "right", Dependencies: []string{"shared"}},
		}, nil)
		if _, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, dependenciesMarketplaceDeps(), ""); err != nil {
			t.Fatalf("add: %v", err)
		}
		plan, err := InstallPluginWithDependencies("team", "right", dependenciesInstallDeps())
		if err != nil {
			t.Fatalf("install: %v", err)
		}
		ids := make([]string, 0, len(plan.Installed))
		for _, entry := range plan.Installed {
			ids = append(ids, entry.ID)
		}
		if !reflect.DeepEqual(ids, []string{"shared@team", "right@team"}) {
			t.Fatalf("ids = %#v", ids)
		}
	})

	t.Run("refuses a dependency cycle instead of looping", func(t *testing.T) {
		_, marketDir, _ := dependenciesTestEnv(t)
		dependenciesWritePlugin(t, marketDir, "first")
		dependenciesWritePlugin(t, marketDir, "second")
		dependenciesWriteManifest(t, marketDir, "team", []dependenciesManifestEntry{
			{Name: "first", Dependencies: []string{"second"}},
			{Name: "second", Dependencies: []string{"first"}},
		}, nil)
		if _, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, dependenciesMarketplaceDeps(), ""); err != nil {
			t.Fatalf("add: %v", err)
		}
		_, err := InstallPluginWithDependencies("team", "first", dependenciesInstallDeps())
		if err == nil || !strings.Contains(err.Error(), "Dependency cycle") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("names a dependency the marketplace does not have", func(t *testing.T) {
		_, marketDir, _ := dependenciesTestEnv(t)
		dependenciesWritePlugin(t, marketDir, "reviewer")
		dependenciesWriteManifest(t, marketDir, "team", []dependenciesManifestEntry{
			{Name: "reviewer", Dependencies: []string{"missing"}},
		}, nil)
		if _, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, dependenciesMarketplaceDeps(), ""); err != nil {
			t.Fatalf("add: %v", err)
		}
		_, err := InstallPluginWithDependencies("team", "reviewer", dependenciesInstallDeps())
		if err == nil || !strings.Contains(err.Error(), "no plugin named missing") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses a dependency in another marketplace by default", func(t *testing.T) {
		_, marketDir, secondMarketDir := dependenciesTestEnv(t)
		dependenciesWritePlugin(t, marketDir, "reviewer")
		dependenciesWritePlugin(t, secondMarketDir, "helper")
		dependenciesWriteManifest(t, secondMarketDir, "other", []dependenciesManifestEntry{{Name: "helper"}}, nil)
		dependenciesWriteManifest(t, marketDir, "team", []dependenciesManifestEntry{
			{Name: "reviewer", Dependencies: []string{"helper@other"}},
		}, nil)
		if _, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, dependenciesMarketplaceDeps(), ""); err != nil {
			t.Fatalf("add team: %v", err)
		}
		if _, err := AddMarketplace("other", MarketplaceSource{Source: "directory", Path: secondMarketDir}, dependenciesMarketplaceDeps(), ""); err != nil {
			t.Fatalf("add other: %v", err)
		}
		_, err := InstallPluginWithDependencies("team", "reviewer", dependenciesInstallDeps())
		if err == nil || !strings.Contains(err.Error(), "does not allow dependencies") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("allows a declared cross-marketplace dependency", func(t *testing.T) {
		_, marketDir, secondMarketDir := dependenciesTestEnv(t)
		dependenciesWritePlugin(t, marketDir, "reviewer")
		dependenciesWritePlugin(t, secondMarketDir, "helper")
		dependenciesWriteManifest(t, secondMarketDir, "other", []dependenciesManifestEntry{{Name: "helper"}}, nil)
		dependenciesWriteManifest(t, marketDir, "team", []dependenciesManifestEntry{
			{Name: "reviewer", Dependencies: []string{"helper@other"}},
		}, map[string]any{"allowCrossMarketplaceDependenciesOn": []string{"other"}})
		if _, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, dependenciesMarketplaceDeps(), ""); err != nil {
			t.Fatalf("add team: %v", err)
		}
		if _, err := AddMarketplace("other", MarketplaceSource{Source: "directory", Path: secondMarketDir}, dependenciesMarketplaceDeps(), ""); err != nil {
			t.Fatalf("add other: %v", err)
		}
		plan, err := InstallPluginWithDependencies("team", "reviewer", dependenciesInstallDeps())
		if err != nil {
			t.Fatalf("install: %v", err)
		}
		ids := make([]string, 0, len(plan.Installed))
		for _, entry := range plan.Installed {
			ids = append(ids, entry.ID)
		}
		if !reflect.DeepEqual(ids, []string{"helper@other", "reviewer@team"}) {
			t.Fatalf("ids = %#v", ids)
		}
	})

	t.Run("still refuses a marketplace that is not registered", func(t *testing.T) {
		dependenciesTestEnv(t)
		_, err := InstallPluginWithDependencies("ghost", "reviewer", dependenciesInstallDeps())
		var installErr *PluginInstallError
		if !errors.As(err, &installErr) {
			t.Fatalf("err = %v, want PluginInstallError", err)
		}
	})

	t.Run("rolls back newly installed dependencies when the main install fails", func(t *testing.T) {
		pluginsDir, marketDir, _ := dependenciesTestEnv(t)
		dependenciesWritePlugin(t, marketDir, "formatter")
		dependenciesWriteManifest(t, marketDir, "team", []dependenciesManifestEntry{
			{Name: "formatter"},
			{Name: "reviewer", Dependencies: []string{"formatter"}},
		}, nil)
		if _, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, dependenciesMarketplaceDeps(), ""); err != nil {
			t.Fatalf("add: %v", err)
		}
		if _, err := InstallPluginWithDependencies("team", "reviewer", dependenciesInstallDeps()); err == nil {
			t.Fatalf("expected install failure")
		}
		installed, _ := LoadInstalledPlugins()
		if len(installed.Plugins) != 0 {
			t.Fatalf("plugins = %#v", installed.Plugins)
		}
		cache := filepath.Join(pluginsDir, "cache", "team", "formatter", "0.0.0")
		if _, err := os.Stat(cache); err == nil {
			t.Fatalf("cache dir should be rolled back")
		}
	})

	t.Run("rollback restores a dependency's prior version record and files", func(t *testing.T) {
		pluginsDir, marketDir, _ := dependenciesTestEnv(t)
		dependenciesWritePlugin(t, marketDir, "formatter")
		dependenciesWriteManifest(t, marketDir, "team", []dependenciesManifestEntry{
			{Name: "formatter"},
			{Name: "reviewer", Dependencies: []string{"formatter"}},
		}, nil)
		if _, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, dependenciesMarketplaceDeps(), ""); err != nil {
			t.Fatalf("add: %v", err)
		}
		oldPath := filepath.Join(pluginsDir, "cache", "team", "formatter", "0.9.0")
		if err := os.MkdirAll(oldPath, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(oldPath, "marker.txt"), []byte("old version"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		registry := map[string]any{
			"version": 2,
			"plugins": map[string]any{
				"formatter@team": []any{map[string]any{
					"scope": "user", "installPath": oldPath, "version": "0.9.0", "installedAt": "2026-01-01T00:00:00.000Z",
				}},
			},
		}
		registryData, _ := json.Marshal(registry)
		if err := os.WriteFile(filepath.Join(pluginsDir, "installed_plugins.json"), registryData, 0o644); err != nil {
			t.Fatalf("write registry: %v", err)
		}
		if _, err := InstallPluginWithDependencies("team", "reviewer", dependenciesInstallDeps()); err == nil {
			t.Fatalf("expected install failure")
		}
		installed, _ := LoadInstalledPlugins()
		records := installed.Plugins["formatter@team"]
		if len(records) != 1 || records[0].Version != "0.9.0" {
			t.Fatalf("records = %#v", records)
		}
		marker, err := os.ReadFile(filepath.Join(oldPath, "marker.txt"))
		if err != nil || string(marker) != "old version" {
			t.Fatalf("marker = %q, err = %v", string(marker), err)
		}
		if _, err := os.Stat(filepath.Join(pluginsDir, "cache", "team", "formatter", "0.0.0")); err == nil {
			t.Fatalf("new version dir should be gone")
		}
	})

	t.Run("describe discloses transitive cross-marketplace dependency sources", func(t *testing.T) {
		_, marketDir, secondMarketDir := dependenciesTestEnv(t)
		dependenciesWritePlugin(t, marketDir, "reviewer")
		dependenciesWritePlugin(t, secondMarketDir, "helper")
		dependenciesWriteManifest(t, secondMarketDir, "other", []dependenciesManifestEntry{{Name: "helper"}}, nil)
		dependenciesWriteManifest(t, marketDir, "team", []dependenciesManifestEntry{
			{Name: "reviewer", Dependencies: []string{"helper@other"}},
		}, map[string]any{"allowCrossMarketplaceDependenciesOn": []string{"other"}})
		if _, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, dependenciesMarketplaceDeps(), ""); err != nil {
			t.Fatalf("add team: %v", err)
		}
		if _, err := AddMarketplace("other", MarketplaceSource{Source: "directory", Path: secondMarketDir}, dependenciesMarketplaceDeps(), ""); err != nil {
			t.Fatalf("add other: %v", err)
		}
		source, err := DescribePluginInstallSource("team", "reviewer")
		if err != nil {
			t.Fatalf("describe: %v", err)
		}
		if len(source.DependencySources) != 1 {
			t.Fatalf("dependencySources = %#v", source.DependencySources)
		}
		dep := source.DependencySources[0]
		if dep.ID != "helper@other" || dep.Marketplace != "other" || !dep.CrossMarketplace || !strings.Contains(dep.PluginSource, "helper") {
			t.Fatalf("dependency = %#v", dep)
		}
	})
}
