// MCP 服务器选择器：列出连接状态、工具/提示词数量，提供单服务器详情、
// 重启/停止操作与“浏览 MCP 服务器”入口。
//
// 来源：extensions/cli/src/ui/MCPSelector.tsx
package ui

import (
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

type uiMCPServerStatus struct {
	icon       string
	color      string
	statusText string
}

func uiMCPServerStatusDisplay(conn coreservices.MCPConnectionInfo, theme uiThemeTokens) uiMCPServerStatus {
	status := uiMCPServerStatus{icon: "⚪️", color: theme.TextPrimary, statusText: i18n.T("mcp.statusIdle", nil)}
	switch conn.Status {
	case "connecting":
		status.icon = "🟡"
		status.color = theme.StatusWarning
		status.statusText = i18n.T("mcp.statusConnecting", nil)
	case "error":
		status.icon = "🔴"
		status.color = theme.StatusError
		status.statusText = i18n.T("mcp.statusError", nil)
	case "connected":
		if len(conn.Warnings) > 0 {
			status.icon = "🟡"
			status.color = theme.StatusWarning
			status.statusText = i18n.T("mcp.statusWithWarnings", nil)
		} else {
			status.icon = "🟢"
			status.color = theme.StatusSuccess
			status.statusText = i18n.T("mcp.statusConnected", nil)
		}
	}
	return status
}

type uiMCPMenuItem struct {
	label string
	value string
}

type uiMCPSelectorMessage struct {
	text string
	tone string // "success" | "error"
}

// MCPSelectorOptions 是选择器需要的状态来源与回调。
type MCPSelectorOptions struct {
	OnCancel          func()
	OnOpenMarketplace func()
	// Connections 非 nil 时直接作为连接列表（测试注入）；nil 时读取全局 MCP 服务状态。
	Connections []coreservices.MCPConnectionInfo
	// Service 为空时使用进程级 services.Services.MCP。
	Service *coreservices.MCPService
}

// MCPSelectorModel 是 MCP 选择器的 Bubble Tea 模型。
type MCPSelectorModel struct {
	opts           MCPSelectorOptions
	menuState      string // "main" | "server-detail"
	selectedServer string
	selectedIndex  int
	message        *uiMCPSelectorMessage
}

// NewMCPSelectorModel 创建选择器模型。
func NewMCPSelectorModel(opts MCPSelectorOptions) *MCPSelectorModel {
	return &MCPSelectorModel{opts: opts, menuState: "main"}
}

func (m *MCPSelectorModel) Init() tea.Cmd { return nil }

func (m *MCPSelectorModel) connections() []coreservices.MCPConnectionInfo {
	if m.opts.Connections != nil {
		return m.opts.Connections
	}
	if service := m.service(); service != nil {
		return service.GetState().Connections
	}
	if state, ok := uiContainerService[coreservices.MCPServiceState](coreservices.ServiceNames["MCP"]); ok {
		return state.Connections
	}
	return nil
}

func (m *MCPSelectorModel) service() *coreservices.MCPService {
	if m.opts.Service != nil {
		return m.opts.Service
	}
	if state, ok := uiContainerService[coreservices.MCPServiceState](coreservices.ServiceNames["MCP"]); ok {
		if service, ok := state.McpService.(*coreservices.MCPService); ok {
			return service
		}
	}
	return nil
}

func uiMCPItemToolName(tool map[string]any) string {
	if name, ok := tool["name"].(string); ok {
		return name
	}
	return ""
}

func (m *MCPSelectorModel) mainMenuItems(theme uiThemeTokens) []uiMCPMenuItem {
	connections := m.connections()
	options := make([]uiMCPMenuItem, 0, len(connections)+3)
	for _, conn := range connections {
		display := uiMCPServerStatusDisplay(conn, theme)
		label := display.icon + " " + conn.Config.Name
		if conn.Status == coreservices.MCPServerStatusConnected {
			toolsCount := len(conn.Tools)
			promptsCount := len(conn.Prompts)
			counts := make([]string, 0, 2)
			if toolsCount > 0 {
				counts = append(counts, i18n.T("mcp.toolsCount", map[string]any{"count": toolsCount}))
			}
			if promptsCount > 0 {
				counts = append(counts, i18n.T("mcp.promptsCount", map[string]any{"count": promptsCount}))
			}
			if len(counts) > 0 {
				label += " (" + strings.Join(counts, " ") + ")"
			}
		}
		options = append(options, uiMCPMenuItem{label: label, value: "server:" + conn.Config.Name})
	}
	if len(connections) > 0 {
		options = append(options,
			uiMCPMenuItem{label: i18n.T("mcp.restartAll", nil), value: "restart-all"},
			uiMCPMenuItem{label: i18n.T("mcp.stopAll", nil), value: "stop-all"},
		)
	}
	options = append(options, uiMCPMenuItem{label: i18n.T("mcp.explore", nil), value: "explore-mcp-servers"})
	return options
}

func (m *MCPSelectorModel) serverDetailItems() []uiMCPMenuItem {
	if m.selectedServer == "" {
		return nil
	}
	var serverInfo *coreservices.MCPConnectionInfo
	connections := m.connections()
	for i := range connections {
		if connections[i].Config.Name == m.selectedServer {
			serverInfo = &connections[i]
			break
		}
	}
	if serverInfo == nil {
		return nil
	}
	items := []uiMCPMenuItem{{label: i18n.T("mcp.restartOne", nil), value: "restart"}}
	if serverInfo.Status == coreservices.MCPServerStatusConnected {
		items = append(items, uiMCPMenuItem{label: i18n.T("mcp.stopOne", nil), value: "stop"})
	}
	return items
}

func (m *MCPSelectorModel) items(theme uiThemeTokens) []uiMCPMenuItem {
	var items []uiMCPMenuItem
	switch m.menuState {
	case "main":
		items = m.mainMenuItems(theme)
	case "server-detail":
		items = m.serverDetailItems()
	}
	return append(items, uiMCPMenuItem{label: i18n.T("mcp.backLabel", nil), value: "back"})
}

func (m *MCPSelectorModel) handleBack() {
	if m.menuState == "server-detail" {
		m.selectedServer = ""
		m.menuState = "main"
		m.selectedIndex = 0
	} else if m.opts.OnCancel != nil {
		m.opts.OnCancel()
	}
	m.message = nil
}

// Update 处理菜单浏览与选择操作。
func (m *MCPSelectorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := uiKeyFromMessage(msg)
	if !ok {
		return m, nil
	}
	if key.escape || (key.ctrl && key.input == "c") {
		m.handleBack()
		return m, nil
	}
	theme := uiDefaultTheme
	items := m.items(theme)
	maxIndex := len(items) - 1
	if maxIndex < 0 {
		maxIndex = 0
	}
	if key.up {
		if m.selectedIndex <= 0 {
			m.selectedIndex = maxIndex
		} else {
			m.selectedIndex--
		}
		return m, nil
	}
	if key.down {
		if m.selectedIndex >= maxIndex {
			m.selectedIndex = 0
		} else {
			m.selectedIndex++
		}
		return m, nil
	}
	if key.returnKey {
		index := m.selectedIndex
		if index < 0 {
			index = 0
		}
		if index >= len(items) {
			return m, nil
		}
		selected := items[index]
		m.message = nil
		if m.menuState == "main" {
			m.handleMainMenuSelect(selected.value)
		} else {
			m.handleServerAction(selected.value)
		}
	}
	return m, nil
}

func (m *MCPSelectorModel) handleMainMenuSelect(value string) {
	if strings.HasPrefix(value, "server:") {
		m.selectedServer = strings.TrimPrefix(value, "server:")
		m.menuState = "server-detail"
		m.selectedIndex = 0
		return
	}
	service := m.service()
	switch value {
	case "restart-all":
		if service != nil {
			if err := service.RestartAllServers(); err != nil {
				m.setError(err)
				return
			}
		}
		m.message = &uiMCPSelectorMessage{text: i18n.T("mcp.restarted", nil), tone: "success"}
	case "stop-all":
		if service != nil {
			if err := service.ShutdownConnections(); err != nil {
				m.setError(err)
				return
			}
		}
		m.message = &uiMCPSelectorMessage{text: i18n.T("mcp.stopped", nil), tone: "success"}
	case "explore-mcp-servers":
		if m.opts.OnOpenMarketplace != nil {
			m.opts.OnOpenMarketplace()
		}
	case "back":
		if m.opts.OnCancel != nil {
			m.opts.OnCancel()
		}
	}
}

func (m *MCPSelectorModel) handleServerAction(action string) {
	service := m.service()
	switch action {
	case "restart":
		if m.selectedServer == "" {
			return
		}
		if service != nil {
			if err := service.RestartServer(m.selectedServer); err != nil {
				m.setError(err)
				return
			}
		}
		m.message = &uiMCPSelectorMessage{text: i18n.T("mcp.serverRestarted", map[string]any{"name": m.selectedServer}), tone: "success"}
	case "stop":
		if m.selectedServer == "" {
			return
		}
		if service != nil {
			if err := service.StopServer(m.selectedServer); err != nil {
				m.setError(err)
				return
			}
		}
		m.message = &uiMCPSelectorMessage{text: i18n.T("mcp.serverStopped", map[string]any{"name": m.selectedServer}), tone: "success"}
	case "back":
		m.handleBack()
	}
}

func (m *MCPSelectorModel) setError(err error) {
	m.message = &uiMCPSelectorMessage{
		text: i18n.T("mcp.actionError", map[string]any{"message": err.Error()}),
		tone: "error",
	}
}

var uiMCPSecretRe = regexp.MustCompile(`\$\{\{.*\}\}`)

func uiShellQuoteArgs(args []string) string {
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		quoted = append(quoted, util.SanitizeShellArgument(arg))
	}
	return strings.Join(quoted, " ")
}

