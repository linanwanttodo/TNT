// 插件浏览器测试：详情、安装、状态单元格、目录部分失败、搜索过滤、
// 详情返回/关闭、市场统计与增删、错误页与 token 估算。
//
// 来源：extensions/cli/src/ui/PluginsBrowser.test.tsx
package ui

import (
	"encoding/json"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	coreplugins "github.com/linanwanttodo/TNT/internal/core/plugins"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

type t18PluginsEnv struct {
	root       string
	pluginsDir string
	projectDir string
	onCancel   *int
}

type t18PluginsBrowser struct {
	*t18PluginsEnv
	browser *PluginsBrowser
}

func t18SetupPluginsBrowser(t *testing.T) *t18PluginsBrowser {
	t.Helper()
	t18SetLocale(t, "en")
	root := t.TempDir()
	pluginsDir := filepath.Join(root, "plugins")
	projectDir := filepath.Join(root, "project")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", filepath.Join(root, "claude-empty"))
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COLUMNS", "200")
	if err := os.MkdirAll(filepath.Join(root, "claude-empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	coreplugins.InvalidatePluginCache()
	_ = os.RemoveAll(settings.GetUserSettingsPath(""))
	// 写入一份新鲜的安装次数缓存，避免后台抓取真实网络。
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	counts := `{"fetchedAt":"` + t18NowUTC() + `","counts":[]}`
	if err := os.WriteFile(filepath.Join(pluginsDir, "install-counts-cache.json"), []byte(counts), 0o644); err != nil {
		t.Fatal(err)
	}
	cancels := 0
	env := &t18PluginsBrowser{
		t18PluginsEnv: &t18PluginsEnv{root: root, pluginsDir: pluginsDir, projectDir: projectDir, onCancel: &cancels},
	}
	t.Cleanup(func() {
		coreplugins.InvalidatePluginCache()
		_ = os.RemoveAll(settings.GetUserSettingsPath(""))
	})
	return env
}

// launch 在测试写好市场清单后创建浏览器（避免 EnsureDefaultMarketplace 联网）；
// 浏览器挂载后异步加载，这里等加载完成再断言。
func (e *t18PluginsBrowser) launch(t *testing.T) *PluginsBrowser {
	t.Helper()
	e.browser = NewPluginsBrowser(PluginsBrowserProps{OnCancel: func() { (*e.onCancel)++ }})
	e.browser.waitLoaded()
	return e.browser
}

func t18NowUTC() string { return "2026-12-31T00:00:00.000Z" }

func (e *t18PluginsBrowser) writeKnownMarketplaces(t *testing.T, entries map[string]string) {
	t.Helper()
	known := map[string]any{}
	for name, installLocation := range entries {
		known[name] = map[string]any{
			"source": map[string]any{
				"source": "directory",
				"path":   filepath.Dir(installLocation),
			},
			"installLocation": installLocation,
			"lastUpdated":     "2026-01-01T00:00:00.000Z",
		}
	}
	if err := os.MkdirAll(e.pluginsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(known)
	if err := os.WriteFile(filepath.Join(e.pluginsDir, "known_marketplaces.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (e *t18PluginsBrowser) writeMarketplace(t *testing.T, name string, plugins []map[string]any) string {
	t.Helper()
	manifestPath := filepath.Join(e.pluginsDir, "marketplaces", name, ".claude-plugin", "marketplace.json")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{
		"name":    name,
		"owner":   map[string]any{"name": "Tester"},
		"plugins": plugins,
	})
	if err := os.WriteFile(manifestPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return manifestPath
}

func (e *t18PluginsBrowser) installOnDisk(t *testing.T, marketplace, name, version string, manifest map[string]any) string {
	t.Helper()
	dir := filepath.Join(e.pluginsDir, "cache", marketplace, name, version)
	if err := os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"name": name, "version": version}
	for key, value := range manifest {
		payload[key] = value
	}
	data, _ := json.Marshal(payload)
	if err := os.WriteFile(filepath.Join(dir, ".claude-plugin", "plugin.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func (e *t18PluginsBrowser) writeSourcePlugin(t *testing.T, marketplace, relative string, manifest map[string]any) string {
	t.Helper()
	dir := filepath.Join(e.pluginsDir, "marketplaces", marketplace, relative)
	if err := os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(dir, ".claude-plugin", "plugin.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func (e *t18PluginsBrowser) writeEnabledPlugins(t *testing.T, names []string) {
	t.Helper()
	file := settings.GetUserSettingsPath("")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"enabledPlugins": names})
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func t18WriteFile(t *testing.T, file, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPluginsBrowserDetails(t *testing.T) {
	env := t18SetupPluginsBrowser(t)
	manifestPath := env.writeMarketplace(t, "alpha-market", []map[string]any{{
		"name":        "hello",
		"source":      "./plugins/hello",
		"version":     "1.0.0",
		"description": "Hello plugin",
		"author":      map[string]any{"name": "Alice"},
	}})
	env.writeKnownMarketplaces(t, map[string]string{"alpha-market": manifestPath})
	installedDir := env.installOnDisk(t, "alpha-market", "hello", "1.0.0", map[string]any{
		"description": "Hello plugin",
		"author":      map[string]any{"name": "Alice"},
		"commands":    []string{"./commands"},
		"agents":      []string{"./agents"},
		"skills":      []string{"./skills"},
		"mcpServers":  map[string]any{"calc": map[string]any{"command": "node"}},
	})
	t18WriteFile(t, filepath.Join(installedDir, "commands", "greet.md"), "# greet")
	t18WriteFile(t, filepath.Join(installedDir, "agents", "review.md"), "# review")
	t18WriteFile(t, filepath.Join(installedDir, "skills", "triage", "SKILL.md"), "---\nname: triage\n---\n")

	env.launch(t)
	env.browser.tab = TabPlugins
	env.browser.selected = 0
	t18Send(env.browser, "\r")
	frame := env.browser.View()
	for _, want := range []string{
		"hello@alpha-market", "Version: 1.0.0", "Status: enabled", "Hello plugin",
		"Author: Alice", "Marketplace: alpha-market", "Source: ./plugins/hello",
		"Will install:", "Commands: greet", "Agents: review", "Skills: triage", "MCP servers: calc",
	} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}
}

func TestPluginsBrowserInstallsFromDetails(t *testing.T) {
	env := t18SetupPluginsBrowser(t)
	manifestPath := env.writeMarketplace(t, "alpha-market", []map[string]any{{
		"name":        "hello",
		"source":      "./plugins/hello",
		"version":     "1.2.0",
		"description": "Hello plugin",
	}})
	env.writeKnownMarketplaces(t, map[string]string{"alpha-market": manifestPath})
	sourceDir := env.writeSourcePlugin(t, "alpha-market", "plugins/hello", map[string]any{
		"name":        "hello",
		"version":     "1.2.0",
		"description": "Hello plugin",
		"commands":    []string{"./commands"},
	})
	t18WriteFile(t, filepath.Join(sourceDir, "commands", "greet.md"), "# greet")

	env.launch(t)
	t18Send(env.browser, "\r")
	if !strings.Contains(env.browser.View(), "Will install:") {
		t.Fatalf("details view missing Will install:")
	}
	if !strings.Contains(env.browser.View(), "Components are listed after the plugin is installed.") {
		t.Fatalf("details view missing components note:\n%s", env.browser.View())
	}
	t18Send(env.browser, "i")

	installedRoot := filepath.Join(env.pluginsDir, "cache", "alpha-market", "hello", "1.2.0")
	if _, err := os.Stat(filepath.Join(installedRoot, ".claude-plugin", "plugin.json")); err != nil {
		t.Fatalf("installed plugin manifest missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(env.pluginsDir, "installed_plugins.json")); err != nil {
		t.Fatalf("installed_plugins.json missing: %v", err)
	}
	frame := env.browser.View()
	for _, want := range []string{"Installed hello@alpha-market 1.2.0", "Version: 1.2.0", "Commands: greet"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}
}

func TestPluginsBrowserStatusCells(t *testing.T) {
	env := t18SetupPluginsBrowser(t)
	manifestPath := env.writeMarketplace(t, "alpha-market", []map[string]any{
		{"name": "hello", "source": "./hello", "version": "2.0.0"},
		{"name": "steady", "source": "./steady", "version": "1.0.0"},
		{"name": "world", "source": "./world", "version": "1.0.0"},
	})
	env.writeKnownMarketplaces(t, map[string]string{"alpha-market": manifestPath})
	env.installOnDisk(t, "alpha-market", "hello", "1.0.0", nil)
	env.installOnDisk(t, "alpha-market", "steady", "1.0.0", nil)
	env.installOnDisk(t, "alpha-market", "world", "1.0.0", nil)
	env.writeEnabledPlugins(t, []string{"hello", "steady"})

	env.launch(t)
	env.browser.tab = TabPlugins
	env.browser.selected = 0
	frame := env.browser.View()
	for _, want := range []string{"update available", "enabled", "disabled"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}
}

func TestPluginsBrowserPartialCatalogLoad(t *testing.T) {
	env := t18SetupPluginsBrowser(t)
	manifestPath := env.writeMarketplace(t, "alpha-market", []map[string]any{
		{"name": "hello", "source": "./hello", "version": "1.0.0"},
	})
	env.writeKnownMarketplaces(t, map[string]string{
		"alpha-market":  manifestPath,
		"broken-market": filepath.Join(env.pluginsDir, "marketplaces", "broken-market", ".claude-plugin", "marketplace.json"),
	})
	env.launch(t)
	frame := env.browser.View()
	for _, want := range []string{"Partial catalog load:", "broken-market", "hello"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}
}

func TestPluginsBrowserFiltersBothLists(t *testing.T) {
	env := t18SetupPluginsBrowser(t)
	manifestPath := env.writeMarketplace(t, "alpha-market", []map[string]any{
		{"name": "hello", "source": "./hello", "version": "1.0.0"},
		{"name": "world", "source": "./world", "version": "1.0.0"},
	})
	env.writeKnownMarketplaces(t, map[string]string{"alpha-market": manifestPath})
	env.installOnDisk(t, "alpha-market", "hello", "1.0.0", nil)
	env.installOnDisk(t, "alpha-market", "world", "1.0.0", nil)
	env.launch(t)
	env.browser.tab = TabPlugins
	t18Send(env.browser, "world")
	frame := env.browser.View()
	if !strings.Contains(frame, "[✓] world") || strings.Contains(frame, "[✓] hello") {
		t.Fatalf("installed filter wrong:\n%s", frame)
	}
	env.browser.tab = TabDiscover
	t18Send(env.browser, "\x7f\x7f\x7f\x7f\x7f")
	t18Send(env.browser, "world")
	frame = env.browser.View()
	if !strings.Contains(frame, "Discover") || !strings.Contains(frame, "world") || strings.Contains(frame, "[ ] hello") {
		t.Fatalf("discover filter wrong:\n%s", frame)
	}
}

func TestPluginsBrowserReturnsFromDetailsAndCloses(t *testing.T) {
	env := t18SetupPluginsBrowser(t)
	manifestPath := env.writeMarketplace(t, "alpha-market", []map[string]any{
		{"name": "hello", "source": "./hello", "version": "1.0.0"},
	})
	env.writeKnownMarketplaces(t, map[string]string{"alpha-market": manifestPath})
	env.installOnDisk(t, "alpha-market", "hello", "1.0.0", nil)
	env.launch(t)
	env.browser.tab = TabPlugins
	env.browser.selected = 0
	t18Send(env.browser, "\r")
	if !strings.Contains(env.browser.View(), "Version: 1.0.0") {
		t.Fatalf("details did not open:\n%s", env.browser.View())
	}
	t18Send(env.browser, "\x1b")
	frame := env.browser.View()
	if !strings.Contains(frame, "Plugins") || strings.Contains(frame, "Version: 1.0.0") {
		t.Fatalf("details did not close:\n%s", frame)
	}
	if *env.onCancel != 0 {
		t.Fatalf("onCancel called when returning from details")
	}
	t18Send(env.browser, "\x1b")
	if *env.onCancel == 0 {
		t.Fatalf("onCancel not called from list")
	}
}

func TestPluginsBrowserMarketplaceStats(t *testing.T) {
	env := t18SetupPluginsBrowser(t)
	manifestPath := env.writeMarketplace(t, "alpha-market", []map[string]any{
		{"name": "hello", "source": "./hello", "version": "1.0.0"},
		{"name": "world", "source": "./world", "version": "1.0.0"},
	})
	env.writeKnownMarketplaces(t, map[string]string{"alpha-market": manifestPath})
	env.installOnDisk(t, "alpha-market", "hello", "1.0.0", nil)
	env.launch(t)
	t18Send(env.browser, "\x1b[C")
	t18Send(env.browser, "\x1b[C")
	t18Send(env.browser, "\x1b[C")
	frame := env.browser.View()
	for _, want := range []string{"Marketplaces", "+ Add marketplace", "alpha-market", "2 available · 1 installed", "updated"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}
	compact := func(value string) string {
		var builder strings.Builder
		for _, r := range value {
			if r == ' ' || r == '\t' || r == '\n' || r == '│' || r == '╭' || r == '╮' || r == '╰' || r == '╯' || r == '─' {
				continue
			}
			builder.WriteRune(r)
		}
		return builder.String()
	}
	expected := filepath.Join(env.pluginsDir, "marketplaces", "alpha-market")
	if !strings.Contains(compact(frame), compact(expected)) {
		t.Fatalf("frame missing marketplace source %q:\n%s", expected, frame)
	}
}

func TestPluginsBrowserAddsAndRemovesMarketplace(t *testing.T) {
	env := t18SetupPluginsBrowser(t)
	manifestPath := env.writeMarketplace(t, "alpha-market", []map[string]any{
		{"name": "hello", "source": "./hello", "version": "1.0.0"},
	})
	env.writeKnownMarketplaces(t, map[string]string{"alpha-market": manifestPath})
	betaManifest := env.writeMarketplace(t, "beta-market", []map[string]any{
		{"name": "beta-plugin", "source": "./beta-plugin", "version": "1.0.0"},
	})
	betaDir := filepath.Dir(filepath.Dir(betaManifest))
	env.launch(t)
	t18Send(env.browser, "\x1b[C")
	t18Send(env.browser, "\x1b[C")
	t18Send(env.browser, "\x1b[C")
	t18Send(env.browser, "\r")
	if !strings.Contains(env.browser.View(), "Marketplace source:") {
		t.Fatalf("add input did not open:\n%s", env.browser.View())
	}
	t18Send(env.browser, "directory:"+betaDir)
	t18Send(env.browser, "\r")
	frame := env.browser.View()
	if !strings.Contains(frame, "Added marketplace beta-market (1 plugins)") || !strings.Contains(frame, "beta-market") {
		t.Fatalf("marketplace add failed:\n%s", frame)
	}
	raw, err := os.ReadFile(filepath.Join(env.pluginsDir, "known_marketplaces.json"))
	if err != nil {
		t.Fatal(err)
	}
	var known map[string]any
	if err := json.Unmarshal(raw, &known); err != nil {
		t.Fatal(err)
	}
	if len(known) != 2 || known["alpha-market"] == nil || known["beta-market"] == nil {
		t.Fatalf("known marketplaces after add = %v", known)
	}
	t18Send(env.browser, "\x1b[B")
	t18Send(env.browser, "\x1b[B")
	t18Send(env.browser, "d")
	frame = env.browser.View()
	if !strings.Contains(frame, "Removed marketplace beta-market") {
		t.Fatalf("marketplace remove failed:\n%s", frame)
	}
	raw, err = os.ReadFile(filepath.Join(env.pluginsDir, "known_marketplaces.json"))
	if err != nil {
		t.Fatal(err)
	}
	known = nil
	if err := json.Unmarshal(raw, &known); err != nil {
		t.Fatal(err)
	}
	if len(known) != 1 || known["alpha-market"] == nil {
		t.Fatalf("known marketplaces after remove = %v", known)
	}
}

func TestPluginsBrowserCountsErrorsInTabLabel(t *testing.T) {
	env := t18SetupPluginsBrowser(t)
	manifestPath := env.writeMarketplace(t, "alpha-market", []map[string]any{
		{"name": "hello", "source": "./hello", "version": "1.0.0"},
	})
	env.writeKnownMarketplaces(t, map[string]string{
		"alpha-market":  manifestPath,
		"broken-market": filepath.Join(env.pluginsDir, "marketplaces", "broken-market", ".claude-plugin", "marketplace.json"),
	})
	env.launch(t)
	frame := env.browser.View()
	for _, want := range []string{"broken-market", "could not be read"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("warning missing %q:\n%s", want, frame)
		}
	}
}

func TestPluginsBrowserDetailsHooksAndTokens(t *testing.T) {
	env := t18SetupPluginsBrowser(t)
	manifestPath := env.writeMarketplace(t, "alpha-market", []map[string]any{{
		"name":           "hello",
		"source":         "./plugins/hello",
		"version":        "1.0.0",
		"description":    "Hello plugin",
		"componentTypes": []string{"skills", "hooks"},
		"dependencies":   []string{"base@alpha-market"},
	}})
	env.writeKnownMarketplaces(t, map[string]string{"alpha-market": manifestPath})
	installedDir := env.installOnDisk(t, "alpha-market", "hello", "1.0.0", map[string]any{
		"description": "Hello plugin",
		"skills":      []string{"./skills"},
	})
	t18WriteFile(t, filepath.Join(installedDir, "skills", "triage", "SKILL.md"), "---\nname: triage\n---\n"+strings.Repeat("x", 400))
	t18WriteFile(t, filepath.Join(installedDir, "hooks", "hooks.json"), `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"true"}]}]}}`)
	env.launch(t)
	if !strings.Contains(env.browser.View(), "[skills, hooks]") {
		t.Fatalf("curated row missing capability badges:\n%s", env.browser.View())
	}
	t18Send(env.browser, "\r")
	frame := env.browser.View()
	for _, want := range []string{"Hooks: PreToolUse", "Dependencies: base@alpha-market", "Declares: skills, hooks", "Context cost estimate: ~", "chars / 4"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("details missing %q:\n%s", want, frame)
		}
	}
}

func TestPluginsBrowserLayoutAndMouse(t *testing.T) {
	previousColors := uiColorsEnabled
	uiColorsEnabled = false
	t.Cleanup(func() { uiColorsEnabled = previousColors })
	env := t18SetupPluginsBrowser(t)
	manifestPath := env.writeMarketplace(t, "alpha-market", []map[string]any{{
		"name":        "hello",
		"source":      "./plugins/hello",
		"version":     "1.0.0",
		"description": "Hello plugin",
	}})
	env.writeKnownMarketplaces(t, map[string]string{"alpha-market": manifestPath})
	env.installOnDisk(t, "alpha-market", "hello", "1.0.0", map[string]any{"description": "Hello plugin"})
	env.launch(t)

	frame := env.browser.View()
	for _, want := range []string{
		"Plugins",
		i18n.T("plugins.browser.discoverHints", nil),
		"Discover", "Installed", "Built-in", "Marketplaces", "Errors",
	} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}
	findLine := func(text string) (int, int) {
		t.Helper()
		for row, line := range strings.Split(frame, "\n") {
			if byteCol := strings.Index(line, text); byteCol >= 0 {
				return row, ansi.StringWidth(line[:byteCol])
			}
		}
		t.Fatalf("frame missing %q:\n%s", text, frame)
		return -1, -1
	}
	tabRow, pluginsCol := findLine("Plugins")
	// 跳过标题里的 Plugins，查找页签栏里的 Plugins：用 Installed 页签定位即可。
	_ = tabRow
	_ = pluginsCol
	_, installedCol := findLine("Installed")
	tabRow = tabRowOf(frame, "Installed")
	if !env.browser.HandleMouse(tabRow, installedCol, "press") {
		t.Fatal("installed tab click not handled")
	}
	if env.browser.tab != TabInstalled {
		t.Fatalf("tab after click = %q, want installed", env.browser.tab)
	}
	frame = env.browser.View()
	_, pluginsTabCol := findLine("Plugins")
	tabRow = tabRowOf(frame, "Plugins")
	if !env.browser.HandleMouse(tabRow, pluginsTabCol, "press") {
		t.Fatal("plugins tab click not handled")
	}
	if env.browser.tab != TabPlugins {
		t.Fatalf("tab after click = %q, want plugins", env.browser.tab)
	}
	frame = env.browser.View()
	rowLine, nameCol := findLine("[✓] hello")
	if !env.browser.HandleMouse(rowLine, nameCol, "press") {
		t.Fatal("row click not handled")
	}
	if !env.browser.HandleMouse(rowLine, nameCol, "press") {
		t.Fatal("row double click not handled")
	}
	if !strings.Contains(env.browser.View(), "Version: 1.0.0") {
		t.Fatalf("double click did not open details:\n%s", env.browser.View())
	}
	frame = env.browser.View()
	backLine, backCol := findLine("back")
	if !env.browser.HandleMouse(backLine, backCol, "press") {
		t.Fatal("back action click not handled")
	}
	if env.browser.detail != nil {
		t.Fatal("back action did not close details")
	}
}

func TestPluginsBrowserEmptyState(t *testing.T) {
	env := t18SetupPluginsBrowser(t)
	root := t.TempDir()
	env.writeKnownMarketplaces(t, map[string]string{"alpha-market": filepath.Join(root, "missing.json")})
	env.launch(t)
	env.browser.tab = TabInstalled
	env.browser.selected = 0
	frame := env.browser.View()
	if !strings.Contains(frame, "No plugins installed.") {
		t.Fatalf("empty state missing:\n%s", frame)
	}
	if !strings.Contains(frame, "Discover") {
		t.Fatalf("tab bar missing:\n%s", frame)
	}
}

func TestPluginsBrowserLoadingState(t *testing.T) {
	t18SetLocale(t, "en")
	b := &PluginsBrowser{
		Props:       PluginsBrowserProps{Columns: 120},
		tab:         TabInstalled,
		catalogNote: "loading-catalog-now",
		loadResults: make(chan pluginsLoadResult, 1),
	}
	b.actions = NewPluginActions(b.reloadCatalogs, b.bumpInstalled)
	frame := b.View()
	if !strings.Contains(frame, "loading-catalog-now") || !strings.Contains(frame, "Plugins") {
		t.Fatalf("loading state wrong:\n%s", frame)
	}
}

func TestPluginsBrowserUsesThemeColors(t *testing.T) {
	env := t18SetupPluginsBrowser(t)
	manifestPath := env.writeMarketplace(t, "alpha-market", []map[string]any{{
		"name":    "hello",
		"source":  "./hello",
		"version": "1.0.0",
	}})
	env.writeKnownMarketplaces(t, map[string]string{"alpha-market": manifestPath})
	env.launch(t)
	env.browser.tab = TabInstalled
	env.browser.selected = 0
	previous := uiColorsEnabled
	uiColorsEnabled = true
	t.Cleanup(func() { uiColorsEnabled = previous })
	frame := env.browser.View()
	th := tuiTheme()
	if !strings.Contains(frame, tuiStyle("Plugins", th.Accent, true, false, false)) {
		t.Fatalf("title not colored with accent:\n%q", frame)
	}
	firstLine := strings.Split(frame, "\n")[0]
	if !strings.HasPrefix(strings.TrimLeft(firstLine, " "), "\x1b[") {
		t.Fatalf("frame border not colored:\n%q", firstLine)
	}
	hint := i18n.T("plugins.browser.installedHints", nil)
	foundHint := false
	for _, line := range strings.Split(frame, "\n") {
		if strings.Contains(line, hint) && strings.Contains(line, "\x1b[") {
			foundHint = true
			break
		}
	}
	if !foundHint {
		t.Fatalf("hint line not colored with secondary:\n%q", frame)
	}
}

func TestPluginsBrowserSpaceTogglesSelectedPlugin(t *testing.T) {
	env := t18SetupPluginsBrowser(t)
	manifestPath := env.writeMarketplace(t, "alpha-market", []map[string]any{{
		"name":    "hello",
		"source":  "./hello",
		"version": "1.0.0",
	}})
	env.writeKnownMarketplaces(t, map[string]string{"alpha-market": manifestPath})
	env.installOnDisk(t, "alpha-market", "hello", "1.0.0", nil)
	env.launch(t)
	env.browser.tab = TabPlugins
	env.browser.selected = 0
	if !strings.Contains(env.browser.View(), "enabled") {
		t.Fatalf("plugin not enabled initially:\n%s", env.browser.View())
	}
	env.browser.HandleKey(" ", lo18Key{Input: " "})
	if !strings.Contains(env.browser.View(), "disabled") {
		t.Fatalf("space did not disable plugin:\n%s", env.browser.View())
	}
	env.browser.HandleKey(" ", lo18Key{Input: " "})
	if !strings.Contains(env.browser.View(), "enabled") {
		t.Fatalf("space did not re-enable plugin:\n%s", env.browser.View())
	}
	raw, err := os.ReadFile(settings.GetUserSettingsPath(""))
	if err != nil || !strings.Contains(string(raw), "hello") {
		t.Fatalf("enabled state not written to settings: %v %s", err, raw)
	}
}

// tabRowOf 返回页签栏所在行（含多个页签标签的那一行）。
func tabRowOf(frame, label string) int {
	for row, line := range strings.Split(frame, "\n") {
		if strings.Contains(line, label) && strings.Contains(line, "Discover") && strings.Contains(line, "Errors") {
			return row
		}
	}
	return -1
}
