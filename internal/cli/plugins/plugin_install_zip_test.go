// ZIP 插件安装测试：子路径解包、manifest 发现与贡献加载、哈希校验、HTTP 错误、
// 危险路径与 symlink 拒绝、子路径越界、manifest 不匹配，以及 HTTPS/校验和守卫。
//
// 来源：extensions/cli/src/plugins/pluginInstall.zip.test.ts
package plugins

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	coreplugins "github.com/linanwanttodo/TNT/internal/core/plugins"
)

func zipArchive(t *testing.T, entries map[string]string, symlink string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := file.Write([]byte(entries[name])); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if symlink != "" {
		header := &zip.FileHeader{Name: symlink, Method: zip.Store}
		header.SetMode(os.ModeSymlink | 0o777)
		file, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatalf("zip symlink: %v", err)
		}
		if _, err := file.Write([]byte("../outside")); err != nil {
			t.Fatalf("zip symlink write: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func zipTestRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	pluginsDir := filepath.Join(root, "plugins")
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	// 隔离全局设置：真实 ~/.tnt/settings.json 的 enabledPlugins 会过滤掉测试插件。
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "tnt-global"))
	// 机器上真实存在的 Claude Code 插件树不应该影响测试。
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", filepath.Join(root, "no-claude-plugins"))
	return root
}

func registerZipMarketplace(t *testing.T, root string, bytes []byte, overrides map[string]any) {
	t.Helper()
	manifestPath := filepath.Join(root, "marketplace.json")
	sha := sha256.Sum256(bytes)
	source := map[string]any{
		"source": "url",
		"type":   "zip",
		"url":    "https://cdn.example.com/plugin.zip",
		"sha256": hex.EncodeToString(sha[:]),
		"path":   "sample",
	}
	for key, value := range overrides {
		if value == nil {
			delete(source, key)
		} else {
			source[key] = value
		}
	}
	body := map[string]any{
		"name":  "zip-market",
		"owner": map[string]any{"name": "Fixture"},
		"plugins": []any{
			map[string]any{
				"name":    "sample",
				"version": "1.2.3",
				"source":  source,
			},
		},
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal marketplace: %v", err)
	}
	if err := os.WriteFile(manifestPath, encoded, 0o644); err != nil {
		t.Fatalf("write marketplace: %v", err)
	}
	coreplugins.RememberMarketplace("zip-market", coreplugins.KnownMarketplace{
		Source:          coreplugins.MarketplaceSource{Source: "file", Path: manifestPath},
		InstallLocation: manifestPath,
		LastUpdated:     "2026-01-01T00:00:00.000Z",
	})
}

func zipDeps(payload []byte, status int) coreplugins.PluginInstallDeps {
	return coreplugins.PluginInstallDeps{
		GitAvailable:           func() bool { return false },
		SSHConfiguredForGitHub: func() (bool, error) { return false, nil },
		FetchJson:              func(string, map[string]string) (any, error) { return map[string]any{}, nil },
		Run: func(file string, args []string, options coreplugins.PluginCommandOptions) (coreplugins.PluginCommandResult, error) {
			return coreplugins.PluginCommandResult{Code: 0}, nil
		},
		FetchArchive: func(rawURL string) (*http.Response, error) {
			return &http.Response{
				StatusCode: status,
				Header:     http.Header{"Content-Type": []string{"application/zip"}},
				Body:       io.NopCloser(bytes.NewReader(payload)),
			}, nil
		},
	}
}

func loadedPluginRegistry(t *testing.T) coreplugins.InstalledPluginsFile {
	t.Helper()
	file, err := coreplugins.LoadInstalledPlugins()
	if err != nil {
		t.Fatalf("LoadInstalledPlugins: %v", err)
	}
	return file
}

