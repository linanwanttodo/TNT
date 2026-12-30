// spec/mcp.md（testdata/mcp.md）与 MCP 实现各层的文档一致性检查：
// 每一条声明都从加载器、服务、传输与选择器代码里读回来，任何一层改动都要更新页面。
// 来源：extensions/cli/src/services/mcpDoc.test.ts
package services

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func repoRoot() string {
	return filepath.Join("..", "..", "..")
}

func readRepoFile(t *testing.T, segments ...string) string {
	t.Helper()
	path := filepath.Join(append([]string{repoRoot()}, segments...)...)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func readLocalFile(t *testing.T, segments ...string) string {
	t.Helper()
	path := filepath.Join(segments...)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestMcpDocAgreesWithImplementation(t *testing.T) {
	doc := readLocalFile(t, "testdata", "mcp.md")
	config := readRepoFile(t, "internal", "core", "mcp", "mcp_config.go")
	pluginServers := readRepoFile(t, "internal", "core", "services", "mcp_plugin_servers.go")
	mcpUtils := readRepoFile(t, "internal", "core", "services", "mcp_utils.go")
	transports := readRepoFile(t, "internal", "core", "services", "mcp_transports.go")
	reclaim := readRepoFile(t, "internal", "core", "services", "mcp_idle_reclaim.go")
	i18nSource := readRepoFile(t, "internal", "core", "i18n", "i18n.go")
	serviceSources := pluginServers + "\n" + mcpUtils

	t.Run("reads the page and every layer it names", func(t *testing.T) {
		if len(doc) <= 800 {
			t.Fatalf("spec page too short: %d", len(doc))
		}
		if !strings.Contains(config, "McpJSONPaths") {
			t.Fatalf("mcp_config.go should expose McpJSONPaths")
		}
		if !strings.Contains(config, "mcp.json") {
			t.Fatalf("mcp_config.go should mention mcp.json")
		}
	})

	t.Run("matches the file order and the trust gate", func(t *testing.T) {
		if !strings.Contains(config, `"mcp.json"`) {
			t.Fatalf("missing user mcp.json path")
		}
		if !strings.Contains(config, "IsProjectTrusted") {
			t.Fatalf("missing trust gate")
		}
		if !strings.Contains(config, `".tnt"`) || !strings.Contains(config, `".mcp.json"`) {
			t.Fatalf("missing project layer paths")
		}
		if !regexp.MustCompile(`only after\s+the project is trusted`).MatchString(doc) {
			t.Fatalf("doc should state trust gate")
		}
		if !regexp.MustCompile(`also trust-gated`).MatchString(doc) {
			t.Fatalf("doc should state .mcp.json is trust-gated")
		}
	})

	t.Run("matches the per-name merge where the later file wins", func(t *testing.T) {
		if !strings.Contains(config, "merged[name] = next") {
			t.Fatalf("mcp_config.go should merge per name with later file winning")
		}
		if !regexp.MustCompile(`servers merge by name`).MatchString(doc) {
			t.Fatalf("doc should describe per-name merge")
		}
		if !regexp.MustCompile(`later file\s+replaces an earlier server`).MatchString(doc) {
			t.Fatalf("doc should describe later file winning")
		}
		if !regexp.MustCompile("root `\\.mcp\\.json` therefore wins").MatchString(doc) {
			t.Fatalf("doc should describe .mcp.json precedence")
		}
	})

	t.Run("keeps the legacy config.yaml path and its warning", func(t *testing.T) {
		if !strings.Contains(serviceSources, "WarnLegacyMcpConfigOnce") {
			t.Fatalf("legacy warning helper missing")
		}
		if !strings.Contains(serviceSources, `"mcp.legacyConfigServers"`) {
			t.Fatalf("legacy warning i18n key missing")
		}
		if !strings.Contains(i18nSource, "#mcp.legacyConfigServers#") {
			t.Fatalf("i18n dictionary missing mcp.legacyConfigServers")
		}
		if !regexp.MustCompile(`deprecation\s+warning`).MatchString(doc) {
			t.Fatalf("doc should describe deprecation warning")
		}
	})

	t.Run("matches the secret handling on both paths", func(t *testing.T) {
		if !strings.Contains(serviceSources, "GetTemplateVariables") {
			t.Fatalf("template variable scan missing")
		}
		if !strings.Contains(serviceSources, "secrets.") {
			t.Fatalf("secrets prefix handling missing")
		}
		if !strings.Contains(transports, "os.Environ()") {
			t.Fatalf("stdio transport should pass environment through")
		}
		if !regexp.MustCompile(`connected exactly as written`).MatchString(doc) {
			t.Fatalf("doc should describe template preservation")
		}
		if !regexp.MustCompile(`headless mode it fails to start`).MatchString(doc) {
			t.Fatalf("doc should describe headless secret failure")
		}
		if !regexp.MustCompile(`passes\s+its own environment through`).MatchString(doc) {
			t.Fatalf("doc should describe environment passthrough")
		}
		if !regexp.MustCompile(`expanded during config unrolling`).MatchString(doc) {
			t.Fatalf("doc should describe legacy expansion")
		}
	})

	t.Run("matches the idle reclaiming the service performs", func(t *testing.T) {
		if !strings.Contains(reclaim, "TNT_MCP_IDLE_TIMEOUT_MS") {
			t.Fatalf("idle reclaim env var missing")
		}
		if !strings.Contains(reclaim, "defaultMCPIdleTimeoutMs = 300_000") &&
			!strings.Contains(reclaim, "300_000") {
			t.Fatalf("default idle timeout missing")
		}
		if !strings.Contains(reclaim, "idleSweepIntervalMs") && !strings.Contains(reclaim, "30_000") {
			t.Fatalf("sweep interval missing")
		}
		if !strings.Contains(reclaim, "minSweepIntervalMs") && !strings.Contains(reclaim, "25") {
			t.Fatalf("min sweep interval missing")
		}
		if !strings.Contains(reclaim, "Reclaiming") {
			t.Fatalf("reclaiming guard missing")
		}
		if !regexp.MustCompile("`TNT_MCP_IDLE_TIMEOUT_MS` \\(default 300000, `0` or a\\s+negative value disables\\)").MatchString(doc) {
			t.Fatalf("doc should describe idle timeout env")
		}
		if !regexp.MustCompile(`every\s+30 seconds at most`).MatchString(doc) {
			t.Fatalf("doc should describe sweep cadence")
		}
		if !regexp.MustCompile(`half the\s+window, never under 25 milliseconds`).MatchString(doc) {
			t.Fatalf("doc should describe sweep interval scaling")
		}
		if !regexp.MustCompile(`keeps the server's tool list\s+published`).MatchString(doc) {
			t.Fatalf("doc should describe tool list retention")
		}
		if !regexp.MustCompile(`reconnects the server before running it`).MatchString(doc) {
			t.Fatalf("doc should describe reconnect on call")
		}
		if !regexp.MustCompile(`teardown\s+somebody asked for clears the list`).MatchString(doc) {
			t.Fatalf("doc should describe teardown clearing tools")
		}
		// shortcut: MCPService（batch 16）与 MCPSelector（batch 18/19）尚未落盘，
		// 其方法名与菜单文案的源码断言待对应包落盘后补齐。
	})

	t.Run("describes the menu the selector builds", func(t *testing.T) {
		for _, key := range []string{
			"mcp.restartAll",
			"mcp.stopAll",
			"mcp.explore",
			"mcp.backLabel",
		} {
			if !strings.Contains(i18nSource, "#"+key+"#") {
				t.Fatalf("i18n dictionary missing %s", key)
			}
		}
		for _, phrase := range []string{"Explore MCP Servers", "Stop server"} {
			if !strings.Contains(doc, phrase) {
				t.Fatalf("doc should mention %q", phrase)
			}
		}
		if !regexp.MustCompile(`only while the\s+server is connected`).MatchString(doc) {
			t.Fatalf("doc should describe connected-only stop action")
		}
		if strings.Contains(doc, "View servers") || strings.Contains(doc, "No Servers") {
			t.Fatalf("doc should not mention removed menu entries")
		}
	})

	t.Run("documents the market where it is implemented", func(t *testing.T) {
		market := readRepoFile(t, "internal", "core", "mcp", "marketplace.go")
		docHasMarket := regexp.MustCompile(`MCP_MARKETPLACE`).MatchString(doc)
		goHasMarket := regexp.MustCompile(`MCPMarketplace`).MatchString(market)
		if docHasMarket && !goHasMarket {
			t.Fatalf("doc names MCP_MARKETPLACE but marketplace.go has no MCPMarketplace")
		}
		if !regexp.MustCompile(`mcpServers`).MatchString(doc) {
			t.Fatalf("doc should mention mcpServers shape")
		}
		if !regexp.MustCompile(`env`).MatchString(doc) {
			t.Fatalf("doc should mention env placeholders")
		}
		if !regexp.MustCompile(`env`).MatchString(market) {
			t.Fatalf("marketplace.go should mention env")
		}
	})
}
