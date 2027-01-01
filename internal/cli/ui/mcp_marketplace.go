// `/mcp market`：内置 MCP 服务器目录；回车把高亮项写入用户 mcp.json，
// 行上出现已安装标记，Esc 关闭。安装后需要重启才连接。
//
// 来源：extensions/cli/src/ui/MCPMarketplace.tsx
package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/mcp"
)

type uiMarketplaceStatus struct {
	message string
	isError bool
}

// MCPMarketplaceOptions 是市场界面的回调。
type MCPMarketplaceOptions struct {
	OnCancel func()
	// Home 覆盖全局目录（测试用）；空串使用 env 的 continueHome。
	Home    string
	Columns int
}

// MCPMarketplaceModel 是 MCP 市场界面的 Bubble Tea 模型。
type MCPMarketplaceModel struct {
	opts          MCPMarketplaceOptions
	selectedIndex int
	installed     map[string]struct{}
	status        *uiMarketplaceStatus
}

// NewMCPMarketplaceModel 创建市场模型并读取已安装列表。
func NewMCPMarketplaceModel(opts MCPMarketplaceOptions) *MCPMarketplaceModel {
	return &MCPMarketplaceModel{
		opts:      opts,
		installed: mcp.InstalledMarketplaceNames(opts.Home),
	}
}

func (m *MCPMarketplaceModel) Init() tea.Cmd { return nil }

// Update 处理上下选择、回车安装与 Esc 关闭。
func (m *MCPMarketplaceModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := uiKeyFromMessage(msg)
	if !ok {
		return m, nil
	}
	if key.escape || (key.ctrl && key.input == "c") {
		if m.opts.OnCancel != nil {
			m.opts.OnCancel()
		}
		return m, nil
	}
	catalog := mcp.MCPMarketplace
	if len(catalog) == 0 {
		return m, nil
	}
	if key.up {
		if m.selectedIndex <= 0 {
			m.selectedIndex = len(catalog) - 1
		} else {
			m.selectedIndex--
		}
		m.selectedIndex = (m.selectedIndex + len(catalog)) % len(catalog)
		return m, nil
	}
	if key.down {
		m.selectedIndex = (m.selectedIndex + 1) % len(catalog)
		return m, nil
	}
	if key.returnKey {
		index := m.selectedIndex
		if index < 0 {
			index = 0
		}
		if index >= len(catalog) {
			index = len(catalog) - 1
		}
		server := catalog[index]
		path, err := mcp.InstallMarketplaceServer(server, m.opts.Home, nil)
		if err != nil {
			message := i18n.T("mcp.marketFailed", map[string]any{"name": server.Title, "message": err.Error()})
			m.status = &uiMarketplaceStatus{message: message, isError: true}
			return m, nil
		}
		m.installed = mcp.InstalledMarketplaceNames(m.opts.Home)
		envNote := ""
		if len(server.EnvKeys) > 0 {
			envNote = " " + i18n.T("mcp.marketNeedsEnv", map[string]any{
				"keys": strings.Join(server.EnvKeys, ", "),
				"path": path,
			})
		}
		message := i18n.T("mcp.marketAdded", map[string]any{"name": server.Title, "path": path}) + envNote
		m.status = &uiMarketplaceStatus{message: message}
	}
	return m, nil
}

// View 渲染目录、当前配置路径、安装状态与提示。
func (m *MCPMarketplaceModel) View() tea.View { return tea.NewView(m.render()) }

func (m *MCPMarketplaceModel) render() string {
	lines := []string{
		ScreenSubtle(mcp.MarketplaceConfigPath(m.opts.Home)),
		"",
	}
	selected := uiSelected()
	for index, server := range mcp.MCPMarketplace {
		isSelected := index == m.selectedIndex
		_, isInstalled := m.installed[server.Name]
		prefix := "  "
		titleColor := "white"
		descColor := "gray"
		if isSelected {
			prefix = selected + " "
			titleColor = "cyan"
			descColor = "cyan"
		}
		desc := server.Description
		if isInstalled {
			desc += " · " + i18n.T("mcp.marketInstalled", nil)
		}
		lines = append(lines,
			uiStyle(prefix+uiPadRight(server.Title, 22), titleColor, "", isSelected, false, false, false, false)+
				uiStyle(desc, descColor, "", false, false, false, false, false))
	}
	if m.status != nil {
		lines = append(lines, "")
		if m.status.isError {
			lines = append(lines, ScreenError(m.status.message))
		} else {
			lines = append(lines, ScreenSuccess(m.status.message))
		}
	}
	columns := m.opts.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	return strings.Join(RenderScreenShell(ScreenShellProps{
		Title:   i18n.T("mcp.marketTitle", nil),
		Body:    lines,
		Footer:  i18n.T("mcp.marketHint", nil),
		Columns: columns,
	}), "\n")
}
