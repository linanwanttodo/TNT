// MCP 市场界面测试：回车安装高亮项并写 mcp.json、目录遍历与 env 提示、Esc 关闭不落盘。
//
// 来源：extensions/cli/src/ui/MCPMarketplace.test.tsx
package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/core/mcp"
)

func tnt250MarketServers(t *testing.T) map[string]map[string]any {
	t.Helper()
	home := os.Getenv("TNT_GLOBAL_DIR")
	path := mcp.MarketplaceConfigPath(home)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read mcp.json: %v", err)
	}
	var doc struct {
		McpServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse mcp.json: %v", err)
	}
	return doc.McpServers
}

func TestTNT250MCPMarketplace(t *testing.T) {
	t.Run("adds the highlighted server on enter", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", home)
		cancelCalls := 0
		model := NewMCPMarketplaceModel(MCPMarketplaceOptions{OnCancel: func() { cancelCalls++ }})
		if !strings.Contains(model.View().Content, "MCP marketplace") {
			t.Fatalf("frame:\n%s", model.View().Content)
		}
		model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		servers := tnt250MarketServers(t)
		filesystem := servers["filesystem"]
		if filesystem["command"] != "npx" {
			t.Fatalf("filesystem.command = %v, want npx", filesystem["command"])
		}
		frame := model.View().Content
		if !strings.Contains(frame, "Added Filesystem") || !strings.Contains(frame, "installed") {
			t.Fatalf("frame:\n%s", frame)
		}
	})

	t.Run("walks the catalog and reports the env a server needs", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", home)
		model := NewMCPMarketplaceModel(MCPMarketplaceOptions{OnCancel: func() {}})
		model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		servers := tnt250MarketServers(t)
		github := servers["github"]
		env, _ := github["env"].(map[string]any)
		if _, ok := env["GITHUB_PERSONAL_ACCESS_TOKEN"]; !ok {
			t.Fatalf("github env = %v", github["env"])
		}
		if !strings.Contains(model.View().Content, "GITHUB_PERSONAL_ACCESS_TOKEN") {
			t.Fatalf("frame:\n%s", model.View().Content)
		}
	})

	t.Run("escape closes without installing", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", home)
		cancelCalls := 0
		model := NewMCPMarketplaceModel(MCPMarketplaceOptions{OnCancel: func() { cancelCalls++ }})
		model.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		if cancelCalls != 1 {
			t.Fatalf("onCancel calls = %d, want 1", cancelCalls)
		}
		if _, err := os.Stat(filepath.Join(home, "mcp.json")); !os.IsNotExist(err) {
			t.Fatalf("mcp.json should not exist, err = %v", err)
		}
	})
}
