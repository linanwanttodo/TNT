// 对象形插件来源与引用解析的单元测试（翻译自 core/plugins/pluginSources.vitest.ts）。
package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func sourceDeps(overrides ...func(*PluginInstallDeps)) PluginInstallDeps {
	return testDeps(append([]func(*PluginInstallDeps){func(deps *PluginInstallDeps) {
		deps.GitAvailable = func() bool { return true }
	}}, overrides...)...)
}

func setupSourceTestDirs(t *testing.T) (string, string) {
	t.Helper()
	pluginsDir := t.TempDir()
	marketDir := t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	return pluginsDir, marketDir
}

func writeSourceManifest(t *testing.T, marketDir string, plugins []any) {
	t.Helper()
	target := filepath.Join(marketDir, ".claude-plugin", "marketplace.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(map[string]any{
		"name":    "team",
		"owner":   map[string]any{"name": "Ops"},
		"plugins": plugins,
	})
	if err := os.WriteFile(target, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
}

func registerSourceMarketplace(t *testing.T, pluginsDir, marketDir string) {
	t.Helper()
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	registry := map[string]any{
		"team": map[string]any{
			"source":          map[string]any{"source": "directory", "path": marketDir},
			"installLocation": filepath.Join(marketDir, ".claude-plugin", "marketplace.json"),
			"lastUpdated":     "2026-01-15T10:30:00.000Z",
		},
	}
	encoded, _ := json.Marshal(registry)
	if err := os.WriteFile(filepath.Join(pluginsDir, "known_marketplaces.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestObjectShapedPluginSources(t *testing.T) {
	t.Run("are accepted by the manifest validator", func(t *testing.T) {
		manifest, err := instParseMarketplaceManifest(map[string]any{
			"name":  "team",
			"owner": map[string]any{"name": "Ops"},
			"plugins": []any{
				map[string]any{"name": "a", "source": map[string]any{"source": "npm", "package": "acme-plugin"}},
				map[string]any{"name": "b", "source": map[string]any{"source": "url", "url": "https://git.test/a.git"}},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(manifest.Plugins) != 2 {
			t.Fatalf("expected 2 plugins, got %d", len(manifest.Plugins))
		}
		expected := map[string]any{"source": "npm", "package": "acme-plugin"}
		if !reflect.DeepEqual(manifest.Plugins[0].Source, expected) {
			t.Fatalf("source mismatch: %#v", manifest.Plugins[0].Source)
		}
	})

	t.Run("still refuses entry with no usable source", func(t *testing.T) {
		_, err := instParseMarketplaceManifest(map[string]any{
			"name":  "team",
			"owner": map[string]any{"name": "Ops"},
			"plugins": []any{
				map[string]any{"name": "a", "source": map[string]any{"package": "acme"}},
			},
		})
		if err == nil || !strings.Contains(err.Error(), "name and a source") {
			t.Fatalf("expected name and source error, got %v", err)
		}
	})

	t.Run("installs npm package source", func(t *testing.T) {
		pluginsDir, marketDir := setupSourceTestDirs(t)
		writeSourceManifest(t, marketDir, []any{
			map[string]any{"name": "tool", "source": map[string]any{"source": "npm", "package": "acme-plugin"}},
		})
		registerSourceMarketplace(t, pluginsDir, marketDir)
		calls := [][]string{}
		originalExtract := instSafeExtractTarball
		t.Cleanup(func() { instSafeExtractTarball = originalExtract })
		instSafeExtractTarball = func(archive, dest string) error {
			manifestDir := filepath.Join(dest, "package", ".claude-plugin")
			if err := os.MkdirAll(manifestDir, 0o755); err != nil {
				return err
			}
			encoded, _ := json.Marshal(map[string]any{"name": "tool"})
			return os.WriteFile(filepath.Join(manifestDir, "plugin.json"), encoded, 0o644)
		}
		_, err := InstallPlugin("team", "tool", sourceDeps(func(deps *PluginInstallDeps) {
			deps.Run = func(file string, args []string, options PluginCommandOptions) (PluginCommandResult, error) {
				calls = append(calls, append([]string{file}, args...))
				if file == "npm" {
					return PluginCommandResult{Code: 0, Stdout: `[{"filename":"acme-plugin-1.0.0.tgz"}]`}, nil
				}
				return PluginCommandResult{Code: 0}, nil
			}
		}))
		if err != nil {
			t.Fatal(err)
		}
		if len(calls) == 0 || calls[0][0] != "npm" {
			t.Fatalf("expected npm command first, got %v", calls)
		}
		joined := strings.Join(calls[0], " ")
		if !strings.Contains(joined, "acme-plugin") || !strings.Contains(joined, "--ignore-scripts") {
			t.Fatalf("unexpected npm args: %v", calls[0])
		}
	})

	t.Run("honours ref on github source", func(t *testing.T) {
		pluginsDir, marketDir := setupSourceTestDirs(t)
		writeSourceManifest(t, marketDir, []any{
			map[string]any{"name": "tool", "source": map[string]any{"source": "github", "repo": "acme/tools", "ref": "stable"}},
		})
		registerSourceMarketplace(t, pluginsDir, marketDir)
		clones := [][]string{}
		_, err := InstallPlugin("team", "tool", sourceDeps(func(deps *PluginInstallDeps) {
			deps.Run = func(file string, args []string, options PluginCommandOptions) (PluginCommandResult, error) {
				if file == "git" && len(args) > 0 && args[0] == "clone" {
					clones = append(clones, args)
					_ = os.MkdirAll(args[len(args)-1], 0o755)
				}
				return PluginCommandResult{Code: 0}, nil
			}
		}))
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(clones[0], " ")
		for _, want := range []string{"--branch", "stable", "https://github.com/acme/tools.git"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("clone args missing %q: %v", want, clones[0])
			}
		}
	})

	t.Run("fetches url source as git repository", func(t *testing.T) {
		pluginsDir, marketDir := setupSourceTestDirs(t)
		writeSourceManifest(t, marketDir, []any{
			map[string]any{"name": "tool", "source": map[string]any{"source": "url", "url": "https://git.test/acme/tool.git"}},
		})
		registerSourceMarketplace(t, pluginsDir, marketDir)
		clones := [][]string{}
		_, err := InstallPlugin("team", "tool", sourceDeps(func(deps *PluginInstallDeps) {
			deps.Run = func(file string, args []string, options PluginCommandOptions) (PluginCommandResult, error) {
				if file == "git" && len(args) > 0 && args[0] == "clone" {
					clones = append(clones, args)
					_ = os.MkdirAll(args[len(args)-1], 0o755)
				}
				return PluginCommandResult{Code: 0}, nil
			}
		}))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.Join(clones[0], " "), "https://git.test/acme/tool.git") {
			t.Fatalf("unexpected clone: %v", clones[0])
		}
	})

	t.Run("also fetches url: spelling as git", func(t *testing.T) {
		pluginsDir, marketDir := setupSourceTestDirs(t)
		writeSourceManifest(t, marketDir, []any{
			map[string]any{"name": "tool", "source": "url:https://git.test/acme/tool.git"},
		})
		registerSourceMarketplace(t, pluginsDir, marketDir)
		clones := [][]string{}
		_, err := InstallPlugin("team", "tool", sourceDeps(func(deps *PluginInstallDeps) {
			deps.Run = func(file string, args []string, options PluginCommandOptions) (PluginCommandResult, error) {
				if file == "git" && len(args) > 0 && args[0] == "clone" {
					clones = append(clones, args)
					_ = os.MkdirAll(args[len(args)-1], 0o755)
				}
				return PluginCommandResult{Code: 0}, nil
			}
		}))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.Join(clones[0], " "), "https://git.test/acme/tool.git") {
			t.Fatalf("unexpected clone: %v", clones[0])
		}
	})

	t.Run("takes named subdirectory and leaves no clone behind", func(t *testing.T) {
		pluginsDir, marketDir := setupSourceTestDirs(t)
		writeSourceManifest(t, marketDir, []any{
			map[string]any{"name": "tool", "source": map[string]any{
				"source": "git-subdir", "url": "https://git.test/mono.git", "path": "packages/tool",
			}},
		})
		registerSourceMarketplace(t, pluginsDir, marketDir)
		installed, err := InstallPlugin("team", "tool", sourceDeps(func(deps *PluginInstallDeps) {
			deps.Run = func(file string, args []string, options PluginCommandOptions) (PluginCommandResult, error) {
				if file == "git" && len(args) > 0 && args[0] == "clone" {
					target := args[len(args)-1]
					inner := filepath.Join(target, "packages", "tool")
					_ = os.MkdirAll(inner, 0o755)
					encoded, _ := json.Marshal(map[string]any{"name": "tool"})
					_ = os.WriteFile(filepath.Join(inner, "plugin.json"), encoded, 0o644)
				}
				return PluginCommandResult{Code: 0}, nil
			}
		}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(installed.InstallPath, "plugin.json")); err != nil {
			t.Fatalf("plugin.json missing: %v", err)
		}
		entries, err := os.ReadDir(filepath.Dir(installed.InstallPath))
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 || entries[0].Name() != filepath.Base(installed.InstallPath) {
			names := []string{}
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			t.Fatalf("unexpected leftovers in install dir: %v", names)
		}
	})

	t.Run("names subdirectory repository does not have", func(t *testing.T) {
		pluginsDir, marketDir := setupSourceTestDirs(t)
		writeSourceManifest(t, marketDir, []any{
			map[string]any{"name": "tool", "source": map[string]any{
				"source": "git-subdir", "url": "https://git.test/mono.git", "path": "packages/missing",
			}},
		})
		registerSourceMarketplace(t, pluginsDir, marketDir)
		_, err := InstallPlugin("team", "tool", sourceDeps(func(deps *PluginInstallDeps) {
			deps.Run = func(file string, args []string, options PluginCommandOptions) (PluginCommandResult, error) {
				if file == "git" && len(args) > 0 && args[0] == "clone" {
					_ = os.MkdirAll(args[len(args)-1], 0o755)
				}
				return PluginCommandResult{Code: 0}, nil
			}
		}))
		if err == nil || !strings.Contains(err.Error(), "does not contain") {
			t.Fatalf("expected subdir missing error, got %v", err)
		}
	})

	t.Run("refuses python package source by name", func(t *testing.T) {
		pluginsDir, marketDir := setupSourceTestDirs(t)
		writeSourceManifest(t, marketDir, []any{
			map[string]any{"name": "tool", "source": map[string]any{"source": "pip", "package": "acme"}},
		})
		registerSourceMarketplace(t, pluginsDir, marketDir)
		_, err := InstallPlugin("team", "tool", sourceDeps())
		if err == nil || !strings.Contains(err.Error(), "Python package plugins are not supported") {
			t.Fatalf("expected pip unsupported error, got %v", err)
		}
	})

	t.Run("refuses unknown object source", func(t *testing.T) {
		pluginsDir, marketDir := setupSourceTestDirs(t)
		writeSourceManifest(t, marketDir, []any{
			map[string]any{"name": "tool", "source": map[string]any{"source": "ftp", "url": "ftp://x"}},
		})
		registerSourceMarketplace(t, pluginsDir, marketDir)
		_, err := InstallPlugin("team", "tool", sourceDeps())
		var installErr *PluginInstallError
		if err == nil || !strings.Contains(err.Error(), "Unsupported plugin source type") {
			t.Fatalf("expected PluginInstallError, got %T %v", err, err)
		}
		_ = installErr
	})
}
