// 测试市场来源解析与 `/plugin marketplace` 命令（list/add/refresh/remove/未知动作）。
//
// 来源：core/plugins/marketplaceCommand.vitest.ts
package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func marketplaceCmdSetup(t *testing.T) (cacheDir, marketDir string) {
	t.Helper()
	cacheDir = t.TempDir()
	marketDir = t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", cacheDir)
	return cacheDir, marketDir
}

func marketplaceCmdWriteManifest(t *testing.T, dir, name string) {
	t.Helper()
	target := filepath.Join(dir, ".claude-plugin", "marketplace.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data, err := json.Marshal(map[string]any{
		"name":  name,
		"owner": map[string]any{"name": "Ops"},
		"plugins": []any{
			map[string]any{"name": "formatter", "source": "./plugins/formatter"},
			map[string]any{"name": "reviewer", "source": "./plugins/reviewer"},
		},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestParseMarketplaceSource(t *testing.T) {
	assertSource := func(t *testing.T, input string, want MarketplaceSource) {
		t.Helper()
		got, err := ParseMarketplaceSource(input)
		if err != nil {
			t.Fatalf("parse %q: %v", input, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("parse %q = %#v, want %#v", input, got, want)
		}
	}

	t.Run("reads the explicit kind prefixes", func(t *testing.T) {
		assertSource(t, "github:acme/tools", MarketplaceSource{Source: "github", Repo: "acme/tools"})
		assertSource(t, "npm:@acme/market", MarketplaceSource{Source: "npm", Package: "@acme/market"})
		assertSource(t, "url:https://example.test/m.json", MarketplaceSource{Source: "url", URL: "https://example.test/m.json"})
		assertSource(t, "git:https://git.test/a/b.git", MarketplaceSource{Source: "git", URL: "https://git.test/a/b.git"})
		abs, _ := filepath.Abs("/srv/market")
		assertSource(t, "directory:/srv/market", MarketplaceSource{Source: "directory", Path: abs})
		absFile, _ := filepath.Abs("/srv/market/manifest.json")
		assertSource(t, "file:/srv/market/manifest.json", MarketplaceSource{Source: "file", Path: absFile})
	})

	t.Run("treats owner/repo as a github source", func(t *testing.T) {
		assertSource(t, "acme/tools", MarketplaceSource{Source: "github", Repo: "acme/tools"})
	})

	t.Run("treats a bare path as a directory source", func(t *testing.T) {
		abs, _ := filepath.Abs("/srv/market")
		assertSource(t, "/srv/market", MarketplaceSource{Source: "directory", Path: abs})
		got, err := ParseMarketplaceSource("./local")
		if err != nil || got.Source != "directory" {
			t.Fatalf("parse ./local = %#v, %v", got, err)
		}
	})

	t.Run("refuses a value it cannot classify", func(t *testing.T) {
		if _, err := ParseMarketplaceSource("just-a-word"); err == nil || !strings.Contains(err.Error(), "Unrecognized marketplace source") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestRunMarketplaceCommand(t *testing.T) {
	t.Run("reports an empty registry", func(t *testing.T) {
		marketplaceCmdSetup(t)
		result, err := RunMarketplaceCommand([]string{"list"})
		if err != nil || result.Output != "No marketplaces registered." {
			t.Fatalf("output = %q, err = %v", result.Output, err)
		}
	})

	t.Run("adds a local marketplace and lists it", func(t *testing.T) {
		_, marketDir := marketplaceCmdSetup(t)
		marketplaceCmdWriteManifest(t, marketDir, "local-market")

		added, err := RunMarketplaceCommand([]string{"add", "local", "directory:" + marketDir})
		if err != nil {
			t.Fatalf("add: %v", err)
		}
		if !strings.Contains(added.Output, "Added marketplace local") || !strings.Contains(added.Output, "2 plugins") {
			t.Fatalf("output = %q", added.Output)
		}
		listed, err := RunMarketplaceCommand([]string{"list"})
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if !strings.Contains(listed.Output, "local") || !strings.Contains(listed.Output, "directory") {
			t.Fatalf("output = %q", listed.Output)
		}
	})

	t.Run("derives a name when only a source is given", func(t *testing.T) {
		_, marketDir := marketplaceCmdSetup(t)
		marketplaceCmdWriteManifest(t, marketDir, "local-market")
		added, err := RunMarketplaceCommand([]string{"add", "directory:" + marketDir})
		if err != nil {
			t.Fatalf("add: %v", err)
		}
		if !strings.Contains(added.Output, "Added marketplace "+filepath.Base(marketDir)) {
			t.Fatalf("output = %q", added.Output)
		}
	})

	t.Run("reports the failure when a source cannot be fetched", func(t *testing.T) {
		_, marketDir := marketplaceCmdSetup(t)
		result, err := RunMarketplaceCommand([]string{"add", "missing", "directory:" + filepath.Join(marketDir, "nope")})
		if err != nil {
			t.Fatalf("command: %v", err)
		}
		if !strings.Contains(result.Output, "Could not add marketplace") {
			t.Fatalf("output = %q", result.Output)
		}
		known, err := LoadKnownMarketplaces()
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if _, exists := known["missing"]; exists {
			t.Fatalf("missing marketplace should not be registered")
		}
	})

	t.Run("asks for a source when none is given", func(t *testing.T) {
		marketplaceCmdSetup(t)
		result, err := RunMarketplaceCommand([]string{"add"})
		if err != nil || !strings.Contains(result.Output, "Usage:") {
			t.Fatalf("output = %q, err = %v", result.Output, err)
		}
	})

	t.Run("removes a registered marketplace", func(t *testing.T) {
		_, marketDir := marketplaceCmdSetup(t)
		marketplaceCmdWriteManifest(t, marketDir, "local-market")
		if _, err := RunMarketplaceCommand([]string{"add", "local", "directory:" + marketDir}); err != nil {
			t.Fatalf("add: %v", err)
		}
		removed, err := RunMarketplaceCommand([]string{"remove", "local"})
		if err != nil || !strings.Contains(removed.Output, "Removed marketplace local") {
			t.Fatalf("output = %q, err = %v", removed.Output, err)
		}
		known, _ := LoadKnownMarketplaces()
		if _, exists := known["local"]; exists {
			t.Fatalf("local should be removed")
		}
	})

	t.Run("says so when removing an unknown marketplace", func(t *testing.T) {
		marketplaceCmdSetup(t)
		result, err := RunMarketplaceCommand([]string{"remove", "ghost"})
		if err != nil || !strings.Contains(result.Output, "No marketplace named ghost") {
			t.Fatalf("output = %q, err = %v", result.Output, err)
		}
	})

	t.Run("lists by default and rejects an unknown action", func(t *testing.T) {
		marketplaceCmdSetup(t)
		empty, err := RunMarketplaceCommand([]string{})
		if err != nil || empty.Output != "No marketplaces registered." {
			t.Fatalf("output = %q, err = %v", empty.Output, err)
		}
		unknown, err := RunMarketplaceCommand([]string{"explode"})
		if err != nil || !strings.Contains(unknown.Output, "Unknown marketplace action") {
			t.Fatalf("output = %q, err = %v", unknown.Output, err)
		}
	})
}
