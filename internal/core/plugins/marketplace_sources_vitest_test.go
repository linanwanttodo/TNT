// 测试市场来源解析：路径/仓库加固、目录/file/url/github/git/npm 来源的缓存与回退、
// 稀疏检出、禁用凭据提示与 npm 打包解包。
//
// 来源：core/plugins/marketplaceSources.vitest.ts
package plugins

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

func TestMarketplaceSourcePathAndRepoHardening(t *testing.T) {
	t.Run("rejects a path that escapes the base", func(t *testing.T) {
		base, _ := filepath.Abs("base-root")
		if _, err := resolveMarketplaceWithin(base, "../escape"); err == nil || !strings.Contains(err.Error(), "escapes") {
			t.Fatalf("err = %v", err)
		}
		if _, err := resolveMarketplaceWithin(base, filepath.Join(string(filepath.Separator), "etc", "passwd")); err == nil || !strings.Contains(err.Error(), "escapes") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("allows in-tree paths, including a leading dot-dot name", func(t *testing.T) {
		base, _ := filepath.Abs("base-root")
		if got, err := resolveMarketplaceWithin(base, "a/../b"); err != nil || got != filepath.Join(base, "b") {
			t.Fatalf("got = %q, err = %v", got, err)
		}
		if got, err := resolveMarketplaceWithin(base, "..foo/x"); err != nil || got != filepath.Join(base, "..foo", "x") {
			t.Fatalf("got = %q, err = %v", got, err)
		}
	})

	t.Run("rejects a github repo that is not owner/name", func(t *testing.T) {
		if _, err := GitHubUrls("--upload-pack=x"); err == nil || !strings.Contains(err.Error(), "invalid github repo") {
			t.Fatalf("err = %v", err)
		}
		if _, err := GitHubUrls("a/b/c"); err == nil || !strings.Contains(err.Error(), "invalid github repo") {
			t.Fatalf("err = %v", err)
		}
		urls, err := GitHubUrls("acme/tools")
		if err != nil || !containsString(urls, "https://github.com/acme/tools.git") {
			t.Fatalf("urls = %#v, err = %v", urls, err)
		}
	})

	if runtime.GOOS != "windows" {
		t.Run("rejects a symlink that points outside the base", func(t *testing.T) {
			root := t.TempDir()
			base := filepath.Join(root, "base")
			outside := filepath.Join(root, "outside")
			if err := os.MkdirAll(base, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			if err := os.MkdirAll(outside, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			if err := os.Symlink(outside, filepath.Join(base, "escape")); err != nil {
				t.Fatalf("symlink: %v", err)
			}
			if _, err := resolveMarketplaceWithin(base, "escape/manifest.json"); err == nil || !strings.Contains(err.Error(), "escapes") {
				t.Fatalf("err = %v", err)
			}
		})

		t.Run("allows a symlink that stays inside the base", func(t *testing.T) {
			root := t.TempDir()
			base := filepath.Join(root, "base")
			inner := filepath.Join(base, "inner")
			if err := os.MkdirAll(inner, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			if err := os.Symlink(inner, filepath.Join(base, "alias")); err != nil {
				t.Fatalf("symlink: %v", err)
			}
			got, err := resolveMarketplaceWithin(base, "alias/manifest.json")
			want := filepath.Join(base, "alias", "manifest.json")
			if err != nil || got != want {
				t.Fatalf("got = %q, err = %v, want %q", got, err, want)
			}
		})
	}
}

type sourceFakeCall struct {
	File string
	Args []string
	Cwd  string
}

type sourceFakeConfig struct {
	Git        *bool
	SSH        bool
	Result     func(call sourceFakeCall, index int) CommandResult
	Fetched    any
	FetchError error
}

func createSourceFakeDeps(t *testing.T, cfg sourceFakeConfig) (MarketplaceDeps, *[]sourceFakeCall) {
	t.Helper()
	calls := make([]sourceFakeCall, 0)
	git := true
	if cfg.Git != nil {
		git = *cfg.Git
	}
	index := 0
	deps := MarketplaceDeps{
		GitAvailable:           func() bool { return git },
		SSHConfiguredForGitHub: func() (bool, error) { return cfg.SSH, nil },
		FetchJSON: func(rawURL string, headers map[string]string) (any, error) {
			headerJSON, _ := json.Marshal(headers)
			calls = append(calls, sourceFakeCall{File: "fetch", Args: []string{rawURL, string(headerJSON)}})
			if cfg.FetchError != nil {
				return nil, cfg.FetchError
			}
			if cfg.Fetched != nil {
				return cfg.Fetched, nil
			}
			return map[string]any{"name": "remote-market"}, nil
		},
		Run: func(file string, args []string, options CommandOptions) (CommandResult, error) {
			call := sourceFakeCall{File: file, Args: append([]string(nil), args...), Cwd: options.Cwd}
			calls = append(calls, call)
			if file == "git" && len(args) > 0 && args[0] == "clone" {
				target := args[len(args)-1]
				if err := os.MkdirAll(filepath.Join(target, ".git"), 0o755); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
			}
			current := index
			index++
			if cfg.Result != nil {
				return cfg.Result(call, current), nil
			}
			return CommandResult{}, nil
		},
	}
	return deps, &calls
}

func sourcesCheckout(cacheDir, name string) string {
	return filepath.Join(cacheDir, "marketplaces", name)
}

func sourcesTestSetup(t *testing.T) string {
	t.Helper()
	cacheDir := t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", cacheDir)
	return cacheDir
}

func TestMarketplaceLocalSources(t *testing.T) {
	t.Run("reads a directory source without running anything", func(t *testing.T) {
		_ = sourcesTestSetup(t)
		deps, calls := createSourceFakeDeps(t, sourceFakeConfig{})
		source := MarketplaceSource{Source: "directory", Path: "/srv/team-marketplace"}
		resolved, err := ResolveMarketplaceSource(source, "team", deps, nil)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		abs, _ := filepath.Abs("/srv/team-marketplace")
		if resolved.ManifestPath != filepath.Join(abs, ".claude-plugin", "marketplace.json") {
			t.Fatalf("manifestPath = %q", resolved.ManifestPath)
		}
		if resolved.CacheDir != abs {
			t.Fatalf("cacheDir = %q", resolved.CacheDir)
		}
		if len(*calls) != 0 {
			t.Fatalf("calls = %#v", *calls)
		}
	})

	t.Run("treats a file source as the manifest itself", func(t *testing.T) {
		_ = sourcesTestSetup(t)
		deps, _ := createSourceFakeDeps(t, sourceFakeConfig{})
		resolved, err := ResolveMarketplaceSource(
			MarketplaceSource{Source: "file", Path: "/data/market/.claude-plugin/marketplace.json"},
			"team", deps, nil,
		)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		manifestAbs, _ := filepath.Abs("/data/market/.claude-plugin/marketplace.json")
		marketAbs, _ := filepath.Abs("/data/market")
		if resolved.ManifestPath != manifestAbs || resolved.CacheDir != marketAbs {
			t.Fatalf("resolved = %#v", resolved)
		}
	})

	t.Run("caches a url source into the marketplace tree", func(t *testing.T) {
		cacheDir := sourcesTestSetup(t)
		deps, calls := createSourceFakeDeps(t, sourceFakeConfig{
			Fetched: map[string]any{"name": "remote-market", "owner": map[string]any{"name": "ops"}},
		})
		resolved, err := ResolveMarketplaceSource(
			MarketplaceSource{Source: "url", URL: "https://example.test/marketplace.json", Headers: map[string]string{"X-Team": "core"}},
			"remote", deps, nil,
		)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		want := filepath.Join(sourcesCheckout(cacheDir, "remote"), ".claude-plugin", "marketplace.json")
		if resolved.ManifestPath != want {
			t.Fatalf("manifestPath = %q, want %q", resolved.ManifestPath, want)
		}
		raw, err := os.ReadFile(resolved.ManifestPath)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		var parsed any
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		wantPayload := map[string]any{"name": "remote-market", "owner": map[string]any{"name": "ops"}}
		if !reflect.DeepEqual(parsed, wantPayload) {
			t.Fatalf("payload = %#v, want %#v", parsed, wantPayload)
		}
		fetchCall := (*calls)[0]
		if !strings.Contains(fetchCall.Args[1], "TNT-Plugin-Manager") || !strings.Contains(fetchCall.Args[1], "core") {
			t.Fatalf("fetch headers = %q", fetchCall.Args[1])
		}
	})

	t.Run("skips the network when an unchanged url source is already cached", func(t *testing.T) {
		cacheDir := sourcesTestSetup(t)
		deps, calls := createSourceFakeDeps(t, sourceFakeConfig{})
		manifest := filepath.Join(sourcesCheckout(cacheDir, "remote"), ".claude-plugin", "marketplace.json")
		if err := os.MkdirAll(filepath.Dir(manifest), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(manifest, []byte("{}"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		source := MarketplaceSource{Source: "url", URL: "https://example.test/marketplace.json"}
		existing := KnownMarketplace{Source: source, InstallLocation: manifest, LastUpdated: "2026-01-01T00:00:00.000Z"}
		resolved, err := ResolveMarketplaceSource(source, "remote", deps, &existing)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if !resolved.Reused || resolved.ManifestPath != manifest || len(*calls) != 0 {
			t.Fatalf("resolved = %#v, calls = %#v", resolved, *calls)
		}
	})

	t.Run("re-fetches a url source whose recorded location vanished", func(t *testing.T) {
		sourcesTestSetup(t)
		deps, _ := createSourceFakeDeps(t, sourceFakeConfig{})
		source := MarketplaceSource{Source: "url", URL: "https://example.test/marketplace.json"}
		existing := KnownMarketplace{Source: source, InstallLocation: "/gone/nowhere.json", LastUpdated: "x"}
		resolved, err := ResolveMarketplaceSource(source, "remote", deps, &existing)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if resolved.Reused {
			t.Fatalf("expected re-fetch")
		}
	})
}

func TestMarketplaceGitSources(t *testing.T) {
	t.Run("tries the ssh remote first when a key is configured", func(t *testing.T) {
		sourcesTestSetup(t)
		deps, calls := createSourceFakeDeps(t, sourceFakeConfig{SSH: true})
		if _, err := ResolveMarketplaceSource(MarketplaceSource{Source: "github", Repo: "acme/tools"}, "acme", deps, nil); err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if !containsString((*calls)[0].Args, "git@github.com:acme/tools.git") {
			t.Fatalf("calls[0] = %#v", (*calls)[0])
		}
	})

	t.Run("prefers https when no ssh key is configured", func(t *testing.T) {
		sourcesTestSetup(t)
		deps, calls := createSourceFakeDeps(t, sourceFakeConfig{SSH: false})
		if _, err := ResolveMarketplaceSource(MarketplaceSource{Source: "github", Repo: "acme/tools"}, "acme", deps, nil); err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if !containsString((*calls)[0].Args, "https://github.com/acme/tools.git") {
			t.Fatalf("calls[0] = %#v", (*calls)[0])
		}
	})

	t.Run("falls back to the other protocol when the first clone fails", func(t *testing.T) {
		sourcesTestSetup(t)
		deps, calls := createSourceFakeDeps(t, sourceFakeConfig{
			SSH: true,
			Result: func(call sourceFakeCall, index int) CommandResult {
				if index == 0 {
					return CommandResult{Code: 128, Stderr: "Permission denied (publickey)."}
				}
				return CommandResult{}
			},
		})
		if _, err := ResolveMarketplaceSource(MarketplaceSource{Source: "github", Repo: "acme/tools"}, "acme", deps, nil); err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if !containsString((*calls)[0].Args, "git@github.com:acme/tools.git") || !containsString((*calls)[1].Args, "https://github.com/acme/tools.git") {
			t.Fatalf("calls = %#v", *calls)
		}
	})

	t.Run("pulls an existing checkout instead of cloning again", func(t *testing.T) {
		cacheDir := sourcesTestSetup(t)
		if err := os.MkdirAll(filepath.Join(sourcesCheckout(cacheDir, "acme"), ".git"), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		deps, calls := createSourceFakeDeps(t, sourceFakeConfig{})
		resolved, err := ResolveMarketplaceSource(MarketplaceSource{Source: "github", Repo: "acme/tools", Ref: "stable"}, "acme", deps, nil)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if (*calls)[0].Args[0] != "fetch" || !containsString((*calls)[0].Args, "stable") || (*calls)[1].Args[0] != "checkout" || !resolved.Reused {
			t.Fatalf("calls = %#v, resolved = %#v", *calls, resolved)
		}
	})

	t.Run("replaces a checkout that cannot be updated", func(t *testing.T) {
		cacheDir := sourcesTestSetup(t)
		if err := os.MkdirAll(filepath.Join(sourcesCheckout(cacheDir, "team"), ".git"), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		deps, calls := createSourceFakeDeps(t, sourceFakeConfig{
			Result: func(call sourceFakeCall, index int) CommandResult {
				if call.Args[0] == "fetch" {
					return CommandResult{Code: 1, Stderr: "fatal: not something we can merge"}
				}
				return CommandResult{}
			},
		})
		resolved, err := ResolveMarketplaceSource(MarketplaceSource{Source: "git", URL: "https://git.example.test/team/market.git"}, "team", deps, nil)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		firstArgs := make([]string, 0, len(*calls))
		for _, call := range *calls {
			firstArgs = append(firstArgs, call.Args[0])
		}
		if !reflect.DeepEqual(firstArgs, []string{"fetch", "clone"}) || resolved.Reused {
			t.Fatalf("calls = %#v, resolved = %#v", firstArgs, resolved)
		}
		if _, err := os.Stat(filepath.Join(sourcesCheckout(cacheDir, "team"), ".git")); err != nil {
			t.Fatalf("checkout missing: %v", err)
		}
	})

	t.Run("rejects an unsafe ref before reaching git", func(t *testing.T) {
		sourcesTestSetup(t)
		deps, calls := createSourceFakeDeps(t, sourceFakeConfig{})
		_, err := ResolveMarketplaceSource(MarketplaceSource{Source: "github", Repo: "acme/tools", Ref: "--upload-pack=touch"}, "acme", deps, nil)
		if err == nil || !strings.Contains(err.Error(), "unsafe ref") {
			t.Fatalf("err = %v", err)
		}
		if len(*calls) != 0 {
			t.Fatalf("calls = %#v", *calls)
		}
	})

	t.Run("rejects an unsafe ref when an existing checkout would be reused", func(t *testing.T) {
		cacheDir := sourcesTestSetup(t)
		if err := os.MkdirAll(filepath.Join(sourcesCheckout(cacheDir, "acme"), ".git"), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		deps, calls := createSourceFakeDeps(t, sourceFakeConfig{})
		_, err := ResolveMarketplaceSource(MarketplaceSource{Source: "github", Repo: "acme/tools", Ref: "--upload-pack=touch"}, "acme", deps, nil)
		if err == nil || !strings.Contains(err.Error(), "unsafe ref") {
			t.Fatalf("err = %v", err)
		}
		if len(*calls) != 0 {
			t.Fatalf("calls = %#v", *calls)
		}
	})

	t.Run("uses a sparse checkout when the source lists paths", func(t *testing.T) {
		sourcesTestSetup(t)
		deps, calls := createSourceFakeDeps(t, sourceFakeConfig{})
		_, err := ResolveMarketplaceSource(MarketplaceSource{
			Source: "git", URL: "https://git.example.test/team/market.git",
			SparsePaths: []string{"marketplace/.claude-plugin"},
		}, "team", deps, nil)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if !containsString((*calls)[0].Args, "--no-checkout") || !containsString((*calls)[0].Args, "--filter=blob:none") {
			t.Fatalf("clone args = %#v", (*calls)[0].Args)
		}
		if !reflect.DeepEqual((*calls)[1].Args[:3], []string{"sparse-checkout", "set", "--cone"}) {
			t.Fatalf("sparse args = %#v", (*calls)[1].Args)
		}
		if !reflect.DeepEqual((*calls)[2].Args, []string{"checkout", "HEAD"}) {
			t.Fatalf("checkout args = %#v", (*calls)[2].Args)
		}
	})

	t.Run("never prompts for credentials", func(t *testing.T) {
		sourcesTestSetup(t)
		deps, _ := createSourceFakeDeps(t, sourceFakeConfig{})
		var capturedEnv []map[string]string
		runs := 0
		deps.Run = func(file string, args []string, options CommandOptions) (CommandResult, error) {
			runs++
			capturedEnv = append(capturedEnv, options.Env)
			return CommandResult{}, nil
		}
		if _, err := ResolveMarketplaceSource(MarketplaceSource{Source: "github", Repo: "acme/tools"}, "acme", deps, nil); err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if runs != 1 {
			t.Fatalf("runs = %d", runs)
		}
		if capturedEnv[0]["GIT_TERMINAL_PROMPT"] != "0" {
			t.Fatalf("GIT_TERMINAL_PROMPT = %q", capturedEnv[0]["GIT_TERMINAL_PROMPT"])
		}
		command := capturedEnv[0]["GIT_SSH_COMMAND"]
		if !strings.Contains(command, "BatchMode=yes") || !strings.Contains(command, "StrictHostKeyChecking=yes") {
			t.Fatalf("GIT_SSH_COMMAND = %q", command)
		}
	})

	t.Run("refuses a git source when git is missing", func(t *testing.T) {
		sourcesTestSetup(t)
		git := false
		deps, _ := createSourceFakeDeps(t, sourceFakeConfig{Git: &git})
		_, err := ResolveMarketplaceSource(MarketplaceSource{Source: "github", Repo: "acme/tools"}, "acme", deps, nil)
		var fetchErr *MarketplaceFetchError
		if !errors.As(err, &fetchErr) {
			t.Fatalf("err = %v, want MarketplaceFetchError", err)
		}
	})

	t.Run("reports both remotes failing rather than leaving a partial checkout", func(t *testing.T) {
		cacheDir := sourcesTestSetup(t)
		deps, _ := createSourceFakeDeps(t, sourceFakeConfig{
			SSH: true,
			Result: func(call sourceFakeCall, index int) CommandResult {
				return CommandResult{Code: 128, Stderr: "network down"}
			},
		})
		_, err := ResolveMarketplaceSource(MarketplaceSource{Source: "github", Repo: "acme/tools"}, "acme", deps, nil)
		if err == nil || !strings.Contains(err.Error(), "network down") {
			t.Fatalf("err = %v", err)
		}
		if _, statErr := os.Stat(sourcesCheckout(cacheDir, "acme")); statErr == nil {
			t.Fatalf("partial checkout left behind")
		}
	})
}

type sourceExtractCall struct {
	Archive     string
	Destination string
}

func mockSourceExtract(t *testing.T, failures ...error) *[]sourceExtractCall {
	t.Helper()
	calls := make([]sourceExtractCall, 0)
	old := safeExtractTarballFn
	pending := failures
	safeExtractTarballFn = func(archive, destination string, limits util.ExtractionLimits) error {
		calls = append(calls, sourceExtractCall{Archive: archive, Destination: destination})
		if len(pending) > 0 {
			err := pending[0]
			pending = pending[1:]
			return err
		}
		return nil
	}
	t.Cleanup(func() { safeExtractTarballFn = old })
	return &calls
}

func TestMarketplaceNpmSource(t *testing.T) {
	t.Run("packs and unpacks the tarball into the cache", func(t *testing.T) {
		cacheDir := sourcesTestSetup(t)
		extractCalls := mockSourceExtract(t)
		deps, calls := createSourceFakeDeps(t, sourceFakeConfig{
			Result: func(call sourceFakeCall, index int) CommandResult {
				return CommandResult{Code: 0, Stdout: `[{"filename":"acme-market-1.0.0.tgz"}]`}
			},
		})
		resolved, err := ResolveMarketplaceSource(MarketplaceSource{Source: "npm", Package: "acme-market"}, "npm-market", deps, nil)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if (*calls)[0].File != "npm" || !containsString((*calls)[0].Args, "acme-market") ||
			!containsString((*calls)[0].Args, "--ignore-scripts") || !containsString((*calls)[0].Args, "--") {
			t.Fatalf("npm call = %#v", (*calls)[0])
		}
		if len(*extractCalls) != 1 || (*extractCalls)[0].Destination != sourcesCheckout(cacheDir, "npm-market") {
			t.Fatalf("extract calls = %#v", *extractCalls)
		}
		want := filepath.Join(sourcesCheckout(cacheDir, "npm-market"), "package", ".claude-plugin", "marketplace.json")
		if resolved.ManifestPath != want {
			t.Fatalf("manifestPath = %q, want %q", resolved.ManifestPath, want)
		}
	})

	t.Run("rejects a package spec that begins with a dash", func(t *testing.T) {
		sourcesTestSetup(t)
		_ = mockSourceExtract(t)
		deps, _ := createSourceFakeDeps(t, sourceFakeConfig{})
		_, err := ResolveMarketplaceSource(MarketplaceSource{Source: "npm", Package: "--registry=http://evil.example"}, "npm-bad", deps, nil)
		if err == nil || !strings.Contains(err.Error(), "may not begin") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("cleans the temporary directory after a failed pack", func(t *testing.T) {
		sourcesTestSetup(t)
		extractCalls := mockSourceExtract(t)
		deps, _ := createSourceFakeDeps(t, sourceFakeConfig{
			Result: func(call sourceFakeCall, index int) CommandResult {
				return CommandResult{Code: 1, Stderr: "404 Not Found"}
			},
		})
		_, err := ResolveMarketplaceSource(MarketplaceSource{Source: "npm", Package: "nope"}, "npm-bad", deps, nil)
		if err == nil || !strings.Contains(err.Error(), "404 Not Found") {
			t.Fatalf("err = %v", err)
		}
		if len(*extractCalls) != 0 {
			t.Fatalf("extract should not be called")
		}
	})

	t.Run("reports a refused archive instead of extracting it", func(t *testing.T) {
		sourcesTestSetup(t)
		_ = mockSourceExtract(t, errors.New("Archive entry outside the package directory: ../etc/passwd"))
		deps, _ := createSourceFakeDeps(t, sourceFakeConfig{
			Result: func(call sourceFakeCall, index int) CommandResult {
				return CommandResult{Code: 0, Stdout: `[{"filename":"evil-1.0.0.tgz"}]`}
			},
		})
		_, err := ResolveMarketplaceSource(MarketplaceSource{Source: "npm", Package: "evil"}, "npm-bad", deps, nil)
		if err == nil || !strings.Contains(err.Error(), "outside the package") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("accepts the bare filename that older npm prints", func(t *testing.T) {
		if got := ParseNpmPackFilename("acme-market-1.0.0.tgz\n"); got == nil || *got != "acme-market-1.0.0.tgz" {
			t.Fatalf("got = %v", got)
		}
		if got := ParseNpmPackFilename(`[{"filename":"x.tgz"}]`); got == nil || *got != "x.tgz" {
			t.Fatalf("got = %v", got)
		}
		if got := ParseNpmPackFilename("npm notice\n"); got != nil {
			t.Fatalf("got = %v", got)
		}
	})
}
