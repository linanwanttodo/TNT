// 测试市场清单校验、添加本地市场、官方名保护与缺少 git 时的拒绝。
//
// 来源：core/plugins/marketplaceManager.vitest.ts
package plugins

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func managerTestEnv(t *testing.T) (cacheDir, marketDir string) {
	t.Helper()
	cacheDir = t.TempDir()
	marketDir = t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", cacheDir)
	return cacheDir, marketDir
}

func managerValidManifest() map[string]any {
	return map[string]any{
		"name":  "team-market",
		"owner": map[string]any{"name": "Ops", "email": "ops@example.test"},
		"plugins": []any{
			map[string]any{"name": "formatter", "source": "./plugins/formatter", "version": "1.2.0"},
			map[string]any{"name": "reviewer", "source": "./plugins/reviewer"},
		},
	}
}

func managerCloneManifest(source map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range source {
		out[key] = value
	}
	return out
}

func managerWriteManifest(t *testing.T, dir string, manifest any) string {
	t.Helper()
	target := filepath.Join(dir, ".claude-plugin", "marketplace.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	return target
}

func managerNoOpsDeps() MarketplaceDeps {
	return MarketplaceDeps{
		GitAvailable:           func() bool { return false },
		SSHConfiguredForGitHub: func() (bool, error) { return false, nil },
		FetchJSON: func(string, map[string]string) (any, error) {
			return nil, &MarketplaceFetchError{Message: "network is not used in these tests"}
		},
		Run: func(string, []string, CommandOptions) (CommandResult, error) {
			return CommandResult{}, &MarketplaceFetchError{Message: "no command should run in these tests"}
		},
	}
}

type managerGitCall struct {
	File string
	Args []string
}

func managerGitDepsFor(t *testing.T, manifest any) (MarketplaceDeps, *[]managerGitCall) {
	t.Helper()
	calls := make([]managerGitCall, 0)
	deps := MarketplaceDeps{
		GitAvailable:           func() bool { return true },
		SSHConfiguredForGitHub: func() (bool, error) { return false, nil },
		FetchJSON:              func(string, map[string]string) (any, error) { return nil, errors.New("unused") },
		Run: func(file string, args []string, options CommandOptions) (CommandResult, error) {
			calls = append(calls, managerGitCall{File: file, Args: append([]string(nil), args...)})
			target := args[len(args)-1]
			if err := os.MkdirAll(filepath.Join(target, ".claude-plugin"), 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			data, err := json.Marshal(manifest)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if err := os.WriteFile(filepath.Join(target, ".claude-plugin", "marketplace.json"), data, 0o644); err != nil {
				t.Fatalf("write: %v", err)
			}
			return CommandResult{Code: 0}, nil
		},
	}
	return deps, &calls
}

func TestMarketplaceManifestValidation(t *testing.T) {
	validManifest := managerValidManifest()

	t.Run("accepts a well-formed manifest", func(t *testing.T) {
		parsed, err := ParseMarketplaceManifest(validManifest, "")
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if parsed.Name != "team-market" || parsed.Owner.Name != "Ops" || len(parsed.Plugins) != 2 || parsed.Plugins[0].Version != "1.2.0" {
			t.Fatalf("parsed = %#v", parsed)
		}
	})

	t.Run("rejects a manifest that is not an object", func(t *testing.T) {
		for _, bad := range []any{nil, []any{}, "name"} {
			if _, err := ParseMarketplaceManifest(bad, ""); err == nil {
				t.Fatalf("expected error for %#v", bad)
			}
		}
	})

	t.Run("rejects a missing name, owner or plugin list", func(t *testing.T) {
		noName := managerCloneManifest(validManifest)
		noName["name"] = ""
		if _, err := ParseMarketplaceManifest(noName, ""); err == nil || !strings.Contains(err.Error(), "no name") {
			t.Fatalf("err = %v", err)
		}
		noOwner := managerCloneManifest(validManifest)
		noOwner["owner"] = map[string]any{}
		if _, err := ParseMarketplaceManifest(noOwner, ""); err == nil || !strings.Contains(err.Error(), "no owner") {
			t.Fatalf("err = %v", err)
		}
		badPlugins := managerCloneManifest(validManifest)
		badPlugins["plugins"] = "formatter"
		if _, err := ParseMarketplaceManifest(badPlugins, ""); err == nil || !strings.Contains(err.Error(), "must be a list") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("rejects a plugin entry without a source", func(t *testing.T) {
		manifest := managerCloneManifest(validManifest)
		manifest["plugins"] = []any{map[string]any{"name": "formatter"}}
		if _, err := ParseMarketplaceManifest(manifest, ""); err == nil || !strings.Contains(err.Error(), "name and a source") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses a lookalike of an official catalogue name", func(t *testing.T) {
		manifest := managerCloneManifest(validManifest)
		manifest["name"] = "official-anthropic"
		if _, err := ParseMarketplaceManifest(manifest, ""); err == nil || !strings.Contains(err.Error(), "impersonates") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses a name that differs from the one demanded", func(t *testing.T) {
		if _, err := ParseMarketplaceManifest(validManifest, "other"); err == nil || !strings.Contains(err.Error(), "was added as other") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestAddingMarketplace(t *testing.T) {
	t.Run("registers a local directory and keeps an absolute manifest location", func(t *testing.T) {
		_, marketDir := managerTestEnv(t)
		manifest := managerWriteManifest(t, marketDir, managerValidManifest())
		result, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, managerNoOpsDeps(), "")
		if err != nil {
			t.Fatalf("add: %v", err)
		}
		if len(result.Manifest.Plugins) != 2 || !result.Reused {
			t.Fatalf("result = %#v", result)
		}
		known, _ := LoadKnownMarketplaces()
		recorded, ok := known["team"]
		if !ok {
			t.Fatalf("team not registered")
		}
		if recorded.InstallLocation != manifest || !filepath.IsAbs(recorded.InstallLocation) {
			t.Fatalf("installLocation = %q, want %q", recorded.InstallLocation, manifest)
		}
		if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T`).MatchString(recorded.LastUpdated) {
			t.Fatalf("lastUpdated = %q", recorded.LastUpdated)
		}
	})

	t.Run("does not register a marketplace whose manifest file is missing", func(t *testing.T) {
		_, marketDir := managerTestEnv(t)
		_, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, managerNoOpsDeps(), "")
		if err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("err = %v", err)
		}
		known, _ := LoadKnownMarketplaces()
		if _, exists := known["team"]; exists {
			t.Fatalf("team should not be registered")
		}
	})

	t.Run("does not register a marketplace whose manifest is invalid", func(t *testing.T) {
		_, marketDir := managerTestEnv(t)
		managerWriteManifest(t, marketDir, map[string]any{"name": "team-market"})
		_, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, managerNoOpsDeps(), "")
		if err == nil || !strings.Contains(err.Error(), "no owner") {
			t.Fatalf("err = %v", err)
		}
		known, _ := LoadKnownMarketplaces()
		if _, exists := known["team"]; exists {
			t.Fatalf("team should not be registered")
		}
	})

	t.Run("rejects a marketplace name that cannot be a safe path segment", func(t *testing.T) {
		_, marketDir := managerTestEnv(t)
		managerWriteManifest(t, marketDir, managerValidManifest())
		_, err := AddMarketplace("../escape", MarketplaceSource{Source: "directory", Path: marketDir}, managerNoOpsDeps(), "")
		if err == nil || !strings.Contains(err.Error(), "Unsafe marketplace name") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses an exact official catalogue name from a non-official source", func(t *testing.T) {
		_, marketDir := managerTestEnv(t)
		manifest := managerCloneManifest(managerValidManifest())
		manifest["name"] = "claude-plugins-official"
		managerWriteManifest(t, marketDir, manifest)
		_, err := AddMarketplace("team", MarketplaceSource{Source: "directory", Path: marketDir}, managerNoOpsDeps(), "")
		if err == nil || !strings.Contains(err.Error(), "only be served from the official organization") {
			t.Fatalf("err = %v", err)
		}
		known, _ := LoadKnownMarketplaces()
		if _, exists := known["team"]; exists {
			t.Fatalf("team should not be registered")
		}
	})

	t.Run("accepts an exact official catalogue name from the official organization", func(t *testing.T) {
		managerTestEnv(t)
		deps, calls := managerGitDepsFor(t, map[string]any{
			"name":  "claude-plugins-official",
			"owner": map[string]any{"name": "Anthropic"},
			"plugins": []any{
				map[string]any{"name": "formatter", "source": "./plugins/formatter"},
			},
		})
		result, err := AddMarketplace(
			"official",
			MarketplaceSource{Source: "github", Repo: "anthropics/claude-plugins-official"},
			deps,
			"",
		)
		if err != nil {
			t.Fatalf("add: %v", err)
		}
		if result.Manifest.Name != "claude-plugins-official" {
			t.Fatalf("name = %q", result.Manifest.Name)
		}
		found := false
		for _, arg := range (*calls)[0].Args {
			if strings.Contains(arg, "anthropics/") {
				found = true
			}
		}
		if !found {
			t.Fatalf("calls[0] = %#v", (*calls)[0])
		}
	})

	t.Run("refuses a github marketplace when git is unavailable", func(t *testing.T) {
		managerTestEnv(t)
		_, err := AddMarketplace("acme", MarketplaceSource{Source: "github", Repo: "acme/tools"}, managerNoOpsDeps(), "")
		if err == nil || !strings.Contains(err.Error(), "git is not installed") {
			t.Fatalf("err = %v", err)
		}
	})
}
