// 测试市场/已安装插件注册表：往返、临时文件清理、名字与路径校验、损坏报错与缓存包含检查。
//
// 来源：core/plugins/marketplaceRegistry.vitest.ts
package plugins

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func marketplaceRegistryTestEnv(t *testing.T) string {
	t.Helper()
	cacheDir := t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", cacheDir)
	return cacheDir
}

func marketplaceRegistryRecord(cacheDir string) KnownMarketplace {
	return KnownMarketplace{
		Source:          MarketplaceSource{Source: "directory", Path: "/srv/team-marketplace"},
		InstallLocation: filepath.Join(cacheDir, "marketplaces", "team", ".claude-plugin", "marketplace.json"),
		LastUpdated:     "2026-01-15T10:30:00.000Z",
	}
}

func TestKnownMarketplacesRegistry(t *testing.T) {
	t.Run("reads an empty registry when the file is absent", func(t *testing.T) {
		marketplaceRegistryTestEnv(t)
		known, err := LoadKnownMarketplaces()
		if err != nil || len(known) != 0 {
			t.Fatalf("known = %#v, err = %v", known, err)
		}
	})

	t.Run("round-trips a marketplace record", func(t *testing.T) {
		cacheDir := marketplaceRegistryTestEnv(t)
		record := marketplaceRegistryRecord(cacheDir)
		if _, err := RememberMarketplace("team", record); err != nil {
			t.Fatalf("remember: %v", err)
		}
		known, err := LoadKnownMarketplaces()
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if !reflect.DeepEqual(known["team"], record) {
			t.Fatalf("record = %#v, want %#v", known["team"], record)
		}
		if _, err := os.Stat(filepath.Join(cacheDir, "known_marketplaces.json")); err != nil {
			t.Fatalf("registry file missing: %v", err)
		}
	})

	t.Run("keeps other records when one marketplace is added", func(t *testing.T) {
		cacheDir := marketplaceRegistryTestEnv(t)
		record := marketplaceRegistryRecord(cacheDir)
		if _, err := RememberMarketplace("team", record); err != nil {
			t.Fatalf("remember: %v", err)
		}
		personal := record
		personal.InstallLocation = filepath.Join(cacheDir, "marketplaces", "personal", "marketplace.json")
		if _, err := RememberMarketplace("personal", personal); err != nil {
			t.Fatalf("remember: %v", err)
		}
		known, _ := LoadKnownMarketplaces()
		names := make([]string, 0, len(known))
		for name := range known {
			names = append(names, name)
		}
		sort.Strings(names)
		if !reflect.DeepEqual(names, []string{"personal", "team"}) {
			t.Fatalf("names = %#v", names)
		}
	})

	t.Run("returns the previous record so a caller can detect a re-add", func(t *testing.T) {
		cacheDir := marketplaceRegistryTestEnv(t)
		record := marketplaceRegistryRecord(cacheDir)
		if _, err := RememberMarketplace("team", record); err != nil {
			t.Fatalf("remember: %v", err)
		}
		previous, err := RememberMarketplace("team", record)
		if err != nil {
			t.Fatalf("remember: %v", err)
		}
		if previous == nil || previous.InstallLocation != record.InstallLocation {
			t.Fatalf("previous = %#v", previous)
		}
	})

	t.Run("leaves no temporary file behind after a write", func(t *testing.T) {
		cacheDir := marketplaceRegistryTestEnv(t)
		if _, err := RememberMarketplace("team", marketplaceRegistryRecord(cacheDir)); err != nil {
			t.Fatalf("remember: %v", err)
		}
		entries, err := os.ReadDir(cacheDir)
		if err != nil {
			t.Fatalf("readdir: %v", err)
		}
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".tmp") {
				t.Fatalf("temporary file left: %s", entry.Name())
			}
		}
	})

	t.Run("refuses a name that could escape the cache directory", func(t *testing.T) {
		cacheDir := marketplaceRegistryTestEnv(t)
		record := marketplaceRegistryRecord(cacheDir)
		for _, bad := range []string{"../evil", "a/b", "", ".hidden", "spaced name"} {
			_, err := RememberMarketplace(bad, record)
			var registryErr *MarketplaceRegistryError
			if !errors.As(err, &registryErr) {
				t.Fatalf("RememberMarketplace(%q) err = %v, want MarketplaceRegistryError", bad, err)
			}
		}
	})

	t.Run("refuses a relative install location", func(t *testing.T) {
		marketplaceRegistryTestEnv(t)
		record := KnownMarketplace{
			Source:          MarketplaceSource{Source: "directory", Path: "/srv/team-marketplace"},
			InstallLocation: "relative/path.json",
			LastUpdated:     "2026-01-15T10:30:00.000Z",
		}
		if _, err := RememberMarketplace("team", record); err == nil || !strings.Contains(err.Error(), "absolute") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("removes a marketplace and reports whether it was there", func(t *testing.T) {
		cacheDir := marketplaceRegistryTestEnv(t)
		record := marketplaceRegistryRecord(cacheDir)
		if _, err := RememberMarketplace("team", record); err != nil {
			t.Fatalf("remember: %v", err)
		}
		removed, err := ForgetMarketplace("team")
		if err != nil || removed == nil || removed.InstallLocation != record.InstallLocation {
			t.Fatalf("removed = %#v, err = %v", removed, err)
		}
		known, _ := LoadKnownMarketplaces()
		if _, exists := known["team"]; exists {
			t.Fatalf("team should be gone")
		}
		again, err := ForgetMarketplace("team")
		if err != nil || again != nil {
			t.Fatalf("again = %#v, err = %v", again, err)
		}
	})

	t.Run("reports a corrupted registry with its path", func(t *testing.T) {
		cacheDir := marketplaceRegistryTestEnv(t)
		if err := os.WriteFile(filepath.Join(cacheDir, "known_marketplaces.json"), []byte("{not json"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		_, err := LoadKnownMarketplaces()
		if err == nil || !strings.Contains(err.Error(), "Corrupted marketplace registry") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("sanitizes the checkout directory for a cache name", func(t *testing.T) {
		cacheDir := marketplaceRegistryTestEnv(t)
		got, err := MarketplaceCheckoutDir("team")
		if err != nil {
			t.Fatalf("checkout dir: %v", err)
		}
		want := filepath.Join(cacheDir, "marketplaces", "team")
		if got != want {
			t.Fatalf("checkout dir = %q, want %q", got, want)
		}
	})
}

func TestInstalledPluginsRegistry(t *testing.T) {
	t.Run("upgrades the legacy single-entry shape to scoped entries", func(t *testing.T) {
		cacheDir := marketplaceRegistryTestEnv(t)
		data := `{"version":1,"plugins":{"formatter@team":{"version":"1.2.0","installedAt":"2026-01-15T10:30:00.000Z","installPath":"/plugins/cache/team/formatter/1.2.0","gitCommitSha":"abc123"}}}`
		if err := os.WriteFile(filepath.Join(cacheDir, "installed_plugins.json"), []byte(data), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		loaded, err := LoadInstalledPlugins()
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if loaded.Version != 2 {
			t.Fatalf("version = %d", loaded.Version)
		}
		want := []PluginInstallationEntry{{
			Scope:        "user",
			InstallPath:  "/plugins/cache/team/formatter/1.2.0",
			Version:      "1.2.0",
			InstalledAt:  "2026-01-15T10:30:00.000Z",
			GitCommitSha: "abc123",
		}}
		if !reflect.DeepEqual(loaded.Plugins["formatter@team"], want) {
			t.Fatalf("entries = %#v, want %#v", loaded.Plugins["formatter@team"], want)
		}
	})

	t.Run("replaces only the installation with the same scope and project", func(t *testing.T) {
		marketplaceRegistryTestEnv(t)
		_ = RecordPluginInstallation("formatter@team", PluginInstallationEntry{
			Scope: "user", InstallPath: "/plugins/cache/team/formatter/1.0.0", Version: "1.0.0",
		})
		_ = RecordPluginInstallation("formatter@team", PluginInstallationEntry{
			Scope: "project", ProjectPath: "/repo", InstallPath: "/repo/.tnt/plugins/formatter", Version: "1.0.0",
		})
		_ = RecordPluginInstallation("formatter@team", PluginInstallationEntry{
			Scope: "user", InstallPath: "/plugins/cache/team/formatter/1.1.0", Version: "1.1.0",
		})
		loaded, err := LoadInstalledPlugins()
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		entries := loaded.Plugins["formatter@team"]
		if len(entries) != 2 {
			t.Fatalf("entries = %#v", entries)
		}
		scopes := []string{entries[0].Scope, entries[1].Scope}
		sort.Strings(scopes)
		if !reflect.DeepEqual(scopes, []string{"project", "user"}) {
			t.Fatalf("scopes = %#v", scopes)
		}
		for _, entry := range entries {
			if entry.Scope == "user" && !strings.Contains(entry.InstallPath, "1.1.0") {
				t.Fatalf("user path = %q", entry.InstallPath)
			}
		}
	})

	t.Run("removes every installation of an id and counts them", func(t *testing.T) {
		marketplaceRegistryTestEnv(t)
		_ = RecordPluginInstallation("formatter@team", PluginInstallationEntry{Scope: "user", InstallPath: "/a"})
		_ = RecordPluginInstallation("formatter@team", PluginInstallationEntry{Scope: "project", ProjectPath: "/repo", InstallPath: "/b"})
		removed, err := RemovePluginInstallation("formatter@team")
		if err != nil || removed != 2 {
			t.Fatalf("removed = %d, err = %v", removed, err)
		}
		loaded, _ := LoadInstalledPlugins()
		if _, exists := loaded.Plugins["formatter@team"]; exists {
			t.Fatalf("id should be removed")
		}
		again, _ := RemovePluginInstallation("formatter@team")
		if again != 0 {
			t.Fatalf("again = %d", again)
		}
	})

	t.Run("refuses an id that is not name@marketplace", func(t *testing.T) {
		marketplaceRegistryTestEnv(t)
		if err := RecordPluginInstallation("formatter", PluginInstallationEntry{Scope: "user", InstallPath: "/a"}); err == nil {
			t.Fatalf("expected error")
		}
		var registryErr *MarketplaceRegistryError
		if err := RecordPluginInstallation("../../evil@team", PluginInstallationEntry{Scope: "user", InstallPath: "/a"}); !errors.As(err, &registryErr) {
			t.Fatalf("err = %v, want MarketplaceRegistryError", err)
		}
	})

	t.Run("returns an empty envelope for a missing file", func(t *testing.T) {
		marketplaceRegistryTestEnv(t)
		loaded, err := LoadInstalledPlugins()
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if loaded.Version != 2 || len(loaded.Plugins) != 0 {
			t.Fatalf("loaded = %#v", loaded)
		}
	})
}

func TestCacheContainment(t *testing.T) {
	cacheDir := marketplaceRegistryTestEnv(t)
	root := filepath.Join(cacheDir, "marketplaces")
	var registryErr *MarketplaceRegistryError
	if err := AssertInsideCache(root, "/etc/passwd"); !errors.As(err, &registryErr) {
		t.Fatalf("err = %v, want MarketplaceRegistryError", err)
	}
	if err := AssertInsideCache(root, filepath.Join(root, "team")); err != nil {
		t.Fatalf("inside path rejected: %v", err)
	}
	registryErr = nil
	if err := AssertInsideCache(root, filepath.Join(cacheDir, "somewhere-else")); !errors.As(err, &registryErr) {
		t.Fatalf("err = %v, want MarketplaceRegistryError", err)
	}
}
