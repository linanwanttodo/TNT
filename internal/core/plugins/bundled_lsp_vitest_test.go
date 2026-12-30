// 测试随包 LSP 预置表、内置市场目录的物化，以及安装后作为普通插件声明语言服务器。
//
// 来源：core/plugins/bundledLsp.vitest.ts
package plugins

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func bundledLspTestEnv(t *testing.T) (pluginsDir, globalDir, homeDir string) {
	t.Helper()
	pluginsDir = t.TempDir()
	globalDir = t.TempDir()
	homeDir = t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", filepath.Join(homeDir, "empty"))
	InvalidatePluginCache()
	t.Cleanup(InvalidatePluginCache)
	return pluginsDir, globalDir, homeDir
}

func bundledLspInstallDeps() PluginInstallDeps {
	return PluginInstallDeps{
		GitAvailable:           func() bool { return false },
		SSHConfiguredForGitHub: func() (bool, error) { return false, nil },
		FetchJson: func(string, map[string]string) (any, error) {
			return nil, errors.New("no fetch in these tests")
		},
		Run: func(string, []string, PluginCommandOptions) (PluginCommandResult, error) {
			return PluginCommandResult{Code: 0}, nil
		},
	}
}

func bundledLspArrayContains(t *testing.T, value any, target string) bool {
	t.Helper()
	list, ok := value.([]any)
	if !ok {
		t.Fatalf("expected array, got %#v", value)
	}
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func TestBundledLSPPlugin(t *testing.T) {
	t.Run("ships presets for the common language servers", func(t *testing.T) {
		for _, name := range []string{
			"typescript-language-server", "pyright", "gopls", "rust-analyzer", "clangd", "jdtls",
		} {
			if _, ok := BundledLSPServers[name]; !ok {
				t.Fatalf("missing preset %q", name)
			}
		}
		rust := BundledLSPServers["rust-analyzer"].(map[string]any)
		if rust["command"] != "rust-analyzer" {
			t.Fatalf("rust command = %#v", rust["command"])
		}
		if !bundledLspArrayContains(t, rust["rootMarkers"], "Cargo.toml") {
			t.Fatalf("rust rootMarkers = %#v", rust["rootMarkers"])
		}
		ts := BundledLSPServers["typescript-language-server"].(map[string]any)
		tsExt := ts["extensionToLanguage"].(map[string]any)
		if tsExt[".ts"] != "typescript" || tsExt[".tsx"] != "typescriptreact" {
			t.Fatalf("ts extensionToLanguage = %#v", tsExt)
		}
		gopls := BundledLSPServers["gopls"].(map[string]any)
		if !bundledLspArrayContains(t, gopls["rootMarkers"], "go.mod") || !bundledLspArrayContains(t, gopls["rootMarkers"], "go.work") {
			t.Fatalf("gopls rootMarkers = %#v", gopls["rootMarkers"])
		}
		clangd := BundledLSPServers["clangd"].(map[string]any)
		if !bundledLspArrayContains(t, clangd["rootMarkers"], "compile_commands.json") {
			t.Fatalf("clangd rootMarkers = %#v", clangd["rootMarkers"])
		}
		pyright := BundledLSPServers["pyright"].(map[string]any)
		if !bundledLspArrayContains(t, pyright["rootMarkers"], "pyproject.toml") {
			t.Fatalf("pyright rootMarkers = %#v", pyright["rootMarkers"])
		}
	})

	t.Run("lists a bundled marketplace catalogue even when none is registered", func(t *testing.T) {
		bundledLspTestEnv(t)
		catalogs, err := LoadMarketplaceCatalogs()
		if err != nil {
			t.Fatalf("catalogs: %v", err)
		}
		found := false
		for _, catalog := range catalogs {
			if catalog.Marketplace == BuiltinMarketplaceName {
				for _, plugin := range catalog.Plugins {
					if plugin.Name == BundledLSPPluginName {
						found = true
					}
				}
			}
		}
		if !found {
			t.Fatalf("bundled lsp not listed")
		}
		record := GetBuiltinMarketplaceRecord()
		if _, err := os.Stat(record.InstallLocation); err != nil {
			t.Fatalf("install location missing: %v", err)
		}
	})

	t.Run("declares nothing until the plugin is installed", func(t *testing.T) {
		bundledLspTestEnv(t)
		if servers := LoadAllPlugins().LSPServers; len(servers) != 0 {
			t.Fatalf("lspServers = %#v", servers)
		}
	})

	t.Run("declares its servers as a normal plugin once installed", func(t *testing.T) {
		bundledLspTestEnv(t)
		// 先物化内置市场（同包安装器只按约定路径读市场清单，不负责写出内置插件树）。
		GetBuiltinMarketplaceRecord()
		plan, err := InstallPluginWithDependencies(BuiltinMarketplaceName, BundledLSPPluginName, bundledLspInstallDeps())
		if err != nil {
			t.Fatalf("install: %v", err)
		}
		installed := plan.Installed[len(plan.Installed)-1]
		wantID := BundledLSPPluginName + "@" + BuiltinMarketplaceName
		if installed.ID != wantID {
			t.Fatalf("installed id = %q, want %q", installed.ID, wantID)
		}
		servers := LoadAllPlugins().LSPServers
		names := make([]string, 0, len(servers))
		configs := map[string]map[string]any{}
		for _, server := range servers {
			names = append(names, server.Name)
			configs[server.Name] = server.Config
		}
		for _, want := range []string{"lsp-typescript-language-server", "lsp-rust-analyzer", "lsp-gopls"} {
			if !containsString(names, want) {
				t.Fatalf("missing %q in %#v", want, names)
			}
		}
		rust := configs["lsp-rust-analyzer"]
		if rust["command"] != "rust-analyzer" {
			t.Fatalf("rust command = %#v", rust["command"])
		}
		if !bundledLspArrayContains(t, rust["rootMarkers"], "Cargo.toml") {
			t.Fatalf("rust rootMarkers = %#v", rust["rootMarkers"])
		}
		ext := rust["extensionToLanguage"].(map[string]any)
		if ext[".rs"] != "rust" {
			t.Fatalf("rust extensionToLanguage = %#v", ext)
		}
	})
}
