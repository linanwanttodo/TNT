// 文件用途：文档声明的工具面检查：内置工具清单、LSP 工具都在、没有 Rename；
// 组合后的工具面是分划：每个内置工具在某个出厂配置下可达，受限工具由其开关放出。
//
// 来源：extensions/cli/src/tools/documentedSurface.test.ts
package tools_test

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

var t247SurfaceCodeModeOnce sync.Once

func t247WireCodeModeHook() {
	t247SurfaceCodeModeOnce.Do(func() {
		tools.SetCodeModeHook(func() (bool, *tools.Tool) {
			return tools.IsCodeModeEnabled(), tools.CodeModeTool
		})
	})
}

func t247AllBuiltInNames() []string {
	names := []string{}
	for _, tool := range tools.AllBuiltInTools() {
		names = append(names, tool.Name)
	}
	return names
}

func TestT247DocumentedSurface(t *testing.T) {
	names := t247AllBuiltInNames()
	readOnlyLSPTools := []string{
		"Diagnostics",
		"FindSymbol",
		"Hover",
		"Completion",
		"References",
		"CallHierarchy",
		"DocumentSymbol",
		"Definition",
	}

	t.Run("reads a registry that is really populated", func(t *testing.T) {
		if len(names) < 20 {
			t.Fatalf("built-in tool count = %d, want >= 20", len(names))
		}
		seen := map[string]bool{}
		for _, name := range names {
			if seen[name] {
				t.Fatalf("duplicate built-in tool name %q", name)
			}
			seen[name] = true
		}
	})

	t.Run("offers the eight language-server tools the note names", func(t *testing.T) {
		for _, want := range readOnlyLSPTools {
			found := false
			for _, name := range names {
				if name == want {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing LSP tool %q", want)
			}
		}
	})

	t.Run("still leaves rename unexposed, as the note states", func(t *testing.T) {
		for _, name := range names {
			if name == "Rename" {
				t.Fatal("Rename should not be exposed")
			}
		}
	})
}

var t247GatedTools = map[string]string{
	"Exit":           "a headless run",
	"Status":         "--id names an agent",
	"ReportFailure":  "--id names an agent",
	"UploadArtifact": "the beta upload flag",
	"Code":           "the Code Mode opt-in switch",
	"GenerateImage":  "the image generation opt-in switch",
}

var t247UnexposedReasons = map[string]string{}

type t247RunConfig struct {
	headless        bool
	agent           bool
	betaSubagent    bool
	betaUpload      bool
	codeMode        bool
	imageGeneration bool
	canDelegate     *bool
	team            bool
}

func t247Offered(t *testing.T, config t247RunConfig) []string {
	t.Helper()
	t247WireCodeModeHook()
	originalArgs := append([]string{}, os.Args...)
	if config.agent {
		os.Args = append(originalArgs, "--id", "test-agent")
	} else {
		os.Args = originalArgs
	}
	t.Cleanup(func() { os.Args = originalArgs })
	tools.SetBetaUploadArtifactToolEnabled(config.betaUpload)
	if config.team {
		session.SetSessionActiveTeam("dev")
	} else {
		session.SetSessionActiveTeam("")
	}
	codeMode := "0"
	if config.codeMode {
		codeMode = "1"
	}
	imageGeneration := "0"
	if config.imageGeneration {
		imageGeneration = "1"
	}
	t.Setenv("TNT_CODE_MODE", codeMode)
	t.Setenv("TNT_IMAGE_GENERATION", imageGeneration)
	tools.SetRegistryHooks(
		func() string { return session.GetSessionActiveTeam() },
		nil,
		func() []tools.MCPConnectionInfo { return nil },
	)
	canDelegate := true
	if config.canDelegate != nil {
		canDelegate = *config.canDelegate
	}
	services := t247PlanServices()
	return engine.RunWithEngineServicesResult(context.Background(), services, func(ctx context.Context) []string {
		list, err := tools.GetAllAvailableTools(ctx, config.headless, canDelegate)
		if err != nil {
			t.Fatalf("GetAllAvailableTools: %v", err)
		}
		out := []string{}
		for _, tool := range list {
			out = append(out, tool.Name)
		}
		return out
	})
}

func t247OfferedByConfigs(t *testing.T, configs []t247RunConfig) map[string]bool {
	t.Helper()
	union := map[string]bool{}
	for _, config := range configs {
		for _, name := range t247Offered(t, config) {
			union[name] = true
		}
	}
	return union
}

func TestT247ComposedToolSurface(t *testing.T) {
	allNames := t247AllBuiltInNames()
	boolPtr := func(v bool) *bool { return &v }

	shippedConfigs := []t247RunConfig{
		{},
		{headless: true},
		{agent: true},
		{betaSubagent: true},
		{betaSubagent: true, team: true},
		{agent: true, betaUpload: true},
		{codeMode: true},
		{imageGeneration: true},
	}

	t.Run("accounts for every built-in name under some shipped configuration", func(t *testing.T) {
		union := t247OfferedByConfigs(t, shippedConfigs)
		ripgrep := tools.CheckIfRipgrepIsInstalled()
		expected := []string{}
		for _, name := range allNames {
			if _, absent := t247UnexposedReasons[name]; absent {
				continue
			}
			if !ripgrep && (name == "Search" || name == "Glob" || name == "AstSearch") {
				continue
			}
			expected = append(expected, name)
		}
		if len(allNames) < 30 {
			t.Fatalf("built-in names = %d, want >= 30", len(allNames))
		}
		if len(union) < 28 {
			t.Fatalf("offered union size = %d, want >= 28", len(union))
		}
		missing := []string{}
		for _, name := range expected {
			if !union[name] {
				missing = append(missing, name)
			}
		}
		extra := []string{}
		for name := range union {
			found := false
			for _, expectedName := range expected {
				if expectedName == name {
					found = true
					break
				}
			}
			if !found {
				extra = append(extra, name)
			}
		}
		if len(missing) > 0 || len(extra) > 0 {
			t.Fatalf("missing=%v extra=%v", missing, extra)
		}
	})

	t.Run("names the flag or configuration that adds every gated tool", func(t *testing.T) {
		tui := map[string]bool{}
		for _, name := range t247Offered(t, t247RunConfig{}) {
			tui[name] = true
		}
		for name, reason := range t247GatedTools {
			if tui[name] {
				t.Fatalf("%s should be gated (%s)", name, reason)
			}
		}

		has := func(names []string, want string) bool {
			for _, name := range names {
				if name == want {
					return true
				}
			}
			return false
		}

		headless := t247Offered(t, t247RunConfig{headless: true})
		if !has(headless, "Exit") {
			t.Fatal("Exit should be offered in a headless run")
		}
		agent := t247Offered(t, t247RunConfig{agent: true})
		if !has(agent, "Status") || !has(agent, "ReportFailure") {
			t.Fatal("Status/ReportFailure should be offered with --id")
		}
		upload := t247Offered(t, t247RunConfig{betaUpload: true})
		if !has(upload, "UploadArtifact") {
			t.Fatal("UploadArtifact should be offered with the beta upload flag")
		}
		codeMode := t247Offered(t, t247RunConfig{codeMode: true})
		if !has(codeMode, "Code") {
			t.Fatal("Code should be offered when code mode is on")
		}
		imageGeneration := t247Offered(t, t247RunConfig{imageGeneration: true})
		if !has(imageGeneration, "GenerateImage") {
			t.Fatal("GenerateImage should be offered when enabled")
		}
		beta := t247Offered(t, t247RunConfig{betaSubagent: true})
		for _, want := range []string{"Subagent", "ListSubagents", "AssignTeamModel", "SummonTeam"} {
			if !has(beta, want) {
				t.Fatalf("%s should be offered with delegation", want)
			}
		}
		team := t247Offered(t, t247RunConfig{betaSubagent: true, team: true})
		if !has(team, "AssignTeamModel") || !has(team, "SummonTeam") {
			t.Fatal("team tools should be offered with delegation and a team")
		}
		noDelegate := t247Offered(t, t247RunConfig{betaSubagent: true, canDelegate: boolPtr(false)})
		for _, want := range []string{"Subagent", "ListSubagents", "AssignTeamModel", "SummonTeam"} {
			if has(noDelegate, want) {
				t.Fatalf("%s should not be offered without delegation", want)
			}
		}
	})

	t.Run("keeps every declared gate a real built-in name", func(t *testing.T) {
		if len(t247GatedTools) < 4 {
			t.Fatalf("gated tools = %d, want >= 4", len(t247GatedTools))
		}
		for name := range t247GatedTools {
			found := false
			for _, builtIn := range allNames {
				if builtIn == name {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("stale gated tool %q is not a built-in", name)
			}
		}
	})

	t.Run("keeps the unexposed table empty while every built-in is reachable", func(t *testing.T) {
		if len(t247UnexposedReasons) != 0 {
			t.Fatalf("unexposed reasons = %v, want empty", t247UnexposedReasons)
		}
	})
}
