// MCP 选择器市场入口测试：选中“浏览 MCP 服务器”打开应用内市场而非浏览器。
//
// 来源：extensions/cli/src/ui/MCPSelector.marketplace.test.tsx
package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestTNT250MCPSelectorMarketplace(t *testing.T) {
	opened := 0
	model := NewMCPSelectorModel(MCPSelectorOptions{
		OnCancel:          func() {},
		OnOpenMarketplace: func() { opened++ },
		Connections:       []coreservices.MCPConnectionInfo{},
	})
	// 没有服务器时，返回之前唯一的菜单项是“浏览 MCP 服务器”。
	model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if opened != 1 {
		t.Fatalf("onOpenMarketplace calls = %d, want 1", opened)
	}
}