func (m *MCPSelectorModel) serverConfigText(conn coreservices.MCPConnectionInfo) string {
	var configText string
	if conn.Config.Command != "" {
		cmd := util.SanitizeShellArgument(conn.Config.Command)
		if len(conn.Config.Args) > 0 {
			cmd = uiShellQuoteArgs(append([]string{conn.Config.Command}, conn.Config.Args...))
		}
		if cmd != "" {
			configText = i18n.T("mcp.commandFragment", map[string]any{"command": cmd})
		}
	} else if conn.Config.URL != "" {
		configText = i18n.T("mcp.urlFragment", map[string]any{"url": conn.Config.URL})
	}
	return uiMCPSecretRe.ReplaceAllString(configText, "(secret)")
}

// View 渲染标题、状态、消息、详情与菜单项。
func (m *MCPSelectorModel) View() tea.View { return tea.NewView(m.render()) }

func (m *MCPSelectorModel) render() string {
	theme := uiDefaultTheme
	connections := m.connections()
	lines := make([]string, 0, 32)
	if m.menuState == "server-detail" && m.selectedServer != "" {
		lines = append(lines, uiStyle(i18n.T("mcp.serverTitle", map[string]any{"name": m.selectedServer}), theme.Accent, "", true, false, false, false, false))
	} else {
		lines = append(lines, uiStyle(i18n.T("mcp.title", nil), theme.Accent, "", true, false, false, false, false))
	}
	if len(connections) == 0 {
		lines = append(lines, uiStyle(i18n.T("mcp.none", nil), theme.TextSecondary, "", false, false, false, false, false))
	}
	if m.menuState == "server-detail" && m.selectedServer != "" {
		for _, conn := range connections {
			if conn.Config.Name != m.selectedServer {
				continue
			}
			display := uiMCPServerStatusDisplay(conn, theme)
			configText := m.serverConfigText(conn)
			lines = append(lines, uiStyle(i18n.T("mcp.statusLabel", nil), theme.TextSecondary, "", false, false, false, false, true)+" "+
				uiStyle(display.statusText, display.color, "", false, false, false, false, false)+configText)
			break
		}
	}
	lines = append(lines, "")
	if m.message != nil {
		color := theme.StatusSuccess
		if m.message.tone == "error" {
			color = theme.StatusError
		}
		lines = append(lines, uiStyle(m.message.text, color, "", false, false, false, false, false), "")
	}
	if m.menuState == "server-detail" {
		lines = append(lines, m.serverInfoLines(theme)...)
	}
	items := m.items(theme)
	selectedIndex := m.selectedIndex
	if selectedIndex < 0 {
		selectedIndex = 0
	}
	if selectedIndex >= len(items) {
		selectedIndex = len(items) - 1
	}
	for index, item := range items {
		isSelected := index == selectedIndex
		color := theme.TextPrimary
		prefix := "  "
		if isSelected {
			prefix = "> "
			color = theme.Accent
		}
		lines = append(lines, uiStyle(prefix+item.label, color, "", isSelected, false, false, false, false))
	}
	lines = append(lines, "", uiStyle(i18n.T("mcp.footerHint", nil), "", "", false, false, false, false, true))
	return strings.Join(lines, "\n")
}

