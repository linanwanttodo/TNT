// 插件安装/卸载的单元测试（翻译自 core/plugins/pluginInstall.vitest.ts）。
package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testDeps(overrides ...func(*PluginInstallDeps)) PluginInstallDeps {
	deps := PluginInstallDeps{
		GitAvailable: func() bool { return false },
		SSHConfiguredForGitHub: func() (bool, error) {
			return false, nil
		},
		FetchJson: func(rawURL string, headers map[string]string) (any, error) {
			return nil, &PluginInstallError{Message: "no fetch in these tests"}
		},
		Run: func(file string, args []string, options PluginCommandOptions) (PluginCommandResult, error) {
			return PluginCommandResult{Code: 0, Stdout: "", Stderr: ""}, nil
		},
	}
	for _, override := range overrides {
		override(&deps)
	}
	return deps
}

func writeTestMarketplace(t *testing.T, marketDir string, declarations []map[string]any) {
	t.Helper()
	target := filepath.Join(marketDir, ".claude-plugin", "marketplace.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{
		"name":    "local-market",
		"owner":   map[string]any{"name": "Ops"},
		"plugins": declarations,
	}
	encoded, _ := json.Marshal(payload)
	if err := os.WriteFile(target, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeTestPluginSource(t *testing.T, marketDir, rel, name, description string) string {
	t.Helper()
	dir := filepath.Join(marketDir, rel)
	if err := os.MkdirAll(filepath.Join(dir, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	pluginManifest := map[string]any{"name": name, "commands": []string{"./commands"}}
	if description != "" {
		pluginManifest["description"] = description
	}
	encoded, _ := json.Marshal(pluginManifest)
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "commands", "hello.md"), []byte("Say hello.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func registerTestMarketplace(t *testing.T, cacheDir, marketDir string) {
	t.Helper()
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	registry := map[string]any{
		"local-market": map[string]any{
			"source":          map[string]any{"source": "directory", "path": marketDir},
			"installLocation": filepath.Join(marketDir, ".claude-plugin", "marketplace.json"),
			"lastUpdated":     "2026-01-15T10:30:00.000Z",
		},
	}
	encoded, _ := json.Marshal(registry)
	if err := os.WriteFile(filepath.Join(cacheDir, "known_marketplaces.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
}

func setupPluginInstallDirs(t *testing.T) (string, string) {
	t.Helper()
	cacheDir := t.TempDir()
	marketDir := t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", cacheDir)
	return cacheDir, marketDir
}

func TestInstallPluginFromMarketplace(t *testing.T) {
	t.Run("copies relative source into cache and records it", func(t *testing.T) {
		cacheDir, marketDir := setupPluginInstallDirs(t)
		writeTestPluginSource(t, marketDir, filepath.Join("plugins", "formatter"), "formatter", "Formats code")
		writeTestMarketplace(t, marketDir, []map[string]any{
			{"name": "formatter", "source": "./plugins/formatter", "version": "1.2.0"},
		})
		registerTestMarketplace(t, cacheDir, marketDir)

		installed, err := InstallPlugin("local-market", "formatter", testDeps())
		if err != nil {
			t.Fatal(err)
		}
		if installed.ID != "formatter@local-market" || installed.Version != "1.2.0" || installed.Reused {
			t.Fatalf("unexpected installed: %+v", installed)
		}
		if _, err := os.Stat(filepath.Join(installed.InstallPath, "plugin.json")); err != nil {
			t.Fatalf("plugin.json missing: %v", err)
		}
		if _, err := os.Stat(filepath.Join(installed.InstallPath, "commands", "hello.md")); err != nil {
			t.Fatalf("commands/hello.md missing: %v", err)
		}
		registry, err := instLoadInstalledPlugins()
		if err != nil {
			t.Fatal(err)
		}
		entry := registry.Plugins["formatter@local-market"]
		if len(entry) != 1 {
			t.Fatalf("expected one entry, got %d", len(entry))
		}
		if entry[0].Scope != "user" || entry[0].InstallPath != installed.InstallPath {
			t.Fatalf("unexpected entry: %+v", entry[0])
		}
		if !strings.HasPrefix(entry[0].InstalledAt, "2026-") && !strings.Contains(entry[0].InstalledAt, "T") {
			t.Fatalf("installedAt not ISO: %q", entry[0].InstalledAt)
		}
	})

	t.Run("reuses an installation already in place", func(t *testing.T) {
		cacheDir, marketDir := setupPluginInstallDirs(t)
		writeTestPluginSource(t, marketDir, filepath.Join("plugins", "formatter"), "formatter", "")
		writeTestMarketplace(t, marketDir, []map[string]any{{"name": "formatter", "source": "./plugins/formatter"}})
		registerTestMarketplace(t, cacheDir, marketDir)
		if _, err := InstallPlugin("local-market", "formatter", testDeps()); err != nil {
			t.Fatal(err)
		}
		again, err := InstallPlugin("local-market", "formatter", testDeps())
		if err != nil {
			t.Fatal(err)
		}
		if !again.Reused {
			t.Fatal("expected reused install")
		}
		registry, _ := instLoadInstalledPlugins()
		if len(registry.Plugins["formatter@local-market"]) != 1 {
			t.Fatal("expected one registry record")
		}
	})

	t.Run("defaults version when entry declares none", func(t *testing.T) {
		cacheDir, marketDir := setupPluginInstallDirs(t)
		writeTestPluginSource(t, marketDir, filepath.Join("plugins", "plain"), "plain", "")
		writeTestMarketplace(t, marketDir, []map[string]any{{"name": "plain", "source": "./plugins/plain"}})
		registerTestMarketplace(t, cacheDir, marketDir)
		installed, err := InstallPlugin("local-market", "plain", testDeps())
		if err != nil {
			t.Fatal(err)
		}
		if installed.Version != "0.0.0" {
			t.Fatalf("expected 0.0.0, got %s", installed.Version)
		}
		if !strings.HasSuffix(installed.InstallPath, filepath.Join("plain", "0.0.0")) {
			t.Fatalf("unexpected install path: %s", installed.InstallPath)
		}
	})

	t.Run("makes plugin visible to discovery once installed", func(t *testing.T) {
		cacheDir, marketDir := setupPluginInstallDirs(t)
		writeTestPluginSource(t, marketDir, filepath.Join("plugins", "formatter"), "formatter", "Formats code")
		writeTestMarketplace(t, marketDir, []map[string]any{{"name": "formatter", "source": "./plugins/formatter"}})
		registerTestMarketplace(t, cacheDir, marketDir)
		if _, err := InstallPlugin("local-market", "formatter", testDeps()); err != nil {
			t.Fatal(err)
		}
		discovered := []string{}
		for _, plugin := range LoadAllPlugins().Plugins {
			discovered = append(discovered, plugin.ID)
		}
		found := false
		for _, id := range discovered {
			if id == "formatter@local-market" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("plugin not discovered by loader: %v", discovered)
		}
		_ = cacheDir
	})

	t.Run("refuses unknown marketplace", func(t *testing.T) {
		_, _ = setupPluginInstallDirs(t)
		_, err := InstallPlugin("nope", "formatter", testDeps())
		if err == nil || !strings.Contains(err.Error(), "No marketplace named nope") {
			t.Fatalf("expected unknown marketplace error, got %v", err)
		}
	})

	t.Run("refuses marketplace whose cache is gone", func(t *testing.T) {
		cacheDir, marketDir := setupPluginInstallDirs(t)
		writeTestMarketplace(t, marketDir, []map[string]any{{"name": "formatter", "source": "./plugins/formatter"}})
		registerTestMarketplace(t, cacheDir, marketDir)
		_ = os.RemoveAll(filepath.Join(marketDir, ".claude-plugin"))
		_, err := InstallPlugin("local-market", "formatter", testDeps())
		if err == nil || !strings.Contains(err.Error(), "not fetched") {
			t.Fatalf("expected not fetched error, got %v", err)
		}
	})

	t.Run("refuses plugin marketplace does not declare", func(t *testing.T) {
		cacheDir, marketDir := setupPluginInstallDirs(t)
		writeTestPluginSource(t, marketDir, filepath.Join("plugins", "formatter"), "formatter", "")
		writeTestMarketplace(t, marketDir, []map[string]any{{"name": "formatter", "source": "./plugins/formatter"}})
		registerTestMarketplace(t, cacheDir, marketDir)
		_, err := InstallPlugin("local-market", "missing", testDeps())
		if err == nil || !strings.Contains(err.Error(), "no plugin named missing") {
			t.Fatalf("expected missing plugin error, got %v", err)
		}
	})

	t.Run("refuses relative source absent from marketplace", func(t *testing.T) {
		cacheDir, marketDir := setupPluginInstallDirs(t)
		writeTestMarketplace(t, marketDir, []map[string]any{{"name": "ghost", "source": "./plugins/ghost"}})
		registerTestMarketplace(t, cacheDir, marketDir)
		_, err := InstallPlugin("local-market", "ghost", testDeps())
		if err == nil || !strings.Contains(err.Error(), "missing from marketplace") {
			t.Fatalf("expected source missing error, got %v", err)
		}
	})

	t.Run("names git requirement when git unavailable", func(t *testing.T) {
		cacheDir, marketDir := setupPluginInstallDirs(t)
		writeTestMarketplace(t, marketDir, []map[string]any{{"name": "remote", "source": "github:acme/tools"}})
		registerTestMarketplace(t, cacheDir, marketDir)
		_, err := InstallPlugin("local-market", "remote", testDeps(func(deps *PluginInstallDeps) {
			deps.GitAvailable = func() bool { return false }
		}))
		if err == nil || !strings.Contains(err.Error(), "needs git to be installed") {
			t.Fatalf("expected needs git error, got %v", err)
		}
	})

	t.Run("clones github plugin and records commit", func(t *testing.T) {
		cacheDir, marketDir := setupPluginInstallDirs(t)
		writeTestMarketplace(t, marketDir, []map[string]any{
			{"name": "remote", "source": "github:acme/tools", "version": "2.0.0"},
		})
		registerTestMarketplace(t, cacheDir, marketDir)
		runs := [][]string{}
		gitDeps := testDeps(func(deps *PluginInstallDeps) {
			deps.GitAvailable = func() bool { return true }
			deps.SSHConfiguredForGitHub = func() (bool, error) { return false, nil }
			deps.Run = func(file string, args []string, options PluginCommandOptions) (PluginCommandResult, error) {
				call := append([]string{file}, args...)
				runs = append(runs, call)
				if len(args) > 0 && args[0] == "clone" {
					target := args[len(args)-1]
					_ = os.MkdirAll(target, 0o755)
					encoded, _ := json.Marshal(map[string]any{"name": "remote"})
					_ = os.WriteFile(filepath.Join(target, "plugin.json"), encoded, 0o644)
				}
				if len(args) > 0 && args[0] == "rev-parse" {
					return PluginCommandResult{Code: 0, Stdout: "abc123def456\n"}, nil
				}
				return PluginCommandResult{Code: 0}, nil
			}
		})
		installed, err := InstallPlugin("local-market", "remote", gitDeps)
		if err != nil {
			t.Fatal(err)
		}
		if len(runs) == 0 || len(runs[0]) < 2 || runs[0][1] != "clone" {
			t.Fatalf("expected clone command first, got %v", runs)
		}
		if installed.GitCommitSha != "abc123def456" {
			t.Fatalf("expected commit sha, got %q", installed.GitCommitSha)
		}
		registry, _ := instLoadInstalledPlugins()
		if registry.Plugins["remote@local-market"][0].GitCommitSha != "abc123def456" {
			t.Fatal("commit sha not recorded")
		}
	})

	t.Run("refuses source form it cannot resolve", func(t *testing.T) {
		cacheDir, marketDir := setupPluginInstallDirs(t)
		writeTestMarketplace(t, marketDir, []map[string]any{{"name": "weird", "source": "ftp:https://example.test/p.json"}})
		registerTestMarketplace(t, cacheDir, marketDir)
		_, err := InstallPlugin("local-market", "weird", testDeps())
		if err == nil || !strings.Contains(err.Error(), "Unsupported plugin source") {
			t.Fatalf("expected unsupported source error, got %v", err)
		}
	})

	t.Run("failed install over existing target leaves it and old records intact", func(t *testing.T) {
		cacheDir, marketDir := setupPluginInstallDirs(t)
		target := filepath.Join(cacheDir, "cache", "local-market", "formatter", "2.0.0")
		_ = os.MkdirAll(target, 0o755)
		_ = os.WriteFile(filepath.Join(target, "marker.txt"), []byte("previous tree"), 0o644)
		oldPath := filepath.Join(cacheDir, "cache", "local-market", "formatter", "1.0.0")
		_ = os.MkdirAll(oldPath, 0o755)
		registry := map[string]any{
			"version": 2,
			"plugins": map[string]any{
				"formatter@local-market": []map[string]any{
					{"scope": "user", "installPath": oldPath, "version": "1.0.0", "installedAt": "2026-01-01T00:00:00.000Z"},
				},
			},
		}
		encoded, _ := json.Marshal(registry)
		_ = os.WriteFile(filepath.Join(cacheDir, "installed_plugins.json"), encoded, 0o644)
		writeTestMarketplace(t, marketDir, []map[string]any{
			{"name": "formatter", "source": "github:acme/formatter", "version": "2.0.0"},
		})
		registerTestMarketplace(t, cacheDir, marketDir)
		_, err := InstallPlugin("local-market", "formatter", testDeps(func(deps *PluginInstallDeps) {
			deps.GitAvailable = func() bool { return true }
			deps.Run = func(file string, args []string, options PluginCommandOptions) (PluginCommandResult, error) {
				return PluginCommandResult{Code: 1, Stderr: "clone failed"}, nil
			}
		}))
		if err == nil {
			t.Fatal("expected install failure")
		}
		marker, err := os.ReadFile(filepath.Join(target, "marker.txt"))
		if err != nil || string(marker) != "previous tree" {
			t.Fatalf("existing target damaged: %v %q", err, marker)
		}
		state, err := instLoadInstalledPlugins()
		if err != nil {
			t.Fatal(err)
		}
		records := state.Plugins["formatter@local-market"]
		if len(records) != 1 || records[0].Version != "1.0.0" || records[0].InstallPath != oldPath {
			t.Fatalf("previous records damaged: %+v", records)
		}
	})
}

func TestUninstallPlugin(t *testing.T) {
	t.Run("drops registry record and leaves cache alone", func(t *testing.T) {
		cacheDir, marketDir := setupPluginInstallDirs(t)
		writeTestPluginSource(t, marketDir, filepath.Join("plugins", "formatter"), "formatter", "")
		writeTestMarketplace(t, marketDir, []map[string]any{{"name": "formatter", "source": "./plugins/formatter"}})
		registerTestMarketplace(t, cacheDir, marketDir)
		installed, err := InstallPlugin("local-market", "formatter", testDeps())
		if err != nil {
			t.Fatal(err)
		}
		if removed := UninstallPlugin("formatter@local-market"); removed != 1 {
			t.Fatalf("expected 1 removed, got %d", removed)
		}
		registry, _ := instLoadInstalledPlugins()
		if _, ok := registry.Plugins["formatter@local-market"]; ok {
			t.Fatal("record must be removed")
		}
		if _, err := os.Stat(installed.InstallPath); err != nil {
			t.Fatalf("cache files must remain: %v", err)
		}
	})

	t.Run("reports nothing removed for unknown id", func(t *testing.T) {
		cacheDir, marketDir := setupPluginInstallDirs(t)
		registerTestMarketplace(t, cacheDir, marketDir)
		if removed := UninstallPlugin("ghost@local-market"); removed != 0 {
			t.Fatalf("expected 0 removed, got %d", removed)
		}
	})
}
