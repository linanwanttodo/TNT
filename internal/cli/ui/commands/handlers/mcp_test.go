// /mcp 处理器测试：默认打开已配置服务器列表、market 子命令打开目录、
// 列出禁用服务器与安全警告、编辑 mcp.json，以及安装前的披露门控。
//
// 来源：extensions/cli/src/ui/commands/handlers/mcp.test.ts
//
// 依赖 terms（同包并行线程 20.2 的 mcp.go）：
//   - func HandleMcp(args []string, deps ...McpCommandDeps) SlashCommandResult
//   - type McpCommandDeps struct { FetchJSON func(url string) (any, error); Cwd string }
package handlers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupMcpTest(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	return home
}

func writeMcpServers(t *testing.T, home string, servers map[string]any) {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{"mcpServers": servers})
	if err := os.WriteFile(filepath.Join(home, "mcp.json"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHandleMcp(t *testing.T) {
	t.Run("opens the configured-server list by default", func(t *testing.T) {
		setupMcpTest(t)
		if result := HandleMcp(nil); !result.OpenMcpSelector {
			t.Fatal("expected openMcpSelector")
		}
		if result := HandleMcp([]string{"list"}); !result.OpenMcpSelector {
			t.Fatal("expected openMcpSelector for list")
		}
	})

	t.Run("opens the marketplace for the market child", func(t *testing.T) {
		setupMcpTest(t)
		if result := HandleMcp([]string{"market"}); !result.OpenMcpMarketplace {
			t.Fatal("expected openMcpMarketplace")
		}
		if result := HandleMcp([]string{"MARKET"}); !result.OpenMcpMarketplace {
			t.Fatal("expected openMcpMarketplace for uppercase")
		}
	})

	t.Run("lists disabled servers with their state", func(t *testing.T) {
		home := setupMcpTest(t)
		writeMcpServers(t, home, map[string]any{
			"on":  map[string]any{"command": "on-server"},
			"off": map[string]any{"command": "off-server", "disabled": true},
		})
		result := HandleMcp([]string{"list"})
		if !strings.Contains(result.Output, "on: on-server") ||
			!strings.Contains(result.Output, "off: off-server [disabled]") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("warns about unpinned or date-versioned filesystem servers", func(t *testing.T) {
		home := setupMcpTest(t)
		writeMcpServers(t, home, map[string]any{
			"old": map[string]any{
				"command": "npx",
				"args":    []string{"-y", "@modelcontextprotocol/server-filesystem"},
			},
			"dated": map[string]any{
				"command": "npx",
				"args":    []string{"-y", "@modelcontextprotocol/server-filesystem@2026.8.31"},
			},
			"pinned": map[string]any{
				"command": "npx",
				"args":    []string{"-y", "@modelcontextprotocol/server-filesystem@2.5.0"},
			},
		})
		result := HandleMcp([]string{"list"})
		if !strings.Contains(result.Output, "old: npx\n    Warning: Security update required:") ||
			!strings.Contains(result.Output, "dated: npx\n    Warning: Security update required:") ||
			strings.Contains(result.Output, "pinned: npx\n    Warning:") {
			t.Fatalf("unexpected warning output: %q", result.Output)
		}
	})

	t.Run("removes, disables and enables servers in mcp.json", func(t *testing.T) {
		home := setupMcpTest(t)
		writeMcpServers(t, home, map[string]any{
			"alpha": map[string]any{"command": "alpha-server"},
			"beta":  map[string]any{"url": "https://example.com/mcp"},
		})
		disabled := HandleMcp([]string{"disable", "alpha"})
		if !strings.Contains(disabled.Output, "Disabled MCP server alpha") {
			t.Fatalf("unexpected disable output: %q", disabled.Output)
		}
		if servers := readMcpFile(t, home); servers["alpha"].(map[string]any)["disabled"] != true {
			t.Fatal("alpha should be disabled")
		}
		enabled := HandleMcp([]string{"enable", "alpha"})
		if !strings.Contains(enabled.Output, "Enabled MCP server alpha") {
			t.Fatalf("unexpected enable output: %q", enabled.Output)
		}
		removed := HandleMcp([]string{"remove", "beta"})
		if !strings.Contains(removed.Output, "Removed MCP server beta") {
			t.Fatalf("unexpected remove output: %q", removed.Output)
		}
		servers := readMcpFile(t, home)
		if len(servers) != 1 || servers["alpha"] == nil {
			t.Fatalf("unexpected servers: %v", servers)
		}
		missing := HandleMcp([]string{"remove", "ghost"})
		if !strings.Contains(missing.Output, "No MCP server named ghost") {
			t.Fatalf("unexpected missing output: %q", missing.Output)
		}
	})

	t.Run("discloses the install source and writes nothing without --yes", func(t *testing.T) {
		home := setupMcpTest(t)
		deps := MCPCommandDeps{FetchJSON: func(url string) (any, error) {
			return map[string]any{
				"name":        "io.github.example/weather",
				"title":       "Weather",
				"description": "Forecasts",
				"packages":    []any{map[string]any{"registry_type": "npm", "identifier": "@example/weather-mcp"}},
			}, nil
		}}
		gated := HandleMcp([]string{"install", "weather"}, deps)
		if !strings.Contains(gated.Output, "registry.modelcontextprotocol.io") ||
			!strings.Contains(gated.Output, "npx -y @example/weather-mcp") ||
			!strings.Contains(gated.Output, "--yes") {
			t.Fatalf("unexpected gated output: %q", gated.Output)
		}
		if _, err := os.Stat(filepath.Join(home, "mcp.json")); err == nil {
			t.Fatal("mcp.json should not be written without --yes")
		}
		installed := HandleMcp([]string{"install", "weather", "--yes"}, deps)
		if !strings.Contains(installed.Output, "Added Weather") {
			t.Fatalf("unexpected installed output: %q", installed.Output)
		}
		servers := readMcpFile(t, home)
		entry, _ := servers["io.github.example/weather"].(map[string]any)
		if entry == nil || entry["command"] != "npx" {
			t.Fatalf("unexpected server entry: %v", servers)
		}
	})
}

func readMcpFile(t *testing.T, home string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "mcp.json"))
	if err != nil {
		t.Fatalf("read mcp.json: %v", err)
	}
	var decoded struct {
		McpServers map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode mcp.json: %v", err)
	}
	return decoded.McpServers
}