func (m *MCPSelectorModel) serverInfoLines(theme uiThemeTokens) []string {
	var serverInfo *coreservices.MCPConnectionInfo
	connections := m.connections()
	for i := range connections {
		if connections[i].Config.Name == m.selectedServer {
			serverInfo = &connections[i]
			break
		}
	}
	if serverInfo == nil {
		return nil
	}
	lines := make([]string, 0, 16)
	if serverInfo.Status == coreservices.MCPServerStatusError && serverInfo.Error != "" {
		lines = append(lines,
			uiStyle(i18n.T("mcp.errorLabel", nil), theme.StatusError, "", true, false, false, false, false),
			uiStyle(serverInfo.Error, theme.StatusError, "", false, false, false, false, false),
		)
	}
	if len(serverInfo.Warnings) > 0 {
		lines = append(lines, uiStyle(i18n.T("mcp.warningsLabel", nil), theme.StatusWarning, "", true, false, false, false, false))
		for _, warning := range serverInfo.Warnings {
			lines = append(lines, uiStyle("• "+warning, theme.StatusWarning, "", false, false, false, false, false))
		}
	}
	if len(serverInfo.Prompts) > 0 {
		lines = append(lines, uiStyle(i18n.T("mcp.promptsLabel", map[string]any{"count": len(serverInfo.Prompts)}), theme.Accent, "", false, false, false, false, false))
		for _, prompt := range serverInfo.Prompts {
			lines = append(lines, uiStyle("• "+uiMCPItemToolName(prompt), "", "", false, false, false, false, true))
		}
	}
	if len(serverInfo.Tools) > 0 {
		lines = append(lines, uiStyle(i18n.T("mcp.toolsLabel", map[string]any{"count": len(serverInfo.Tools)}), theme.Accent, "", false, false, false, false, false))
		for _, tool := range serverInfo.Tools {
			lines = append(lines, uiStyle("• "+uiMCPItemToolName(tool), "", "", false, false, false, false, true))
		}
	}
	return lines
}
