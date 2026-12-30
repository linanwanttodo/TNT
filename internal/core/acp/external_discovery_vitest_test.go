// 外部 ACP 后端发现的单元测试，逐条对应 externalDiscovery.vitest.ts。
package acp

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/meeting/node"
)

func fixturesDir() string {
	return filepath.Join("testdata", "fixtures")
}

func TestStripJSONComments(t *testing.T) {
	cleaned := StripJSONComments(`{
          // line comment
          "url": "https://127.0.0.1/keep//this",
          /* block comment */
          "list": [1, 2,],
        }`)
	var parsed struct {
		URL  string `json:"url"`
		List []int  `json:"list"`
	}
	if err := json.Unmarshal([]byte(cleaned), &parsed); err != nil {
		t.Fatalf("unmarshal cleaned JSON: %v\n%s", err, cleaned)
	}
	if parsed.URL != "https://127.0.0.1/keep//this" {
		t.Fatalf("url = %q", parsed.URL)
	}
	if len(parsed.List) != 2 || parsed.List[0] != 1 || parsed.List[1] != 2 {
		t.Fatalf("list = %v", parsed.List)
	}
}

func TestDiscoverExternalAcpBackendsReadsAllSources(t *testing.T) {
	home := filepath.Join(fixturesDir(), "home")
	result := DiscoverExternalAcpBackends(ExternalDiscoveryOptions{HomeDir: home})
	if len(result.Warnings) != 0 {
		t.Fatalf("warnings = %v", result.Warnings)
	}
	if len(result.Files) != 4 {
		t.Fatalf("files len = %d, want 4", len(result.Files))
	}
	names := make([]string, 0, len(result.Backends))
	for _, b := range result.Backends {
		names = append(names, string(b.Source)+":"+b.Name)
	}
	want := []string{
		"zed:Zed Agent",
		"zed:Shared Agent",
		"jetbrains-air:Air Agent",
		"jetbrains-legacy:Legacy Agent",
		"android-studio:Android Agent",
	}
	if strings.Join(names, "|") != strings.Join(want, "|") {
		t.Fatalf("names = %v, want %v", names, want)
	}
	zed := result.Backends[0]
	if zed.Name != "Zed Agent" || zed.Command != "zed-agent" || len(zed.Args) != 1 || zed.Args[0] != "acp" ||
		zed.Env["ZED_TOKEN"] != "scoped" || zed.SourceLabel != "Zed" {
		t.Fatalf("zed backend = %+v", zed)
	}
	if !strings.Contains(zed.SourcePath, filepath.Join(".config", "zed", "settings.json")) {
		t.Fatalf("zed sourcePath = %q", zed.SourcePath)
	}
	var legacy *DiscoveredExternalBackend
	for i := range result.Backends {
		if result.Backends[i].Name == "Legacy Agent" {
			legacy = &result.Backends[i]
		}
	}
	if legacy == nil {
		t.Fatalf("legacy backend missing")
	}
	if legacy.Command != "legacy-agent" || len(legacy.Args) != 1 || legacy.Args[0] != "--acp" || legacy.SourceLabel != "JetBrains (legacy)" {
		t.Fatalf("legacy backend = %+v", legacy)
	}
}

func TestDiscoverExternalAcpBackendsDeduplicates(t *testing.T) {
	result := DiscoverExternalAcpBackends(ExternalDiscoveryOptions{HomeDir: filepath.Join(fixturesDir(), "home")})
	shared := []DiscoveredExternalBackend{}
	air := []DiscoveredExternalBackend{}
	for _, b := range result.Backends {
		if b.Name == "Shared Agent" {
			shared = append(shared, b)
		}
		if b.Name == "Air Agent" {
			air = append(air, b)
		}
	}
	if len(shared) != 1 || shared[0].Source != ExternalSourceZed {
		t.Fatalf("shared = %+v", shared)
	}
	if len(air) != 1 || air[0].Source != ExternalSourceJetBrainsAir {
		t.Fatalf("air = %+v", air)
	}
}

func TestDiscoverExternalAcpBackendsMissingHome(t *testing.T) {
	result := DiscoverExternalAcpBackends(ExternalDiscoveryOptions{HomeDir: filepath.Join(fixturesDir(), "does-not-exist")})
	if len(result.Backends) != 0 || len(result.Warnings) != 0 || len(result.Files) != 0 {
		t.Fatalf("result = %+v", result)
	}
}