func TestZipPluginInstallation(t *testing.T) {
	manifest := `{"name":"sample","version":"1.2.3"}`

	t.Run("installs the declared subpath without git and records a loadable plugin", func(t *testing.T) {
		root := zipTestRoot(t)
		mcpJSON, _ := json.Marshal(map[string]any{
			"mcpServers": map[string]any{
				"docs": map[string]any{"command": "node", "args": []any{"${CLAUDE_PLUGIN_ROOT}/server.js"}},
			},
		})
		archiveBytes := zipArchive(t, map[string]string{
			"sample/.claude-plugin/plugin.json": manifest,
			"sample/skills/helper/SKILL.md":     "name: helper\ndescription: Test skill\n",
			"sample/.mcp.json":                  string(mcpJSON),
			"other/ignored.txt":                 "not part of sample",
		}, "")
		registerZipMarketplace(t, root, archiveBytes, nil)
		result, err := coreplugins.InstallPlugin("zip-market", "sample", zipDeps(archiveBytes, 200))
		if err != nil {
			t.Fatalf("InstallPlugin: %v", err)
		}
		skillBytes, err := os.ReadFile(filepath.Join(result.InstallPath, "skills", "helper", "SKILL.md"))
		if err != nil {
			t.Fatalf("read installed skill: %v", err)
		}
		if !strings.Contains(string(skillBytes), "helper") {
			t.Fatalf("SKILL.md does not contain helper: %q", string(skillBytes))
		}
		if _, err := os.Stat(filepath.Join(result.InstallPath, "other")); err == nil {
			t.Fatalf("other/ should not be extracted")
		}
		loaded := coreplugins.LoadPluginFromDirectory(result.InstallPath, "zip-market")
		if loaded == nil {
			t.Fatalf("LoadPluginFromDirectory returned nil")
		}
		if loaded.ID != "sample@zip-market" {
			t.Fatalf("loaded.id = %q, want sample@zip-market", loaded.ID)
		}
		servers := coreplugins.LoadPluginMcpServers([]coreplugins.LoadedPlugin{*loaded})
		want := map[string]any{
			"sample-docs": map[string]any{
				"command": "node",
				"args":    []any{result.InstallPath + "/server.js"},
			},
		}
		if !reflect.DeepEqual(servers, want) {
			t.Fatalf("mcp servers = %#v, want %#v", servers, want)
		}
		entries := loadedPluginRegistry(t).Plugins[result.ID]
		if len(entries) != 1 {
			t.Fatalf("installed entries = %d, want 1", len(entries))
		}
		entry := entries[0]
		if entry.InstallPath != result.InstallPath || entry.Version != "1.2.3" || entry.Scope != "user" {
			t.Fatalf("entry = %+v, want installPath=%q version=1.2.3 scope=user", entry, result.InstallPath)
		}
		again, err := coreplugins.InstallPlugin("zip-market", "sample", zipDeps(archiveBytes, 200))
		if err != nil {
			t.Fatalf("second InstallPlugin: %v", err)
		}
		if !again.Reused {
			t.Fatalf("second install reused = false, want true")
		}
	})

	t.Run("loads ZCode-only manifests and root archives", func(t *testing.T) {
		root := zipTestRoot(t)
		archiveBytes := zipArchive(t, map[string]string{
			".zcode-plugin/plugin.json": manifest,
		}, "")
		registerZipMarketplace(t, root, archiveBytes, map[string]any{"path": nil})
		result, err := coreplugins.InstallPlugin("zip-market", "sample", zipDeps(archiveBytes, 200))
		if err != nil {
			t.Fatalf("InstallPlugin: %v", err)
		}
		loaded := coreplugins.LoadPluginFromDirectory(result.InstallPath, "zip-market")
		if loaded == nil || loaded.Name != "sample" {
			t.Fatalf("loaded = %+v, want name sample", loaded)
		}
	})

	t.Run("refuses a hash mismatch without publishing or recording files", func(t *testing.T) {
		root := zipTestRoot(t)
		archiveBytes := zipArchive(t, map[string]string{
			"sample/plugin.json": manifest,
		}, "")
		registerZipMarketplace(t, root, archiveBytes, map[string]any{"sha256": strings.Repeat("0", 64)})
		_, err := coreplugins.InstallPlugin("zip-market", "sample", zipDeps(archiveBytes, 200))
		if err == nil || !regexp.MustCompile(`SHA-256`).MatchString(err.Error()) {
			t.Fatalf("err = %v, want SHA-256 mismatch", err)
		}
		if registry := loadedPluginRegistry(t); len(registry.Plugins) != 0 {
			t.Fatalf("installed plugins should be empty: %+v", registry.Plugins)
		}
		if _, statErr := os.Stat(filepath.Join(root, "plugins", "cache", "zip-market", "sample", "1.2.3")); statErr == nil {
			t.Fatalf("install target should not exist after hash mismatch")
		}
	})

	t.Run("reports HTTP failure before extraction", func(t *testing.T) {
		root := zipTestRoot(t)
		archiveBytes := zipArchive(t, map[string]string{
			"sample/plugin.json": manifest,
		}, "")
		registerZipMarketplace(t, root, archiveBytes, nil)
		_, err := coreplugins.InstallPlugin("zip-market", "sample", zipDeps(archiveBytes, 404))
		if err == nil || !strings.Contains(err.Error(), "404") {
			t.Fatalf("err = %v, want HTTP 404", err)
		}
		if registry := loadedPluginRegistry(t); len(registry.Plugins) != 0 {
			t.Fatalf("installed plugins should be empty: %+v", registry.Plugins)
		}
	})

	t.Run("rejects unsafe archive entries", func(t *testing.T) {
		for _, unsafe := range []string{
			"../outside.txt",
			"/outside.txt",
			"C:/outside.txt",
			"sample/../../outside.txt",
			`sample\outside.txt`,
		} {
			root := zipTestRoot(t)
			archiveBytes := zipArchive(t, map[string]string{
				"sample/plugin.json": manifest,
				unsafe:               "unsafe",
			}, "")
			registerZipMarketplace(t, root, archiveBytes, nil)
			_, err := coreplugins.InstallPlugin("zip-market", "sample", zipDeps(archiveBytes, 200))
			if err == nil || !regexp.MustCompile(`Unsafe`).MatchString(err.Error()) {
				t.Fatalf("entry %q: err = %v, want Unsafe", unsafe, err)
			}
			if registry := loadedPluginRegistry(t); len(registry.Plugins) != 0 {
				t.Fatalf("entry %q: installed plugins should be empty", unsafe)
			}
			if _, statErr := os.Stat(filepath.Join(root, "outside.txt")); statErr == nil {
				t.Fatalf("entry %q: outside.txt should not exist", unsafe)
			}
		}
	})

	t.Run("rejects archive symlinks", func(t *testing.T) {
		root := zipTestRoot(t)
		archiveBytes := zipArchive(t, map[string]string{
			"sample/plugin.json": manifest,
		}, "sample/link")
		registerZipMarketplace(t, root, archiveBytes, nil)
		_, err := coreplugins.InstallPlugin("zip-market", "sample", zipDeps(archiveBytes, 200))
		if err == nil || !regexp.MustCompile(`Unsafe`).MatchString(err.Error()) {
			t.Fatalf("err = %v, want Unsafe", err)
		}
	})

	t.Run("rejects unsafe subpath", func(t *testing.T) {
		for _, subpath := range []string{"../sample", "/sample", "C:/sample"} {
			root := zipTestRoot(t)
			archiveBytes := zipArchive(t, map[string]string{
				"sample/plugin.json": manifest,
			}, "")
			registerZipMarketplace(t, root, archiveBytes, map[string]any{"path": subpath})
			_, err := coreplugins.InstallPlugin("zip-market", "sample", zipDeps(archiveBytes, 200))
			if err == nil || !regexp.MustCompile(`Unsafe`).MatchString(err.Error()) {
				t.Fatalf("subpath %q: err = %v, want Unsafe", subpath, err)
			}
		}
	})

	t.Run("refuses a missing or differently named plugin manifest", func(t *testing.T) {
		root := zipTestRoot(t)
		archiveBytes := zipArchive(t, map[string]string{
			"sample/plugin.json": `{"name":"other"}`,
		}, "")
		registerZipMarketplace(t, root, archiveBytes, nil)
		_, err := coreplugins.InstallPlugin("zip-market", "sample", zipDeps(archiveBytes, 200))
		if err == nil || !regexp.MustCompile(`manifest`).MatchString(err.Error()) {
			t.Fatalf("err = %v, want manifest", err)
		}
		if registry := loadedPluginRegistry(t); len(registry.Plugins) != 0 {
			t.Fatalf("installed plugins should be empty: %+v", registry.Plugins)
		}
	})

	t.Run("requires HTTPS and a valid checksum for remote code", func(t *testing.T) {
		root := zipTestRoot(t)
		archiveBytes := zipArchive(t, map[string]string{
			"sample/plugin.json": manifest,
		}, "")
		registerZipMarketplace(t, root, archiveBytes, map[string]any{"url": "http://cdn.example.com/plugin.zip"})
		_, err := coreplugins.InstallPlugin("zip-market", "sample", zipDeps(archiveBytes, 200))
		if err == nil || !regexp.MustCompile(`HTTPS`).MatchString(err.Error()) {
			t.Fatalf("err = %v, want HTTPS", err)
		}
		registerZipMarketplace(t, root, archiveBytes, map[string]any{"sha256": nil})
		_, err = coreplugins.InstallPlugin("zip-market", "sample", zipDeps(archiveBytes, 200))
		if err == nil || !regexp.MustCompile(`SHA-256`).MatchString(err.Error()) {
			t.Fatalf("err = %v, want SHA-256", err)
		}
	})
}