func TestDiscoverExternalAcpBackendsBrokenHome(t *testing.T) {
	result := DiscoverExternalAcpBackends(ExternalDiscoveryOptions{HomeDir: filepath.Join(fixturesDir(), "broken-home")})
	if len(result.Files) != 1 {
		t.Fatalf("files len = %d", len(result.Files))
	}
	names := make([]string, 0, len(result.Backends))
	for _, b := range result.Backends {
		names = append(names, b.Name)
	}
	if len(names) != 1 || names[0] != "Good Air" {
		t.Fatalf("names = %v", names)
	}
	foundInvalid, foundArgs := false, false
	for _, w := range result.Warnings {
		if strings.Contains(w, "invalid JSON") {
			foundInvalid = true
		}
		if strings.Contains(w, "args must be an array") {
			foundArgs = true
		}
	}
	if !foundInvalid || !foundArgs {
		t.Fatalf("warnings = %v", result.Warnings)
	}
}

func TestDiscoverExternalAcpBackendsRestrictedSources(t *testing.T) {
	result := DiscoverExternalAcpBackends(ExternalDiscoveryOptions{
		HomeDir: filepath.Join(fixturesDir(), "home"),
		Sources: []ExternalAcpSourceID{ExternalSourceJetBrainsLegacy},
	})
	names := make([]string, 0, len(result.Backends))
	for _, b := range result.Backends {
		names = append(names, b.Name)
	}
	want := []string{"Legacy Agent", "Shared Agent"}
	if strings.Join(names, "|") != strings.Join(want, "|") {
		t.Fatalf("names = %v, want %v", names, want)
	}
	if len(result.Files) != 1 {
		t.Fatalf("files len = %d", len(result.Files))
	}
}

func TestDedupeDiscoveredBackends(t *testing.T) {
	backend := func(command string) DiscoveredExternalBackend {
		return DiscoveredExternalBackend{
			Name:        "Agent",
			Command:     command,
			Source:      ExternalSourceZed,
			SourceLabel: "Zed",
			SourcePath:  "/tmp/settings.json",
		}
	}
	got := DedupeDiscoveredBackends([]DiscoveredExternalBackend{backend("a"), backend("a"), backend("b")})
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
}

func TestMergeDiscoveredKernels(t *testing.T) {
	discovered := []DiscoveredExternalBackend{
		{
			Name:        "OpenCode",
			Command:     "/usr/bin/opencode",
			Args:        []string{"acp"},
			Source:      ExternalSourceJetBrainsAir,
			SourceLabel: "JetBrains Air",
			SourcePath:  "/home/u/.config/JetBrains/Air/acp.json",
		},
		{
			Name:        "Claude Code ACP",
			Command:     "npx",
			Args:        []string{"-y", "@agentclientprotocol/claude-agent-acp"},
			Source:      ExternalSourceZed,
			SourceLabel: "Zed",
			SourcePath:  "/home/u/.config/zed/settings.json",
		},
	}
	ids := func(kernels []node.KernelConfig) []string {
		out := make([]string, 0, len(kernels))
		for _, k := range kernels {
			out = append(out, k.ID)
		}
		return out
	}

	t.Run("appends discovered kernels tagged with their source", func(t *testing.T) {
		kernels := MergeDiscoveredKernels(MergeDiscoveredOptions{
			Configured:  []node.KernelConfig{},
			Discovered:  discovered,
			ReservedIDs: []string{"claude-code"},
		})
		if strings.Join(ids(kernels), ",") != "opencode,claude-code-acp" {
			t.Fatalf("ids = %v", ids(kernels))
		}
		first := kernels[0]
		if first.Name != "OpenCode" || first.Command != "/usr/bin/opencode" || len(first.Args) != 1 || first.Args[0] != "acp" || first.Source != "JetBrains Air" {
			t.Fatalf("first kernel = %+v", first)
		}
	})

	t.Run("skips discovered kernels already configured with the same name and command", func(t *testing.T) {
		configured := node.KernelConfig{ID: "mine", Name: "OpenCode", Command: "/usr/bin/opencode"}
		kernels := MergeDiscoveredKernels(MergeDiscoveredOptions{
			Configured: []node.KernelConfig{configured},
			Discovered: discovered,
		})
		if strings.Join(ids(kernels), ",") != "mine,claude-code-acp" {
			t.Fatalf("ids = %v", ids(kernels))
		}
	})

	t.Run("suffixes ids that collide with configured or reserved ids", func(t *testing.T) {
		configured := node.KernelConfig{ID: "opencode", Name: "OpenCode Two", Command: "/other/opencode"}
		kernels := MergeDiscoveredKernels(MergeDiscoveredOptions{
			Configured: []node.KernelConfig{configured},
			Discovered: discovered,
		})
		if strings.Join(ids(kernels), ",") != "opencode,opencode-2,claude-code-acp" {
			t.Fatalf("ids = %v", ids(kernels))
		}
	})

	t.Run("builds stable slugs for display names", func(t *testing.T) {
		if got := KernelIDFromName("OMP (Oh My Pi)"); got != "omp-oh-my-pi" {
			t.Fatalf("got %q", got)
		}
		if got := KernelIDFromName("  "); got != "external" {
			t.Fatalf("got %q", got)
		}
	})
}
